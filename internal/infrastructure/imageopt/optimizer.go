package imageopt

import (
	"bytes"
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kolesa-team/go-webp/v2/encoder"
	"github.com/kolesa-team/go-webp/v2/webp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/sync/singleflight"
	"micro_anime/internal/platform/netutil"
)

const (
	DefaultQuality           = 75.0
	DefaultMaxBannerWidth    = 1280
	DefaultMaxCoverWidth     = 420
	DefaultMaxThumbnailWidth = 360
	DefaultMaxCacheBytes     = 2 * 1024 * 1024 * 1024 // 2 GB
	DefaultMaxMemCacheBytes  = 32 * 1024 * 1024       // 32 MB RAM LRU
	DefaultMaxAsyncPending   = 24                     // max queued async WebP jobs
	DefaultMaxAsyncBytes     = 32 * 1024 * 1024       // 32 MB raw buffer cap across pending async encodes
	maxMemItemBytes          = 2 * 1024 * 1024        // don't let >2MB items dominate RAM LRU
	maxImageDimension        = 8192
	maxImagePixels           = 40_000_000
	defaultEncodeWorkers     = 8
)

type Config struct {
	CacheDir          string
	MaxCacheBytes     int64
	MaxMemCacheBytes  int64
	MaxAsyncPending   int
	MaxAsyncBytes     int64
	Quality           float32
	MaxBannerWidth    int
	MaxCoverWidth     int
	MaxThumbnailWidth int
	AsyncOptimize     bool
	HTTPClient        *http.Client
}

type Result struct {
	Data        []byte
	ContentType string
	ETag        string
	Optimized   bool
}

type memEntry struct {
	key string
	res *Result
	sz  int64
}

type Optimizer struct {
	cacheDir          string
	maxCacheBytes     int64
	maxMemCacheBytes  int64
	quality           float32
	maxBannerWidth    int
	maxCoverWidth     int
	maxThumbnailWidth int
	asyncOptimize     bool
	client            *http.Client
	group             singleflight.Group
	encodeSem         chan struct{}
	cleaning          int32
	lastLRUUnix       int64
	mu                sync.RWMutex
	memMu             sync.Mutex
	memMap            map[string]*list.Element
	memList           *list.List
	memBytes          int64
	maxAsyncPending   int
	maxAsyncBytes     int64
	asyncMu           sync.Mutex
	asyncInFlight     map[string]struct{}
	asyncPendingBytes int64
	bgWG              sync.WaitGroup
}

func NewOptimizer(cfg Config) (*Optimizer, error) {
	cacheDir := cfg.CacheDir
	if cacheDir == "" {
		cacheDir = os.Getenv("IMAGE_CACHE_DIR")
	}
	if cacheDir == "" {
		cacheDir = filepath.Join(os.TempDir(), "micro_anime_images")
	}
	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return nil, fmt.Errorf("create image cache dir: %w", err)
	}

	maxCache := cfg.MaxCacheBytes
	if maxCache <= 0 {
		maxCache = DefaultMaxCacheBytes
	}
	maxMem := cfg.MaxMemCacheBytes
	if maxMem <= 0 {
		maxMem = DefaultMaxMemCacheBytes
	}
	maxAsyncPending := cfg.MaxAsyncPending
	if maxAsyncPending <= 0 {
		maxAsyncPending = DefaultMaxAsyncPending
	}
	maxAsyncBytes := cfg.MaxAsyncBytes
	if maxAsyncBytes <= 0 {
		maxAsyncBytes = DefaultMaxAsyncBytes
	}
	quality := cfg.Quality
	if quality <= 0 {
		quality = DefaultQuality
	}
	bannerW := cfg.MaxBannerWidth
	if bannerW <= 0 {
		bannerW = DefaultMaxBannerWidth
	}
	coverW := cfg.MaxCoverWidth
	if coverW <= 0 {
		coverW = DefaultMaxCoverWidth
	}
	thumbW := cfg.MaxThumbnailWidth
	if thumbW <= 0 {
		thumbW = DefaultMaxThumbnailWidth
	}
	client := cfg.HTTPClient
	if client == nil {
		client = netutil.NewHTTPClient(15*time.Second, false)
	}

	opt := &Optimizer{
		cacheDir:          cacheDir,
		maxCacheBytes:     maxCache,
		maxMemCacheBytes:  maxMem,
		maxAsyncPending:   maxAsyncPending,
		maxAsyncBytes:     maxAsyncBytes,
		quality:           quality,
		maxBannerWidth:    bannerW,
		maxCoverWidth:     coverW,
		maxThumbnailWidth: thumbW,
		asyncOptimize:     cfg.AsyncOptimize,
		client:            client,
		encodeSem:         make(chan struct{}, defaultEncodeWorkers),
		memMap:            make(map[string]*list.Element),
		memList:           list.New(),
		asyncInFlight:     make(map[string]struct{}),
	}

	return opt, nil
}

