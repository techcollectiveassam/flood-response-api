package auth

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/response"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/validation"
)

type Handler struct {
	service       *Service
	secureCookies bool
}

func NewHandler(service *Service, secureCookies bool) *Handler {
	return &Handler{
		service:       service,
		secureCookies: secureCookies,
	}
}

const (
	maxAuthBodyBytes       = 8 << 10
	refreshTokenCookieName = "refresh_token"
	refreshTokenCookiePath = "/api/v1/auth"
)

func (h *Handler) setRefreshCookie(c *gin.Context, token string) {
	ttl := h.service.RefreshTokenTTL()
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     refreshTokenCookieName,
		Value:    token,
		Path:     refreshTokenCookiePath,
		MaxAge:   int(ttl.Seconds()),
		Expires:  time.Now().Add(ttl),
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearRefreshCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     refreshTokenCookieName,
		Value:    "",
		Path:     refreshTokenCookiePath,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   h.secureCookies,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) Login(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")

	// Reject non-JSON form posts so cross-site forms cannot trigger login CSRF.
	if c.ContentType() != "application/json" {
		logger.Warn("login: unsupported content type", "content_type", c.ContentType())
		response.Error(c, apperror.New(http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json"))
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAuthBodyBytes)

	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Warn("login: invalid request body", "error", err)
		response.Error(c, apperror.BadRequest("invalid_request_body", validation.MessageValidationFailed).WithDetails(validation.Details(err)))
		return
	}

	result, err := h.service.Login(c.Request.Context(), req)
	if err != nil {
		// 5xx causes are logged once, in the service, with context.
		response.Error(c, err)
		return
	}

	h.setRefreshCookie(c, result.refreshToken)
	response.Data(c, http.StatusOK, result)
}

func (h *Handler) Refresh(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")

	token, _ := c.Cookie(refreshTokenCookieName)

	result, err := h.service.Refresh(c.Request.Context(), token)
	if err != nil {
		if errors.Is(err, ErrInvalidRefreshToken) {
			h.clearRefreshCookie(c)
		}
		response.Error(c, err)
		return
	}

	h.setRefreshCookie(c, result.refreshToken)
	response.Data(c, http.StatusOK, result)
}

func (h *Handler) Logout(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")

	token, _ := c.Cookie(refreshTokenCookieName)

	// Revoke first, clear the cookie only on success: if revocation fails
	// (5xx), the cookie stays in the browser so the client can retry.
	if err := h.service.Logout(c.Request.Context(), token); err != nil {
		response.Error(c, err)
		return
	}

	h.clearRefreshCookie(c)
	c.Status(http.StatusNoContent)
}

func (h *Handler) Register(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAuthBodyBytes)

	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Warn("register: invalid request body", "error", err)
		response.Error(c, apperror.BadRequest("invalid_request_body", validation.MessageValidationFailed).WithDetails(validation.Details(err)))
		return
	}

	result, err := h.service.Register(c.Request.Context(), req)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, http.StatusCreated, result)
}

func (h *Handler) VerifyEmail(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAuthBodyBytes)

	var req VerifyEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Warn("verify email: invalid request body", "error", err)
		response.Error(c, apperror.BadRequest("invalid_request_body", validation.MessageValidationFailed).WithDetails(validation.Details(err)))
		return
	}

	result, err := h.service.VerifyEmail(c.Request.Context(), req)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, http.StatusOK, result)
}

const resendVerificationEmailMessage = "If an unverified account exists for this email, a new verification code has been sent."

func (h *Handler) ResendVerificationEmail(c *gin.Context) {
	logger := logging.FromContext(c.Request.Context())
	c.Header("Cache-Control", "no-store")
	c.Header("Pragma", "no-cache")

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAuthBodyBytes)

	var req ResendVerificationEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		logger.Warn("resend verification email: invalid request body", "error", err)
		response.Error(c, apperror.BadRequest("invalid_request_body", validation.MessageValidationFailed).WithDetails(validation.Details(err)))
		return
	}

	// 202 with the same generic message whether a code was actually sent,
	// the account is unknown/verified/inactive, or the cooldown skipped
	// this request. Status and body never reveal account state; response
	// timing still can, because an eligible account sends mail inline.
	if err := h.service.ResendVerificationEmail(c.Request.Context(), req.Email); err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, http.StatusAccepted, ResendVerificationEmailResponse{Message: resendVerificationEmailMessage})
}

func (h *Handler) GetCurrentUser(c *gin.Context) {
	principal, ok := authpkg.FromGinContext(c)
	if !ok {
		response.Error(c, ErrUnauthenticated)
		return
	}

	user, err := h.service.GetCurrentUser(c.Request.Context(), principal.UserID)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.Data(c, http.StatusOK, user)
}
