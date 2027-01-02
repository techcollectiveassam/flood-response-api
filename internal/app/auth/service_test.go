package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/mailer"
)

const testJWTSecret = "test-jwt-secret-for-auth-tests-0123456789"

const testOTPSecret = "test-otp-secret-for-auth-tests-0123456789"

const testPassword = "correct-password"

const testRefreshTokenTTL = 24 * time.Hour

type fakeRepository struct {
	usersByEmail  map[string]*User
	usersByMobile map[string]*User
	usersByID     map[int64]*User
	lookupErr     error

	refreshTokensByHash map[string]*RefreshToken
	refreshTokensByID   map[int64]*RefreshToken
	nextRefreshTokenID  int64
	getRefreshErr       error
	createRefreshErr    error
	revokeRefreshErr    error
	revokeUserErr       error
	revokeUserCalls     []int64
	revokeSessionErr    error

	nextUserID         int64
	volunteersByUserID map[int64]bool
	createUserErr      error

	verificationTokenHashes []string
	verificationTokens      []*EmailVerificationToken
	nextVerificationTokenID int64
	// createVerificationTokenErrors are returned (in order) by the next
	// CreateEmailVerificationToken calls instead of succeeding.
	createVerificationTokenErrors []error
}

type fakeMailer struct {
	messages []mailer.Message
	err      error
}

func (m *fakeMailer) Send(_ context.Context, msg mailer.Message) error {
	m.messages = append(m.messages, msg)
	return m.err
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{
		usersByEmail:        map[string]*User{},
		usersByMobile:       map[string]*User{},
		usersByID:           map[int64]*User{},
		refreshTokensByHash: map[string]*RefreshToken{},
		refreshTokensByID:   map[int64]*RefreshToken{},
		volunteersByUserID:  map[int64]bool{},
	}
}

func (f *fakeRepository) WithTx(_ context.Context, fn func(Repository) error) error {
	return fn(f)
}

func (f *fakeRepository) GetUserByEmail(_ context.Context, email string) (*User, error) {
	if f.lookupErr != nil {
		return nil, f.lookupErr
	}
	if user, ok := f.usersByEmail[email]; ok {
		return user, nil
	}
	return nil, ErrUserNotFound
}

func (f *fakeRepository) GetUserByMobile(_ context.Context, mobile string) (*User, error) {
	if f.lookupErr != nil {
		return nil, f.lookupErr
	}
	if user, ok := f.usersByMobile[mobile]; ok {
		return user, nil
	}
	return nil, ErrUserNotFound
}

func (f *fakeRepository) GetUserByID(_ context.Context, id int64) (*User, error) {
	if f.lookupErr != nil {
		return nil, f.lookupErr
	}
	if user, ok := f.usersByID[id]; ok {
		return user, nil
	}
	return nil, ErrUserNotFound
}

func (f *fakeRepository) LockUserForUpdate(_ context.Context, userID int64) error {
	if _, exists := f.usersByID[userID]; !exists {
		return ErrUserNotFound
	}
	return nil
}

func (f *fakeRepository) CreateRefreshToken(_ context.Context, token *RefreshToken) error {
	if f.createRefreshErr != nil {
		return f.createRefreshErr
	}
	if token.SessionID == uuid.Nil {
		token.SessionID = uuid.New()
	}
	f.nextRefreshTokenID++
	token.ID = f.nextRefreshTokenID
	stored := *token
	f.refreshTokensByID[stored.ID] = &stored
	f.refreshTokensByHash[stored.TokenHash] = &stored
	return nil
}

func (f *fakeRepository) GetRefreshTokenByHash(_ context.Context, tokenHash string) (*RefreshToken, error) {
	if f.getRefreshErr != nil {
		return nil, f.getRefreshErr
	}
	token, ok := f.refreshTokensByHash[tokenHash]
	if !ok {
		return nil, ErrRefreshTokenNotFound
	}
	copied := *token
	return &copied, nil
}

func (f *fakeRepository) RevokeRefreshToken(_ context.Context, id int64) error {
	if f.revokeRefreshErr != nil {
		return f.revokeRefreshErr
	}
	token, ok := f.refreshTokensByID[id]
	if !ok || token.RevokedAt != nil {
		return ErrRefreshTokenNotFound
	}
	revokedAt := time.Now()
	token.RevokedAt = &revokedAt
	return nil
}

