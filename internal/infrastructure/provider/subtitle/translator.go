package subtitle

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sync/singleflight"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// ErrPartialTranslation is returned alongside best-effort translated output when one or more
// batches failed (e.g. upstream 429/timeout) so callers can serve it with Cache-Control: no-store
// without persisting incomplete output into permanent caches.
var ErrPartialTranslation = errors.New("partial subtitle translation")

var errProviderRateLimited = errors.New("translation provider rate limited")

var (
	batchMarkerPattern       = regexp.MustCompile(`^\s*\[\[\s*(\d+)\s*\]\]\s*(.*)$`)
	inlineBatchMarkerPattern = regexp.MustCompile(`\[\[\s*(\d+)\s*\]\]`)
	bingIGPattern            = regexp.MustCompile(`IG:"([^"]+)"`)
	bingIIDPattern           = regexp.MustCompile(`data-iid="([^"]+)"`)
	bingAbuseParamsPattern   = regexp.MustCompile(`params_AbusePreventionHelper\s*=\s*\[(\d+),\s*"([^"]+)"`)
)

const (
	maxTranslatorCacheBytes    = 16 << 20 // 16 MB
	maxTranslateWorkers        = 4
	defaultGoogleMaxConcurrent = 2
	defaultGoogleMinInterval   = 350 * time.Millisecond
	defaultGoogleCooldown      = 2 * time.Minute
	defaultBingCooldown        = 2 * time.Minute
	defaultBingTokenTTL        = 8 * time.Minute
	defaultBingMaxChars        = 850
	defaultMyMemoryCooldown    = 10 * time.Minute
	defaultOfficialCooldown    = 2 * time.Minute
	defaultTranslateAPIURL     = "https://translate.googleapis.com/translate_a/single"
	defaultBingPageURL         = "https://www.bing.com/translator"
	defaultBingTranslateURL    = "https://www.bing.com/ttranslatev3"
	defaultMyMemoryAPIURL      = "https://api.mymemory.translated.net/get"
	defaultAzureAPIURL         = "https://api.cognitive.microsofttranslator.com/translate"
	defaultDeepLFreeAPIURL     = "https://api-free.deepl.com/v2/translate"
	defaultDeepLProAPIURL      = "https://api.deepl.com/v2/translate"
)

// TranslatorConfig configures primary/fallback translation providers and burst pacing.
type TranslatorConfig struct {
	Provider              string // "auto" (default), "azure", "deepl", "google", "bing", "mymemory"
	AzureKey              string
	AzureRegion           string
	AzureEndpoint         string
	DeepLKey              string
	DeepLEndpoint         string
	BingPageEndpoint      string
	BingTranslateEndpoint string
	MyMemoryEmail         string
	MyMemoryEndpoint      string
	GoogleEndpoint        string
	GoogleMinInterval     time.Duration
	GoogleMaxConcurrent   int
	GoogleCooldown        time.Duration
}

type Translator struct {
	client            *http.Client
	provider          string
	endpoint          string
	azureKey          string
	azureRegion       string
	azureEndpoint     string
	deeplKey          string
	deeplEndpoint     string
	bingPageURL       string
	bingTranslateURL  string
	myMemoryEmail     string
	myMemoryEndpoint  string
	googleMinInterval time.Duration
	googleCooldown    time.Duration
	googleSem         chan struct{}
	bingSem           chan struct{}
	forcePacing       bool

	paceMu       sync.Mutex
	googleNextAt time.Time

	bingMu      sync.Mutex
	bingIG      string
	bingIID     string
	bingKey     string
	bingToken   string
	bingCookies []*http.Cookie
	bingExp     time.Time
	bingCounter int

	breakerMu            sync.Mutex
	googleBlockedUntil   time.Time
	bingBlockedUntil     time.Time
	azureBlockedUntil    time.Time
	deeplBlockedUntil    time.Time
	myMemoryBlockedUntil time.Time

	mu         sync.RWMutex
	cache      map[string]string
	cacheBytes int
	group      singleflight.Group
}

func NewTranslator() *Translator {
	return NewTranslatorWithConfig(TranslatorConfig{})
}

