package subtitle

import (
	"strings"
	"testing"
)

func TestToWebVTT_SRTAndASSAndValidation(t *testing.T) {
	srt := "\ufeff1\r\n00:00:07,882 --> 00:00:09,300\r\n{\\an8}Benda apa itu?\r\n"
	gotSRT := ToWebVTT(srt)
	if !IsValidWebVTT(gotSRT) || !strings.Contains(gotSRT, "00:00:07.882 --> 00:00:09.300") || strings.Contains(gotSRT, "{\\an8}") {
		t.Fatalf("unexpected SRT conversion:\n%s", gotSRT)
	}

	ass := "[Script Info]\nTitle: Test\n[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
		"Dialogue: 0,0:00:10.50,0:00:12.75,Default,,0,0,0,,{\\i1}Hello, world!{\\i0}\\NLine two\n" +
		"Dialogue: 0,0:00:01.00,0:00:02.00,Default,,0,0,0,,{\\p1}m 0 0 l 10 10\n" +
		"Dialogue: 0,0:00:03.00,0:00:05.20,Default,,0,0,0,,First cue\n"
	gotASS := ToWebVTT(ass)
	if !IsValidWebVTT(gotASS) {
		t.Fatalf("expected valid VTT from ASS, got:\n%s", gotASS)
	}
	if strings.Contains(gotASS, "m 0 0") || strings.Contains(gotASS, "{\\i1}") {
		t.Fatalf("ASS override/drawing tags leaked into VTT:\n%s", gotASS)
	}
	idxFirst := strings.Index(gotASS, "00:00:03.000 --> 00:00:05.200")
	idxSecond := strings.Index(gotASS, "00:00:10.500 --> 00:00:12.750")
	if idxFirst < 0 || idxSecond < 0 || idxFirst > idxSecond {
		t.Fatalf("ASS cues not sorted/formatted properly:\n%s", gotASS)
	}
	if !strings.Contains(gotASS, "Hello, world!\nLine two") {
		t.Fatalf("ASS comma or newline handling failed:\n%s", gotASS)
	}

	if IsValidWebVTT("<html><body>403 Forbidden</body></html>") {
		t.Fatal("HTML error page must fail IsValidWebVTT")
	}
}
