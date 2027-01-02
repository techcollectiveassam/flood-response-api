package auth

import (
	"encoding/json"
	"strings"
	"time"
)

type LoginRequest struct {
	Email    string `json:"email" binding:"omitempty,email,max=255"`
	Mobile   string `json:"mobile" binding:"omitempty,max=20"`
	Password string `json:"password" binding:"required,max=1024"`
}

// UnmarshalJSON normalizes identifiers before Gin's binding validation runs,
// so " Admin@Example.ORG " validates the same way Service.Login handles it.
// Password is left untouched.
func (r *LoginRequest) UnmarshalJSON(data []byte) error {
	type loginRequestAlias LoginRequest
	aux := &struct{ *loginRequestAlias }{loginRequestAlias: (*loginRequestAlias)(r)}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	r.Email, r.Mobile = normalizeIdentifiers(r.Email, r.Mobile)
	return nil
}

func normalizeIdentifiers(email, mobile string) (string, string) {
	return strings.ToLower(strings.TrimSpace(email)), strings.TrimSpace(mobile)
}

// The password min below mirrors authpkg.MinPasswordLength (validator tags
// cannot reference constants).
type RegisterRequest struct {
	Email    string `json:"email" binding:"omitempty,email,max=255"`
	Mobile   string `json:"mobile" binding:"required,max=20"`
	Password string `json:"password" binding:"required,min=12,max=1024"`
}

func (r *RegisterRequest) UnmarshalJSON(data []byte) error {
	type registerRequestAlias RegisterRequest
	aux := &struct{ *registerRequestAlias }{registerRequestAlias: (*registerRequestAlias)(r)}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	r.Email, r.Mobile = normalizeIdentifiers(r.Email, r.Mobile)
	return nil
}

// VerifyEmailRequest redeems the 6-digit code emailed at registration.
// The code is a string: leading zeros are significant.
type VerifyEmailRequest struct {
	Email string `json:"email" binding:"required,email,max=255"`
	Code  string `json:"code" binding:"required,len=6"`
}

func (r *VerifyEmailRequest) UnmarshalJSON(data []byte) error {
	type verifyEmailRequestAlias VerifyEmailRequest
	aux := &struct{ *verifyEmailRequestAlias }{verifyEmailRequestAlias: (*verifyEmailRequestAlias)(r)}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	r.Email, _ = normalizeIdentifiers(r.Email, "")
	r.Code = strings.TrimSpace(r.Code)
	return nil
}

type ResendVerificationEmailRequest struct {
	Email string `json:"email" binding:"required,email,max=255"`
}

func (r *ResendVerificationEmailRequest) UnmarshalJSON(data []byte) error {
	type resendVerificationEmailRequestAlias ResendVerificationEmailRequest
	aux := &struct {
		*resendVerificationEmailRequestAlias
	}{resendVerificationEmailRequestAlias: (*resendVerificationEmailRequestAlias)(r)}
	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}
	r.Email, _ = normalizeIdentifiers(r.Email, "")
	return nil
}

type ResendVerificationEmailResponse struct {
	Message string `json:"message"`
}

type LoginResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`

	// refreshToken is returned to the handler for the httpOnly cookie only.
	// Unexported so it can never be serialized into the JSON response.
	refreshToken string
}

// MeResponse is the current-user payload. It deliberately has no password
// hash or other auth internals.
type MeResponse struct {
	Email       *string    `json:"email"`
	Mobile      string     `json:"mobile"`
	VerifiedAt  *time.Time `json:"verified_at"`
	VerifiedVia *string    `json:"verified_via"`
}
