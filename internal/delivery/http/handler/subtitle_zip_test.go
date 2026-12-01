package handler

import (
	"archive/zip"
	"bytes"
	"testing"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUnzipSubtitlePrefersSRT(t *testing.T) {
	body := zipOf(t, map[string]string{
		"readme.txt":          "not a subtitle",
		"Fool Night - 01.ass": "[Script Info]\nlonger ass content to outrank by size",
		"Fool Night - 01.srt": "1\n00:00:01,000 --> 00:00:02,000\nHalo\n",
	})
	got, ok := unzipSubtitle(body)
	if !ok || !bytes.HasPrefix(got, []byte("1\n00:00:01,000")) {
		t.Fatalf("unzipSubtitle = %q, %v; want the .srt member", got, ok)
	}
}

func TestUnzipSubtitleASSOnly(t *testing.T) {
	got, ok := unzipSubtitle(zipOf(t, map[string]string{"ep12.en.ass": "[Script Info]\n"}))
	if !ok || string(got) != "[Script Info]\n" {
		t.Fatalf("unzipSubtitle = %q, %v; want the .ass member", got, ok)
	}
}

func TestUnzipSubtitleRejectsNonSubtitleArchives(t *testing.T) {
	if _, ok := unzipSubtitle(zipOf(t, map[string]string{"notes.txt": "x"})); ok {
		t.Fatal("archive without subtitle files accepted")
	}
	if _, ok := unzipSubtitle([]byte("WEBVTT\n\n")); ok {
		t.Fatal("plain WebVTT treated as a zip")
	}
}