func (o *Optimizer) SetHTTPClient(client *http.Client) {
	if client == nil {
		return
	}
	o.mu.Lock()
	o.client = client
	o.mu.Unlock()
}

func (o *Optimizer) httpClient() *http.Client {
	o.mu.RLock()
	c := o.client
	o.mu.RUnlock()
	return c
}

func (o *Optimizer) Close() {
	o.bgWG.Wait()
}

func (o *Optimizer) GetOrOptimize(ctx context.Context, targetURL string, assetKind string, acceptWebP bool) (*Result, error) {
	if targetURL == "" {
		return nil, errors.New("empty target url")
	}

	flightKey := targetURL + "|" + assetKind + "|" + strconv.FormatBool(acceptWebP)
	val, err, _ := o.group.Do(flightKey, func() (any, error) {
		sharedCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		return o.getOrProcess(sharedCtx, targetURL, assetKind, acceptWebP)
	})
	if err != nil {
		return nil, err
	}
	return val.(*Result), nil
}

func (o *Optimizer) cacheKey(targetURL string, assetKind string, acceptWebP bool) (hash string, filePath string) {
	h := sha256.Sum256([]byte(targetURL + "|" + assetKind + "|" + strconv.FormatBool(acceptWebP)))
	hash = hex.EncodeToString(h[:])
	ext := ".bin"
	if acceptWebP {
		ext = ".webp"
	}
	sub := hash[:2]
	fileName := hash[2:] + ext
	filePath = filepath.Join(o.cacheDir, sub, fileName)
	return hash, filePath
}