func (f *fakeRepository) CreateUser(_ context.Context, user *User) error {
	if f.createUserErr != nil {
		return f.createUserErr
	}
	if _, exists := f.usersByMobile[user.Mobile]; exists {
		return apperror.Conflict("duplicate_record", "a record with the same key already exists")
	}
	if user.Email != "" {
		if _, exists := f.usersByEmail[user.Email]; exists {
			return apperror.Conflict("duplicate_record", "a record with the same key already exists")
		}
	}
	for {
		f.nextUserID++
		if _, exists := f.usersByID[f.nextUserID]; !exists {
			break
		}
	}
	user.ID = f.nextUserID
	user.IsActive = true // simulate DB default
	stored := *user
	f.usersByID[stored.ID] = &stored
	f.usersByMobile[stored.Mobile] = &stored
	if stored.Email != "" {
		f.usersByEmail[stored.Email] = &stored
	}
	return nil
}

func (f *fakeRepository) CreateVolunteer(_ context.Context, userID int64) error {
	if _, exists := f.usersByID[userID]; !exists {
		return ErrUserNotFound
	}
	f.volunteersByUserID[userID] = true
	return nil
}

func (f *fakeRepository) CreateEmailVerificationToken(_ context.Context, userID int64, email string, tokenHash string, expiresAt time.Time) error {
	if len(f.createVerificationTokenErrors) > 0 {
		err := f.createVerificationTokenErrors[0]
		f.createVerificationTokenErrors = f.createVerificationTokenErrors[1:]
		return err
	}
	f.verificationTokenHashes = append(f.verificationTokenHashes, tokenHash)
	f.nextVerificationTokenID++
	f.verificationTokens = append(f.verificationTokens, &EmailVerificationToken{
		ID:        f.nextVerificationTokenID,
		UserID:    &userID,
		Email:     email,
		TokenHash: tokenHash,
		ExpiresAt: expiresAt,
		CreatedAt: time.Now(),
	})
	return nil
}

func (f *fakeRepository) GetLatestActiveEmailVerificationToken(_ context.Context, userID int64, email string) (*EmailVerificationToken, error) {
	for i := len(f.verificationTokens) - 1; i >= 0; i-- {
		token := f.verificationTokens[i]
		if token.UserID != nil && *token.UserID == userID && token.Email == email && token.UsedAt == nil {
			copied := *token
			return &copied, nil
		}
	}
	return nil, ErrEmailVerificationTokenNotFound
}

func (f *fakeRepository) GetLatestEmailVerificationToken(_ context.Context, userID int64, email string) (*EmailVerificationToken, error) {
	for i := len(f.verificationTokens) - 1; i >= 0; i-- {
		token := f.verificationTokens[i]
		if token.UserID != nil && *token.UserID == userID && token.Email == email {
			copied := *token
			return &copied, nil
		}
	}
	return nil, ErrEmailVerificationTokenNotFound
}

func (f *fakeRepository) InvalidateEmailVerificationTokens(_ context.Context, userID int64, email string) error {
	now := time.Now()
	for _, token := range f.verificationTokens {
		if token.UserID != nil && *token.UserID == userID && token.Email == email && token.UsedAt == nil {
			token.UsedAt = &now
		}
	}
	return nil
}

func (f *fakeRepository) CountEmailVerificationTokensSince(_ context.Context, userID int64, email string, since time.Time) (int64, error) {
	var count int64
	for _, token := range f.verificationTokens {
		if token.UserID != nil && *token.UserID == userID && token.Email == email && !token.CreatedAt.Before(since) {
			count++
		}
	}
	return count, nil
}

func (f *fakeRepository) RecordFailedEmailVerificationAttempt(_ context.Context, tokenID int64) error {
	for _, token := range f.verificationTokens {
		if token.ID == tokenID && token.UsedAt == nil {
			token.Attempts++
			if token.Attempts >= maxVerificationAttempts {
				now := time.Now()
				token.UsedAt = &now
			}
			return nil
		}
	}
	return ErrEmailVerificationTokenNotFound
}

func (f *fakeRepository) UseEmailVerificationToken(_ context.Context, tokenID int64) error {
	for _, token := range f.verificationTokens {
		if token.ID == tokenID && token.UsedAt == nil && token.ExpiresAt.After(time.Now()) {
			now := time.Now()
			token.UsedAt = &now
			return nil
		}
	}
	return ErrEmailVerificationTokenNotFound
}

func (f *fakeRepository) MarkUserVerified(_ context.Context, userID int64) (*User, error) {
	user, exists := f.usersByID[userID]
	if !exists {
		return nil, ErrUserNotFound
	}
	if user.VerifiedAt != nil {
		return nil, ErrUserAlreadyVerified
	}
	now := time.Now()
	via := "email"
	user.VerifiedAt = &now
	user.VerifiedVia = &via
	copied := *user
	return &copied, nil
}

