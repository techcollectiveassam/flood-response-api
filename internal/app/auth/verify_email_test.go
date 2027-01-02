package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
)

// registerWithEmailCode registers an account with an email through the real
// service and returns the address plus the code captured from the fake
// mailer, exactly as a user would receive it.
func registerWithEmailCode(t *testing.T, service *Service, mailer *fakeMailer, email string) string {
	t.Helper()

	_, err := service.Register(context.Background(), RegisterRequest{
		Email: email, Mobile: "9876543210", Password: testRegistrationPassword,
	})
	require.NoError(t, err)
	require.Len(t, mailer.messages, 1)

	for _, line := range strings.Split(mailer.messages[0].Body, "\n") {
		if isSixDigitCode(line) {
			return line
		}
	}
	t.Fatalf("verification email contains no 6-digit code:\n%s", mailer.messages[0].Body)
	return ""
}

func wrongCode(code string) string {
	if code != "000000" {
		return "000000"
	}
	return "111111"
}

func TestVerifyEmailSuccessStampsVerifiedViaEmailAndUnlocksLogin(t *testing.T) {
	repo := newFakeRepository()
	mailer := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, mailer)
	code := registerWithEmailCode(t, service, mailer, "new@example.org")

	// Before redemption the current login gate still applies.
	_, err := service.Login(context.Background(), LoginRequest{Email: "new@example.org", Password: testRegistrationPassword})
	require.ErrorIs(t, err, ErrEmailNotVerified)

	resp, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: " New@Example.ORG ", Code: code})
	require.NoError(t, err)
	require.NotNil(t, resp.Email)
	assert.Equal(t, "new@example.org", *resp.Email)
	assert.Equal(t, "9876543210", resp.Mobile)
	assert.NotNil(t, resp.VerifiedAt)
	require.NotNil(t, resp.VerifiedVia)
	assert.Equal(t, "email", *resp.VerifiedVia)

	// The code is consumed single-use and the stored user is stamped.
	require.Len(t, repo.verificationTokens, 1)
	assert.NotNil(t, repo.verificationTokens[0].UsedAt)
	stored := repo.usersByID[1]
	assert.NotNil(t, stored.VerifiedAt)
	require.NotNil(t, stored.VerifiedVia)
	assert.Equal(t, "email", *stored.VerifiedVia)
	assert.Nil(t, stored.VerifiedBy)

	// Login now succeeds.
	loginResp, err := service.Login(context.Background(), LoginRequest{Email: "new@example.org", Password: testRegistrationPassword})
	require.NoError(t, err)
	assert.NotEmpty(t, loginResp.AccessToken)

	// The same code cannot be redeemed twice.
	_, err = service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: code})
	require.ErrorIs(t, err, ErrInvalidVerificationCode)
}

func TestVerifyEmailWrongCodeCountsAttemptAndStaysUnverified(t *testing.T) {
	repo := newFakeRepository()
	mailer := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, mailer)
	code := registerWithEmailCode(t, service, mailer, "new@example.org")

	_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: wrongCode(code)})
	require.ErrorIs(t, err, ErrInvalidVerificationCode)
	assert.Equal(t, 400, apperror.HTTPStatus(err))
	assert.Equal(t, "invalid_verification_code", apperror.Code(err))

	require.Len(t, repo.verificationTokens, 1)
	assert.Equal(t, int32(1), repo.verificationTokens[0].Attempts)
	assert.Nil(t, repo.verificationTokens[0].UsedAt)
	assert.Nil(t, repo.usersByID[1].VerifiedAt)

	// One wrong guess does not burn the real code.
	_, err = service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: code})
	require.NoError(t, err)
}

func TestVerifyEmailBurnsTokenAfterMaxAttempts(t *testing.T) {
	repo := newFakeRepository()
	mailer := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, mailer)
	code := registerWithEmailCode(t, service, mailer, "new@example.org")

	for i := 0; i < maxVerificationAttempts; i++ {
		_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: wrongCode(code)})
		require.ErrorIs(t, err, ErrInvalidVerificationCode, "attempt %d", i+1)
	}

	require.Len(t, repo.verificationTokens, 1)
	token := repo.verificationTokens[0]
	assert.Equal(t, int32(maxVerificationAttempts), token.Attempts)
	assert.NotNil(t, token.UsedAt, "token must be burned at the attempt limit")

	// Even the correct code is now refused.
	_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: code})
	require.ErrorIs(t, err, ErrInvalidVerificationCode)
	assert.Nil(t, repo.usersByID[1].VerifiedAt)
}

func TestVerifyEmailRejectsExpiredCode(t *testing.T) {
	repo := newFakeRepository()
	mailer := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, mailer)
	code := registerWithEmailCode(t, service, mailer, "new@example.org")

	repo.verificationTokens[0].ExpiresAt = time.Now().Add(-time.Minute)

	_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: code})
	require.ErrorIs(t, err, ErrInvalidVerificationCode)
	assert.Nil(t, repo.usersByID[1].VerifiedAt)
}

func TestVerifyEmailRejectsMalformedCodeWithoutCountingAttempt(t *testing.T) {
	repo := newFakeRepository()
	mailer := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, mailer)
	registerWithEmailCode(t, service, mailer, "new@example.org")

	for _, code := range []string{"", "12345", "1234567", "12a456", " 1234 "} {
		_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: code})
		require.ErrorIs(t, err, ErrInvalidVerificationCode, "code %q", code)
	}
	assert.Equal(t, int32(0), repo.verificationTokens[0].Attempts)
}

func TestVerifyEmailSameGenericErrorForUnknownInactiveAndVerifiedAccounts(t *testing.T) {
	const knownCode = "123456"
	seedToken := func(t *testing.T, repo *fakeRepository, user *User) {
		t.Helper()
		hash := authpkg.HashOTP(testOTPSecret, user.Email, knownCode)
		require.NoError(t, repo.CreateEmailVerificationToken(context.Background(), user.ID, user.Email, hash, time.Now().Add(time.Minute)))
	}

	t.Run("unknown account", func(t *testing.T) {
		service, _ := newTestService(newFakeRepository())
		_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "nobody@example.org", Code: knownCode})
		require.ErrorIs(t, err, ErrInvalidVerificationCode)
	})

	t.Run("inactive account", func(t *testing.T) {
		user := newTestUser(t, func(u *User) {
			u.VerifiedAt = nil
			u.IsActive = false
		})
		repo := repoWith(user)
		seedToken(t, repo, user)
		service, _ := newTestService(repo)

		_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: user.Email, Code: knownCode})
		require.ErrorIs(t, err, ErrInvalidVerificationCode)
	})

	t.Run("already verified account keeps original provenance", func(t *testing.T) {
		user := newTestUser(t, nil) // verified_at set by the fixture
		repo := repoWith(user)
		seedToken(t, repo, user)
		service, _ := newTestService(repo)

		_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: user.Email, Code: knownCode})
		require.ErrorIs(t, err, ErrInvalidVerificationCode)
		assert.Equal(t, user.VerifiedAt, repo.usersByID[user.ID].VerifiedAt)
		assert.Nil(t, repo.usersByID[user.ID].VerifiedVia)
	})
}

func TestVerifyEmailPropagatesRepositoryError(t *testing.T) {
	repo := repoWith(newTestUser(t, func(u *User) { u.VerifiedAt = nil }))
	repo.lookupErr = errors.New("db down")
	service, _ := newTestService(repo)

	_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "admin@example.org", Code: "123456"})
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrInvalidVerificationCode))
	assert.Equal(t, 500, apperror.HTTPStatus(err))
}
