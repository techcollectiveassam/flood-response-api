package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func newTestRouter(repo Repository) *gin.Engine {
	gin.SetMode(gin.TestMode)
	service, _ := newTestService(repo)
	handler := NewHandler(service)

	router := gin.New()
	router.POST("/api/v1/auth/login", handler.Login)
	return router
}

func postLogin(router *gin.Engine, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestLoginHandlerSuccess(t *testing.T) {
	router := newTestRouter(repoWith(newTestUser(t, nil)))

	rec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"access_token":`)
	assert.Contains(t, rec.Body.String(), `"token_type":"Bearer"`)
	assert.Contains(t, rec.Body.String(), `"expires_in":60`)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
}

func TestLoginHandlerNormalizesSpacedEmail(t *testing.T) {
	router := newTestRouter(repoWith(newTestUser(t, nil)))

	rec := postLogin(router, `{"email":" Admin@Example.ORG ","password":"correct-password"}`)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestLoginHandlerRejectsInvalidRequests(t *testing.T) {
	router := newTestRouter(repoWith(newTestUser(t, nil)))

	rec := postLogin(router, `{"email":"admin@example.org"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_request_body"`)

	rec = postLogin(router, `{"password":"correct-password"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_request"`)

	assert.Equal(t, http.StatusBadRequest, postLogin(router, `not-json`).Code)
}

func TestLoginHandlerRejectsUnverifiedEmail(t *testing.T) {
	user := newTestUser(t, func(u *User) { u.EmailVerifiedAt = nil })
	router := newTestRouter(repoWith(user))

	rec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"email_not_verified"`)
}

func TestLoginHandlerServerError(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	repo.lookupErr = errors.New("db down")
	router := newTestRouter(repo)

	rec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestLoginHandlerRejectsWrongPassword(t *testing.T) {
	router := newTestRouter(repoWith(newTestUser(t, nil)))

	rec := postLogin(router, `{"email":"admin@example.org","password":"wrong-password"}`)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_credentials"`)
}
