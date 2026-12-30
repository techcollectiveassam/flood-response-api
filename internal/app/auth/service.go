package auth

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"

	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
)

var (
	ErrInvalidCredentials      = apperror.Unauthorized("invalid_credentials", "invalid email/mobile or password")
	ErrEmailNotVerified        = apperror.Forbidden("email_not_verified", "email address is not verified")
	ErrMissingIdentifier       = apperror.BadRequest("invalid_request", "email or mobile is required")
	ErrTooManyConcurrentLogins = apperror.New(http.StatusServiceUnavailable, "too_many_concurrent_logins", "too many concurrent login attempts")
)

// maxConcurrentVerifications bounds simultaneous Argon2id derivations
// (64 MiB each): 4 concurrent ≈ 256 MiB hashing memory. Excess attempts
// fail fast instead of queueing.
const maxConcurrentVerifications = 4

// dummyPasswordHash is verified against on the unknown-user path so login
// timing does not reveal whether an account exists. Computed once, lazily.
var dummyPasswordHash = sync.OnceValue(func() string {
	hash, _ := authpkg.HashPassword("dummy-password-for-timing-equalization")
	return hash
})

type Service struct {
	repository Repository
	tokens     *authpkg.TokenService
	verifySem  chan struct{}
}

func NewService(repository Repository, tokens *authpkg.TokenService) *Service {
	return &Service{
		repository: repository,
		tokens:     tokens,
		verifySem:  make(chan struct{}, maxConcurrentVerifications),
	}
}

func (s *Service) acquireVerification() bool {
	select {
	case s.verifySem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *Service) releaseVerification() {
	<-s.verifySem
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
			if !s.acquireVerification() {
				logger.Warn("login failed", "reason", "too_many_concurrent_logins")
				return nil, ErrTooManyConcurrentLogins
			}
			// Spend the same Argon2id time as a real verification so
			// response timing does not reveal account existence.
			_ = authpkg.VerifyPassword(dummyPasswordHash(), req.Password)
			s.releaseVerification()
			logger.Warn("login failed", "reason", "invalid_credentials")
			return nil, ErrInvalidCredentials
		}
		logger.Error("login: lookup user", "error", err)
		return nil, err
	}

	// Verify the password before any account-state check so every failure
	// path costs the same and returns the same generic error.
	if !s.acquireVerification() {
		logger.Warn("login failed", "reason", "too_many_concurrent_logins")
		return nil, ErrTooManyConcurrentLogins
	}
	passwordOK := authpkg.VerifyPassword(user.PasswordHash, req.Password)
	s.releaseVerification()
	if !passwordOK {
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
