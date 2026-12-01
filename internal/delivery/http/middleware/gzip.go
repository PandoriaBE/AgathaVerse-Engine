package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

var gzipWriterPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return w
	},
}

type gzipWriter struct {
	gin.ResponseWriter
	writer      *gzip.Writer
	wroteHeader bool
	compressing bool
	status      int
}

func (g *gzipWriter) shouldCompress(code int) bool {
	if code == 0 {
		code = http.StatusOK
	}
	return code >= 200 && code != http.StatusNoContent && code != http.StatusNotModified
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.status = code
	g.wroteHeader = true
	if g.shouldCompress(code) {
		g.Header().Del("Content-Length")
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) startGzip() {
	if g.compressing {
		return
	}
	g.Header().Del("Content-Length")
	g.Header().Set("Content-Encoding", "gzip")
	g.Header().Add("Vary", "Accept-Encoding")
	g.writer = gzipWriterPool.Get().(*gzip.Writer)
	g.writer.Reset(g.ResponseWriter)
	g.compressing = true
}

func (g *gzipWriter) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	if !g.wroteHeader {
		g.status = http.StatusOK
		g.startGzip()
		g.wroteHeader = true
		g.ResponseWriter.WriteHeader(g.status)
	} else if !g.compressing && g.shouldCompress(g.status) {
		g.startGzip()
	}
	if !g.compressing {
		return g.ResponseWriter.Write(data)
	}
	return g.writer.Write(data)
}

func (g *gzipWriter) WriteString(s string) (int, error) {
	return g.Write([]byte(s))
}

func (g *gzipWriter) close() {
	if g.compressing && g.writer != nil {
		_ = g.writer.Close()
		g.writer.Reset(io.Discard)
		gzipWriterPool.Put(g.writer)
		g.writer = nil
		g.compressing = false
	}
}

func Gzip() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodHead || c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		if !strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") {
			c.Next()
			return
		}
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/stream/proxy") || strings.HasPrefix(path, "/api/v1/anime/stream/proxy") || strings.HasPrefix(path, "/images/") || strings.HasPrefix(path, "/api/v1/anime/images/") {
			c.Next()
			return
		}

		gw := &gzipWriter{ResponseWriter: c.Writer}
		c.Writer = gw
		defer gw.close()
		c.Next()
	}
}
