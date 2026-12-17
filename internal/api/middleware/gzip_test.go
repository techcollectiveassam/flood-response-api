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
)

func gzipTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(GzipMiddleware())
	body := strings.Repeat("x", 2048)
	router.GET("/api/v1/map/sos", func(c *gin.Context) { c.String(http.StatusOK, body) })
	router.GET("/api/v1/sos", func(c *gin.Context) { c.String(http.StatusOK, body) })
	router.GET("/api/v1/map/small", func(c *gin.Context) { c.String(http.StatusOK, "tiny") })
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

	// Without Accept-Encoding: gzip, map responses stay plain.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/map/sos", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	assert.Empty(t, w.Header().Get("Content-Encoding"))
}
