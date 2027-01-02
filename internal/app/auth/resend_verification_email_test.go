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
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/mailer"
)

func codeFromMessage(t *testing.T, msg mailer.Message) string {
	t.Helper()
	for _, line := range strings.Split(msg.Body, "\n") {
		if isSixDigitCode(line) {
			return line
		}
	}
	t.Fatalf("message contains no 6-digit code:\n%s", msg.Body)
	return ""
}

// backdateVerificationTokens ages every stored token past the resend
// cooldown, as if time had passed since registration.
func backdateVerificationTokens(repo *fakeRepository) {
	for _, token := range repo.verificationTokens {
		token.CreatedAt = time.Now().Add(-2 * verificationResendCooldown)
	}
}

func TestResendVerificationEmailInvalidatesPreviousCode(t *testing.T) {
	repo := newFakeRepository()
	sender := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, sender)
	oldCode := registerWithEmailCode(t, service, sender, "new@example.org")

	backdateVerificationTokens(repo)
	require.NoError(t, service.ResendVerificationEmail(context.Background(), " New@Example.ORG "))

	require.Len(t, sender.messages, 2)
	assert.Equal(t, "new@example.org", sender.messages[1].To)
	newCode := codeFromMessage(t, sender.messages[1])

	require.Len(t, repo.verificationTokens, 2)
	assert.NotNil(t, repo.verificationTokens[0].UsedAt, "previous code must be invalidated")
	assert.Nil(t, repo.verificationTokens[1].UsedAt)

	// The old code no longer redeems; the new one does.
	_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: oldCode})
	require.ErrorIs(t, err, ErrInvalidVerificationCode)

	resp, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: newCode})
	require.NoError(t, err)
	require.NotNil(t, resp.VerifiedVia)
	assert.Equal(t, "email", *resp.VerifiedVia)
}

func TestResendVerificationEmailForExpiredCode(t *testing.T) {
	repo := newFakeRepository()
	sender := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, sender)
	oldCode := registerWithEmailCode(t, service, sender, "new@example.org")

	repo.verificationTokens[0].ExpiresAt = time.Now().Add(-time.Minute)
	backdateVerificationTokens(repo)

	_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: oldCode})
	require.ErrorIs(t, err, ErrInvalidVerificationCode)

	require.NoError(t, service.ResendVerificationEmail(context.Background(), "new@example.org"))
	require.Len(t, sender.messages, 2)

	_, err = service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: codeFromMessage(t, sender.messages[1])})
	require.NoError(t, err)
}

func TestResendVerificationEmailCooldownSkipsImmediateResend(t *testing.T) {
	repo := newFakeRepository()
	sender := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, sender)
	registerWithEmailCode(t, service, sender, "new@example.org")

	// Registration just issued a code, so an immediate resend is a no-op.
	require.NoError(t, service.ResendVerificationEmail(context.Background(), "new@example.org"))
	assert.Len(t, sender.messages, 1)
	assert.Len(t, repo.verificationTokens, 1)
	assert.Nil(t, repo.verificationTokens[0].UsedAt)
}

func TestResendVerificationEmailSilentForUnknownVerifiedAndInactive(t *testing.T) {
	t.Run("unknown account", func(t *testing.T) {
		repo := newFakeRepository()
		sender := &fakeMailer{}
		service, _ := newTestServiceWithMailer(repo, sender)

		require.NoError(t, service.ResendVerificationEmail(context.Background(), "nobody@example.org"))
		assert.Empty(t, sender.messages)
		assert.Empty(t, repo.verificationTokens)
	})

	t.Run("already verified account", func(t *testing.T) {
		repo := repoWith(newTestUser(t, nil))
		sender := &fakeMailer{}
		service, _ := newTestServiceWithMailer(repo, sender)

		require.NoError(t, service.ResendVerificationEmail(context.Background(), "admin@example.org"))
		assert.Empty(t, sender.messages)
		assert.Empty(t, repo.verificationTokens)
	})

	t.Run("inactive account", func(t *testing.T) {
		user := newTestUser(t, func(u *User) {
			u.VerifiedAt = nil
			u.IsActive = false
		})
		repo := repoWith(user)
		sender := &fakeMailer{}
		service, _ := newTestServiceWithMailer(repo, sender)

		require.NoError(t, service.ResendVerificationEmail(context.Background(), user.Email))
		assert.Empty(t, sender.messages)
		assert.Empty(t, repo.verificationTokens)
	})
}

func TestResendVerificationEmailForBurnedCode(t *testing.T) {
	repo := newFakeRepository()
	sender := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, sender)
	code := registerWithEmailCode(t, service, sender, "new@example.org")

	for i := 0; i < maxVerificationAttempts; i++ {
		_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: wrongCode(code)})
		require.ErrorIs(t, err, ErrInvalidVerificationCode)
	}
	require.NotNil(t, repo.verificationTokens[0].UsedAt)

	backdateVerificationTokens(repo)
	require.NoError(t, service.ResendVerificationEmail(context.Background(), "new@example.org"))
	require.Len(t, sender.messages, 2)

	_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: codeFromMessage(t, sender.messages[1])})
	require.NoError(t, err)
}

