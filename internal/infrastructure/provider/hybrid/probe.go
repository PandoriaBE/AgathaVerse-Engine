package hybrid

import (
	"micro_anime/internal/infrastructure/provider/sources"
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"micro_anime/internal/platform/netutil"
)

func (p *PlaybackProvider) verifyEpisodeSource(ctx context.Context, record *episodeSource) bool {
	budget := 10 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)-time.Second)
	}
	probeCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	type mediaKey struct{ url, referer string }
	probed := make(map[mediaKey]bool)
	isPlayable := func(url, referer string) bool {
		key := mediaKey{url, referer}
		if result, ok := probed[key]; ok {
			return result
		}
		result := probeCtx.Err() == nil && p.verifyEpisodeMedia(probeCtx, url, referer)
		probed[key] = result
		return result
	}
	found := false
	for _, quality := range sortedQualityKeys(record.qualities) {
		source := record.qualities[quality]
		if !isPlayable(source.URL, source.Referer) || (source.Audio != "" && !isPlayable(source.Audio, source.Referer)) {
			delete(record.qualities, quality)
			continue
		}
		if !found {
			record.stream.URL = source.URL
			record.stream.Quality = quality
			record.referer = source.Referer
			found = true
		}
	}
	return found
}

func (p *PlaybackProvider) verifyEpisodeMedia(ctx context.Context, target, referer string) bool {
	for depth := 0; depth < 3; depth++ {
		resp, err := p.openEpisodeProbe(ctx, target, referer, "")
		if err != nil {
			return false
		}
		next, media, offset, length, ok := readEpisodePlaylist(resp)
		resp.Body.Close()
		if !ok {
			return false
		}
		if next == "" {
			return true
		}
		if !media {
			target = next
			continue
		}
		resp, err = p.openEpisodeProbe(ctx, next, referer, fmt.Sprintf("bytes=%d-%d", offset, offset+length-1))
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return verifyEpisodeSegment(resp, offset, length)
	}
	return false
}

func (p *PlaybackProvider) openEpisodeProbe(ctx context.Context, target, referer, byteRange string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	referer = strings.TrimSpace(referer)
	if referer == sources.DefaultReferer || netutil.ValidatePublicURL(referer, false) != nil {
		referer = sources.DefaultReferer
	} else if parsed, err := url.Parse(referer); err == nil {
		req.Header.Set("Origin", parsed.Scheme+"://"+parsed.Host)
	}
	req.Header.Set("Referer", referer)
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	return p.probeHTTP.Do(req)
}

func verifyEpisodeSegment(resp *http.Response, offset, length int64) bool {
	expected := int64(0)
	switch resp.StatusCode {
	case http.StatusPartialContent:
		var start, end int64
		n, _ := fmt.Sscanf(resp.Header.Get("Content-Range"), "bytes %d-%d/", &start, &end)
		if n != 2 || start != offset || end < start || end-start >= length {
			return false
		}
		expected = end - start + 1
	case http.StatusOK:
		if offset != 0 {
			return false
		}
	default:
		return false
	}
	sample, err := io.ReadAll(io.LimitReader(resp.Body, length))
	if err != nil || expected > int64(len(sample)) {
		return false
	}
	trimmed := bytes.TrimSpace(sample)
	if len(trimmed) == 0 || trimmed[0] == '<' ||
		strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "json") {
		return false
	}
	if utf8.Valid(sample) {
		for _, r := range string(sample) {
			if !unicode.IsPrint(r) && !unicode.IsSpace(r) {
				return true
			}
		}
		return false
	}
	return true
}

func readEpisodePlaylist(resp *http.Response) (next string, media bool, offset, length int64, ok bool) {
	if resp.StatusCode != http.StatusOK {
		return "", false, 0, 0, false
	}
	reader := bufio.NewReader(io.LimitReader(resp.Body, 512<<10))
	if head, _ := reader.Peek(12); len(head) >= 8 && bytes.Equal(head[4:8], []byte("ftyp")) {
		return "", false, 0, 0, true // Legacy direct MP4 sources.
	}
	lines := bufio.NewScanner(reader)
	if !lines.Scan() || strings.TrimSpace(strings.TrimPrefix(lines.Text(), "\uFEFF")) != "#EXTM3U" {
		return "", false, 0, 0, false
	}
	var variant bool
	length = 1024
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		switch {
		case strings.HasPrefix(line, "#EXTINF:"):
			media = true
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
			variant = true
		case strings.HasPrefix(line, "#EXT-X-BYTERANGE:"):
			var size, start int64
			n, _ := fmt.Sscanf(strings.TrimPrefix(line, "#EXT-X-BYTERANGE:"), "%d@%d", &size, &start)
			if n == 0 || size <= 0 || start < 0 || start > 1<<60 {
				return "", false, 0, 0, false
			}
			offset, length = start, min(size, length)
		case line != "" && !strings.HasPrefix(line, "#") && (variant || media):
			resolved, err := resp.Request.URL.Parse(line)
			if err == nil {
				return resolved.String(), media, offset, length, true
			}
			return "", false, 0, 0, false
		}
	}
	return "", false, 0, 0, false
}
