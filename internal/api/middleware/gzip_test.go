package middleware

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/response"
)

func gzipTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(GzipMiddleware())
	body := strings.Repeat("x", 2048)
	router.GET("/api/v1/map/sos", func(c *gin.Context) {
		c.Header("ETag", `"abc123"`)
		c.String(http.StatusOK, body)
	})
	router.GET("/api/v1/sos", func(c *gin.Context) { c.String(http.StatusOK, body) })
	router.GET("/api/v1/map/small", func(c *gin.Context) { c.String(http.StatusOK, "tiny") })
	router.GET("/api/v1/map/conditional", func(c *gin.Context) {
		c.Header("ETag", `"abc123"`)
		if c.GetHeader("If-None-Match") == `"abc123"` {
			c.Status(http.StatusNotModified)
			return
		}
		c.String(http.StatusOK, body)
	})
	return router
}

func TestGzipMiddlewareCompressesMapResponses(t *testing.T) {
	router := gzipTestRouter()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/map/sos", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "gzip", w.Header().Get("Content-Encoding"))
	assert.Contains(t, w.Header().Get("Vary"), "Accept-Encoding")
	assert.Equal(t, `"abc123-gzip"`, w.Header().Get("ETag"), "gzip variant gets a distinct strong ETag")

	zr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	require.NoError(t, err)
	out, err := io.ReadAll(zr)
	require.NoError(t, err)
	assert.Equal(t, strings.Repeat("x", 2048), string(out))
}

func TestGzipMiddlewareSkipsNonMapAndSmallBodies(t *testing.T) {
	router := gzipTestRouter()

	for _, path := range []string{"/api/v1/sos", "/api/v1/map/small"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code, path)
		assert.Empty(t, w.Header().Get("Content-Encoding"), path)
	}

	// Without Accept-Encoding: gzip, map responses stay plain but still
	// carry Vary so caches cannot reuse them for gzip-capable requests.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/map/sos", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Empty(t, w.Header().Get("Content-Encoding"))
	assert.Contains(t, w.Header().Get("Vary"), "Accept-Encoding")
	assert.Equal(t, `"abc123"`, w.Header().Get("ETag"))
}

func TestGzipMiddlewareHonorsQZero(t *testing.T) {
	router := gzipTestRouter()

	for _, enc := range []string{"gzip;q=0", "gzip;q=0.0", "gzip;q=0, identity;q=1", "GZIP;q=0"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/map/sos", nil)
		req.Header.Set("Accept-Encoding", enc)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Empty(t, w.Header().Get("Content-Encoding"), enc)
		assert.Equal(t, `"abc123"`, w.Header().Get("ETag"), enc)
	}

	for _, enc := range []string{"gzip", "gzip;q=1", "gzip;q=0.5", "br, gzip"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/map/sos", nil)
		req.Header.Set("Accept-Encoding", enc)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		assert.Equal(t, "gzip", w.Header().Get("Content-Encoding"), enc)
	}
}

func TestGzipMiddlewareEchoesMatchingValidatorOn304(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(GzipMiddleware())
	router.GET("/api/v1/map/conditional", func(c *gin.Context) {
		etag := `W/"abc123"`
		c.Header("ETag", etag)
		if response.IfNoneMatch(c, etag) {
			c.Status(http.StatusNotModified)
			return
		}
		c.String(http.StatusOK, "tiny")
	})

	// A stale gzip validator elsewhere in the list must not turn the matched
	// identity validator into its gzip form.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/map/conditional", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("If-None-Match", `W/"stale-gzip", W/"abc123"`)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusNotModified, w.Code)
	assert.Equal(t, `W/"abc123"`, w.Header().Get("ETag"))

	// The gzip validator itself still revalidates; the weak response validator
	// stays shared across encodings rather than gaining a "-gzip" suffix.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/map/conditional", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("If-None-Match", `W/"abc123-gzip"`)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusNotModified, w.Code)
	assert.Equal(t, `W/"abc123"`, w.Header().Get("ETag"))

	// Pre-change strong validators still revalidate under weak comparison.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/map/conditional", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("If-None-Match", `"abc123"`)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusNotModified, w.Code)
	assert.Equal(t, `W/"abc123"`, w.Header().Get("ETag"))

	req = httptest.NewRequest(http.MethodGet, "/api/v1/map/conditional", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("If-None-Match", `"abc123-gzip"`)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusNotModified, w.Code)
	assert.Equal(t, `W/"abc123"`, w.Header().Get("ETag"))
}

func TestGzipMiddlewareSharesWeakETagAcrossEncodings(t *testing.T) {
	gin.SetMode(gin.TestMode)
	etag := `W/"abc123"`
	router := gin.New()
	router.Use(GzipMiddleware())
	router.GET("/api/v1/map/compressible", func(c *gin.Context) {
		c.Header("ETag", etag)
		if response.IfNoneMatch(c, etag) {
			c.Status(http.StatusNotModified)
			return
		}
		c.String(http.StatusOK, strings.Repeat("x", 2048))
	})

	// Unconditional gzip response uses the shared weak validator.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/map/compressible", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "gzip", w.Header().Get("Content-Encoding"))
	assert.Equal(t, etag, w.Header().Get("ETag"))
	assert.Contains(t, w.Header().Get("Vary"), "Accept-Encoding")

	// Conditional request with that identity validator and gzip accepted
	// revalidates against the same weak validator.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/map/compressible", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("If-None-Match", etag)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusNotModified, w.Code)
	assert.Equal(t, etag, w.Header().Get("ETag"))
}

func TestGzipMiddlewarePreservesNotFoundForUnmatchedMapRoutes(t *testing.T) {
	router := gzipTestRouter()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/map/missing", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Equal(t, "404 page not found", w.Body.String())
}

func TestGzipMiddlewareConditionalGetWithGzipETag(t *testing.T) {
	router := gzipTestRouter()

	// A client revalidating with the stored gzip ETag gets a 304 echoing
	// that same gzip ETag, with Vary set.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/map/conditional", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("If-None-Match", `"abc123-gzip"`)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusNotModified, w.Code)
	assert.Equal(t, `"abc123-gzip"`, w.Header().Get("ETag"))
	assert.Contains(t, w.Header().Get("Vary"), "Accept-Encoding")

	// The identity ETag revalidates as-is without Accept-Encoding.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/map/conditional", nil)
	req.Header.Set("If-None-Match", `"abc123"`)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusNotModified, w.Code)
	assert.Equal(t, `"abc123"`, w.Header().Get("ETag"))
}