func NewTranslatorWithConfig(cfg TranslatorConfig) *Translator {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		provider = "auto"
	}
	googleEP := strings.TrimSpace(cfg.GoogleEndpoint)
	if googleEP == "" {
		googleEP = defaultTranslateAPIURL
	}
	bingPageEP := strings.TrimSpace(cfg.BingPageEndpoint)
	if bingPageEP == "" {
		bingPageEP = defaultBingPageURL
	}
	bingTranslateEP := strings.TrimSpace(cfg.BingTranslateEndpoint)
	if bingTranslateEP == "" {
		bingTranslateEP = defaultBingTranslateURL
	}
	myMemoryEP := strings.TrimSpace(cfg.MyMemoryEndpoint)
	if myMemoryEP == "" {
		myMemoryEP = defaultMyMemoryAPIURL
	}
	azureEP := strings.TrimSpace(cfg.AzureEndpoint)
	if azureEP == "" {
		azureEP = defaultAzureAPIURL
	}
	deeplKey := strings.TrimSpace(cfg.DeepLKey)
	deeplEP := strings.TrimSpace(cfg.DeepLEndpoint)
	if deeplEP == "" {
		if strings.HasSuffix(deeplKey, ":fx") {
			deeplEP = defaultDeepLFreeAPIURL
		} else {
			deeplEP = defaultDeepLProAPIURL
		}
	}
	maxConc := cfg.GoogleMaxConcurrent
	if maxConc <= 0 {
		maxConc = defaultGoogleMaxConcurrent
	}
	minInterval := cfg.GoogleMinInterval
	if minInterval == 0 && cfg.GoogleEndpoint == "" {
		minInterval = defaultGoogleMinInterval
	}
	cooldown := cfg.GoogleCooldown
	if cooldown <= 0 {
		cooldown = defaultGoogleCooldown
	}

	return &Translator{
		provider:          provider,
		endpoint:          googleEP,
		azureKey:          strings.TrimSpace(cfg.AzureKey),
		azureRegion:       strings.TrimSpace(cfg.AzureRegion),
		azureEndpoint:     azureEP,
		deeplKey:          deeplKey,
		deeplEndpoint:     deeplEP,
		bingPageURL:       bingPageEP,
		bingTranslateURL:  bingTranslateEP,
		myMemoryEmail:     strings.TrimSpace(cfg.MyMemoryEmail),
		myMemoryEndpoint:  myMemoryEP,
		googleMinInterval: minInterval,
		googleCooldown:    cooldown,
		googleSem:         make(chan struct{}, maxConc),
		bingSem:           make(chan struct{}, 4),
		client: &http.Client{
			Timeout: 15 * time.Second,
			// Do not follow 302 redirects (e.g. Google /sorry rate-limit redirect) so we detect and trip breaker immediately.
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment,
				DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
					d := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
					host, port, err := net.SplitHostPort(addr)
					if err != nil {
						return d.DialContext(ctx, network, addr)
					}
					if ip := net.ParseIP(host); ip != nil {
						return d.DialContext(ctx, network, addr)
					}
					ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
					if err != nil || len(ips) == 0 {
						return d.DialContext(ctx, network, addr)
					}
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
						conn, dialErr := d.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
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
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 20,
				IdleConnTimeout:     90 * time.Second,
				TLSHandshakeTimeout: 10 * time.Second,
			},
		},
		cache: make(map[string]string),
	}
}

func (t *Translator) cacheKey(content, targetLang string) string {
	h := sha256.Sum256([]byte(content + ":" + targetLang))
	return hex.EncodeToString(h[:])
}

func (t *Translator) batchWorkers(jobCount int) int {
	workers := maxTranslateWorkers
	if t.azureKey == "" && t.deeplKey == "" && !t.isBlocked(&t.googleBlockedUntil) && t.provider != "bing" {
		if cap(t.googleSem) > 0 && cap(t.googleSem) < workers {
			workers = cap(t.googleSem)
		}
	}
	if jobCount < workers {
		workers = jobCount
	}
	if workers < 1 {
		workers = 1
	}
	return workers
}

func (t *Translator) isBlocked(until *time.Time) bool {
	t.breakerMu.Lock()
	defer t.breakerMu.Unlock()
	return time.Now().Before(*until)
}

func (t *Translator) tripBreaker(until *time.Time, d time.Duration) {
	if d <= 0 {
		return
	}
	t.breakerMu.Lock()
	defer t.breakerMu.Unlock()
	next := time.Now().Add(d)
	if next.After(*until) {
		*until = next
	}
}