func (f *fakeRepository) RevokeUserRefreshTokens(_ context.Context, userID int64) error {
	f.revokeUserCalls = append(f.revokeUserCalls, userID)
	if f.revokeUserErr != nil {
		return f.revokeUserErr
	}
	for _, token := range f.refreshTokensByID {
		if token.UserID == userID && token.RevokedAt == nil {
			revokedAt := time.Now()
			token.RevokedAt = &revokedAt
		}
	}
	return nil
}

func (f *fakeRepository) RevokeSessionRefreshTokens(_ context.Context, sessionID uuid.UUID) error {
	if f.revokeSessionErr != nil {
		return f.revokeSessionErr
	}
	for _, token := range f.refreshTokensByID {
		if token.SessionID == sessionID && token.RevokedAt == nil {
			revokedAt := time.Now()
			token.RevokedAt = &revokedAt
		}
	}
	return nil
}

func newTestUser(t *testing.T, mutate func(*User)) *User {
	t.Helper()
	hash, err := authpkg.HashPassword(testPassword)
	require.NoError(t, err)
	verifiedAt := time.Now()
	user := &User{
		ID:           42,
		Email:        "admin@example.org",
		Mobile:       "9876543210",
		PasswordHash: hash,
		IsActive:     true,
		VerifiedAt:   &verifiedAt,
	}
	if mutate != nil {
		mutate(user)
	}
	return user
}

func newTestService(repo Repository) (*Service, *authpkg.TokenService) {
	return newTestServiceWithMailer(repo, &fakeMailer{})
}

func newTestServiceWithMailer(repo Repository, mailSender mailer.Mailer) (*Service, *authpkg.TokenService) {
	tokens := authpkg.NewTokenService(testJWTSecret, time.Minute)
	return NewService(repo, tokens, testRefreshTokenTTL, mailSender, testOTPSecret), tokens
}

func repoWith(users ...*User) *fakeRepository {
	repo := newFakeRepository()
	for _, user := range users {
		repo.usersByEmail[user.Email] = user
		repo.usersByMobile[user.Mobile] = user
		repo.usersByID[user.ID] = user
	}
	return repo
}

func seedRefreshToken(t *testing.T, repo *fakeRepository, userID int64, rawToken string, expiresAt time.Time) *RefreshToken {
	t.Helper()
	token := &RefreshToken{
		UserID:    userID,
		TokenHash: authpkg.HashOpaqueToken(rawToken),
		ExpiresAt: expiresAt,
	}
	require.NoError(t, repo.CreateRefreshToken(context.Background(), token))
	return repo.refreshTokensByID[token.ID]
}

func TestLoginSuccessByEmail(t *testing.T) {
	service, tokens := newTestService(repoWith(newTestUser(t, nil)))

	resp, err := service.Login(context.Background(), LoginRequest{Email: " Admin@Example.ORG ", Password: testPassword})
	require.NoError(t, err)
	assert.Equal(t, "Bearer", resp.TokenType)
	assert.Equal(t, int64(time.Minute.Seconds()), resp.ExpiresIn)

	principal, err := tokens.Parse(resp.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, int64(42), principal.UserID)
}

func TestLoginSuccessByMobile(t *testing.T) {
	service, _ := newTestService(repoWith(newTestUser(t, nil)))

	resp, err := service.Login(context.Background(), LoginRequest{Mobile: "9876543210", Password: testPassword})
	require.NoError(t, err)
	assert.NotEmpty(t, resp.AccessToken)
}

