package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/mailer"
)

var (
	ErrInvalidCredentials             = apperror.Unauthorized("invalid_credentials", "invalid email/mobile or password")
	ErrEmailNotVerified               = apperror.Forbidden("email_not_verified", "email address is not verified")
	ErrMissingIdentifier              = apperror.BadRequest("invalid_request", "email or mobile is required")
	ErrInvalidRefreshToken            = apperror.Unauthorized("invalid_refresh_token", "invalid or expired refresh token")
	ErrUnauthenticated                = apperror.Unauthorized("unauthenticated", "authentication required")
	ErrMissingMobile                  = apperror.BadRequest("invalid_request", "mobile is required")
	ErrShortPassword                  = apperror.BadRequest("invalid_password", "password must be at least 12 characters")
	ErrPasswordTooLong                = apperror.BadRequest("invalid_password", "password must be at most 1024 characters")
	ErrInvalidMobile                  = apperror.BadRequest("invalid_mobile", "invalid mobile number")
	ErrTooManyConcurrentRegistrations = apperror.New(http.StatusServiceUnavailable, "too_many_concurrent_registrations", "too many concurrent registration attempts")
	ErrTooManyConcurrentLogins        = apperror.New(http.StatusServiceUnavailable, "too_many_concurrent_logins", "too many concurrent login attempts")
	ErrInvalidVerificationCode        = apperror.BadRequest("invalid_verification_code", "invalid or expired verification code")
)

// maxConcurrentVerifications bounds simultaneous Argon2id derivations
// (64 MiB each): 4 concurrent ≈ 256 MiB hashing memory. Excess attempts
// fail fast instead of queueing.
const maxConcurrentVerifications = 4

const defaultRefreshTokenTTL = 7 * 24 * time.Hour

const emailVerificationCodeTTL = 10 * time.Minute

const maxVerificationAttempts = 5

const verificationResendCooldown = time.Minute

const maxVerificationCodesPerWindow = 10

const verificationCodeWindow = 24 * time.Hour

const maxVerificationCodeGenerations = 3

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
	mailer          mailer.Mailer
	otpSecret       string
	verifySem       chan struct{}
}

