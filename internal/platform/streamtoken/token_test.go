package streamtoken

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSealer_RoundTripAndTamperAndExpiry(t *testing.T) {
	s := New("super-secret-key")
	in := Payload{
		URL:     "https://cdn-a.example.net/manifest/a/b/playlist.m3u8",
		Referer: "https://cdn-a.example.net/",
		Audio:   "https://cdn-a.example.net/manifest/a/audio/playlist.m3u8",
		Lang:    "id",
		Source:  "en",
		Fallback: []Alt{
			{URL: "https://cdn-d.example.net/sub.vtt", Referer: "https://cdn-b.example.net/"},
		},
		Exp: time.Now().UTC().Add(time.Hour).Unix(),
	}

	tok, err := s.Seal(in)
	if err != nil {
		t.Fatalf("seal failed: %v", err)
	}
	if strings.Contains(tok, "cdn-a.example") || strings.Contains(tok, "cdn-d.example") || strings.Contains(tok, "http") {
		t.Fatalf("token leaked plaintext upstream URL: %s", tok)
	}

	out, err := s.Open(tok)
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	if out.URL != in.URL || out.Referer != in.Referer || out.Audio != in.Audio || out.Lang != "id" || len(out.Fallback) != 1 || out.Fallback[0].Referer != "https://cdn-b.example.net/" {
		t.Fatalf("round-trip mismatch: got %+v", out)
	}

	// Wrong secret must reject
	other := New("different-secret")
	if _, err := other.Open(tok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for wrong secret, got %v", err)
	}

	// Tampered ciphertext must reject
	tampered := tok[:len(tok)-2] + "AA"
	if tampered == tok {
		tampered = tok[:len(tok)-2] + "BB"
	}
	if _, err := s.Open(tampered); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for tampered token, got %v", err)
	}

	// Expired token must reject
	expTok, err := s.Seal(Payload{URL: "https://example.com/a.m3u8", Exp: time.Now().UTC().Add(-time.Minute).Unix()})
	if err != nil {
		t.Fatalf("seal expired failed: %v", err)
	}
	if _, err := s.Open(expTok); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("expected ErrExpiredToken, got %v", err)
	}
}