func TestLoginStoresHashedRefreshToken(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	service, _ := newTestService(repo)
	before := time.Now()

	resp, err := service.Login(context.Background(), LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.NoError(t, err)
	require.NotEmpty(t, resp.refreshToken)

	require.Len(t, repo.refreshTokensByID, 1)
	stored := repo.refreshTokensByID[1]
	assert.Equal(t, int64(42), stored.UserID)
	assert.Equal(t, authpkg.HashOpaqueToken(resp.refreshToken), stored.TokenHash)
	assert.NotEqual(t, resp.refreshToken, stored.TokenHash)
	assert.WithinDuration(t, before.Add(testRefreshTokenTTL), stored.ExpiresAt, 5*time.Second)
	assert.Nil(t, stored.RevokedAt)
}

func TestLoginEmailPrecedenceOverMobile(t *testing.T) {
	emailUser := newTestUser(t, func(u *User) { u.ID = 42 })
	mobileUser := newTestUser(t, func(u *User) {
		u.ID = 7
		u.Email = "other@example.org"
		u.Mobile = "9000000000"
	})
	service, tokens := newTestService(repoWith(emailUser, mobileUser))

	resp, err := service.Login(context.Background(), LoginRequest{
		Email: emailUser.Email, Mobile: mobileUser.Mobile, Password: testPassword,
	})
	require.NoError(t, err)

	principal, err := tokens.Parse(resp.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, int64(42), principal.UserID)
}

func TestLoginRejectsUnverifiedMobile(t *testing.T) {
	user := newTestUser(t, func(u *User) { u.VerifiedAt = nil })
	service, _ := newTestService(repoWith(user))

	_, err := service.Login(context.Background(), LoginRequest{Mobile: user.Mobile, Password: testPassword})
	require.ErrorIs(t, err, ErrEmailNotVerified)
}

func TestLoginInactiveUnverifiedReturnsInvalidCredentials(t *testing.T) {
	user := newTestUser(t, func(u *User) {
		u.IsActive = false
		u.VerifiedAt = nil
	})
	service, _ := newTestService(repoWith(user))

	_, err := service.Login(context.Background(), LoginRequest{Email: user.Email, Password: testPassword})
	require.ErrorIs(t, err, ErrInvalidCredentials)
}

func TestLoginRejectsUnverifiedEmail(t *testing.T) {
	user := newTestUser(t, func(u *User) { u.VerifiedAt = nil })
	service, _ := newTestService(repoWith(user))

	_, err := service.Login(context.Background(), LoginRequest{Email: user.Email, Password: testPassword})
	require.ErrorIs(t, err, ErrEmailNotVerified)
	assert.Equal(t, 403, apperror.HTTPStatus(err))
}

func TestLoginRejectsWrongPasswordAndUnknownUser(t *testing.T) {
	service, _ := newTestService(repoWith(newTestUser(t, nil)))

	_, err := service.Login(context.Background(), LoginRequest{Email: "admin@example.org", Password: "wrong-password"})
	require.ErrorIs(t, err, ErrInvalidCredentials)

	_, err = service.Login(context.Background(), LoginRequest{Email: "nobody@example.org", Password: testPassword})
	require.ErrorIs(t, err, ErrInvalidCredentials)

	_, err = service.Login(context.Background(), LoginRequest{Mobile: "9000000000", Password: testPassword})
	require.ErrorIs(t, err, ErrInvalidCredentials)

	_, err = service.Login(context.Background(), LoginRequest{Email: "admin@example.org", Password: "   "})
	require.ErrorIs(t, err, ErrInvalidCredentials)
}

func TestLoginRejectsInactiveOrDeletedUser(t *testing.T) {
	inactive := newTestUser(t, func(u *User) { u.IsActive = false })
	service, _ := newTestService(repoWith(inactive))
	_, err := service.Login(context.Background(), LoginRequest{Email: inactive.Email, Password: testPassword})
	require.ErrorIs(t, err, ErrInvalidCredentials)

	now := time.Now()
	deleted := newTestUser(t, func(u *User) { u.DeletedAt = &now })
	service, _ = newTestService(repoWith(deleted))
	_, err = service.Login(context.Background(), LoginRequest{Email: deleted.Email, Password: testPassword})
	require.ErrorIs(t, err, ErrInvalidCredentials)
}

func TestLoginRequiresIdentifier(t *testing.T) {
	service, _ := newTestService(repoWith(newTestUser(t, nil)))

	_, err := service.Login(context.Background(), LoginRequest{Password: testPassword})
	require.ErrorIs(t, err, ErrMissingIdentifier)
}

func TestLoginPropagatesRepositoryError(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	repo.lookupErr = errors.New("db down")
	service, _ := newTestService(repo)

	_, err := service.Login(context.Background(), LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrInvalidCredentials))
	assert.Equal(t, 500, apperror.HTTPStatus(err))
}

