package subtitle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTranslateVTT(t *testing.T) {
	svc := NewTranslator()

	input := `WEBVTT

00:00:01.000 --> 00:00:04.000
Hello world!

00:00:05.000 --> 00:00:08.000
We are ready for battle.`

	ctx := context.Background()
	out, err := svc.TranslateVTT(ctx, input, "id")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(out, "WEBVTT") {
		t.Fatal("missing WEBVTT header")
	}
	if !strings.Contains(out, "00:00:01.000 --> 00:00:04.000") {
		t.Fatal("missing timestamp 1")
	}
	if !strings.Contains(out, "00:00:05.000 --> 00:00:08.000") {
		t.Fatal("missing timestamp 2")
	}

	lower := strings.ToLower(out)
	if !strings.Contains(lower, "halo") && !strings.Contains(lower, "dunia") {
		t.Fatalf("expected indonesian translation for hello world, got:\n%s", out)
	}
}

func TestTranslateVTT_PartialFailureReturnsSentinelAndDoesNotPoisonCache(t *testing.T) {
	var failSecondBatch atomic.Bool
	failSecondBatch.Store(true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		q := r.FormValue("q")
		if failSecondBatch.Load() && strings.Contains(q, "Cue number 31") {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		translated := strings.ReplaceAll(q, "Cue number", "Baris nomor")
		payload := []any{
			[]any{
				[]any{translated, q},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()

	svc := NewTranslator()
	svc.endpoint = srv.URL
	svc.client = srv.Client()
	svc.googleCooldown = 0

	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for i := 1; i <= 35; i++ {
		fmt.Fprintf(&b, "00:00:%02d.000 --> 00:00:%02d.500\nCue number %d\n\n", i, i, i)
	}
	vtt := b.String()

	// First attempt: batch 2 fails -> returns best-effort VTT + ErrPartialTranslation, NOT cached.
	partial, err := svc.TranslateVTT(context.Background(), vtt, "id")
	if !errors.Is(err, ErrPartialTranslation) {
		t.Fatalf("expected ErrPartialTranslation, got %v", err)
	}
	if !strings.Contains(partial, "Baris nomor 1") || !strings.Contains(partial, "Cue number 31") {
		t.Fatalf("expected partial translation output, got:\n%s", partial)
	}

	// Second attempt after upstream recovers: must retry (not poisoned) and succeed 100%.
	failSecondBatch.Store(false)
	full, err := svc.TranslateVTT(context.Background(), vtt, "id")
	if err != nil {
		t.Fatalf("expected clean retry success, got %v", err)
	}
	if !strings.Contains(full, "Baris nomor 1") || !strings.Contains(full, "Baris nomor 35") {
		t.Fatalf("expected full translation after recovery, got:\n%s", full)
	}
}

func TestTranslateParagraphs_CharBudgetAndErrors(t *testing.T) {
	var maxSeenQuery atomic.Int64
	var reqCount atomic.Int32
	var failAll atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		q := r.FormValue("q")
		reqCount.Add(1)
		for {
			cur := maxSeenQuery.Load()
			if int64(len(q)) <= cur || maxSeenQuery.CompareAndSwap(cur, int64(len(q))) {
				break
			}
		}
		if failAll.Load() {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		translated := strings.ReplaceAll(q, "Paragraph", "Paragraf")
		payload := []any{[]any{[]any{translated, q}}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()

	svc := NewTranslator()
	svc.endpoint = srv.URL
	svc.client = srv.Client()
	svc.googleCooldown = 0

	// 15 paragraphs x ~300 chars = ~4500 chars -> must split into >= 3 batches under 1800 chars each.
	paras := make([]string, 15)
	filler := strings.Repeat("word ", 55)
	for i := range paras {
		paras[i] = fmt.Sprintf("Paragraph %d %s", i+1, filler)
	}
	out, err := svc.TranslateParagraphs(context.Background(), paras, "id")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(out) != len(paras) {
		t.Fatalf("expected %d paras, got %d", len(paras), len(out))
	}
	if reqCount.Load() < 3 {
		t.Fatalf("expected >= 3 char-budgeted batches, got %d", reqCount.Load())
	}
	if maxSeenQuery.Load() > 1850 {
		t.Fatalf("expected batch query <= 1850 chars, got %d", maxSeenQuery.Load())
	}
	if !strings.HasPrefix(out[0], "Paragraf 1") || !strings.HasPrefix(out[14], "Paragraf 15") {
		t.Fatalf("expected marker-aligned translated paragraphs, got %q / %q", out[0], out[14])
	}

	failAll.Store(true)
	if _, err := svc.TranslateParagraphs(context.Background(), paras[:2], "id"); err == nil {
		t.Fatal("expected error when all translation batches fail")
	}
}

func TestTranslator_Google302TripsBreakerAndFallsBackToMyMemory(t *testing.T) {
	var googleCalls atomic.Int32
	var myMemCalls atomic.Int32

	googleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleCalls.Add(1)
		w.Header().Set("Location", "https://www.google.com/sorry/index?continue=https://translate.googleapis.com")
		w.WriteHeader(http.StatusFound)
	}))
	defer googleSrv.Close()

	myMemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		myMemCalls.Add(1)
		q := r.URL.Query().Get("q")
		if r.URL.Query().Get("de") != "ops@pandoria.web.id" {
			t.Errorf("expected de email param, got %q", r.URL.Query().Get("de"))
		}
		tr := strings.ReplaceAll(q, "Hello", "Halo")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"responseData":   map[string]any{"translatedText": tr},
			"quotaFinished":  false,
			"responseStatus": 200,
		})
	}))
	defer myMemSrv.Close()

	svc := NewTranslatorWithConfig(TranslatorConfig{
		Provider:         "auto",
		GoogleEndpoint:   googleSrv.URL,
		MyMemoryEndpoint: myMemSrv.URL,
		MyMemoryEmail:    "ops@pandoria.web.id",
		GoogleCooldown:   time.Minute,
	})

	// 1st call: Google returns 302 -> trips circuit breaker -> MyMemory translates cleanly.
	out1, err := svc.TranslateParagraphs(context.Background(), []string{"Hello world"}, "id")
	if err != nil {
		t.Fatalf("expected MyMemory fallback success, got %v", err)
	}
	if len(out1) != 1 || out1[0] != "Halo world" {
		t.Fatalf("unexpected fallback output: %#v", out1)
	}
	if googleCalls.Load() != 1 || myMemCalls.Load() != 1 {
		t.Fatalf("expected 1 google + 1 mymemory call, got google=%d mymem=%d", googleCalls.Load(), myMemCalls.Load())
	}

	// 2nd call within cooldown: Google must be skipped completely (breaker open) -> direct MyMemory.
	out2, err := svc.TranslateParagraphs(context.Background(), []string{"Hello again"}, "id")
	if err != nil {
		t.Fatalf("expected 2nd call fallback success, got %v", err)
	}
	if len(out2) != 1 || out2[0] != "Halo again" {
		t.Fatalf("unexpected 2nd output: %#v", out2)
	}
	if googleCalls.Load() != 1 {
		t.Fatalf("expected Google circuit breaker to skip 2nd call, got googleCalls=%d", googleCalls.Load())
	}
	if myMemCalls.Load() != 2 {
		t.Fatalf("expected 2nd MyMemory call, got %d", myMemCalls.Load())
	}

	// 3. MyMemory warning text with quotaFinished=null must be rejected and trip breaker (never returned as text).
	warnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"responseData":   map[string]any{"translatedText": "MYMEMORY WARNING: YOU USED ALL AVAILABLE FREE TRANSLATIONS FOR TODAY."},
			"quotaFinished":  nil,
			"responseStatus": 200,
		})
	}))
	defer warnSrv.Close()
	warnSvc := NewTranslatorWithConfig(TranslatorConfig{
		Provider:         "mymemory",
		MyMemoryEndpoint: warnSrv.URL,
	})
	if _, err := warnSvc.TranslateParagraphs(context.Background(), []string{"Hello"}, "id"); err == nil {
		t.Fatal("expected MYMEMORY WARNING response to return error instead of polluting chapter text")
	}
}

