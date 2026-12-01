package imageopt_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"micro_anime/internal/infrastructure/imageopt"

	"github.com/kolesa-team/go-webp/v2/webp"
)

func createTestPNG(width, height int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	// Fill with color pattern
	for x := 0; x < width; x++ {
		for y := 0; y < height; y++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestOptimizer_WebPCompressionAndDownscaling(t *testing.T) {
	testPNG := createTestPNG(2000, 1000)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	}))
	defer server.Close()

	tempDir, err := os.MkdirTemp("", "img_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	opt, err := imageopt.NewOptimizer(imageopt.Config{
		CacheDir:   tempDir,
		Quality:    82.0,
		HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Test Banner downscaling (max 1280px)
	res, err := opt.GetOrOptimize(context.Background(), server.URL+"/banner.png", "banner", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.ContentType != "image/webp" {
		t.Errorf("expected image/webp, got %s", res.ContentType)
	}
	if len(res.Data) >= len(testPNG) {
		t.Errorf("expected compressed size < %d, got %d", len(testPNG), len(res.Data))
	}

	decodedImg, err := webp.Decode(bytes.NewReader(res.Data), nil)
	if err != nil {
		t.Fatalf("failed to decode output webp: %v", err)
	}
	if decodedImg.Bounds().Dx() != 1280 || decodedImg.Bounds().Dy() != 640 {
		t.Errorf("expected 1280x640 banner dimensions, got %dx%d", decodedImg.Bounds().Dx(), decodedImg.Bounds().Dy())
	}

	// 2. Test Cover downscaling (max 420px)
	resCover, err := opt.GetOrOptimize(context.Background(), server.URL+"/cover.png", "cover", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	decodedCover, err := webp.Decode(bytes.NewReader(resCover.Data), nil)
	if err != nil {
		t.Fatalf("failed to decode cover webp: %v", err)
	}
	if decodedCover.Bounds().Dx() != 420 || decodedCover.Bounds().Dy() != 210 {
		t.Errorf("expected 420x210 cover dimensions, got %dx%d", decodedCover.Bounds().Dx(), decodedCover.Bounds().Dy())
	}

	// 3. Test Thumbnail downscaling (max 360px)
	resThumb, err := opt.GetOrOptimize(context.Background(), server.URL+"/thumb.png", "thumbnail", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	decodedThumb, err := webp.Decode(bytes.NewReader(resThumb.Data), nil)
	if err != nil {
		t.Fatalf("failed to decode thumb webp: %v", err)
	}
	if decodedThumb.Bounds().Dx() != 360 || decodedThumb.Bounds().Dy() != 180 {
		t.Errorf("expected 360x180 thumbnail dimensions, got %dx%d", decodedThumb.Bounds().Dx(), decodedThumb.Bounds().Dy())
	}
}

func TestOptimizer_AsyncFirstLoadThenWebPFromRAM(t *testing.T) {
	testPNG := createTestPNG(800, 400)
	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	}))
	defer server.Close()

	tempDir, err := os.MkdirTemp("", "img_async_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	opt, err := imageopt.NewOptimizer(imageopt.Config{
		CacheDir:      tempDir,
		AsyncOptimize: true,
		HTTPClient:    server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// First request returns raw immediately without waiting for WebP encode
	res1, err := opt.GetOrOptimize(context.Background(), server.URL+"/async.png", "cover", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res1.Optimized || res1.ContentType != "image/png" {
		t.Fatalf("expected immediate raw png (Optimized=false), got optimized=%v ct=%s", res1.Optimized, res1.ContentType)
	}

	// Wait for background WebP worker to finish
	opt.Close()

	// Second request hits RAM LRU cache directly with optimized WebP (still only 1 upstream call)
	res2, err := opt.GetOrOptimize(context.Background(), server.URL+"/async.png", "cover", true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res2.Optimized || res2.ContentType != "image/webp" {
		t.Fatalf("expected optimized webp from cache, got optimized=%v ct=%s", res2.Optimized, res2.ContentType)
	}
	if res1.ETag == res2.ETag {
		t.Fatalf("expected distinct ETags for raw vs webp, both were %q", res1.ETag)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("expected 1 upstream fetch, got %d", hits)
	}
}

func TestOptimizer_AsyncQueueCapDegradesGracefully(t *testing.T) {
	testPNG := createTestPNG(400, 400)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	}))
	defer server.Close()

	tempDir, err := os.MkdirTemp("", "img_cap_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	// Tiny async buffer cap (1 byte) forces graceful raw degradation without spawning unbounded workers.
	opt, err := imageopt.NewOptimizer(imageopt.Config{
		CacheDir:        tempDir,
		AsyncOptimize:   true,
		MaxAsyncPending: 1,
		MaxAsyncBytes:   1,
		HTTPClient:      server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := opt.GetOrOptimize(context.Background(), server.URL+"/capped.png", "cover", true)
	if err != nil {
		t.Fatalf("expected graceful raw serve under cap, got %v", err)
	}
	if res.Optimized || res.ContentType != "image/png" {
		t.Fatalf("expected raw png fallback, got optimized=%v ct=%s", res.Optimized, res.ContentType)
	}
	opt.Close()

	// Re-open with normal async budget -> existing .bin on disk should now schedule WebP recovery.
	opt2, err := imageopt.NewOptimizer(imageopt.Config{
		CacheDir:      tempDir,
		AsyncOptimize: true,
		HTTPClient:    server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	resBin, err := opt2.GetOrOptimize(context.Background(), server.URL+"/capped.png", "cover", true)
	if err != nil {
		t.Fatalf("unexpected error reading .bin fallback: %v", err)
	}
	if resBin.Optimized {
		t.Fatalf("expected initial .bin read to return raw while scheduling webp")
	}
	opt2.Close()

	resWebP, err := opt2.GetOrOptimize(context.Background(), server.URL+"/capped.png", "cover", true)
	if err != nil {
		t.Fatalf("unexpected error after .bin recovery: %v", err)
	}
	if !resWebP.Optimized || resWebP.ContentType != "image/webp" {
		t.Fatalf("expected recovered webp after .bin reschedule, got optimized=%v ct=%s", resWebP.Optimized, resWebP.ContentType)
	}
	if resBin.ETag == resWebP.ETag {
		t.Fatalf("expected distinct ETags between .bin raw and recovered webp: %q", resWebP.ETag)
	}
}

func TestOptimizer_DiskCachingAndETag(t *testing.T) {
	testPNG := createTestPNG(400, 400)
	var calls int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	}))
	defer server.Close()

	tempDir, err := os.MkdirTemp("", "img_cache_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	opt, err := imageopt.NewOptimizer(imageopt.Config{
		CacheDir:   tempDir,
		HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// First fetch
	res1, err := opt.GetOrOptimize(context.Background(), server.URL+"/test.png", "cover", true)
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("expected 1 server call, got %d", calls)
	}

	// Second fetch (should hit disk cache directly)
	res2, err := opt.GetOrOptimize(context.Background(), server.URL+"/test.png", "cover", true)
	if err != nil {
		t.Fatal(err)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("expected still 1 server call (cached), got %d", calls)
	}
	if res1.ETag != res2.ETag || res1.ETag == "" {
		t.Errorf("expected matching non-empty ETags: %s vs %s", res1.ETag, res2.ETag)
	}
	if !bytes.Equal(res1.Data, res2.Data) {
		t.Errorf("cached data mismatch")
	}
}

func TestOptimizer_SingleflightDeduplication(t *testing.T) {
	testPNG := createTestPNG(300, 300)
	var serverHits int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&serverHits, 1)
		time.Sleep(50 * time.Millisecond) // Simulate slow network
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	}))
	defer server.Close()

	tempDir, err := os.MkdirTemp("", "img_sf_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	opt, err := imageopt.NewOptimizer(imageopt.Config{
		CacheDir:   tempDir,
		HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	const concurrent = 10
	errChan := make(chan error, concurrent)

	for i := 0; i < concurrent; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := opt.GetOrOptimize(context.Background(), server.URL+"/dedup.png", "cover", true)
			if err != nil {
				errChan <- err
			}
		}()
	}

	wg.Wait()
	close(errChan)

	for err := range errChan {
		t.Fatalf("concurrent request failed: %v", err)
	}

	if hits := atomic.LoadInt32(&serverHits); hits != 1 {
		t.Fatalf("expected singleflight to collapse calls into 1, got %d", hits)
	}
}