func TestLoginFailsWhenRefreshTokenCannotBeStored(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	repo.createRefreshErr = errors.New("db down")
	service, _ := newTestService(repo)

	_, err := service.Login(context.Background(), LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.Error(t, err)
	assert.Equal(t, 500, apperror.HTTPStatus(err))
	assert.Equal(t, "token_issue_failed", apperror.Code(err))
}

func TestLoginRejectsWhenVerificationSaturated(t *testing.T) {
	service, _ := newTestService(repoWith(newTestUser(t, nil)))
	for i := 0; i < maxConcurrentVerifications; i++ {
		service.verifySem <- struct{}{}
	}

	_, err := service.Login(context.Background(), LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.ErrorIs(t, err, ErrTooManyConcurrentLogins)
	assert.Equal(t, http.StatusServiceUnavailable, apperror.HTTPStatus(err))

	_, err = service.Login(context.Background(), LoginRequest{Email: "nobody@example.org", Password: testPassword})
	require.ErrorIs(t, err, ErrTooManyConcurrentLogins)
}

func TestRefreshRotatesRefreshToken(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	service, tokens := newTestService(repo)
	login, err := service.Login(context.Background(), LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.NoError(t, err)
	oldRawToken := login.refreshToken
	oldStored := repo.refreshTokensByID[1]
	before := time.Now()

	rotated, err := service.Refresh(context.Background(), oldRawToken)
	require.NoError(t, err)
	assert.Equal(t, "Bearer", rotated.TokenType)
	assert.Equal(t, int64(time.Minute.Seconds()), rotated.ExpiresIn)
	assert.NotEmpty(t, rotated.refreshToken)
	assert.NotEqual(t, oldRawToken, rotated.refreshToken)

	principal, err := tokens.Parse(rotated.AccessToken)
	require.NoError(t, err)
	assert.Equal(t, int64(42), principal.UserID)

	assert.NotNil(t, oldStored.RevokedAt)
	require.Len(t, repo.refreshTokensByID, 2)
	newStored := repo.refreshTokensByID[2]
	assert.Equal(t, int64(42), newStored.UserID)
	assert.Equal(t, authpkg.HashOpaqueToken(rotated.refreshToken), newStored.TokenHash)
	assert.Nil(t, newStored.RevokedAt)
	assert.WithinDuration(t, before.Add(testRefreshTokenTTL), newStored.ExpiresAt, 5*time.Second)
}

func TestRefreshRejectsReusedTokenAndRevokesAllUserTokens(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	service, _ := newTestService(repo)
	login, err := service.Login(context.Background(), LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.NoError(t, err)
	rotated, err := service.Refresh(context.Background(), login.refreshToken)
	require.NoError(t, err)

	_, err = service.Refresh(context.Background(), login.refreshToken)
	require.ErrorIs(t, err, ErrInvalidRefreshToken)
	assert.Equal(t, 401, apperror.HTTPStatus(err))
	assert.Equal(t, []int64{42}, repo.revokeUserCalls)
	for _, token := range repo.refreshTokensByID {
		assert.NotNil(t, token.RevokedAt)
	}

	_, err = service.Refresh(context.Background(), rotated.refreshToken)
	require.ErrorIs(t, err, ErrInvalidRefreshToken)
}

func TestRefreshReuseRevocationFailureStillRejects(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	service, _ := newTestService(repo)
	login, err := service.Login(context.Background(), LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.NoError(t, err)
	require.NoError(t, repo.RevokeRefreshToken(context.Background(), 1))
	repo.revokeUserErr = errors.New("db down")

	_, err = service.Refresh(context.Background(), login.refreshToken)
	require.ErrorIs(t, err, ErrInvalidRefreshToken)
	assert.Equal(t, []int64{42}, repo.revokeUserCalls)
}

func TestRefreshRejectsMissingUnknownAndExpiredTokens(t *testing.T) {
	user := newTestUser(t, nil)
	repo := repoWith(user)
	service, _ := newTestService(repo)

	for _, token := range []string{"", "   ", "unknown-token"} {
		_, err := service.Refresh(context.Background(), token)
		require.ErrorIs(t, err, ErrInvalidRefreshToken)
		assert.Equal(t, 401, apperror.HTTPStatus(err))
	}

	stored := seedRefreshToken(t, repo, user.ID, "expired-token", time.Now().Add(-time.Minute))
	_, err := service.Refresh(context.Background(), "expired-token")
	require.ErrorIs(t, err, ErrInvalidRefreshToken)
	assert.Nil(t, stored.RevokedAt)
	assert.Len(t, repo.refreshTokensByID, 1)
}

func TestRefreshRejectsMissingUserInactiveDeletedOrUnverified(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name   string
		user   *User
		mutate func(*User)
	}{
		{name: "missing user"},
		{name: "inactive", mutate: func(u *User) { u.IsActive = false }},
		{name: "deleted", mutate: func(u *User) { u.DeletedAt = &now }},
		{name: "unverified email", mutate: func(u *User) { u.VerifiedAt = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeRepository()
			userID := int64(42)
			if tc.name != "missing user" {
				user := newTestUser(t, tc.mutate)
				repo = repoWith(user)
				userID = user.ID
			}
			service, _ := newTestService(repo)
			stored := seedRefreshToken(t, repo, userID, "valid-token", time.Now().Add(time.Hour))

			_, err := service.Refresh(context.Background(), "valid-token")
			require.ErrorIs(t, err, ErrInvalidRefreshToken)
			assert.Equal(t, 401, apperror.HTTPStatus(err))
			if tc.name == "missing user" {
				assert.Nil(t, stored.RevokedAt)
			} else {
				// Inactive/deleted/unverified: presented token is revoked so
				// it cannot revive on reactivation or verification.
				assert.NotNil(t, stored.RevokedAt)
			}
		})
	}
}

func TestRefreshPropagatesRepositoryErrors(t *testing.T) {
	user := newTestUser(t, nil)

	t.Run("lookup refresh token", func(t *testing.T) {
		repo := repoWith(user)
		repo.getRefreshErr = errors.New("db down")
		service, _ := newTestService(repo)

		_, err := service.Refresh(context.Background(), "some-token")
		require.Error(t, err)
		assert.False(t, errors.Is(err, ErrInvalidRefreshToken))
		assert.Equal(t, 500, apperror.HTTPStatus(err))
	})

	t.Run("lookup user", func(t *testing.T) {
		repo := repoWith(user)
		seedRefreshToken(t, repo, user.ID, "valid-token", time.Now().Add(time.Hour))
		repo.lookupErr = errors.New("db down")
		service, _ := newTestService(repo)

		_, err := service.Refresh(context.Background(), "valid-token")
		require.Error(t, err)
		assert.False(t, errors.Is(err, ErrInvalidRefreshToken))
		assert.Equal(t, 500, apperror.HTTPStatus(err))
	})

	t.Run("store rotated token", func(t *testing.T) {
		repo := repoWith(user)
		service, _ := newTestService(repo)
		login, err := service.Login(context.Background(), LoginRequest{Email: user.Email, Password: testPassword})
		require.NoError(t, err)
		repo.createRefreshErr = errors.New("db down")

		_, err = service.Refresh(context.Background(), login.refreshToken)
		require.Error(t, err)
		assert.Equal(t, 500, apperror.HTTPStatus(err))
		assert.Equal(t, "token_issue_failed", apperror.Code(err))
	})

	t.Run("concurrent rotation", func(t *testing.T) {
		repo := repoWith(user)
		seedRefreshToken(t, repo, user.ID, "valid-token", time.Now().Add(time.Hour))
		repo.revokeRefreshErr = ErrRefreshTokenNotFound
		service, _ := newTestService(repo)

		_, err := service.Refresh(context.Background(), "valid-token")
		require.ErrorIs(t, err, ErrInvalidRefreshToken)
		assert.Equal(t, 401, apperror.HTTPStatus(err))
	})
}

func TestNewServiceRefreshTokenTTLValidation(t *testing.T) {
	tokens := authpkg.NewTokenService(testJWTSecret, time.Minute)
	service := NewService(newFakeRepository(), tokens, 0, mailer.LoggingMailer{}, testOTPSecret)
	assert.Equal(t, defaultRefreshTokenTTL, service.RefreshTokenTTL())
	assert.Panics(t, func() {
		NewService(newFakeRepository(), tokens, 500*time.Millisecond, mailer.LoggingMailer{}, testOTPSecret)
	})
	assert.Panics(t, func() { NewService(newFakeRepository(), tokens, time.Hour, mailer.LoggingMailer{}, "short") })
}

func TestLogoutRevokesOnlyPresentedRefreshToken(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	service, _ := newTestService(repo)
	ctx := context.Background()

	first, err := service.Login(ctx, LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.NoError(t, err)
	_, err = service.Login(ctx, LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.NoError(t, err)

	require.NoError(t, service.Logout(ctx, first.refreshToken))
	assert.NotNil(t, repo.refreshTokensByID[1].RevokedAt)
	assert.Nil(t, repo.refreshTokensByID[2].RevokedAt)
	assert.Empty(t, repo.revokeUserCalls)
}

func TestLogoutIsIdempotent(t *testing.T) {
	user := newTestUser(t, nil)
	repo := repoWith(user)
	service, _ := newTestService(repo)
	ctx := context.Background()

	require.NoError(t, service.Logout(ctx, ""))
	require.NoError(t, service.Logout(ctx, "   "))
	require.NoError(t, service.Logout(ctx, "unknown-token"))

	stored := seedRefreshToken(t, repo, user.ID, "valid-token", time.Now().Add(time.Hour))
	require.NoError(t, service.Logout(ctx, "valid-token"))
	require.NotNil(t, stored.RevokedAt)
	firstRevokedAt := *stored.RevokedAt

	require.NoError(t, service.Logout(ctx, "valid-token"))
	assert.Equal(t, firstRevokedAt, *stored.RevokedAt)
	assert.Empty(t, repo.revokeUserCalls)
}

func TestLogoutRevokesRotatedSessionButNotOtherSessions(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	service, _ := newTestService(repo)
	ctx := context.Background()

	first, err := service.Login(ctx, LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.NoError(t, err)
	second, err := service.Login(ctx, LoginRequest{Email: "admin@example.org", Password: testPassword})
	require.NoError(t, err)
	rotated, err := service.Refresh(ctx, first.refreshToken)
	require.NoError(t, err)

	require.NoError(t, service.Logout(ctx, first.refreshToken))

	revokedHashes := map[string]bool{
		authpkg.HashOpaqueToken(first.refreshToken):   true,
		authpkg.HashOpaqueToken(rotated.refreshToken): true,
	}
	secondHash := authpkg.HashOpaqueToken(second.refreshToken)
	require.Len(t, repo.refreshTokensByID, 3)
	for _, token := range repo.refreshTokensByID {
		if token.TokenHash == secondHash {
			assert.Nil(t, token.RevokedAt)
			continue
		}
		assert.True(t, revokedHashes[token.TokenHash], "unexpected token hash")
		assert.NotNil(t, token.RevokedAt)
	}
}

func TestLogoutPropagatesRepositoryErrors(t *testing.T) {
	user := newTestUser(t, nil)

	t.Run("lookup refresh token", func(t *testing.T) {
		repo := repoWith(user)
		repo.getRefreshErr = errors.New("db down")
		service, _ := newTestService(repo)

		err := service.Logout(context.Background(), "valid-token")
		require.Error(t, err)
		assert.Equal(t, 500, apperror.HTTPStatus(err))
	})

	t.Run("revoke session refresh tokens", func(t *testing.T) {
		repo := repoWith(user)
		seedRefreshToken(t, repo, user.ID, "valid-token", time.Now().Add(time.Hour))
		repo.revokeSessionErr = errors.New("db down")
		service, _ := newTestService(repo)

		err := service.Logout(context.Background(), "valid-token")
		require.Error(t, err)
		assert.Equal(t, 500, apperror.HTTPStatus(err))
	})
}

func TestGetCurrentUserSuccess(t *testing.T) {
	user := newTestUser(t, nil)
	service, _ := newTestService(repoWith(user))

	me, err := service.GetCurrentUser(context.Background(), user.ID)
	require.NoError(t, err)
	require.NotNil(t, me.Email)
	assert.Equal(t, user.Email, *me.Email)
	assert.Equal(t, user.Mobile, me.Mobile)
	assert.Equal(t, user.VerifiedAt, me.VerifiedAt)
}

func TestGetCurrentUserRejectsMissingInactiveOrDeleted(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name   string
		mutate func(*User)
	}{
		{name: "inactive", mutate: func(u *User) { u.IsActive = false }},
		{name: "deleted", mutate: func(u *User) { u.DeletedAt = &now }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			user := newTestUser(t, tc.mutate)
			service, _ := newTestService(repoWith(user))

			_, err := service.GetCurrentUser(context.Background(), user.ID)
			require.ErrorIs(t, err, ErrUnauthenticated)
			assert.Equal(t, 401, apperror.HTTPStatus(err))
			assert.Equal(t, "unauthenticated", apperror.Code(err))
		})
	}

	t.Run("missing user", func(t *testing.T) {
		service, _ := newTestService(newFakeRepository())

		_, err := service.GetCurrentUser(context.Background(), 42)
		require.ErrorIs(t, err, ErrUnauthenticated)
		assert.Equal(t, "unauthenticated", apperror.Code(err))
	})
}

func TestGetCurrentUserPropagatesRepositoryError(t *testing.T) {
	repo := repoWith(newTestUser(t, nil))
	repo.lookupErr = errors.New("db down")
	service, _ := newTestService(repo)

	_, err := service.GetCurrentUser(context.Background(), 42)
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrUnauthenticated))
	assert.Equal(t, 500, apperror.HTTPStatus(err))
}

const testRegistrationPassword = "test-password-123"

func TestRegisterMobileOnlyCreatesVolunteerWithoutEmail(t *testing.T) {
	repo := newFakeRepository()
	mailer := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, mailer)

	resp, err := service.Register(context.Background(), RegisterRequest{Mobile: "9876543210", Password: testRegistrationPassword})
	require.NoError(t, err)
	assert.Nil(t, resp.Email)
	assert.Equal(t, "9876543210", resp.Mobile)
	assert.Nil(t, resp.VerifiedAt)

	require.Len(t, repo.usersByID, 1)
	stored := repo.usersByID[1]
	assert.True(t, stored.IsActive)
	assert.NotEqual(t, testRegistrationPassword, stored.PasswordHash)
	assert.True(t, authpkg.VerifyPassword(stored.PasswordHash, testRegistrationPassword))
	assert.True(t, repo.volunteersByUserID[stored.ID])
	assert.Empty(t, mailer.messages)
	assert.Empty(t, repo.verificationTokenHashes)
}

func TestRegisterWithEmailSendsVerificationEmail(t *testing.T) {
	repo := newFakeRepository()
	mailer := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, mailer)

	resp, err := service.Register(context.Background(), RegisterRequest{Email: "New@Example.ORG", Mobile: "9876543210", Password: testRegistrationPassword})
	require.NoError(t, err)
	require.NotNil(t, resp.Email)
	assert.Equal(t, "new@example.org", *resp.Email)
	assert.Nil(t, resp.VerifiedAt)
	assert.True(t, repo.volunteersByUserID[1])

	require.Len(t, mailer.messages, 1)
	msg := mailer.messages[0]
	assert.Equal(t, "new@example.org", msg.To)
	var code string
	for _, line := range strings.Split(msg.Body, "\n") {
		if len(line) == 6 && strings.Trim(line, "0123456789") == "" {
			code = line
		}
	}
	require.NotEmpty(t, code, "email body should contain a 6-digit code:\n%s", msg.Body)
	assert.Contains(t, msg.Body, "expires in 10 minutes")
	assert.NotContains(t, msg.Body, "http")
	require.Len(t, repo.verificationTokenHashes, 1)
	assert.Equal(t, authpkg.HashOTP(testOTPSecret, "new@example.org", code), repo.verificationTokenHashes[0])
	assert.NotEqual(t, code, repo.verificationTokenHashes[0])
}

func TestRegisterNormalizesFormattedMobile(t *testing.T) {
	repo := newFakeRepository()
	service, _ := newTestService(repo)

	resp, err := service.Register(context.Background(), RegisterRequest{Mobile: "+91 98765-43210", Password: testRegistrationPassword})
	require.NoError(t, err)
	assert.Equal(t, "9876543210", resp.Mobile)
	assert.Contains(t, repo.usersByMobile, "9876543210")
}

func TestRegisterRejectsInvalidMobileFormats(t *testing.T) {
	service, _ := newTestService(newFakeRepository())

	for _, mobile := range []string{"abc-def", "12345", "1234567890", "987654321"} {
		_, err := service.Register(context.Background(), RegisterRequest{Mobile: mobile, Password: testRegistrationPassword})
		assert.ErrorIs(t, err, ErrInvalidMobile, "mobile %q", mobile)
	}
}

func TestRegisterRejectsWhitespaceAndTooLongPasswords(t *testing.T) {
	service, _ := newTestService(newFakeRepository())

	_, err := service.Register(context.Background(), RegisterRequest{Mobile: "9876543210", Password: strings.Repeat(" ", 12)})
	require.ErrorIs(t, err, ErrShortPassword)

	_, err = service.Register(context.Background(), RegisterRequest{Mobile: "9876543210", Password: strings.Repeat("a", 1025)})
	require.ErrorIs(t, err, ErrPasswordTooLong)
}

func TestLoginWithFormattedMobile(t *testing.T) {
	service, _ := newTestService(repoWith(newTestUser(t, nil)))

	resp, err := service.Login(context.Background(), LoginRequest{Mobile: "+91 98765-43210", Password: testPassword})
	require.NoError(t, err)
	assert.NotEmpty(t, resp.AccessToken)
}

func TestRegisterRejectsMissingMobileAndShortPassword(t *testing.T) {
	service, _ := newTestService(newFakeRepository())

	_, err := service.Register(context.Background(), RegisterRequest{Password: testRegistrationPassword})
	require.ErrorIs(t, err, ErrMissingMobile)

	_, err = service.Register(context.Background(), RegisterRequest{Mobile: "9876543210", Password: "short"})
	require.ErrorIs(t, err, ErrShortPassword)
}

func TestRegisterDuplicateMobileConflict(t *testing.T) {
	repo := newFakeRepository()
	service, _ := newTestService(repo)

	_, err := service.Register(context.Background(), RegisterRequest{Mobile: "9876543210", Password: testRegistrationPassword})
	require.NoError(t, err)

	_, err = service.Register(context.Background(), RegisterRequest{Mobile: "9876543210", Password: testRegistrationPassword})
	require.Error(t, err)
	assert.Equal(t, http.StatusConflict, apperror.HTTPStatus(err))
	assert.Equal(t, "duplicate_record", apperror.Code(err))
	assert.Len(t, repo.usersByID, 1)
}

func TestRegisterPropagatesCreateError(t *testing.T) {
	repo := newFakeRepository()
	repo.createUserErr = errors.New("db down")
	service, _ := newTestService(repo)

	_, err := service.Register(context.Background(), RegisterRequest{Mobile: "9876543210", Password: testRegistrationPassword})
	require.Error(t, err)
	assert.Equal(t, 500, apperror.HTTPStatus(err))
}
