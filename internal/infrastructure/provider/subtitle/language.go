package subtitle

import (
	"strings"
	"unicode"
)

// MatchesVTTLanguage rejects clear English/Indonesian mismatches. Short or
// ambiguous tracks still use the source's language label.
func MatchesVTTLanguage(vtt, lang string) bool {
	if lang != "id" && lang != "en" {
		return true
	}
	var id, en int
	for _, line := range strings.Split(vtt, "\n") {
		if strings.Contains(line, "-->") {
			continue
		}
		for _, word := range strings.FieldsFunc(strings.ToLower(line), func(r rune) bool { return !unicode.IsLetter(r) }) {
			switch word {
			case "yang", "tidak", "dengan", "untuk", "saya", "kamu", "adalah", "mereka", "sudah", "harus":
				id++
			case "the", "you", "your", "and", "with", "not", "what", "that", "have", "this":
				en++
			}
		}
	}
	if lang == "id" {
		return en < 8 || en <= 3*id
	}
	return id < 8 || id <= 3*en
}