func NewService(repository Repository, tokens *authpkg.TokenService, refreshTokenTTL time.Duration, mailSender mailer.Mailer, otpSecret string) *Service {
	if refreshTokenTTL <= 0 {
		refreshTokenTTL = defaultRefreshTokenTTL
	}
	if refreshTokenTTL < time.Second {
		panic("auth: refresh token TTL must be at least 1 second")
	}
	if len(otpSecret) < 32 {
		panic("auth: OTP secret must be at least 32 bytes")
	}
	return &Service{
		repository:      repository,
		tokens:          tokens,
		refreshTokenTTL: refreshTokenTTL,
		mailer:          mailSender,
		otpSecret:       otpSecret,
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
	rawMobile := strings.TrimSpace(req.Mobile)
	if email == "" && rawMobile == "" {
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
		mobile, ok := authpkg.NormalizeMobile(rawMobile)
		if !ok {
			logger.Warn("login failed", "reason", "invalid_mobile_format")
			return nil, ErrInvalidCredentials
		}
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
	if user.Email != "" && user.VerifiedAt == nil {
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
		err := s.repository.WithTx(ctx, func(repo Repository) error {
			if err := repo.LockUserForUpdate(ctx, stored.UserID); err != nil {
				return err
			}
			return repo.RevokeUserRefreshTokens(ctx, stored.UserID)
		})
		if err != nil {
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
	if !user.IsActive || user.DeletedAt != nil || (user.Email != "" && user.VerifiedAt == nil) {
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
		if err := repo.LockUserForUpdate(ctx, user.ID); err != nil {
			return err
		}
		if err := repo.RevokeRefreshToken(ctx, stored.ID); err != nil {
			return err
		}
		return repo.CreateRefreshToken(ctx, &RefreshToken{
			UserID:    user.ID,
			SessionID: stored.SessionID,
			TokenHash: newTokenHash,
			ExpiresAt: now.Add(s.refreshTokenTTL),
		})
	})
	if err != nil {
		if errors.Is(err, ErrRefreshTokenNotFound) || errors.Is(err, ErrUserNotFound) {
			// Another request rotated or revoked the same token concurrently.
			logger.Warn("refresh failed", "reason", "refresh_token_rotated", "user_id", stored.UserID)
			return nil, ErrInvalidRefreshToken
		}
		logger.Error("refresh: rotate refresh token", "error", err)
		return nil, apperror.Internal("token_issue_failed", "failed to issue tokens", err)
	}

	logger.Info("refresh succeeded", "user_id", user.ID)
	return s.sessionResponse(accessToken, newRawToken), nil
}

// Logout revokes every active token in the presented token's session,
// including a replacement issued by an in-flight rotation. Other sessions
// stay active. It is idempotent: a missing, unknown, expired, or already-
// revoked token is a success. Unlike Refresh, presenting a revoked token
// here does not trigger reuse mass-revocation: logout is a deliberate call
// by the session holder, not a credential presentation.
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
	err = s.repository.WithTx(ctx, func(repo Repository) error {
		if err := repo.LockUserForUpdate(ctx, stored.UserID); err != nil {
			if errors.Is(err, ErrUserNotFound) {
				return nil
			}
			return err
		}
		return repo.RevokeSessionRefreshTokens(ctx, stored.SessionID)
	})
	if err != nil {
		logger.Error("logout: revoke session refresh tokens", "error", err)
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
		Email:       database.NullableString(user.Email),
		Mobile:      user.Mobile,
		VerifiedAt:  user.VerifiedAt,
		VerifiedVia: user.VerifiedVia,
	}, nil
}

// Register creates a volunteer account by mobile number, with an optional
// email. When an email is supplied, a verification code is created in the
// same transaction and the verification email is sent after commit
// (best-effort: a mail failure does not fail registration). The request can
// never choose a role or organization:
// every registration is a plain volunteer. No session is issued here.
func (s *Service) Register(ctx context.Context, req RegisterRequest) (*MeResponse, error) {
	logger := logging.FromContext(ctx)

	email, rawMobile := normalizeIdentifiers(req.Email, req.Mobile)
	if rawMobile == "" {
		logger.Warn("registration failed", "reason", "missing_mobile")
		return nil, ErrMissingMobile
	}
	mobile, ok := authpkg.NormalizeMobile(rawMobile)
	if !ok {
		logger.Warn("registration failed", "reason", "invalid_mobile_format")
		return nil, ErrInvalidMobile
	}
	passwordRunes := utf8.RuneCountInString(req.Password)
	if passwordRunes < authpkg.MinPasswordLength || strings.TrimSpace(req.Password) == "" {
		logger.Warn("registration failed", "reason", "short_password")
		return nil, ErrShortPassword
	}
	if passwordRunes > authpkg.MaxPasswordLength {
		logger.Warn("registration failed", "reason", "password_too_long")
		return nil, ErrPasswordTooLong
	}

	// Bound Argon2id work the same way login does: an unauthenticated
	// endpoint must not allocate unbounded hashing memory.
	if !s.acquireVerification() {
		logger.Warn("registration failed", "reason", "too_many_concurrent_registrations")
		return nil, ErrTooManyConcurrentRegistrations
	}
	hash, err := authpkg.HashPassword(req.Password)
	s.releaseVerification()
	if err != nil {
		logger.Error("register: hash password", "error", err)
		return nil, apperror.Internal("password_hash_failed", "failed to hash password", err)
	}

	var verificationCode, verificationCodeHash string
	if email != "" {
		var codeErr error
		verificationCode, codeErr = authpkg.NewOTPCode()
		if codeErr != nil {
			logger.Error("register: generate verification code", "error", codeErr)
			return nil, apperror.Internal("verification_code_failed", "failed to generate verification code", codeErr)
		}
		verificationCodeHash = authpkg.HashOTP(s.otpSecret, email, verificationCode)
	}

	user := &User{Email: email, Mobile: mobile, PasswordHash: hash}
	err = s.repository.WithTx(ctx, func(repo Repository) error {
		if err := repo.CreateUser(ctx, user); err != nil {
			return err
		}
		if err := repo.CreateVolunteer(ctx, user.ID); err != nil {
			return err
		}
		if email != "" {
			return repo.CreateEmailVerificationToken(ctx, user.ID, email, verificationCodeHash, time.Now().Add(emailVerificationCodeTTL))
		}
		return nil
	})
	if err != nil {
		if apperror.HTTPStatus(err) >= 500 {
			logger.Error("register: create user", "error", err)
		} else {
			logger.Warn("registration failed", "error", err)
		}
		return nil, err
	}

	if email != "" {
		// WithoutCancel: the account is already committed, so a client
		// disconnect must not abort delivery (the mailer deadlines bound it).
		if err := s.mailer.Send(context.WithoutCancel(ctx), verificationEmail(email, verificationCode, emailVerificationCodeTTL)); err != nil {
			logger.Error("register: send verification email", "error", err)
		}
	}

	logger.Info("registration succeeded", "user_id", user.ID)
	return &MeResponse{Email: database.NullableString(user.Email), Mobile: user.Mobile, VerifiedAt: user.VerifiedAt, VerifiedVia: user.VerifiedVia}, nil
}

// VerifyEmail redeems the 6-digit code emailed at registration. Knowing
// the code proves control of the email address it was issued for (the HMAC
// is bound to that address), so no session is required or issued: on
// success the account is stamped verified_via=email (first verification
// wins via the conditional SQL; an account verified by another method in
// the meantime fails generically like every other redemption failure)
// and the caller can simply log in.
func (s *Service) VerifyEmail(ctx context.Context, req VerifyEmailRequest) (*MeResponse, error) {
	logger := logging.FromContext(ctx)

	email, _ := normalizeIdentifiers(req.Email, "")
	code := strings.TrimSpace(req.Code)
	if email == "" || !isSixDigitCode(code) {
		logger.Warn("verify email failed", "reason", "malformed_request")
		return nil, ErrInvalidVerificationCode
	}

	user, err := s.repository.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			logger.Warn("verify email failed", "reason", "unknown_account")
			return nil, ErrInvalidVerificationCode
		}
		logger.Error("verify email: lookup user", "error", err)
		return nil, err
	}
	if !user.IsActive || user.DeletedAt != nil || user.VerifiedAt != nil {
		logger.Warn("verify email failed", "reason", "account_not_verifiable", "user_id", user.ID)
		return nil, ErrInvalidVerificationCode
	}

	token, err := s.repository.GetLatestActiveEmailVerificationToken(ctx, user.ID, email)
	if err != nil {
		if errors.Is(err, ErrEmailVerificationTokenNotFound) {
			logger.Warn("verify email failed", "reason", "no_active_code", "user_id", user.ID)
			return nil, ErrInvalidVerificationCode
		}
		logger.Error("verify email: lookup verification token", "error", err)
		return nil, err
	}
	if !token.ExpiresAt.After(time.Now()) {
		logger.Warn("verify email failed", "reason", "code_expired", "user_id", user.ID)
		return nil, ErrInvalidVerificationCode
	}

	computed := authpkg.HashOTP(s.otpSecret, email, code)
	if subtle.ConstantTimeCompare([]byte(computed), []byte(token.TokenHash)) != 1 {
		if err := s.repository.RecordFailedEmailVerificationAttempt(ctx, token.ID); err != nil && !errors.Is(err, ErrEmailVerificationTokenNotFound) {
			logger.Error("verify email: record failed attempt", "error", err)
		}
		logger.Warn("verify email failed", "reason", "wrong_code", "user_id", user.ID)
		return nil, ErrInvalidVerificationCode
	}

	var verified *User
	err = s.repository.WithTx(ctx, func(repo Repository) error {
		if err := repo.LockUserForUpdate(ctx, user.ID); err != nil {
			return err
		}
		// Single-use consume re-checks expiry/unused atomically: a code
		// burned by concurrent guesses lands here and fails.
		if err := repo.UseEmailVerificationToken(ctx, token.ID); err != nil {
			return err
		}
		stamped, err := repo.MarkUserVerified(ctx, user.ID)
		if err != nil {
			return err
		}
		verified = stamped
		return nil
	})
	if err != nil {
		// ErrUserAlreadyVerified: the account was verified by another
		// method between the pre-check and the lock. Report the same
		// generic failure as every other redemption failure so the
		// already-verified outcome never depends on timing.
		if errors.Is(err, ErrEmailVerificationTokenNotFound) || errors.Is(err, ErrUserAlreadyVerified) {
			logger.Warn("verify email failed", "reason", "code_no_longer_active", "user_id", user.ID)
			return nil, ErrInvalidVerificationCode
		}
		logger.Error("verify email: mark user verified", "error", err)
		return nil, err
	}

	logger.Info("email verified", "user_id", user.ID)
	return &MeResponse{
		Email:       database.NullableString(verified.Email),
		Mobile:      verified.Mobile,
		VerifiedAt:  verified.VerifiedAt,
		VerifiedVia: verified.VerifiedVia,
	}, nil
}

