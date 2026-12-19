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
// separately (RFC 9111 §4.1). Weak ETags are shared by both encodings because
// they are semantically equivalent; strong ETags get a distinct "-gzip" suffix
// (RFC 9110 §8.8.3.3). An incoming If-None-Match carrying that suffix is
// normalized back before the handler compares it.
func GzipMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Gin has already set a pending error status (e.g. 404) for unmatched
		// routes and writes its default body after the handler chain; leave the
		// response untouched so buffering cannot replace that status with 200.
		if !strings.HasPrefix(c.Request.URL.Path, "/api/v1/map/") || c.FullPath() == "" {
			c.Next()
			return
		}
		addVaryToken(c.Writer.Header(), "Accept-Encoding")

		if !acceptsGzip(c) {
			c.Next()
			return
		}

		ifNoneMatch := c.GetHeader("If-None-Match")
		if strings.Contains(ifNoneMatch, `-gzip"`) {
			c.Request.Header.Set("If-None-Match", strings.ReplaceAll(ifNoneMatch, `-gzip"`, `"`))
		}

		writer := &bufferingResponseWriter{ResponseWriter: c.Writer, status: http.StatusOK}
		c.Writer = writer
		c.Next()

		body := writer.body.Bytes()
		if writer.status == http.StatusNotModified || len(body) < gzipMinBytes {
			etag := writer.ResponseWriter.Header().Get("ETag")
			if writer.status == http.StatusNotModified && !strings.HasPrefix(etag, "W/") && ifNoneMatchMatchesGzipETag(ifNoneMatch, etag) {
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

func addVaryToken(h http.Header, token string) {
	for _, v := range h.Values("Vary") {
		for _, part := range strings.Split(v, ",") {
			if p := strings.TrimSpace(part); strings.EqualFold(p, token) || p == "*" {
				return
			}
		}
	}
	h.Add("Vary", token)
}

// ifNoneMatchMatchesGzipETag reports whether the original If-None-Match list
// contains a -gzip validator that, after normalization, matches the response
// ETag. On a 304 the response ETag is the validator the handler matched, so
// only that validator's gzip form may be echoed.
func ifNoneMatchMatchesGzipETag(ifNoneMatch, etag string) bool {
	tag := strings.TrimPrefix(etag, "W/")
	for _, part := range strings.Split(ifNoneMatch, ",") {
		v := strings.TrimSpace(part)
		if !strings.Contains(v, `-gzip"`) {
			continue
		}
		v = strings.ReplaceAll(v, `-gzip"`, `"`)
		if strings.TrimPrefix(v, "W/") == tag {
			return true
		}
	}
	return false
}

// suffixETagForGzip rewrites a strong ETag `"abc"` to `"abc-gzip"` so strong
// validators stay distinct across encodings. Weak validators are shared across
// identity and gzip responses because those representations are semantically
// equivalent. Hex ETags never contain the "-gzip" sequence, so the rewrite is
// unambiguous.
func suffixETagForGzip(h http.Header) {
	etag := h.Get("ETag")
	if etag == "" || strings.HasPrefix(etag, "W/") || strings.Contains(etag, `-gzip"`) {
		return
	}
	if len(etag) < 2 || etag[0] != '"' || etag[len(etag)-1] != '"' {
		return
	}
	h.Set("ETag", etag[:len(etag)-1]+`-gzip"`)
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
