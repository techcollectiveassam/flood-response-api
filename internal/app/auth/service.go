package auth

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
)

var (
	ErrInvalidCredentials      = apperror.Unauthorized("invalid_credentials", "invalid email/mobile or password")
	ErrEmailNotVerified        = apperror.Forbidden("email_not_verified", "email address is not verified")
	ErrMissingIdentifier       = apperror.BadRequest("invalid_request", "email or mobile is required")
	ErrInvalidRefreshToken     = apperror.Unauthorized("invalid_refresh_token", "invalid or expired refresh token")
	ErrUnauthenticated         = apperror.Unauthorized("unauthenticated", "authentication required")
	ErrTooManyConcurrentLogins = apperror.New(http.StatusServiceUnavailable, "too_many_concurrent_logins", "too many concurrent login attempts")
)

// maxConcurrentVerifications bounds simultaneous Argon2id derivations
// (64 MiB each): 4 concurrent ≈ 256 MiB hashing memory. Excess attempts
// fail fast instead of queueing.
const maxConcurrentVerifications = 4

const defaultRefreshTokenTTL = 7 * 24 * time.Hour

// dummyPasswordHash is verified against on the unknown-user path so login
// timing does not reveal whether an account exists. Computed once, lazily.
var dummyPasswordHash = sync.OnceValue(func() string {
	hash, _ := authpkg.HashPassword("dummy-password-for-timing-equalization")
	return hash
})

type Service struct {
	repository      Repository
	tokens          *authpkg.TokenService
	refreshTokenTTL time.Duration
	verifySem       chan struct{}
}

func NewService(repository Repository, tokens *authpkg.TokenService, refreshTokenTTL time.Duration) *Service {
	if refreshTokenTTL <= 0 {
		refreshTokenTTL = defaultRefreshTokenTTL
	}
	if refreshTokenTTL < time.Second {
		panic("auth: refresh token TTL must be at least 1 second")
	}
	return &Service{
		repository:      repository,
		tokens:          tokens,
		refreshTokenTTL: refreshTokenTTL,
		verifySem:       make(chan struct{}, maxConcurrentVerifications),
	}
}

func (s *Service) RefreshTokenTTL() time.Duration {
	return s.refreshTokenTTL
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

	result, err := s.issueSession(ctx, user.ID)
	if err != nil {
		logger.Error("login: issue session", "error", err)
		return nil, apperror.Internal("token_issue_failed", "failed to issue tokens", err)
	}

	logger.Info("login succeeded", "user_id", user.ID)
	return result, nil
}

func (s *Service) Refresh(ctx context.Context, rawToken string) (*LoginResponse, error) {
	logger := logging.FromContext(ctx)

	if strings.TrimSpace(rawToken) == "" {
		logger.Warn("refresh failed", "reason", "missing_refresh_token")
		return nil, ErrInvalidRefreshToken
	}

	stored, err := s.repository.GetRefreshTokenByHash(ctx, authpkg.HashOpaqueToken(rawToken))
	if err != nil {
		if errors.Is(err, ErrRefreshTokenNotFound) {
			logger.Warn("refresh failed", "reason", "invalid_refresh_token")
			return nil, ErrInvalidRefreshToken
		}
		logger.Error("refresh: lookup refresh token", "error", err)
		return nil, err
	}

	now := time.Now()
	if stored.RevokedAt != nil {
		// A revoked token presented again is treated as replay (theft or
		// reuse): revoke every session for the user.
		logger.Warn("refresh failed", "reason", "refresh_token_reuse", "user_id", stored.UserID)
		if err := s.repository.RevokeUserRefreshTokens(ctx, stored.UserID); err != nil {
			logger.Error("refresh: revoke user refresh tokens", "error", err)
		}
		return nil, ErrInvalidRefreshToken
	}
	if !stored.ExpiresAt.After(now) {
		logger.Warn("refresh failed", "reason", "refresh_token_expired", "user_id", stored.UserID)
		return nil, ErrInvalidRefreshToken
	}

	user, err := s.repository.GetUserByID(ctx, stored.UserID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			logger.Warn("refresh failed", "reason", "user_not_found", "user_id", stored.UserID)
			return nil, ErrInvalidRefreshToken
		}
		logger.Error("refresh: lookup user", "error", err)
		return nil, err
	}
	if !user.IsActive || user.DeletedAt != nil || (user.Email != "" && user.EmailVerifiedAt == nil) {
		logger.Warn("refresh failed", "reason", "inactive_or_unverified_user", "user_id", user.ID)
		// Revoke the presented token so it cannot revive if the account is
		// later reactivated or verified. Best-effort: still reject.
		if err := s.repository.RevokeRefreshToken(ctx, stored.ID); err != nil && !errors.Is(err, ErrRefreshTokenNotFound) {
			logger.Error("refresh: revoke token for inactive user", "error", err)
		}
		return nil, ErrInvalidRefreshToken
	}

	accessToken, err := s.tokens.Issue(user.ID)
	if err != nil {
		logger.Error("refresh: issue access token", "error", err)
		return nil, apperror.Internal("token_issue_failed", "failed to issue tokens", err)
	}
	newRawToken, newTokenHash, err := authpkg.NewOpaqueToken()
	if err != nil {
		logger.Error("refresh: generate refresh token", "error", err)
		return nil, apperror.Internal("token_issue_failed", "failed to issue tokens", err)
	}

	err = s.repository.WithTx(ctx, func(repo Repository) error {
		if err := repo.RevokeRefreshToken(ctx, stored.ID); err != nil {
			return err
		}
		return repo.CreateRefreshToken(ctx, &RefreshToken{
			UserID:    user.ID,
			TokenHash: newTokenHash,
			ExpiresAt: now.Add(s.refreshTokenTTL),
		})
	})
	if err != nil {
		if errors.Is(err, ErrRefreshTokenNotFound) {
			// Another request rotated the same token concurrently.
			logger.Warn("refresh failed", "reason", "refresh_token_rotated", "user_id", stored.UserID)
			return nil, ErrInvalidRefreshToken
		}
		logger.Error("refresh: rotate refresh token", "error", err)
		return nil, apperror.Internal("token_issue_failed", "failed to issue tokens", err)
	}

	logger.Info("refresh succeeded", "user_id", user.ID)
	return s.sessionResponse(accessToken, newRawToken), nil
}

