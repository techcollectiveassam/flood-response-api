package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakePermissionProvider struct {
	permissions []string
	err         error
}

func (f fakePermissionProvider) ListUserPermissionNames(_ context.Context, _ int64) ([]string, error) {
	return f.permissions, f.err
}

func newProtectedRouter(t *testing.T, provider PermissionProvider) (*gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	tokens := NewTokenService(testJWTSecret, time.Minute)
	token, err := tokens.Issue(7)
	require.NoError(t, err)

	router := gin.New()
	router.Use(Authenticate(tokens))
	router.GET("/protected", RequirePermission(provider, "command_center:view"), func(c *gin.Context) {
		principal, ok := FromGinContext(c)
		if !ok {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.JSON(http.StatusOK, gin.H{"user_id": principal.UserID})
	})
	return router, token
}

func getProtected(router *gin.Engine, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestAuthenticateRejectsMissingOrInvalidToken(t *testing.T) {
	router, _ := newProtectedRouter(t, fakePermissionProvider{permissions: []string{"command_center:view"}})

	assert.Equal(t, http.StatusUnauthorized, getProtected(router, "").Code)
	assert.Equal(t, http.StatusUnauthorized, getProtected(router, "garbage").Code)
}

func TestRequirePermissionAllowsGrantedUser(t *testing.T) {
	router, token := newProtectedRouter(t, fakePermissionProvider{permissions: []string{"command_center:view"}})

	rec := getProtected(router, token)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"user_id":7`)
}

func TestRequirePermissionDeniesMissingPermission(t *testing.T) {
	router, token := newProtectedRouter(t, fakePermissionProvider{permissions: []string{"users:manage"}})

	assert.Equal(t, http.StatusForbidden, getProtected(router, token).Code)
}

func TestRequirePermissionFailsClosedOnProviderError(t *testing.T) {
	router, token := newProtectedRouter(t, fakePermissionProvider{err: errors.New("db down")})

	assert.Equal(t, http.StatusInternalServerError, getProtected(router, token).Code)
}

func TestAuthenticateAcceptsCaseInsensitiveBearerScheme(t *testing.T) {
	router, token := newProtectedRouter(t, fakePermissionProvider{permissions: []string{"command_center:view"}})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "bearer "+token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestRequirePermissionWithoutAuthentication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/protected", RequirePermission(fakePermissionProvider{permissions: []string{"command_center:view"}}, "command_center:view"), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}
