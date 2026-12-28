package auth

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"

	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
)

var (
	ErrInvalidCredentials = apperror.Unauthorized("invalid_credentials", "invalid email/mobile or password")
	ErrEmailNotVerified   = apperror.Forbidden("email_not_verified", "email address is not verified")
	ErrMissingIdentifier  = apperror.BadRequest("invalid_request", "email or mobile is required")
)

// dummyPasswordHash is verified against on the unknown-user path so login
// timing does not reveal whether an account exists. Computed once, lazily.
var dummyPasswordHash = sync.OnceValue(func() string {
	hash, _ := authpkg.HashPassword("dummy-password-for-timing-equalization")
	return hash
})

type Service struct {
	repository Repository
	tokens     *authpkg.TokenService
}

func NewService(repository Repository, tokens *authpkg.TokenService) *Service {
	return &Service{repository: repository, tokens: tokens}
}

func (s *Service) Login(ctx context.Context, req LoginRequest) (*LoginResponse, error) {
	logger := logging.FromContext(ctx)

	email := strings.ToLower(strings.TrimSpace(req.Email))
	mobile := strings.TrimSpace(req.Mobile)
	if email == "" && mobile == "" {
		return nil, ErrMissingIdentifier
	}
	if strings.TrimSpace(req.Password) == "" {
		return nil, ErrInvalidCredentials
	}

	var user *User
	var err error
	if email != "" {
		user, err = s.repository.GetUserByEmail(ctx, email)
	} else {
		user, err = s.repository.GetUserByMobile(ctx, mobile)
	}
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			// Spend the same Argon2id time as a real verification so
			// response timing does not reveal account existence.
			_ = authpkg.VerifyPassword(dummyPasswordHash(), req.Password)
			logger.Warn("login failed", "reason", "invalid_credentials")
			return nil, ErrInvalidCredentials
		}
		logger.Error("login: lookup user", "error", err)
		return nil, err
	}

	// Verify the password before any account-state check so every failure
	// path costs the same and returns the same generic error.
	if !authpkg.VerifyPassword(user.PasswordHash, req.Password) {
		logger.Warn("login failed", "reason", "invalid_credentials")
		return nil, ErrInvalidCredentials
	}
	if !user.IsActive || user.DeletedAt != nil {
		logger.Warn("login failed", "reason", "invalid_credentials")
		return nil, ErrInvalidCredentials
	}
	if user.Email != "" && user.EmailVerifiedAt == nil {
		logger.Warn("login failed", "reason", "email_not_verified")
		return nil, ErrEmailNotVerified
	}

	token, err := s.tokens.Issue(user.ID)
	if err != nil {
		logger.Error("login: issue token", "error", err)
		return nil, apperror.Internal("token_issue_failed", "failed to issue access token", err)
	}

	logger.Info("login succeeded", "user_id", user.ID)
	return &LoginResponse{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   int64(math.Ceil(s.tokens.TTL().Seconds())),
	}, nil
}