func TestTranslator_AzurePrimaryAndDeepLFallback(t *testing.T) {
	azureSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Ocp-Apim-Subscription-Key") != "az-key" || r.Header.Get("Ocp-Apim-Subscription-Region") != "southeastasia" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req []struct{ Text string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		tr := strings.ReplaceAll(req[0].Text, "Knight", "Ksatria")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"translations": []map[string]string{{"text": tr}}},
		})
	}))
	defer azureSrv.Close()

	deeplSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "DeepL-Auth-Key dl-key:fx" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_ = r.ParseForm()
		tr := strings.ReplaceAll(r.FormValue("text"), "Sword", "Pedang")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"translations": []map[string]string{{"text": tr}},
		})
	}))
	defer deeplSrv.Close()

	azSvc := NewTranslatorWithConfig(TranslatorConfig{
		AzureKey:      "az-key",
		AzureRegion:   "southeastasia",
		AzureEndpoint: azureSrv.URL,
	})
	outAz, err := azSvc.TranslateParagraphs(context.Background(), []string{"Knight rises"}, "id")
	if err != nil || len(outAz) != 1 || outAz[0] != "Ksatria rises" {
		t.Fatalf("azure translate failed: out=%#v err=%v", outAz, err)
	}

	dlSvc := NewTranslatorWithConfig(TranslatorConfig{
		DeepLKey:      "dl-key:fx",
		DeepLEndpoint: deeplSrv.URL,
	})
	outDL, err := dlSvc.TranslateParagraphs(context.Background(), []string{"Sword gleams"}, "id")
	if err != nil || len(outDL) != 1 || outDL[0] != "Pedang gleams" {
		t.Fatalf("deepl translate failed: out=%#v err=%v", outDL, err)
	}
}

