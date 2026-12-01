package subtitle

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	srtCommaPattern = regexp.MustCompile(`(\d{2}:\d{2}:\d{2}),(\d{3})`)
	assTagPattern   = regexp.MustCompile(`\{[^}]*\}`)
	assDrawPattern  = regexp.MustCompile(`\{\\[^}]*p[1-9][^}]*\}`)
)

// IsValidWebVTT verifies that content is a real WebVTT file with at least one timing cue
// (rejecting HTML error pages or empty responses before caching).
func IsValidWebVTT(content string) bool {
	trimmed := strings.TrimSpace(strings.TrimPrefix(content, "\ufeff"))
	if !strings.HasPrefix(trimmed, "WEBVTT") {
		return false
	}
	return strings.Contains(trimmed, "-->")
}

// ToWebVTT normalizes WebVTT, SRT, or ASS/SSA subtitle text into clean WebVTT.
func ToWebVTT(raw string) string {
	cleaned := strings.TrimPrefix(raw, "\ufeff")
	cleaned = strings.ReplaceAll(cleaned, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")
	trimmed := strings.TrimSpace(cleaned)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "WEBVTT") {
		return trimmed + "\n"
	}
	if strings.Contains(trimmed, "[Events]") || strings.Contains(trimmed, "Dialogue:") {
		if vtt := convertASSToVTT(trimmed); vtt != "" {
			return vtt
		}
	}
	// Default: SRT -> WebVTT
	converted := srtCommaPattern.ReplaceAllString(trimmed, "$1.$2")
	converted = assTagPattern.ReplaceAllString(converted, "")
	return "WEBVTT\n\n" + strings.TrimLeft(converted, "\n") + "\n"
}

type assCue struct {
	startMS int
	endMS   int
	text    string
}

func parseASSTimeMS(ts string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(ts), ":")
	if len(parts) != 3 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	secParts := strings.Split(parts[2], ".")
	if err1 != nil || err2 != nil || len(secParts) != 2 {
		return 0, false
	}
	s, err3 := strconv.Atoi(secParts[0])
	fracStr := secParts[1]
	if len(fracStr) == 2 {
		fracStr += "0" // centiseconds -> milliseconds
	} else if len(fracStr) == 1 {
		fracStr += "00"
	} else if len(fracStr) > 3 {
		fracStr = fracStr[:3]
	}
	ms, err4 := strconv.Atoi(fracStr)
	if err3 != nil || err4 != nil {
		return 0, false
	}
	return ((h*60+m)*60+s)*1000 + ms, true
}

func formatVTTTime(totalMS int) string {
	if totalMS < 0 {
		totalMS = 0
	}
	h := totalMS / 3600000
	rem := totalMS % 3600000
	m := rem / 60000
	rem %= 60000
	s := rem / 1000
	ms := rem % 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, ms)
}

func convertASSToVTT(raw string) string {
	var cues []assCue
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "Dialogue:") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "Dialogue:"))
		// Standard ASS Dialogue has 10 comma-separated fields; Text (index 9) may contain commas.
		fields := strings.SplitN(rest, ",", 10)
		if len(fields) < 10 {
			continue
		}
		startMS, ok1 := parseASSTimeMS(fields[1])
		endMS, ok2 := parseASSTimeMS(fields[2])
		if !ok1 || !ok2 || endMS <= startMS {
			continue
		}
		text := fields[9]
		if assDrawPattern.MatchString(text) {
			continue
		}
		text = assTagPattern.ReplaceAllString(text, "")
		text = strings.ReplaceAll(text, `\N`, "\n")
		text = strings.ReplaceAll(text, `\n`, "\n")
		text = strings.ReplaceAll(text, `\h`, " ")
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		cues = append(cues, assCue{startMS: startMS, endMS: endMS, text: text})
	}
	if len(cues) == 0 {
		return ""
	}
	sort.SliceStable(cues, func(i, j int) bool {
		if cues[i].startMS != cues[j].startMS {
			return cues[i].startMS < cues[j].startMS
		}
		return cues[i].endMS < cues[j].endMS
	})
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		b.WriteString(formatVTTTime(c.startMS))
		b.WriteString(" --> ")
		b.WriteString(formatVTTTime(c.endMS))
		b.WriteString("\n")
		b.WriteString(c.text)
		b.WriteString("\n\n")
	}
	return b.String()
}