func (t *Translator) waitGoogleSlot(ctx context.Context) error {
	interval := t.googleMinInterval
	// Keep unit tests that override t.endpoint to httptest fast unless forcePacing is set.
	if t.endpoint != defaultTranslateAPIURL && !t.forcePacing {
		interval = 0
	}
	if interval <= 0 {
		return nil
	}

	t.paceMu.Lock()
	now := time.Now()
	wait := time.Until(t.googleNextAt)
	if wait < 0 {
		wait = 0
	}
	if now.After(t.googleNextAt) {
		t.googleNextAt = now.Add(interval)
	} else {
		t.googleNextAt = t.googleNextAt.Add(interval)
	}
	t.paceMu.Unlock()

	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (t *Translator) TranslateVTT(ctx context.Context, rawVTT string, targetLang string) (string, error) {
	if rawVTT == "" {
		return "", nil
	}
	key := t.cacheKey(rawVTT, targetLang)
	t.mu.RLock()
	if cached, ok := t.cache[key]; ok {
		t.mu.RUnlock()
		return cached, nil
	}
	t.mu.RUnlock()

	ch := t.group.DoChan(key, func() (res any, err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("subtitle translate panic: %v", r)
			}
		}()
		sharedCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 50*time.Second)
		defer cancel()
		return t.translateVTTUncached(sharedCtx, key, rawVTT, targetLang)
	})
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			if errors.Is(res.Err, ErrPartialTranslation) {
				if partial, ok := res.Val.(string); ok {
					return partial, res.Err
				}
			}
			return "", res.Err
		}
		return res.Val.(string), nil
	}
}

func (t *Translator) translateVTTUncached(ctx context.Context, key, rawVTT, targetLang string) (string, error) {
	scanner := bufio.NewScanner(strings.NewReader(rawVTT))
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	var lines []string
	type textRef struct {
		lineIdx int
		text    string
	}
	var texts []textRef

	isCue := false
	idx := 0
	for scanner.Scan() {
		line := scanner.Text()
		lines = append(lines, line)
		trimmed := strings.TrimSpace(line)

		if strings.Contains(trimmed, "-->") {
			isCue = true
			idx++
			continue
		}
		if trimmed == "" {
			isCue = false
			idx++
			continue
		}
		if isCue && !strings.HasPrefix(trimmed, "NOTE") && !strings.HasPrefix(trimmed, "REGION") {
			texts = append(texts, textRef{lineIdx: idx, text: line})
		}
		idx++
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}

	if len(texts) == 0 {
		return rawVTT, nil
	}

	const (
		maxBatchCues  = 25
		maxBatchChars = 820
	)
	type batchJob struct {
		chunk []textRef
		query string
	}
	var jobs []batchJob
	for i := 0; i < len(texts); {
		var chunk []textRef
		var queryBuilder strings.Builder
		for i < len(texts) && len(chunk) < maxBatchCues {
			item := texts[i]
			entry := fmt.Sprintf("[[%d]] %s", len(chunk), strings.ReplaceAll(strings.TrimSpace(item.text), "\n", " "))
			if len(chunk) > 0 && queryBuilder.Len()+1+len(entry) > maxBatchChars {
				break
			}
			if len(chunk) > 0 {
				queryBuilder.WriteByte('\n')
			}
			queryBuilder.WriteString(entry)
			chunk = append(chunk, item)
			i++
		}
		jobs = append(jobs, batchJob{chunk: chunk, query: queryBuilder.String()})
	}

	type batchResult struct {
		translated []string
		err        error
	}
	results := make([]batchResult, len(jobs))
	workers := t.batchWorkers(len(jobs))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for idx, job := range jobs {
		wg.Add(1)
		go func(bIdx int, q string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[bIdx] = batchResult{err: ctx.Err()}
				return
			}
			tr, err := t.translateBatch(ctx, q, targetLang)
			results[bIdx] = batchResult{translated: tr, err: err}
		}(idx, job.query)
	}
	wg.Wait()

	succeededBatches := 0
	failedBatches := 0
	var lastErr error
	for bIdx, res := range results {
		if res.err != nil {
			failedBatches++
			lastErr = res.err
			continue
		}
		succeededBatches++
		chunk := jobs[bIdx].chunk
		matchedByMarker := 0
		for _, trLine := range res.translated {
			if m := batchMarkerPattern.FindStringSubmatch(trLine); len(m) == 3 {
				if idxVal, convErr := strconv.Atoi(m[1]); convErr == nil && idxVal >= 0 && idxVal < len(chunk) {
					lines[chunk[idxVal].lineIdx] = strings.TrimSpace(m[2])
					matchedByMarker++
				}
			}
		}
		if matchedByMarker == 0 && len(res.translated) == len(chunk) {
			for j, tr := range res.translated {
				lines[chunk[j].lineIdx] = tr
			}
		}
	}

	if succeededBatches == 0 && lastErr != nil {
		return "", lastErr
	}

	result := strings.Join(lines, "\n")
	if failedBatches > 0 {
		return result, ErrPartialTranslation
	}
	t.mu.Lock()
	if prev, ok := t.cache[key]; ok {
		t.cacheBytes -= len(prev)
	}
	if len(t.cache) >= 500 || t.cacheBytes+len(result) > maxTranslatorCacheBytes {
		evict := len(t.cache) / 2
		if evict < 1 {
			evict = 1
		}
		for k, v := range t.cache {
			t.cacheBytes -= len(v)
			delete(t.cache, k)
			evict--
			if evict <= 0 && len(t.cache) < 500 && t.cacheBytes+len(result) <= maxTranslatorCacheBytes {
				break
			}
		}
	}
	if len(result) <= maxTranslatorCacheBytes {
		t.cache[key] = result
		t.cacheBytes += len(result)
	}
	t.mu.Unlock()

	return result, nil
}

