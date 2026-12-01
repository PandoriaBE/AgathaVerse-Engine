package netutil

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var (
	cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")
	zeroPrefix  = netip.MustParsePrefix("0.0.0.0/8")
)

// IsBlockedIP reports whether ip points to loopback, private, link-local,
// multicast, unspecified, CGNAT (100.64.0.0/10), or 0.0.0.0/8 space.
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if addr, ok := netip.AddrFromSlice(ip); ok {
		addr = addr.Unmap()
		if cgnatPrefix.Contains(addr) || zeroPrefix.Contains(addr) {
			return true
		}
		if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
			return true
		}
	}
	return false
}

// ValidatePublicURL verifies that raw is an http(s) URL and, unless allowPrivate
// is set (for unit tests), rejects localhost, *.local, *.internal, and blocked IPs.
func ValidatePublicURL(raw string, allowPrivate bool) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return errors.New("invalid url")
	}
	if !allowPrivate {
		host := strings.ToLower(u.Hostname())
		if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
			return errors.New("private host blocked")
		}
		if ip := net.ParseIP(host); ip != nil && IsBlockedIP(ip) {
			return errors.New("private ip blocked")
		}
	}
	return nil
}

// NewHTTPClient returns an HTTP client hardened against SSRF and redirect-to-private attacks.
// Pass timeout == 0 for long-lived media streaming (ResponseHeaderTimeout still applies).
func NewHTTPClient(timeout time.Duration, allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}
	headerTimeout := 20 * time.Second
	if timeout > 0 && timeout < headerTimeout {
		headerTimeout = timeout
	}
	transport := &http.Transport{
		Proxy:                 nil, // Never allow env proxy to bypass SSRF dial checks.
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: headerTimeout,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if allowPrivate {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil || len(ips) == 0 {
				return nil, errors.New("proxy host resolution failed")
			}
			for _, ipAddr := range ips {
				if IsBlockedIP(ipAddr.IP) {
					return nil, errors.New("proxy target ip not allowed")
				}
			}
			// Prefer IPv4 addresses first so IPv4-only VPS hosts do not stall on unreachable AAAA records,
			// while still falling back across every validated resolved IP.
			ordered := make([]net.IPAddr, 0, len(ips))
			for _, ipAddr := range ips {
				if ipAddr.IP.To4() != nil {
					ordered = append(ordered, ipAddr)
				}
			}
			for _, ipAddr := range ips {
				if ipAddr.IP.To4() == nil {
					ordered = append(ordered, ipAddr)
				}
			}
			var lastErr error
			for _, ipAddr := range ordered {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
				if ctx.Err() != nil {
					break
				}
			}
			return nil, lastErr
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("invalid redirect scheme")
			}
			if !allowPrivate {
				host := strings.ToLower(req.URL.Hostname())
				if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
					return errors.New("redirect to private host blocked")
				}
				if ip := net.ParseIP(host); ip != nil && IsBlockedIP(ip) {
					return errors.New("redirect to private ip blocked")
				}
			}
			return nil
		},
	}
}