func TestOptimizer_GracefulFallbackOnCorrupt(t *testing.T) {
	corruptPayload := []byte("this is not a valid image payload")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(corruptPayload)
	}))
	defer server.Close()

	tempDir, err := os.MkdirTemp("", "img_corrupt_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	opt, err := imageopt.NewOptimizer(imageopt.Config{
		CacheDir:   tempDir,
		HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	res, err := opt.GetOrOptimize(context.Background(), server.URL+"/corrupt.dat", "cover", true)
	if err != nil {
		t.Fatalf("expected graceful fallback, got error: %v", err)
	}
	if !bytes.Equal(res.Data, corruptPayload) {
		t.Errorf("expected raw bytes returned on fallback, got %s", string(res.Data))
	}
}

func TestOptimizer_LRUEviction(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "img_lru_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	// Trigger single request to activate LRU
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(createTestPNG(50, 50))
	}))
	defer server.Close()

	// Set tiny cache budget of 50 KB
	opt, err := imageopt.NewOptimizer(imageopt.Config{
		CacheDir:      tempDir,
		MaxCacheBytes: 50 * 1024,
		HTTPClient:    server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Create 5 dummy cached files totaling ~100 KB
	for i := 0; i < 5; i++ {
		p := filepath.Join(tempDir, "00", filepath.Base(filepath.Join(tempDir, "file"+string(rune('a'+i))+".webp")))
		_ = os.MkdirAll(filepath.Dir(p), 0755)
		data := make([]byte, 20*1024) // 20 KB each
		_ = os.WriteFile(p, data, 0644)
		// set older modTime for first files
		oldTime := time.Now().Add(time.Duration(-5+i) * time.Hour)
		_ = os.Chtimes(p, oldTime, oldTime)
	}

	_, _ = opt.GetOrOptimize(context.Background(), server.URL+"/trigger.png", "cover", true)
	opt.Close()

	var remainingSize int64
	_ = filepath.Walk(tempDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			remainingSize += info.Size()
		}
		return nil
	})

	if remainingSize > 50*1024 {
		t.Errorf("expected LRU to purge files under 50 KB, got %d bytes", remainingSize)
	}
}

