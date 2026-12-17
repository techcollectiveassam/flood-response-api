package middleware

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// gzipMinBytes is the smallest body worth compressing.
const gzipMinBytes = 512

type bufferingResponseWriter struct {
	gin.ResponseWriter
	body   bytes.Buffer
	status int
}

func (w *bufferingResponseWriter) WriteHeader(status int) {
	w.status = status
}

func (w *bufferingResponseWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(data)
}

func (w *bufferingResponseWriter) WriteHeaderNow() {}

// GzipMiddleware compresses responses for the public map endpoints when the
// client accepts gzip. Map payloads are bounded (see mapapi), so buffering
// the body in memory is safe. Other paths pass through untouched.
func GzipMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !strings.HasPrefix(c.Request.URL.Path, "/api/v1/map/") || !acceptsGzip(c) {
			c.Next()
			return
		}

		writer := &bufferingResponseWriter{ResponseWriter: c.Writer, status: http.StatusOK}
		c.Writer = writer
		c.Next()

		body := writer.body.Bytes()
		if writer.status == http.StatusNotModified || len(body) < gzipMinBytes {
			writer.ResponseWriter.Header().Del("Content-Length")
			writer.ResponseWriter.WriteHeader(writer.status)
			_, _ = writer.ResponseWriter.Write(body)
			return
		}

		var compressed bytes.Buffer
		gz := gzip.NewWriter(&compressed)
		if _, err := gz.Write(body); err != nil {
			writer.ResponseWriter.Header().Del("Content-Length")
			writer.ResponseWriter.WriteHeader(writer.status)
			_, _ = writer.ResponseWriter.Write(body)
			return
		}
		_ = gz.Close()

		writer.ResponseWriter.Header().Set("Content-Encoding", "gzip")
		writer.ResponseWriter.Header().Add("Vary", "Accept-Encoding")
		writer.ResponseWriter.Header().Del("Content-Length")
		writer.ResponseWriter.WriteHeader(writer.status)
		_, _ = writer.ResponseWriter.Write(compressed.Bytes())
	}
}

func acceptsGzip(c *gin.Context) bool {
	for _, part := range strings.Split(c.GetHeader("Accept-Encoding"), ",") {
		if strings.TrimSpace(strings.SplitN(part, ";", 2)[0]) == "gzip" {
			return true
		}
	}
	return false
}