func isWebPBytes(data []byte) bool {
	return len(data) >= 12 && bytes.Equal(data[0:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP"))
}

func (o *Optimizer) readCachedFile(path string) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return nil, false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	// Throttle mtime updates to at most once per hour to avoid disk write IOPS on every GET.
	if time.Since(info.ModTime()) > time.Hour {
		now := time.Now()
		_ = os.Chtimes(path, now, now)
	}
	return data, true
}

func (o *Optimizer) getMem(key string) (*Result, bool) {
	o.memMu.Lock()
	defer o.memMu.Unlock()
	if el, ok := o.memMap[key]; ok {
		o.memList.MoveToFront(el)
		return el.Value.(*memEntry).res, true
	}
	return nil, false
}

func (o *Optimizer) putMem(key string, res *Result) {
	if res == nil || len(res.Data) == 0 || int64(len(res.Data)) > maxMemItemBytes || o.maxMemCacheBytes <= 0 {
		return
	}
	sz := int64(len(res.Data))
	o.memMu.Lock()
	defer o.memMu.Unlock()
	if el, ok := o.memMap[key]; ok {
		old := el.Value.(*memEntry)
		o.memBytes -= old.sz
		old.res = res
		old.sz = sz
		o.memBytes += sz
		o.memList.MoveToFront(el)
	} else {
		el := o.memList.PushFront(&memEntry{key: key, res: res, sz: sz})
		o.memMap[key] = el
		o.memBytes += sz
	}
	for o.memBytes > o.maxMemCacheBytes && o.memList.Len() > 0 {
		tail := o.memList.Back()
		entry := tail.Value.(*memEntry)
		o.memList.Remove(tail)
		delete(o.memMap, entry.key)
		o.memBytes -= entry.sz
	}
}

func (o *Optimizer) getOrProcess(ctx context.Context, targetURL string, assetKind string, acceptWebP bool) (*Result, error) {
	hash, filePath := o.cacheKey(targetURL, assetKind, acceptWebP)
	_, binPath := o.cacheKey(targetURL, assetKind, false)
	webpETag := `W/"` + hash[:16] + `-webp"`
	rawETag := `W/"` + hash[:16] + `-raw"`
	memKey := hash + "|" + strconv.FormatBool(acceptWebP)

	// 0. Check hot RAM LRU cache (<0.5 ms)
	if res, ok := o.getMem(memKey); ok {
		return res, nil
	}

	// 1. Check disk cache (verify WebP magic bytes so mis-cached non-WebP files are never served as image/webp).
	if data, ok := o.readCachedFile(filePath); ok {
		contentType := http.DetectContentType(data)
		etag := rawETag
		if isWebPBytes(data) {
			contentType = "image/webp"
			etag = webpETag
		}
		res := &Result{
			Data:        data,
			ContentType: contentType,
			ETag:        etag,
			Optimized:   true,
		}
		o.putMem(memKey, res)
		return res, nil
	}
	if acceptWebP && binPath != filePath {
		if data, ok := o.readCachedFile(binPath); ok {
			if o.asyncOptimize && !isWebPBytes(data) {
				o.scheduleAsyncOptimize(memKey, filePath, webpETag, assetKind, data)
			}
			etag := rawETag
			contentType := http.DetectContentType(data)
			if isWebPBytes(data) {
				contentType = "image/webp"
				etag = webpETag
			}
			res := &Result{
				Data:        data,
				ContentType: contentType,
				ETag:        etag,
				Optimized:   !o.asyncOptimize,
			}
			if !o.asyncOptimize {
				o.putMem(memKey, res)
			}
			return res, nil
		}
	}

	// 2. Fetch original image from upstream
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create upstream request: %w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	resp, err := o.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("upstream fetch: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream returned %d", resp.StatusCode)
	}

	rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, 20*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read upstream body: %w", err)
	}

	// 3. Process & Compress
	resultData := rawBytes
	resultContentType := resp.Header.Get("Content-Type")
	if resultContentType == "" {
		resultContentType = http.DetectContentType(rawBytes)
	}

	// Fast-path non-blocking first load: serve raw bytes immediately while encoding WebP in background.
	if acceptWebP && o.asyncOptimize && !isWebPBytes(rawBytes) {
		_ = o.saveToCache(binPath, rawBytes)
		o.scheduleAsyncOptimize(memKey, filePath, webpETag, assetKind, rawBytes)
		return &Result{
			Data:        rawBytes,
			ContentType: resultContentType,
			ETag:        rawETag,
			Optimized:   false,
		}, nil
	}

	savePath := binPath
	resETag := rawETag
	if acceptWebP {
		if isWebPBytes(rawBytes) {
			resultContentType = "image/webp"
			savePath = filePath
			resETag = webpETag
		} else {
			optimizedWebP, optErr := o.optimizeToWebP(ctx, rawBytes, assetKind)
			if optErr == nil && len(optimizedWebP) > 0 && isWebPBytes(optimizedWebP) {
				resultData = optimizedWebP
				resultContentType = "image/webp"
				savePath = filePath
				resETag = webpETag
			}
		}
	}

	// 4. Save to disk cache atomically (only write .webp when encoding actually produced WebP).
	_ = o.saveToCache(savePath, resultData)

	// 5. Trigger non-blocking LRU check
	o.triggerLRU()

	res := &Result{
		Data:        resultData,
		ContentType: resultContentType,
		ETag:        resETag,
		Optimized:   true,
	}
	o.putMem(memKey, res)
	return res, nil
}

func (o *Optimizer) scheduleAsyncOptimize(memKey, webpPath, etag, assetKind string, rawBytes []byte) {
	sz := int64(len(rawBytes))
	if sz == 0 {
		return
	}
	o.asyncMu.Lock()
	if _, exists := o.asyncInFlight[memKey]; exists {
		o.asyncMu.Unlock()
		return
	}
	if len(o.asyncInFlight) >= o.maxAsyncPending || (o.maxAsyncBytes > 0 && o.asyncPendingBytes+sz > o.maxAsyncBytes) {
		o.asyncMu.Unlock()
		return
	}
	o.asyncInFlight[memKey] = struct{}{}
	o.asyncPendingBytes += sz
	o.asyncMu.Unlock()

	rawCopy := make([]byte, len(rawBytes))
	copy(rawCopy, rawBytes)

	o.bgWG.Add(1)
	go func() {
		defer o.bgWG.Done()
		defer func() {
			o.asyncMu.Lock()
			delete(o.asyncInFlight, memKey)
			o.asyncPendingBytes -= sz
			if o.asyncPendingBytes < 0 {
				o.asyncPendingBytes = 0
			}
			o.asyncMu.Unlock()
		}()
		bgCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		optimizedWebP, err := o.optimizeToWebP(bgCtx, rawCopy, assetKind)
		if err != nil || len(optimizedWebP) == 0 || !isWebPBytes(optimizedWebP) {
			return
		}
		_ = o.saveToCache(webpPath, optimizedWebP)
		o.putMem(memKey, &Result{
			Data:        optimizedWebP,
			ContentType: "image/webp",
			ETag:        etag,
			Optimized:   true,
		})
		o.triggerLRU()
	}()
}

