package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/validation"
)

func newTestRouterWithOptions(repo Repository, secureCookies bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		validation.RegisterJSONTagNames(v)
	}
	service, tokens := newTestService(repo)
	handler := NewHandler(service, secureCookies)

	router := gin.New()
	router.POST("/api/v1/auth/register", handler.Register)
	router.POST("/api/v1/auth/verify-email", handler.VerifyEmail)
	router.POST("/api/v1/auth/resend-verification-email", handler.ResendVerificationEmail)
	router.POST("/api/v1/auth/login", handler.Login)
	router.POST("/api/v1/auth/refresh", handler.Refresh)
	router.POST("/api/v1/auth/logout", handler.Logout)
	protected := router.Group("", authpkg.Authenticate(tokens))
	protected.GET("/api/v1/auth/me", handler.GetCurrentUser)
	return router
}

func newTestRouter(repo Repository) *gin.Engine {
	return newTestRouterWithOptions(repo, false)
}

func cookieFrom(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func postLogin(router *gin.Engine, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func postRefresh(router *gin.Engine, refreshCookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
	if refreshCookie != nil {
		req.AddCookie(refreshCookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func postLogout(router *gin.Engine, refreshCookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	if refreshCookie != nil {
		req.AddCookie(refreshCookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func postVerifyEmail(router *gin.Engine, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/verify-email", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// seedVerificationCode stores a registration token for code against user,
// as registration would have at signup.
func seedVerificationCode(t *testing.T, repo *fakeRepository, user *User, code string) {
	t.Helper()
	hash := authpkg.HashOTP(testOTPSecret, user.Email, code)
	require.NoError(t, repo.CreateEmailVerificationToken(context.Background(), user.ID, user.Email, hash, time.Now().Add(10*time.Minute)))
}

func postResendVerificationEmail(router *gin.Engine, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/resend-verification-email", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func postRegister(router *gin.Engine, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func getMe(router *gin.Engine, accessToken string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func accessTokenFromLogin(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Data struct {
			AccessToken string `json:"access_token"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.NotEmpty(t, body.Data.AccessToken)
	return body.Data.AccessToken
}

func TestLoginHandlerSuccess(t *testing.T) {
	router := newTestRouter(repoWith(newTestUser(t, nil)))

	rec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"access_token":`)
	assert.Contains(t, rec.Body.String(), `"token_type":"Bearer"`)
	assert.Contains(t, rec.Body.String(), `"expires_in":60`)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))

	cookie := cookieFrom(rec, refreshTokenCookieName)
	require.NotNil(t, cookie)
	assert.NotEmpty(t, cookie.Value)
	assert.True(t, cookie.HttpOnly)
	assert.False(t, cookie.Secure)
	assert.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
	assert.Equal(t, refreshTokenCookiePath, cookie.Path)
	assert.Equal(t, int(testRefreshTokenTTL.Seconds()), cookie.MaxAge)
	assert.False(t, cookie.Expires.IsZero())
	assert.NotContains(t, rec.Body.String(), cookie.Value)
}

func TestLoginHandlerSetsSecureRefreshCookieWhenConfigured(t *testing.T) {
	router := newTestRouterWithOptions(repoWith(newTestUser(t, nil)), true)

	rec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	require.Equal(t, http.StatusOK, rec.Code)

	cookie := cookieFrom(rec, refreshTokenCookieName)
	require.NotNil(t, cookie)
	assert.True(t, cookie.Secure)
	assert.True(t, cookie.HttpOnly)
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
	assert.Nil(t, cookieFrom(rec, refreshTokenCookieName))

	rec = postLogin(router, `{"password":"correct-password"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_request"`)

	assert.Equal(t, http.StatusBadRequest, postLogin(router, `not-json`).Code)
}

func TestLoginHandlerRejectsNonJSONContentType(t *testing.T) {
	router := newTestRouter(repoWith(newTestUser(t, nil)))

	for _, contentType := range []string{"text/plain", "application/x-www-form-urlencoded", ""} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"admin@example.org","password":"correct-password"}`))
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnsupportedMediaType, rec.Code, contentType)
		assert.Contains(t, rec.Body.String(), `"code":"unsupported_media_type"`)
		assert.Nil(t, cookieFrom(rec, refreshTokenCookieName))
	}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"admin@example.org","password":"correct-password"}`))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestLoginHandlerRejectsUnverifiedEmail(t *testing.T) {
	user := newTestUser(t, func(u *User) { u.VerifiedAt = nil })
	router := newTestRouter(repoWith(user))

	rec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"email_not_verified"`)
	assert.Nil(t, cookieFrom(rec, refreshTokenCookieName))
}

func TestLoginHandlerServerError(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	repo.lookupErr = errors.New("db down")
	router := newTestRouter(repo)

	rec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Nil(t, cookieFrom(rec, refreshTokenCookieName))
}

func TestLoginHandlerRejectsWrongPassword(t *testing.T) {
	router := newTestRouter(repoWith(newTestUser(t, nil)))

	rec := postLogin(router, `{"email":"admin@example.org","password":"wrong-password"}`)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_credentials"`)
	assert.Nil(t, cookieFrom(rec, refreshTokenCookieName))
}

func TestRefreshHandlerRotatesRefreshCookie(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	router := newTestRouter(repo)

	loginRec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	require.Equal(t, http.StatusOK, loginRec.Code)
	oldCookie := cookieFrom(loginRec, refreshTokenCookieName)
	require.NotNil(t, oldCookie)
	oldStored := repo.refreshTokensByID[1]
	require.Nil(t, oldStored.RevokedAt)

	rec := postRefresh(router, oldCookie)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"access_token":`)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.Equal(t, "no-cache", rec.Header().Get("Pragma"))

	newCookie := cookieFrom(rec, refreshTokenCookieName)
	require.NotNil(t, newCookie)
	assert.NotEmpty(t, newCookie.Value)
	assert.NotEqual(t, oldCookie.Value, newCookie.Value)
	assert.True(t, newCookie.HttpOnly)
	assert.NotContains(t, rec.Body.String(), newCookie.Value)

	assert.NotNil(t, oldStored.RevokedAt)
	require.Len(t, repo.refreshTokensByID, 2)
	newStored := repo.refreshTokensByID[2]
	assert.Equal(t, authpkg.HashOpaqueToken(newCookie.Value), newStored.TokenHash)
	assert.Nil(t, newStored.RevokedAt)
}

func TestRefreshHandlerRejectsMissingOrInvalidCookie(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	router := newTestRouter(repo)

	for _, cookie := range []*http.Cookie{
		nil,
		{Name: refreshTokenCookieName, Value: "invalid-token"},
	} {
		rec := postRefresh(router, cookie)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Contains(t, rec.Body.String(), `"code":"invalid_refresh_token"`)

		cleared := cookieFrom(rec, refreshTokenCookieName)
		require.NotNil(t, cleared)
		assert.Empty(t, cleared.Value)
		assert.True(t, cleared.HttpOnly)
		assert.Equal(t, refreshTokenCookiePath, cleared.Path)
		assert.True(t, cleared.Expires.Before(time.Now()))
		assert.Less(t, cleared.MaxAge, 0)
	}
}

func TestRefreshHandlerServerError(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	router := newTestRouter(repo)
	loginRec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	require.Equal(t, http.StatusOK, loginRec.Code)
	refreshCookie := cookieFrom(loginRec, refreshTokenCookieName)
	require.NotNil(t, refreshCookie)

	repo.getRefreshErr = errors.New("db down")
	rec := postRefresh(router, refreshCookie)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Nil(t, cookieFrom(rec, refreshTokenCookieName))
}

func TestLogoutHandlerRevokesRefreshTokenAndClearsCookie(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	router := newTestRouter(repo)
	loginRec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	require.Equal(t, http.StatusOK, loginRec.Code)
	refreshCookie := cookieFrom(loginRec, refreshTokenCookieName)
	require.NotNil(t, refreshCookie)

	rec := postLogout(router, refreshCookie)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(t, rec.Body.String())
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.Equal(t, "no-cache", rec.Header().Get("Pragma"))
	assert.NotNil(t, repo.refreshTokensByID[1].RevokedAt)

	cleared := cookieFrom(rec, refreshTokenCookieName)
	require.NotNil(t, cleared)
	assert.Empty(t, cleared.Value)
	assert.True(t, cleared.HttpOnly)
	assert.Equal(t, refreshTokenCookiePath, cleared.Path)
	assert.True(t, cleared.Expires.Before(time.Now()))
	assert.Less(t, cleared.MaxAge, 0)
}

func TestLogoutHandlerWithoutOrInvalidCookie(t *testing.T) {
	router := newTestRouter(repoWith(newTestUser(t, nil)))

	for _, cookie := range []*http.Cookie{
		nil,
		{Name: refreshTokenCookieName, Value: "invalid-token"},
	} {
		rec := postLogout(router, cookie)
		assert.Equal(t, http.StatusNoContent, rec.Code)

		cleared := cookieFrom(rec, refreshTokenCookieName)
		require.NotNil(t, cleared)
		assert.Empty(t, cleared.Value)
		assert.True(t, cleared.HttpOnly)
		assert.True(t, cleared.Expires.Before(time.Now()))
		assert.Less(t, cleared.MaxAge, 0)
	}
}

func TestLogoutHandlerServerErrorKeepsCookie(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	router := newTestRouter(repo)
	loginRec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	require.Equal(t, http.StatusOK, loginRec.Code)
	refreshCookie := cookieFrom(loginRec, refreshTokenCookieName)
	require.NotNil(t, refreshCookie)

	// Revocation failed: cookie must NOT be cleared, so the client can retry.
	repo.getRefreshErr = errors.New("db down")
	rec := postLogout(router, refreshCookie)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.Nil(t, repo.refreshTokensByID[1].RevokedAt)
	assert.Nil(t, cookieFrom(rec, refreshTokenCookieName))
}

func TestGetCurrentUserHandlerSuccess(t *testing.T) {
	user := newTestUser(t, nil)
	router := newTestRouter(repoWith(user))
	loginRec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	require.Equal(t, http.StatusOK, loginRec.Code)

	rec := getMe(router, accessTokenFromLogin(t, loginRec))
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"email":"admin@example.org"`)
	assert.Contains(t, rec.Body.String(), `"mobile":"9876543210"`)
	assert.Contains(t, rec.Body.String(), `"verified_at":`)
	assert.NotContains(t, rec.Body.String(), `"id":`)
	assert.NotContains(t, rec.Body.String(), "password_hash")
	assert.NotContains(t, rec.Body.String(), user.PasswordHash)
}

func TestGetCurrentUserHandlerRejectsMissingOrInvalidToken(t *testing.T) {
	router := newTestRouter(repoWith(newTestUser(t, nil)))

	rec := getMe(router, "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"unauthenticated"`)

	rec = getMe(router, "not-a-real-token")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_token"`)
}

func TestGetCurrentUserHandlerRejectsDeletedUserWithValidToken(t *testing.T) {
	user := newTestUser(t, nil)
	router := newTestRouter(repoWith(user))
	loginRec := postLogin(router, `{"email":"admin@example.org","password":"correct-password"}`)
	require.Equal(t, http.StatusOK, loginRec.Code)
	accessToken := accessTokenFromLogin(t, loginRec)

	// Token is still unexpired and correctly signed, but the account is gone.
	now := time.Now()
	user.DeletedAt = &now

	rec := getMe(router, accessToken)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"unauthenticated"`)
}

func TestRegisterHandlerSuccessMobileOnly(t *testing.T) {
	repo := newFakeRepository()
	router := newTestRouter(repo)

	rec := postRegister(router, `{"mobile":"9876543210","password":"test-password-123"}`)
	assert.Equal(t, http.StatusCreated, rec.Code)
	assert.Contains(t, rec.Body.String(), `"mobile":"9876543210"`)
	assert.Contains(t, rec.Body.String(), `"email":null`)
	assert.Contains(t, rec.Body.String(), `"verified_at":null`)
	assert.NotContains(t, rec.Body.String(), "access_token")
	assert.NotContains(t, rec.Body.String(), "password_hash")
	assert.Nil(t, cookieFrom(rec, refreshTokenCookieName))
	assert.True(t, repo.volunteersByUserID[1])
}

func TestRegisterHandlerRejectsShortPasswordAndMissingMobile(t *testing.T) {
	router := newTestRouter(newFakeRepository())

	rec := postRegister(router, `{"mobile":"9876543210","password":"short"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_request_body"`)
	assert.Contains(t, rec.Body.String(), `"field":"password"`)

	rec = postRegister(router, `{"password":"test-password-123"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"field":"mobile"`)
}

func TestVerifyEmailHandlerSuccess(t *testing.T) {
	user := newTestUser(t, func(u *User) { u.VerifiedAt = nil })
	repo := repoWith(user)
	seedVerificationCode(t, repo, user, "123456")
	router := newTestRouter(repo)

	rec := postVerifyEmail(router, `{"email":"admin@example.org","code":"123456"}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"email":"admin@example.org"`)
	assert.Contains(t, rec.Body.String(), `"verified_via":"email"`)
	assert.Contains(t, rec.Body.String(), `"verified_at":`)
	assert.NotContains(t, rec.Body.String(), "access_token")
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	assert.NotNil(t, repo.usersByID[user.ID].VerifiedAt)
}

func TestVerifyEmailHandlerAcceptsPaddedCode(t *testing.T) {
	user := newTestUser(t, func(u *User) { u.VerifiedAt = nil })
	repo := repoWith(user)
	seedVerificationCode(t, repo, user, "123456")
	router := newTestRouter(repo)

	rec := postVerifyEmail(router, `{"email":"admin@example.org","code":" 123456 "}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"verified_via":"email"`)
}

func TestResendVerificationEmailHandlerUnknownEmail(t *testing.T) {
	router := newTestRouter(newFakeRepository())

	rec := postResendVerificationEmail(router, `{"email":"nobody@example.org"}`)
	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Contains(t, rec.Body.String(), `"message":"If an unverified account exists for this email, a new verification code has been sent."`)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
}

func TestResendVerificationEmailHandlerIssuesNewCodeAndInvalidatesOld(t *testing.T) {
	user := newTestUser(t, func(u *User) { u.VerifiedAt = nil })
	repo := repoWith(user)
	seedVerificationCode(t, repo, user, "123456")
	// Age the seeded token past the resend cooldown.
	repo.verificationTokens[0].CreatedAt = time.Now().Add(-2 * verificationResendCooldown)
	router := newTestRouter(repo)

	rec := postResendVerificationEmail(router, `{"email":"admin@example.org"}`)
	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Contains(t, rec.Body.String(), `"message":"If an unverified account exists`)

	require.Len(t, repo.verificationTokens, 2)
	assert.NotNil(t, repo.verificationTokens[0].UsedAt, "previous code must be invalidated")
	assert.Nil(t, repo.verificationTokens[1].UsedAt, "new code must be active")
}

func TestResendVerificationEmailHandlerCooldownSkipsImmediateResend(t *testing.T) {
	user := newTestUser(t, func(u *User) { u.VerifiedAt = nil })
	repo := repoWith(user)
	seedVerificationCode(t, repo, user, "123456")
	router := newTestRouter(repo)

	rec := postResendVerificationEmail(router, `{"email":"admin@example.org"}`)
	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Len(t, repo.verificationTokens, 1)
	assert.Nil(t, repo.verificationTokens[0].UsedAt)
}

func TestResendVerificationEmailHandlerVerifiedAccountSameResponse(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	router := newTestRouter(repo)

	rec := postResendVerificationEmail(router, `{"email":"admin@example.org"}`)
	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Contains(t, rec.Body.String(), `"message":"If an unverified account exists`)
	assert.Empty(t, repo.verificationTokens)
}

func TestResendVerificationEmailHandlerRejectsInvalidRequests(t *testing.T) {
	router := newTestRouter(newFakeRepository())

	rec := postResendVerificationEmail(router, `{}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_request_body"`)
	assert.Contains(t, rec.Body.String(), `"field":"email"`)

	assert.Equal(t, http.StatusBadRequest, postResendVerificationEmail(router, `not-json`).Code)
}

func TestVerifyEmailHandlerRejectsWrongCode(t *testing.T) {
	user := newTestUser(t, func(u *User) { u.VerifiedAt = nil })
	repo := repoWith(user)
	seedVerificationCode(t, repo, user, "123456")
	router := newTestRouter(repo)

	rec := postVerifyEmail(router, `{"email":"admin@example.org","code":"000000"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_verification_code"`)
	assert.Nil(t, repo.usersByID[user.ID].VerifiedAt)
}

func TestVerifyEmailHandlerRejectsUnknownAccountWithSameError(t *testing.T) {
	router := newTestRouter(newFakeRepository())

	rec := postVerifyEmail(router, `{"email":"nobody@example.org","code":"123456"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_verification_code"`)
}

func TestVerifyEmailHandlerRejectsInvalidRequests(t *testing.T) {
	router := newTestRouter(newFakeRepository())

	rec := postVerifyEmail(router, `{"email":"admin@example.org"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"code":"invalid_request_body"`)
	assert.Contains(t, rec.Body.String(), `"field":"code"`)

	rec = postVerifyEmail(router, `{"code":"123456"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), `"field":"email"`)

	assert.Equal(t, http.StatusBadRequest, postVerifyEmail(router, `not-json`).Code)
}

func TestRegisterHandlerWithEmailSucceeds(t *testing.T) {
	repo := newFakeRepository()
	router := newTestRouter(repo)

	rec := postRegister(router, `{"email":"new@example.org","mobile":"9876543210","password":"test-password-123"}`)
	assert.Equal(t, http.StatusCreated, rec.Code)
	assert.Contains(t, rec.Body.String(), `"email":"new@example.org"`)
	assert.Contains(t, rec.Body.String(), `"verified_at":null`)
	assert.True(t, repo.volunteersByUserID[1])
	require.Len(t, repo.verificationTokenHashes, 1)
}