func (t *Translator) translateBatch(ctx context.Context, query, targetLang string) ([]string, error) {
	var lastErr error

	// 1. Optional official Azure Translator (primary when key is configured)
	if t.azureKey != "" && (t.provider == "" || t.provider == "auto" || t.provider == "azure") {
		if !t.isBlocked(&t.azureBlockedUntil) {
			if res, err := t.translateAzureBatch(ctx, query, targetLang); err == nil {
				return res, nil
			} else {
				lastErr = err
				if errors.Is(err, errProviderRateLimited) {
					t.tripBreaker(&t.azureBlockedUntil, defaultOfficialCooldown)
				}
			}
		}
		if t.provider == "azure" && lastErr != nil {
			return nil, lastErr
		}
	}

	// 2. Optional official DeepL API (primary when key is configured)
	if t.deeplKey != "" && (t.provider == "" || t.provider == "auto" || t.provider == "deepl") {
		if !t.isBlocked(&t.deeplBlockedUntil) {
			if res, err := t.translateDeepLBatch(ctx, query, targetLang); err == nil {
				return res, nil
			} else {
				lastErr = err
				if errors.Is(err, errProviderRateLimited) {
					t.tripBreaker(&t.deeplBlockedUntil, defaultOfficialCooldown)
				}
			}
		}
		if t.provider == "deepl" && lastErr != nil {
			return nil, lastErr
		}
	}

	// 3. Google Translate with global concurrency semaphore + pacing + circuit breaker
	if t.provider == "" || t.provider == "auto" || t.provider == "google" {
		if !t.isBlocked(&t.googleBlockedUntil) {
			if res, err := t.translateGoogleBatch(ctx, query, targetLang); err == nil {
				return res, nil
			} else {
				lastErr = err
				if errors.Is(err, errProviderRateLimited) {
					t.tripBreaker(&t.googleBlockedUntil, t.googleCooldown)
				}
			}
		} else if lastErr == nil {
			lastErr = errProviderRateLimited
		}
		if t.provider == "google" && lastErr != nil {
			return nil, lastErr
		}
	}

	// 4. Fallback to Bing Translator (works cleanly on IPv4 when Google trips 302/429).
	// Skip live Bing if a test overrode t.endpoint without configuring a mock bingTranslateURL.
	allowBing := t.bingTranslateURL != "" && (t.endpoint == defaultTranslateAPIURL || t.bingTranslateURL != defaultBingTranslateURL || t.provider == "bing")
	if allowBing && (t.provider == "" || t.provider == "auto" || t.provider == "bing") && !t.isBlocked(&t.bingBlockedUntil) {
		if res, err := t.translateBingBatch(ctx, query, targetLang); err == nil {
			return res, nil
		} else {
			lastErr = err
			if errors.Is(err, errProviderRateLimited) {
				t.tripBreaker(&t.bingBlockedUntil, defaultBingCooldown)
			}
		}
		if t.provider == "bing" && lastErr != nil {
			return nil, lastErr
		}
	}

	// 5. Fallback to MyMemory API when Google and Bing are rate-limited/unavailable.
	// Skip live MyMemory if a test overrode t.endpoint without configuring a mock myMemoryEndpoint.
	allowMyMemory := t.myMemoryEndpoint != "" && (t.endpoint == defaultTranslateAPIURL || t.myMemoryEndpoint != defaultMyMemoryAPIURL || t.provider == "mymemory")
	if allowMyMemory && !t.isBlocked(&t.myMemoryBlockedUntil) {
		if res, err := t.translateMyMemoryBatch(ctx, query, targetLang); err == nil {
			return res, nil
		} else {
			lastErr = err
			if errors.Is(err, errProviderRateLimited) {
				t.tripBreaker(&t.myMemoryBlockedUntil, defaultMyMemoryCooldown)
			}
		}
	}

	if lastErr == nil {
		lastErr = errors.New("no translation provider available")
	}
	return nil, lastErr
}