// Logout revokes the presented refresh token, ending that session only.
// It is idempotent: a missing, unknown, expired, or already-revoked token
// is a success (a concurrent rotation or logout may have won the race, in
// which case the token is already revoked). Unlike Refresh, presenting a
// revoked token here does not trigger reuse mass-revocation: logout is a
// deliberate call by the session holder, not a credential presentation.
func (s *Service) Logout(ctx context.Context, rawToken string) error {
	logger := logging.FromContext(ctx)

	if strings.TrimSpace(rawToken) == "" {
		return nil
	}

	stored, err := s.repository.GetRefreshTokenByHash(ctx, authpkg.HashOpaqueToken(rawToken))
	if err != nil {
		if errors.Is(err, ErrRefreshTokenNotFound) {
			return nil
		}
		logger.Error("logout: lookup refresh token", "error", err)
		return err
	}
	if stored.RevokedAt != nil {
		return nil
	}
	if err := s.repository.RevokeRefreshToken(ctx, stored.ID); err != nil {
		// NotFound: concurrently rotated, logged out, or expired at commit
		// time — the token is unusable either way.
		if errors.Is(err, ErrRefreshTokenNotFound) {
			return nil
		}
		logger.Error("logout: revoke refresh token", "error", err)
		return err
	}

	logger.Info("logout succeeded", "user_id", stored.UserID)
	return nil
}

// GetCurrentUser loads the user behind a valid access token. The JWT only
// proves signature and expiry, so existence and account state are rechecked
// here: a deleted or deactivated account's unexpired token is rejected.
func (s *Service) GetCurrentUser(ctx context.Context, userID int64) (*MeResponse, error) {
	logger := logging.FromContext(ctx)

	user, err := s.repository.GetUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			logger.Warn("get current user failed", "reason", "user_not_found", "user_id", userID)
			return nil, ErrUnauthenticated
		}
		logger.Error("get current user: lookup user", "error", err)
		return nil, err
	}
	if !user.IsActive || user.DeletedAt != nil {
		logger.Warn("get current user failed", "reason", "inactive_or_deleted_user", "user_id", user.ID)
		return nil, ErrUnauthenticated
	}

	return &MeResponse{
		Email:           user.Email,
		Mobile:          user.Mobile,
		EmailVerifiedAt: user.EmailVerifiedAt,
	}, nil
}

func (s *Service) sessionResponse(accessToken, rawRefreshToken string) *LoginResponse {
	return &LoginResponse{
		AccessToken:  accessToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(math.Ceil(s.tokens.TTL().Seconds())),
		refreshToken: rawRefreshToken,
	}
}

func (s *Service) issueSession(ctx context.Context, userID int64) (*LoginResponse, error) {
	accessToken, err := s.tokens.Issue(userID)
	if err != nil {
		return nil, err
	}
	rawToken, tokenHash, err := authpkg.NewOpaqueToken()
	if err != nil {
		return nil, err
	}
	err = s.repository.CreateRefreshToken(ctx, &RefreshToken{
		UserID:    userID,
		TokenHash: tokenHash,
		ExpiresAt: time.Now().Add(s.refreshTokenTTL),
	})
	if err != nil {
		return nil, err
	}
	return s.sessionResponse(accessToken, rawToken), nil
}
