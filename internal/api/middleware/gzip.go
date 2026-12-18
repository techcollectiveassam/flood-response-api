package middleware

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strconv"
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
// the body in memory is safe. Every map response carries
// "Vary: Accept-Encoding" so caches key the gzip and identity variants
// separately (RFC 9111 §4.1). Compressed responses also get a distinct
// strong ETag ("-gzip" suffix, RFC 9110 §8.8.3.3); an incoming
// If-None-Match carrying that suffix is normalized back to the identity
// ETag before the handler compares it, and remembered so a 304 echoes the
// gzip form the client stored.
func GzipMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !strings.HasPrefix(c.Request.URL.Path, "/api/v1/map/") {
			c.Next()
			return
		}
		addVaryAcceptEncoding(c.Writer.Header())

		if !acceptsGzip(c) {
			c.Next()
			return
		}

		sawGzipETag := strings.Contains(c.GetHeader("If-None-Match"), `-gzip"`)
		if sawGzipETag {
			c.Request.Header.Set("If-None-Match", strings.ReplaceAll(c.GetHeader("If-None-Match"), `-gzip"`, `"`))
		}

		writer := &bufferingResponseWriter{ResponseWriter: c.Writer, status: http.StatusOK}
		c.Writer = writer
		c.Next()

		body := writer.body.Bytes()
		if writer.status == http.StatusNotModified || len(body) < gzipMinBytes {
			if writer.status == http.StatusNotModified && sawGzipETag {
				suffixETagForGzip(writer.ResponseWriter.Header())
			}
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

		suffixETagForGzip(writer.ResponseWriter.Header())
		writer.ResponseWriter.Header().Set("Content-Encoding", "gzip")
		writer.ResponseWriter.Header().Del("Content-Length")
		writer.ResponseWriter.WriteHeader(writer.status)
		_, _ = writer.ResponseWriter.Write(compressed.Bytes())
	}
}

func addVaryAcceptEncoding(h http.Header) {
	for _, v := range h.Values("Vary") {
		for _, part := range strings.Split(v, ",") {
			if p := strings.TrimSpace(part); strings.EqualFold(p, "Accept-Encoding") || p == "*" {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}

// suffixETagForGzip rewrites a strong ETag `"abc"` to `"abc-gzip"` (and the
// weak form likewise) so the gzip representation does not share the identity
// representation's validator. Hex ETags never contain the "-gzip" sequence,
// so the rewrite is unambiguous.
func suffixETagForGzip(h http.Header) {
	etag := h.Get("ETag")
	if etag == "" || strings.Contains(etag, `-gzip"`) {
		return
	}
	weak := strings.HasPrefix(etag, "W/")
	quote := etag
	if weak {
		quote = strings.TrimPrefix(etag, "W/")
	}
	if len(quote) < 2 || quote[0] != '"' || quote[len(quote)-1] != '"' {
		return
	}
	v := quote[:len(quote)-1] + `-gzip"`
	if weak {
		v = "W/" + v
	}
	h.Set("ETag", v)
}

func acceptsGzip(c *gin.Context) bool {
	for _, part := range strings.Split(c.GetHeader("Accept-Encoding"), ",") {
		fields := strings.Split(part, ";")
		if !strings.EqualFold(strings.TrimSpace(fields[0]), "gzip") {
			continue
		}
		for _, p := range fields[1:] {
			k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
			if strings.EqualFold(strings.TrimSpace(k), "q") {
				if q, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && q == 0 {
					return false
				}
			}
		}
		return true
	}
	return false
}