func (o *Optimizer) optimizeToWebP(ctx context.Context, raw []byte, assetKind string) ([]byte, error) {
	// Guard against decompression bombs before allocating full RGBA buffers.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageDimension || cfg.Height > maxImageDimension || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, errors.New("image dimensions exceed safe bounds")
	}

	select {
	case o.encodeSem <- struct{}{}:
		defer func() { <-o.encodeSem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	srcImg, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	bounds := srcImg.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, errors.New("invalid image bounds")
	}

	// Smart HD Downscaling
	maxAllowedW := o.maxCoverWidth
	switch assetKind {
	case "banner":
		maxAllowedW = o.maxBannerWidth
	case "thumbnail":
		maxAllowedW = o.maxThumbnailWidth
	}

	var targetImg image.Image = srcImg
	if srcW > maxAllowedW {
		targetW := maxAllowedW
		targetH := int(float64(srcH) * float64(targetW) / float64(srcW))
		if targetH <= 0 {
			targetH = 1
		}
		dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
		draw.BiLinear.Scale(dst, dst.Bounds(), srcImg, srcImg.Bounds(), draw.Over, nil)
		targetImg = dst
	}

	// Encode to WebP lossy with alpha preservation
	opts, err := encoder.NewLossyEncoderOptions(encoder.PresetDefault, o.quality)
	if err != nil {
		return nil, fmt.Errorf("webp options: %w", err)
	}

	var buf bytes.Buffer
	if err := webp.EncodeContext(ctx, &buf, targetImg, opts); err != nil {
		return nil, fmt.Errorf("webp encode: %w", err)
	}

	return buf.Bytes(), nil
}

func (o *Optimizer) saveToCache(filePath string, data []byte) error {
	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmpFile := filePath + fmt.Sprintf(".tmp.%d", time.Now().UnixNano())
	if err := os.WriteFile(tmpFile, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmpFile, filePath)
}

type fileInfo struct {
	path    string
	size    int64
	modTime time.Time
}

func (o *Optimizer) triggerLRU() {
	now := time.Now().Unix()
	last := atomic.LoadInt64(&o.lastLRUUnix)
	if last > 0 && now-last < 300 {
		return
	}
	if !atomic.CompareAndSwapInt32(&o.cleaning, 0, 1) {
		return
	}
	atomic.StoreInt64(&o.lastLRUUnix, now)
	o.bgWG.Add(1)
	go func() {
		defer o.bgWG.Done()
		defer atomic.StoreInt32(&o.cleaning, 0)
		defer func() { _ = recover() }()
		o.runLRU()
	}()
}

func (o *Optimizer) runLRU() {
	var files []fileInfo
	var totalSize int64
	staleTmpCutoff := time.Now().Add(-5 * time.Minute)

	_ = filepath.Walk(o.cacheDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		if strings.HasSuffix(info.Name(), ".tmp") || strings.Contains(info.Name(), ".tmp.") {
			if info.ModTime().Before(staleTmpCutoff) {
				_ = os.Remove(path)
			}
			return nil
		}
		files = append(files, fileInfo{
			path:    path,
			size:    info.Size(),
			modTime: info.ModTime(),
		})
		totalSize += info.Size()
		return nil
	})

	if totalSize <= o.maxCacheBytes {
		return
	}

	// Sort oldest first
	sort.Slice(files, func(i, j int) bool {
		return files[i].modTime.Before(files[j].modTime)
	})

	// Target 85% of budget
	targetSize := int64(float64(o.maxCacheBytes) * 0.85)
	for _, f := range files {
		if totalSize <= targetSize {
			break
		}
		if err := os.Remove(f.path); err == nil {
			totalSize -= f.size
		}
	}
}