func (t *Translator) translateGoogleBatch(ctx context.Context, query, targetLang string) ([]string, error) {
	if t.googleSem != nil {
		select {
		case t.googleSem <- struct{}{}:
			defer func() { <-t.googleSem }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := t.waitGoogleSlot(ctx); err != nil {
		return nil, err
	}

	apiURL := t.endpoint
	if apiURL == "" {
		apiURL = defaultTranslateAPIURL
	}
	data := url.Values{}
	data.Set("client", "gtx")
	data.Set("sl", "auto")
	data.Set("tl", targetLang)
	data.Set("dt", "t")
	data.Set("q", query)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusFound || resp.StatusCode == http.StatusMovedPermanently ||
		resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden ||
		resp.StatusCode == http.StatusServiceUnavailable {
		return nil, fmt.Errorf("%w: google status %d", errProviderRateLimited, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("translate api status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}

	var raw []any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty translation response")
	}
	segments, ok := raw[0].([]any)
	if !ok {
		return nil, fmt.Errorf("invalid segments array")
	}

	var currentBuilder strings.Builder
	for _, seg := range segments {
		pair, ok := seg.([]any)
		if !ok || len(pair) == 0 {
			continue
		}
		part, ok := pair[0].(string)
		if !ok {
			continue
		}
		currentBuilder.WriteString(part)
	}

	return splitTranslatedLines(currentBuilder.String()), nil
}

func (t *Translator) translateAzureBatch(ctx context.Context, query, targetLang string) ([]string, error) {
	ep := t.azureEndpoint
	if ep == "" {
		ep = defaultAzureAPIURL
	}
	u, err := url.Parse(ep)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("api-version", "3.0")
	q.Set("to", targetLang)
	u.RawQuery = q.Encode()

	payload, err := json.Marshal([]map[string]string{{"Text": query}})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Ocp-Apim-Subscription-Key", t.azureKey)
	if t.azureRegion != "" {
		req.Header.Set("Ocp-Apim-Subscription-Region", t.azureRegion)
	}

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusUnauthorized ||
		resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable {
		return nil, fmt.Errorf("%w: azure status %d", errProviderRateLimited, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("azure translate status %d", resp.StatusCode)
	}

	var parsed []struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&parsed); err != nil {
		return nil, err
	}
	if len(parsed) == 0 || len(parsed[0].Translations) == 0 {
		return nil, errors.New("empty azure translation")
	}
	return splitTranslatedLines(parsed[0].Translations[0].Text), nil
}

func (t *Translator) translateDeepLBatch(ctx context.Context, query, targetLang string) ([]string, error) {
	ep := t.deeplEndpoint
	if ep == "" {
		ep = defaultDeepLFreeAPIURL
	}
	form := url.Values{}
	form.Set("text", query)
	form.Set("target_lang", strings.ToUpper(targetLang))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "DeepL-Auth-Key "+t.deeplKey)

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 456 ||
		resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable {
		return nil, fmt.Errorf("%w: deepl status %d", errProviderRateLimited, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("deepl translate status %d", resp.StatusCode)
	}

	var parsed struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&parsed); err != nil {
		return nil, err
	}
	if len(parsed.Translations) == 0 {
		return nil, errors.New("empty deepl translation")
	}
	return splitTranslatedLines(parsed.Translations[0].Text), nil
}

func detectSourceLangForMyMemory(text string) string {
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			return "zh-CN"
		}
		if unicode.Is(unicode.Hangul, r) {
			return "ko"
		}
		if unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			return "ja"
		}
	}
	return "en"
}

func splitTextForMyMemory(text string, maxBytes int) []string {
	text = strings.TrimSpace(text)
	if len(text) <= maxBytes {
		return []string{text}
	}
	var out []string
	remaining := text
	for len(remaining) > maxBytes {
		cut := maxBytes
		// Avoid splitting mid UTF-8 rune.
		for cut > 0 && (remaining[cut]&0xC0) == 0x80 {
			cut--
		}
		// Prefer sentence or word boundary.
		if idx := strings.LastIndexAny(remaining[:cut], ".!? "); idx > maxBytes/2 {
			cut = idx + 1
		}
		if cut <= 0 {
			cut = maxBytes
		}
		part := strings.TrimSpace(remaining[:cut])
		if part != "" {
			out = append(out, part)
		}
		remaining = strings.TrimSpace(remaining[cut:])
	}
	if remaining != "" {
		out = append(out, remaining)
	}
	return out
}

