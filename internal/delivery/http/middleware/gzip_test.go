package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGzipMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(Gzip())
	r.GET("/test", func(c *gin.Context) {
		c.String(http.StatusOK, "Hello World! This is a long compressible string for testing GZIP performance.")
	})

	// 1. Without Accept-Encoding
	req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
	w1 := httptest.NewRecorder()
	r.ServeHTTP(w1, req1)
	if w1.Header().Get("Content-Encoding") != "" {
		t.Fatal("expected no compression without Accept-Encoding")
	}

	// 2. With Accept-Encoding: gzip
	req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req2.Header.Set("Accept-Encoding", "gzip")
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip encoding, got %s", w2.Header().Get("Content-Encoding"))
	}

	gr, err := gzip.NewReader(w2.Body)
	if err != nil {
		t.Fatalf("failed to read gzip body: %v", err)
	}
	defer gr.Close()
	decompressed, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("failed to decompress body: %v", err)
	}
	if string(decompressed) != "Hello World! This is a long compressible string for testing GZIP performance." {
		t.Fatalf("unexpected content: %s", string(decompressed))
	}

	// 3. HEAD / 204 / 304 must not be gzip-encoded or emit stray trailer bytes
	r.HEAD("/test", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/nocontent", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	r.GET("/notmod", func(c *gin.Context) { c.Status(http.StatusNotModified) })
	for _, tc := range []struct {
		method, path string
		wantStatus   int
	}{
		{http.MethodHead, "/test", http.StatusOK},
		{http.MethodGet, "/nocontent", http.StatusNoContent},
		{http.MethodGet, "/notmod", http.StatusNotModified},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.wantStatus || w.Header().Get("Content-Encoding") != "" || w.Body.Len() != 0 {
			t.Fatalf("%s %s: expected status=%d no gzip empty body, got status=%d enc=%q len=%d", tc.method, tc.path, tc.wantStatus, w.Code, w.Header().Get("Content-Encoding"), w.Body.Len())
		}
	}
}