func TestOptimizer_BlocksPrivateSSRFAndDoesNotMislabelFallback(t *testing.T) {
	corruptPayload := []byte("plain text not an image")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write(corruptPayload)
	}))
	defer server.Close()

	tempDir, err := os.MkdirTemp("", "img_ssrf_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	// 1. Default optimizer must block loopback SSRF
	defaultOpt, err := imageopt.NewOptimizer(imageopt.Config{CacheDir: tempDir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := defaultOpt.GetOrOptimize(context.Background(), server.URL+"/secret.png", "cover", true); err == nil {
		t.Fatal("expected default optimizer to block loopback SSRF")
	}

	// 2. Fallback non-WebP cached file must not be served as image/webp on second hit
	opt, err := imageopt.NewOptimizer(imageopt.Config{CacheDir: tempDir, HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = opt.GetOrOptimize(context.Background(), server.URL+"/fallback.txt", "cover", true)
	if err != nil {
		t.Fatal(err)
	}
	res2, err := opt.GetOrOptimize(context.Background(), server.URL+"/fallback.txt", "cover", true)
	if err != nil {
		t.Fatal(err)
	}
	if res2.ContentType == "image/webp" {
		t.Fatalf("expected non-webp content type on cached fallback hit, got %q", res2.ContentType)
	}
}
