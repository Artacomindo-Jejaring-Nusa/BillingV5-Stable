package middleware

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

var gzipPool = sync.Pool{
	New: func() any { return gzip.NewWriter(io.Discard) },
}

func compressible(contentType string) bool {
	for _, ct := range []string{"application/json", "text/", "application/javascript", "image/svg+xml"} {
		if strings.HasPrefix(contentType, ct) {
			return true
		}
	}
	return false
}

// Gzip compresses JSON/text responses for clients that accept gzip.
// Paths containing "/ws" are skipped: WebSocket upgrades need the raw
// ResponseWriter (http.Hijacker) and must not be wrapped.
func Gzip() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !strings.Contains(c.Request.Header.Get("Accept-Encoding"), "gzip") ||
			strings.Contains(c.Request.URL.Path, "/ws") {
			c.Next()
			return
		}

		gz := gzipPool.Get().(*gzip.Writer)
		w := &gzipResponseWriter{ResponseWriter: c.Writer, gz: gz}
		c.Writer = w
		c.Next()
		w.start()
		if w.compress {
			_ = gz.Close()
		}
		gzipPool.Put(gz)
	}
}

type gzipResponseWriter struct {
	gin.ResponseWriter
	gz       *gzip.Writer
	status   int
	started  bool
	compress bool
}

func (w *gzipResponseWriter) start() {
	if w.started {
		return
	}
	w.started = true
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if compressible(w.Header().Get("Content-Type")) {
		w.compress = true
		w.Header().Del("Content-Length")
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		w.gz.Reset(w.ResponseWriter)
	}
	w.ResponseWriter.WriteHeader(w.status)
}

// The header is held back until the first body write: gin sets the status
// (c.Status) before the renderer sets Content-Type.
func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.started {
		return
	}
	w.status = code
}

func (w *gzipResponseWriter) WriteHeaderNow() {
	w.start()
}

func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	w.start()
	if w.compress {
		return w.gz.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

func (w *gzipResponseWriter) WriteString(s string) (int, error) {
	return w.Write([]byte(s))
}

func (w *gzipResponseWriter) Flush() {
	w.start()
	if w.compress {
		_ = w.gz.Flush()
	}
	if flusher, ok := w.ResponseWriter.(interface{ Flush() }); ok {
		flusher.Flush()
	}
}
