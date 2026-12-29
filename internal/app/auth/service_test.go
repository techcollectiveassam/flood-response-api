package auth

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
)

const testJWTSecret = "test-jwt-secret-for-auth-tests-0123456789"

const testPassword = "correct-password"

type fakeRepository struct {
	usersByEmail  map[string]*User
	usersByMobile map[string]*User
	lookupErr     error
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

func newTestUser(t *testing.T, mutate func(*User)) *User {
	t.Helper()
	hash, err := authpkg.HashPassword(testPassword)
	require.NoError(t, err)
	verifiedAt := time.Now()
	user := &User{
		ID:              42,
		Email:           "admin@example.org",
		Mobile:          "9876543210",
		PasswordHash:    hash,
		IsActive:        true,
		EmailVerifiedAt: &verifiedAt,
	}
	if mutate != nil {
		mutate(user)
	}
	return user
}

func newTestService(repo Repository) (*Service, *authpkg.TokenService) {
	tokens := authpkg.NewTokenService(testJWTSecret, time.Minute)
	return NewService(repo, tokens), tokens
}

func repoWith(users ...*User) *fakeRepository {
	repo := &fakeRepository{
		usersByEmail:  map[string]*User{},
		usersByMobile: map[string]*User{},
	}
	for _, user := range users {
		repo.usersByEmail[user.Email] = user
		repo.usersByMobile[user.Mobile] = user
	}
	return repo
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
	user := newTestUser(t, func(u *User) { u.EmailVerifiedAt = nil })
	service, _ := newTestService(repoWith(user))

	_, err := service.Login(context.Background(), LoginRequest{Mobile: user.Mobile, Password: testPassword})
	require.ErrorIs(t, err, ErrEmailNotVerified)
}

func TestLoginInactiveUnverifiedReturnsInvalidCredentials(t *testing.T) {
	user := newTestUser(t, func(u *User) {
		u.IsActive = false
		u.EmailVerifiedAt = nil
	})
	service, _ := newTestService(repoWith(user))

	_, err := service.Login(context.Background(), LoginRequest{Email: user.Email, Password: testPassword})
	require.ErrorIs(t, err, ErrInvalidCredentials)
}

func TestLoginRejectsUnverifiedEmail(t *testing.T) {
	user := newTestUser(t, func(u *User) { u.EmailVerifiedAt = nil })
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
