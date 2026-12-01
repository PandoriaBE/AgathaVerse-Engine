package subtitle

import (
	"strings"
	"testing"
)

func TestMatchesVTTLanguage(t *testing.T) {
	en := "WEBVTT\n\n00:00:00.000 --> 00:00:02.000\n" + strings.Repeat("You and I are not going to the house. ", 3)
	id := "WEBVTT\n\n00:00:00.000 --> 00:00:02.000\n" + strings.Repeat("Saya tidak tahu apa yang akan kamu lakukan di sana. ", 3)
	if MatchesVTTLanguage(en, "id") || MatchesVTTLanguage(id, "en") {
		t.Fatal("accepted a track in the opposite language")
	}
	if !MatchesVTTLanguage(en, "en") || !MatchesVTTLanguage(id, "id") {
		t.Fatal("rejected the matching language")
	}
}