func (s *Service) ResendVerificationEmail(ctx context.Context, email string) error {
	logger := logging.FromContext(ctx)

	email, _ = normalizeIdentifiers(email, "")
	if email == "" {
		return nil
	}

	user, err := s.repository.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			logger.Warn("resend verification email skipped", "reason", "unknown_account")
			return nil
		}
		logger.Error("resend verification email: lookup user", "error", err)
		return err
	}

	var send bool
	var storedEmail string
	var code string
	for generation := 0; generation < maxVerificationCodeGenerations; generation++ {
		code, err = authpkg.NewOTPCode()
		if err != nil {
			logger.Error("resend verification email: generate verification code", "error", err)
			return apperror.Internal("verification_code_failed", "failed to generate verification code", err)
		}
		codeHash := authpkg.HashOTP(s.otpSecret, email, code)
		now := time.Now()
		send = false

		err = s.repository.WithTx(ctx, func(repo Repository) error {
			if err := repo.LockUserForUpdate(ctx, user.ID); err != nil {
				return err
			}
			current, err := repo.GetUserByID(ctx, user.ID)
			if err != nil {
				return err
			}
			if !current.IsActive || current.DeletedAt != nil || current.VerifiedAt != nil || current.Email == "" {
				logger.Warn("resend verification email skipped", "reason", "account_not_verifiable", "user_id", user.ID)
				return nil
			}
			storedEmail = current.Email

			latest, err := repo.GetLatestEmailVerificationToken(ctx, user.ID, storedEmail)
			if err == nil && latest.CreatedAt.After(now.Add(-verificationResendCooldown)) {
				logger.Warn("resend verification email skipped", "reason", "cooldown", "user_id", user.ID)
				return nil
			}
			if err != nil && !errors.Is(err, ErrEmailVerificationTokenNotFound) {
				return err
			}

			count, err := repo.CountEmailVerificationTokensSince(ctx, user.ID, storedEmail, now.Add(-verificationCodeWindow))
			if err != nil {
				return err
			}
			if count >= maxVerificationCodesPerWindow {
				logger.Warn("resend verification email skipped", "reason", "cap_reached", "user_id", user.ID)
				return nil
			}

			if err := repo.InvalidateEmailVerificationTokens(ctx, user.ID, storedEmail); err != nil {
				return err
			}
			if err := repo.CreateEmailVerificationToken(ctx, user.ID, storedEmail, codeHash, now.Add(emailVerificationCodeTTL)); err != nil {
				return err
			}
			send = true
			return nil
		})
		if err == nil {
			break
		}
		if errors.Is(err, ErrEmailVerificationTokenConflict) && generation < maxVerificationCodeGenerations-1 {
			logger.Warn("resend verification email: generated code collided with a retained code, regenerating", "user_id", user.ID)
			continue
		}
		if errors.Is(err, ErrEmailVerificationTokenConflict) {
			logger.Error("resend verification email: hash collisions exhausted generations", "user_id", user.ID)
			return nil
		}
		logger.Error("resend verification email: issue verification code", "error", err)
		return err
	}

	if send {
		// WithoutCancel: the new code is already committed, so a client
		// disconnect must not abort delivery (the mailer deadlines bound it).
		if err := s.mailer.Send(context.WithoutCancel(ctx), verificationEmail(storedEmail, code, emailVerificationCodeTTL)); err != nil {
			logger.Error("resend verification email: send verification email", "error", err)
		} else {
			logger.Info("verification email re-sent", "user_id", user.ID)
		}
	}
	return nil
}

func isSixDigitCode(code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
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
		SessionID: uuid.New(),
		TokenHash: tokenHash,
		ExpiresAt: time.Now().Add(s.refreshTokenTTL),
	})
	if err != nil {
		return nil, err
	}
	return s.sessionResponse(accessToken, rawToken), nil
}
