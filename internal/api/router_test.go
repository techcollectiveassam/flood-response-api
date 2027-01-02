package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/techcollectiveassam/flood-response-api/internal/app"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/config"
)

func newTestRouter(t *testing.T, allowedOrigins ...string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	logger := slog.Default()
	features := app.NewFeatures(&app.Application{
		Logger: logger,
		Config: &config.Config{
			Auth: config.AuthConfig{
				JWTSecret:       "router-test-jwt-secret-for-tests-0123456789",
				OTPSecret:       "router-test-otp-secret-for-tests-0123456789",
				AccessTokenTTL:  time.Minute,
				RefreshTokenTTL: time.Hour,
			},
		},
	})
	return NewRouter(features, logger, allowedOrigins)
}

func TestHealthEndpoint(t *testing.T) {
	router := newTestRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]string
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	assert.NoError(t, err)
	assert.Equal(t, "ok", resp["status"])
}

func TestCORSAllowsConfiguredOriginOnPreflight(t *testing.T) {
	router := newTestRouter(t, "https://app.example.org")

	req := httptest.NewRequest(http.MethodOptions, "/api/v1/sos", nil)
	req.Header.Set("Origin", "https://app.example.org")
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	req.Header.Set("Access-Control-Request-Headers", "Content-Type, Authorization")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, "https://app.example.org", w.Header().Get("Access-Control-Allow-Origin"))
	assert.Contains(t, w.Header().Get("Access-Control-Allow-Methods"), http.MethodPost)
	assert.Contains(t, w.Header().Get("Access-Control-Allow-Headers"), "Authorization")
	assert.Equal(t, "true", w.Header().Get("Access-Control-Allow-Credentials"))
}

func TestCORSHeadersOnSimpleRequest(t *testing.T) {
	router := newTestRouter(t, "https://app.example.org")

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://app.example.org")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "https://app.example.org", w.Header().Get("Access-Control-Allow-Origin"))
}

func TestCORSPreservesAcceptEncodingInVary(t *testing.T) {
	router := newTestRouter(t, "https://app.example.org")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/map/sos", nil)
	req.Header.Set("Origin", "https://app.example.org")
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, "https://app.example.org", w.Header().Get("Access-Control-Allow-Origin"))
	vary := strings.Join(w.Header().Values("Vary"), ", ")
	assert.Contains(t, vary, "Origin")
	assert.Contains(t, vary, "Accept-Encoding")
}

func TestCORSVaryOriginOnDirectMapRequest(t *testing.T) {
	router := newTestRouter(t, "https://app.example.org")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/map/sos", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Empty(t, w.Header().Get("Access-Control-Allow-Origin"))
	vary := strings.Join(w.Header().Values("Vary"), ", ")
	assert.Contains(t, vary, "Origin")
	assert.Contains(t, vary, "Accept-Encoding")
}

func TestCORSBlocksUnlistedOrigin(t *testing.T) {
	router := newTestRouter(t, "https://app.example.org")

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://evil.example.com")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Empty(t, w.Header().Get("Access-Control-Allow-Origin"))
}

func TestCORSBlocksAllOriginsWhenNoneConfigured(t *testing.T) {
	router := newTestRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://app.example.org")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Empty(t, w.Header().Get("Access-Control-Allow-Origin"))
}

func TestSessionOriginRejectsUntrustedSameSiteOriginWithoutCORS(t *testing.T) {
	router := newTestRouter(t)

	req := httptest.NewRequest(http.MethodPost, "https://api.example.org/api/v1/auth/refresh", nil)
	req.Header.Set("Origin", "https://evil.example.org")
	w := httptest.NewRecorder()

	router.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), `"code":"invalid_origin"`)
}

func TestSessionOriginAllowsSameOriginAndMissingOrigin(t *testing.T) {
	router := newTestRouter(t)

	for _, tc := range []struct {
		name   string
		origin string
	}{
		{name: "same origin", origin: "https://api.example.org"},
		{name: "no origin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "https://api.example.org/api/v1/auth/refresh", nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			w := httptest.NewRecorder()

			router.ServeHTTP(w, req)

			assert.Equal(t, http.StatusUnauthorized, w.Code)
			assert.Contains(t, w.Body.String(), `"code":"invalid_refresh_token"`)
		})
	}
}

func TestRouterRegistersAPIRoutes(t *testing.T) {
	router := newTestRouter(t)

	routes := make(map[string]bool)
	for _, r := range router.Routes() {
		routes[r.Method+" "+r.Path] = true
	}

	assert.True(t, routes["GET /health"])
	assert.True(t, routes["POST /api/v1/affected-areas"])
	assert.True(t, routes["POST /api/v1/command-centers"])
	assert.True(t, routes["POST /api/v1/disasters"])
	assert.True(t, routes["GET /api/v1/disasters"])
	assert.True(t, routes["GET /api/v1/disasters/:ref_id"])
	assert.True(t, routes["GET /api/v1/disasters/:ref_id/command-center"])
	assert.True(t, routes["POST /api/v1/auth/register"])
	assert.True(t, routes["POST /api/v1/auth/verify-email"])
	assert.True(t, routes["POST /api/v1/auth/resend-verification-email"])
	assert.True(t, routes["POST /api/v1/auth/login"])
	assert.True(t, routes["POST /api/v1/auth/refresh"])
	assert.True(t, routes["POST /api/v1/auth/logout"])
	assert.True(t, routes["GET /api/v1/auth/me"])
}