func TestTranslator_Google302FallsBackToBingWithInlineMarkers(t *testing.T) {
	var googleCalls atomic.Int32
	var bingPageCalls atomic.Int32
	var bingCalls atomic.Int32

	googleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleCalls.Add(1)
		w.Header().Set("Location", "https://www.google.com/sorry/index")
		w.WriteHeader(http.StatusFound)
	}))
	defer googleSrv.Close()

	bingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/translator":
			bingPageCalls.Add(1)
			_, _ = fmt.Fprint(w, `<div data-iid="translator.5028"></div><script>IG:"TESTIG123";var params_AbusePreventionHelper = [1732880000,"TOK_ABC",3600000];</script>`)
		case "/ttranslatev3":
			bingCalls.Add(1)
			_ = r.ParseForm()
			if r.FormValue("token") != "TOK_ABC" || r.FormValue("key") != "1732880000" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// Simulate Bing collapsing newline before [[1]] into a space.
			raw := r.FormValue("text")
			tr := strings.ReplaceAll(raw, "Ten billion dollars", "Sepuluh miliar dolar")
			tr = strings.ReplaceAll(tr, "Charlie was shocked", "Charlie terkejut")
			tr = strings.ReplaceAll(tr, "\n[[1]]", " [[1]]")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"translations": []map[string]string{{"text": tr, "to": "id"}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer bingSrv.Close()

	svc := NewTranslatorWithConfig(TranslatorConfig{
		Provider:              "auto",
		GoogleEndpoint:        googleSrv.URL,
		BingPageEndpoint:      bingSrv.URL + "/translator",
		BingTranslateEndpoint: bingSrv.URL + "/ttranslatev3",
		GoogleCooldown:        time.Minute,
	})

	out, err := svc.TranslateParagraphs(context.Background(), []string{
		"Ten billion dollars?!",
		"Charlie was shocked.",
	}, "id")
	if err != nil {
		t.Fatalf("expected Bing fallback to succeed, got %v", err)
	}
	if len(out) != 2 || out[0] != "Sepuluh miliar dolar?!" || out[1] != "Charlie terkejut." {
		t.Fatalf("unexpected Bing fallback output: %#v", out)
	}
	if googleCalls.Load() != 1 || bingPageCalls.Load() != 1 || bingCalls.Load() != 1 {
		t.Fatalf("expected 1 google + 1 bing page + 1 bing translate call, got g=%d bp=%d bt=%d", googleCalls.Load(), bingPageCalls.Load(), bingCalls.Load())
	}
}