func (t *Translator) translateMyMemoryChunk(ctx context.Context, chunk, srcLang, targetLang string) (string, error) {
	u, err := url.Parse(t.myMemoryEndpoint)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("q", chunk)
	q.Set("langpair", srcLang+"|"+targetLang)
	if t.myMemoryEmail != "" {
		q.Set("de", t.myMemoryEmail)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

	resp, err := t.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden ||
		resp.StatusCode == http.StatusServiceUnavailable {
		return "", fmt.Errorf("%w: mymemory status %d", errProviderRateLimited, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("mymemory status %d", resp.StatusCode)
	}

	var parsed struct {
		ResponseData struct {
			TranslatedText string `json:"translatedText"`
		} `json:"responseData"`
		QuotaFinished  bool `json:"quotaFinished"`
		ResponseStatus any  `json:"responseStatus"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512*1024)).Decode(&parsed); err != nil {
		return "", err
	}
	if parsed.QuotaFinished {
		return "", fmt.Errorf("%w: mymemory quota finished", errProviderRateLimited)
	}
	switch st := parsed.ResponseStatus.(type) {
	case float64:
		if int(st) == 429 {
			return "", fmt.Errorf("%w: mymemory responseStatus 429", errProviderRateLimited)
		}
		if int(st) != 200 {
			return "", fmt.Errorf("mymemory responseStatus %d", int(st))
		}
	case string:
		if st == "429" {
			return "", fmt.Errorf("%w: mymemory responseStatus 429", errProviderRateLimited)
		}
		if st != "" && st != "200" {
			return "", fmt.Errorf("mymemory responseStatus %s", st)
		}
	}
	tr := strings.TrimSpace(parsed.ResponseData.TranslatedText)
	if tr == "" {
		return "", errors.New("empty mymemory translation")
	}
	if strings.Contains(strings.ToUpper(tr), "MYMEMORY WARNING:") {
		return "", fmt.Errorf("%w: mymemory daily quota exhausted", errProviderRateLimited)
	}
	return tr, nil
}

// translateMyMemoryBatch translates marker-prefixed lines ("[[0]] text") while respecting
// MyMemory's 500-byte per-request limit.
func (t *Translator) translateMyMemoryBatch(ctx context.Context, query, targetLang string) ([]string, error) {
	rawLines := strings.Split(query, "\n")
	out := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		prefix := ""
		text := strings.TrimSpace(line)
		if m := batchMarkerPattern.FindStringSubmatch(line); len(m) == 3 {
			prefix = "[[" + m[1] + "]] "
			text = strings.TrimSpace(m[2])
		}
		if text == "" {
			out = append(out, prefix)
			continue
		}
		srcLang := detectSourceLangForMyMemory(text)
		if strings.EqualFold(srcLang, targetLang) {
			out = append(out, prefix+text)
			continue
		}
		chunks := splitTextForMyMemory(text, 440)
		var b strings.Builder
		for i, ch := range chunks {
			tr, err := t.translateMyMemoryChunk(ctx, ch, srcLang, targetLang)
			if err != nil {
				return nil, err
			}
			if i > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(tr)
		}
		out = append(out, prefix+b.String())
	}
	return out, nil
}

func (t *Translator) ensureBingAuth(ctx context.Context) (ig, iid, key, token string, cookies []*http.Cookie, seq int, err error) {
	t.bingMu.Lock()
	if t.bingIG != "" && t.bingKey != "" && t.bingToken != "" && time.Now().Before(t.bingExp) {
		t.bingCounter++
		ig, iid, key, token, cookies, seq = t.bingIG, t.bingIID, t.bingKey, t.bingToken, t.bingCookies, t.bingCounter
		t.bingMu.Unlock()
		return ig, iid, key, token, cookies, seq, nil
	}
	t.bingMu.Unlock()

	pageURL := t.bingPageURL
	if pageURL == "" {
		pageURL = defaultBingPageURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", "", "", "", nil, 0, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	resp, err := t.client.Do(req)
	if err != nil {
		return "", "", "", "", nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusServiceUnavailable {
		return "", "", "", "", nil, 0, fmt.Errorf("%w: bing page status %d", errProviderRateLimited, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return "", "", "", "", nil, 0, fmt.Errorf("bing page status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", "", "", nil, 0, err
	}
	htmlStr := string(body)
	igMatch := bingIGPattern.FindStringSubmatch(htmlStr)
	paramsMatch := bingAbuseParamsPattern.FindStringSubmatch(htmlStr)
	if len(igMatch) < 2 || len(paramsMatch) < 3 {
		return "", "", "", "", nil, 0, errors.New("bing translator tokens not found")
	}
	iidVal := "translator.5028"
	if iidMatch := bingIIDPattern.FindStringSubmatch(htmlStr); len(iidMatch) >= 2 && strings.TrimSpace(iidMatch[1]) != "" {
		iidVal = strings.TrimSpace(iidMatch[1])
	}

	respCookies := resp.Cookies()
	t.bingMu.Lock()
	t.bingIG = igMatch[1]
	t.bingIID = iidVal
	t.bingKey = paramsMatch[1]
	t.bingToken = paramsMatch[2]
	t.bingCookies = respCookies
	t.bingExp = time.Now().Add(defaultBingTokenTTL)
	t.bingCounter = 1
	ig, iid, key, token, cookies, seq = t.bingIG, t.bingIID, t.bingKey, t.bingToken, t.bingCookies, t.bingCounter
	t.bingMu.Unlock()
	return ig, iid, key, token, cookies, seq, nil
}

func (t *Translator) invalidateBingAuth() {
	t.bingMu.Lock()
	t.bingExp = time.Time{}
	t.bingToken = ""
	t.bingKey = ""
	t.bingCookies = nil
	t.bingMu.Unlock()
}

func (t *Translator) translateBingChunk(ctx context.Context, chunk, targetLang string, allowRetry bool) (string, error) {
	if t.bingSem != nil {
		select {
		case t.bingSem <- struct{}{}:
			defer func() { <-t.bingSem }()
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	ig, iid, key, token, cookies, seq, err := t.ensureBingAuth(ctx)
	if err != nil {
		return "", err
	}

	ep := t.bingTranslateURL
	if ep == "" {
		ep = defaultBingTranslateURL
	}
	u, err := url.Parse(ep)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("isVertical", "1")
	q.Set("IG", ig)
	q.Set("IID", fmt.Sprintf("%s.%d", iid, seq))
	u.RawQuery = q.Encode()

	form := url.Values{}
	form.Set("fromLang", "auto-detect")
	form.Set("text", chunk)
	form.Set("to", targetLang)
	form.Set("token", token)
	form.Set("key", key)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Referer", t.bingPageURL)
	for _, ck := range cookies {
		req.AddCookie(ck)
	}

	resp, err := t.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden ||
		resp.StatusCode == http.StatusServiceUnavailable {
		return "", fmt.Errorf("%w: bing status %d", errProviderRateLimited, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("bing translate status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return "", errors.New("empty bing translation response")
	}
	// Bing returns a JSON object (e.g. {"statusCode": 400/205}) when token expired or captcha triggered.
	if trimmed[0] == '{' {
		t.invalidateBingAuth()
		if allowRetry {
			return t.translateBingChunk(ctx, chunk, targetLang, false)
		}
		return "", fmt.Errorf("%w: bing error payload", errProviderRateLimited)
	}

	var parsed []struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		return "", err
	}
	if len(parsed) == 0 || len(parsed[0].Translations) == 0 {
		return "", errors.New("empty bing translation")
	}
	return parsed[0].Translations[0].Text, nil
}

// translateBingBatch translates marker-prefixed lines ("[[0]] text") while respecting
// Bing's 1000-character per-request cap.
func (t *Translator) translateBingBatch(ctx context.Context, query, targetLang string) ([]string, error) {
	rawLines := strings.Split(query, "\n")
	var chunks []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			chunks = append(chunks, cur.String())
			cur.Reset()
		}
	}
	for _, line := range rawLines {
		if len([]rune(line)) > defaultBingMaxChars {
			flush()
			prefix := ""
			text := strings.TrimSpace(line)
			if m := batchMarkerPattern.FindStringSubmatch(line); len(m) == 3 {
				prefix = "[[" + m[1] + "]] "
				text = strings.TrimSpace(m[2])
			}
			parts := splitTextForMyMemory(text, defaultBingMaxChars-len(prefix)-16)
			var joined strings.Builder
			for i, part := range parts {
				tr, err := t.translateBingChunk(ctx, part, targetLang, true)
				if err != nil {
					return nil, err
				}
				if i > 0 {
					joined.WriteByte(' ')
				}
				joined.WriteString(strings.TrimSpace(tr))
			}
			// Emit sentinel directly via a synthetic chunk result? Easier: translate inline and append directly!
			// Store already-translated oversized line by handling sequentially below.
			chunks = append(chunks, "\x00PRETRANSLATED:"+prefix+joined.String())
			continue
		}
		lineRunes := len([]rune(line))
		if cur.Len() > 0 && len([]rune(cur.String()))+1+lineRunes > defaultBingMaxChars {
			flush()
		}
		if cur.Len() > 0 {
			cur.WriteByte('\n')
		}
		cur.WriteString(line)
	}
	flush()

	var out []string
	for _, ch := range chunks {
		if strings.HasPrefix(ch, "\x00PRETRANSLATED:") {
			out = append(out, strings.TrimPrefix(ch, "\x00PRETRANSLATED:"))
			continue
		}
		tr, err := t.translateBingChunk(ctx, ch, targetLang, true)
		if err != nil {
			return nil, err
		}
		out = append(out, splitTranslatedLines(tr)...)
	}
	return out, nil
}

func splitTranslatedLines(s string) []string {
	// Ensure inline [[N]] markers (e.g. when a translator collapses "\n[[1]]" into " [[1]]")
	// are split onto separate lines so marker-based alignment matches 100% of cues/paragraphs.
	normalized := strings.ReplaceAll(s, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	rawParts := strings.Split(normalized, "\n")
	translatedLines := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		locs := inlineBatchMarkerPattern.FindAllStringIndex(p, -1)
		if len(locs) <= 1 {
			translatedLines = append(translatedLines, p)
			continue
		}
		for i, loc := range locs {
			start := loc[0]
			end := len(p)
			if i+1 < len(locs) {
				end = locs[i+1][0]
			}
			seg := strings.TrimSpace(p[start:end])
			if seg != "" {
				translatedLines = append(translatedLines, seg)
			}
		}
	}
	return translatedLines
}

func (t *Translator) TranslateParagraphs(ctx context.Context, paras []string, targetLang string) ([]string, error) {
	if len(paras) == 0 {
		return paras, nil
	}
	out := make([]string, len(paras))
	copy(out, paras)

	const (
		maxBatchParas = 10
		maxBatchChars = 1800
	)
	type paraJob struct {
		start int
		count int
		query string
	}
	var jobs []paraJob
	for i := 0; i < len(paras); {
		var q strings.Builder
		count := 0
		start := i
		for i < len(paras) && count < maxBatchParas {
			line := strings.ReplaceAll(strings.TrimSpace(paras[i]), "\n", " ")
			entry := fmt.Sprintf("[[%d]] %s", count, line)
			if count > 0 && q.Len()+1+len(entry) > maxBatchChars {
				break
			}
			if count > 0 {
				q.WriteByte('\n')
			}
			q.WriteString(entry)
			count++
			i++
		}
		jobs = append(jobs, paraJob{start: start, count: count, query: q.String()})
	}

	type paraResult struct {
		translated []string
		err        error
	}
	results := make([]paraResult, len(jobs))
	workers := t.batchWorkers(len(jobs))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for idx, job := range jobs {
		wg.Add(1)
		go func(bIdx int, j paraJob) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[bIdx] = paraResult{err: ctx.Err()}
				return
			}
			tr, err := t.translateBatch(ctx, j.query, targetLang)
			results[bIdx] = paraResult{translated: tr, err: err}
		}(idx, job)
	}
	wg.Wait()

	succeededBatches := 0
	failedBatches := 0
	var lastErr error
	for bIdx, res := range results {
		if res.err != nil {
			failedBatches++
			lastErr = res.err
			continue
		}
		succeededBatches++
		job := jobs[bIdx]
		matchedByMarker := 0
		for _, trLine := range res.translated {
			if m := batchMarkerPattern.FindStringSubmatch(trLine); len(m) == 3 {
				if idxVal, convErr := strconv.Atoi(m[1]); convErr == nil && idxVal >= 0 && idxVal < job.count {
					if trimmed := strings.TrimSpace(m[2]); trimmed != "" {
						out[job.start+idxVal] = trimmed
						matchedByMarker++
					}
				}
			}
		}
		if matchedByMarker == 0 && len(res.translated) == job.count {
			for k, tr := range res.translated {
				if trimmed := strings.TrimSpace(tr); trimmed != "" {
					out[job.start+k] = trimmed
				}
			}
		}
	}

	if succeededBatches == 0 && lastErr != nil {
		return nil, lastErr
	}
	if failedBatches > 0 {
		return out, ErrPartialTranslation
	}
	return out, nil
}