// seedVerificationTokens appends retained token rows for userID/email aged
// createdAt, as earlier issuances would have left behind.
func seedVerificationTokens(repo *fakeRepository, userID int64, email string, count int, createdAt time.Time) {
	for i := 0; i < count; i++ {
		repo.nextVerificationTokenID++
		repo.verificationTokens = append(repo.verificationTokens, &EmailVerificationToken{
			ID:        repo.nextVerificationTokenID,
			UserID:    &userID,
			Email:     email,
			TokenHash: "seeded-token-hash",
			ExpiresAt: createdAt.Add(time.Hour),
			CreatedAt: createdAt,
		})
	}
}

func TestResendVerificationEmailCapBoundary(t *testing.T) {
	// 9 codes issued (registration's own + 8 seeded) → the 10th is allowed.
	t.Run("below cap allows the 10th code", func(t *testing.T) {
		repo := newFakeRepository()
		sender := &fakeMailer{}
		service, _ := newTestServiceWithMailer(repo, sender)
		registerWithEmailCode(t, service, sender, "new@example.org")

		seedVerificationTokens(repo, 1, "new@example.org", maxVerificationCodesPerWindow-2, time.Now().Add(-time.Hour))
		require.Len(t, repo.verificationTokens, maxVerificationCodesPerWindow-1)

		require.NoError(t, service.ResendVerificationEmail(context.Background(), "new@example.org"))
		assert.Len(t, sender.messages, 2, "the 10th code is issued")
		assert.Len(t, repo.verificationTokens, maxVerificationCodesPerWindow, "now at the cap")
	})

	// 10 codes issued (registration's own + 9 seeded) → the 11th is blocked.
	t.Run("at cap blocks the 11th code", func(t *testing.T) {
		repo := newFakeRepository()
		sender := &fakeMailer{}
		service, _ := newTestServiceWithMailer(repo, sender)
		registerWithEmailCode(t, service, sender, "new@example.org")

		seedVerificationTokens(repo, 1, "new@example.org", maxVerificationCodesPerWindow-1, time.Now().Add(-time.Hour))
		tokenCount := len(repo.verificationTokens)
		require.Equal(t, maxVerificationCodesPerWindow, tokenCount)

		require.NoError(t, service.ResendVerificationEmail(context.Background(), "new@example.org"))
		assert.Len(t, sender.messages, 1, "no new mail beyond registration")
		assert.Len(t, repo.verificationTokens, tokenCount, "no new token issued")
		assert.Nil(t, repo.verificationTokens[0].UsedAt, "active code is not invalidated when capped")
	})
}

func TestResendVerificationEmailCapIgnoresTokensOutsideWindow(t *testing.T) {
	repo := newFakeRepository()
	sender := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, sender)
	registerWithEmailCode(t, service, sender, "new@example.org")

	seedVerificationTokens(repo, 1, "new@example.org", maxVerificationCodesPerWindow, time.Now().Add(-verificationCodeWindow-time.Hour))

	require.NoError(t, service.ResendVerificationEmail(context.Background(), "new@example.org"))
	assert.Len(t, sender.messages, 2, "aged-out codes do not count toward the cap")
}

func TestResendVerificationEmailRetriesOnTokenHashCollision(t *testing.T) {
	repo := newFakeRepository()
	sender := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, sender)
	registerWithEmailCode(t, service, sender, "new@example.org")

	backdateVerificationTokens(repo)
	// First generated code collides with a retained token hash; the retry
	// with a fresh code must succeed and stay indistinguishable outside.
	repo.createVerificationTokenErrors = []error{ErrEmailVerificationTokenConflict}

	require.NoError(t, service.ResendVerificationEmail(context.Background(), "new@example.org"))
	require.Len(t, sender.messages, 2)

	_, err := service.VerifyEmail(context.Background(), VerifyEmailRequest{Email: "new@example.org", Code: codeFromMessage(t, sender.messages[1])})
	require.NoError(t, err)
}

func TestResendVerificationEmailStaysGenericWhenGenerationsExhausted(t *testing.T) {
	repo := newFakeRepository()
	sender := &fakeMailer{}
	service, _ := newTestServiceWithMailer(repo, sender)
	registerWithEmailCode(t, service, sender, "new@example.org")

	backdateVerificationTokens(repo)
	repo.createVerificationTokenErrors = []error{
		ErrEmailVerificationTokenConflict,
		ErrEmailVerificationTokenConflict,
		ErrEmailVerificationTokenConflict,
	}

	// Collision retries exhausted: same generic outcome as any skipped
	// resend (no 409, no account-state signal), and no email sent.
	require.NoError(t, service.ResendVerificationEmail(context.Background(), "new@example.org"))
	assert.Len(t, sender.messages, 1, "no mail sent when no code could be issued")
}

func TestResendVerificationEmailPropagatesRepositoryError(t *testing.T) {
	repo := repoWith(newTestUser(t, func(u *User) { u.VerifiedAt = nil }))
	repo.lookupErr = errors.New("db down")
	service, _ := newTestService(repo)

	err := service.ResendVerificationEmail(context.Background(), "admin@example.org")
	require.Error(t, err)
	assert.Equal(t, 500, apperror.HTTPStatus(err))
}
