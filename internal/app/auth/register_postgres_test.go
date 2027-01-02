package auth

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/mailer"
)

// TestRegisterPostgres exercises registration, the nullable-email migration
// triggers, and transaction rollback against a real migrated Postgres:
//
//	AUTH_TEST_DATABASE_URL=postgres://... go test ./internal/app/auth/ -run TestRegisterPostgres
func TestRegisterPostgres(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	// Registered first so it runs last: user cleanup below (registered
	// later) still has a live pool.
	t.Cleanup(pool.Close)

	base := time.Now().UnixNano() % 900_000_000
	mobile := func(i int64) string { return fmt.Sprintf("9%09d", base+i) }

	var createdUserIDs []int64
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM tenant_members WHERE user_id = ANY($1)`, createdUserIDs)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM organization_memberships WHERE user_id = ANY($1)`, createdUserIDs)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM volunteers WHERE user_id = ANY($1)`, createdUserIDs)
		_, _ = pool.Exec(cleanupCtx, `DELETE FROM users WHERE id = ANY($1)`, createdUserIDs)
	})

	repo := NewRepository(pool)
	tokens := authpkg.NewTokenService(testJWTSecret, time.Minute)
	service := NewService(repo, tokens, time.Hour, mailer.LoggingMailer{}, testOTPSecret)

	// Two mobile-only volunteers: multiple NULL emails must coexist.
	for i := int64(0); i < 2; i++ {
		resp, err := service.Register(ctx, RegisterRequest{Mobile: mobile(i), Password: testRegistrationPassword})
		require.NoError(t, err)
		assert.Nil(t, resp.Email)

		user, err := repo.GetUserByMobile(ctx, mobile(i))
		require.NoError(t, err)
		createdUserIDs = append(createdUserIDs, user.ID)
	}

	var volunteerCount int
	err = pool.QueryRow(ctx, `SELECT count(*) FROM volunteers WHERE user_id = ANY($1)`, createdUserIDs).Scan(&volunteerCount)
	require.NoError(t, err)
	assert.Equal(t, 2, volunteerCount)

	// Mobile-only login works after registration.
	loginResp, err := service.Login(ctx, LoginRequest{Mobile: mobile(0), Password: testRegistrationPassword})
	require.NoError(t, err)
	assert.NotEmpty(t, loginResp.AccessToken)

	// Registration with an email stores a verification token for that user.
	emailResp, err := service.Register(ctx, RegisterRequest{
		Email:  fmt.Sprintf("verify-%s@example.org", mobile(70)),
		Mobile: mobile(70), Password: testRegistrationPassword,
	})
	require.NoError(t, err)
	require.NotNil(t, emailResp.Email)
	emailUser, err := repo.GetUserByMobile(ctx, mobile(70))
	require.NoError(t, err)
	createdUserIDs = append(createdUserIDs, emailUser.ID)
	var tokenCount int
	err = pool.QueryRow(ctx,
		`SELECT count(*) FROM email_verification_tokens WHERE user_id = $1 AND purpose = 'registration' AND used_at IS NULL AND expires_at > now()`,
		emailUser.ID).Scan(&tokenCount)
	require.NoError(t, err)
	assert.Equal(t, 1, tokenCount)

	// Duplicate mobile surfaces as a conflict through the real repository.
	_, err = service.Register(ctx, RegisterRequest{Mobile: mobile(0), Password: testRegistrationPassword})
	require.Error(t, err)
	assert.Equal(t, 409, apperror.HTTPStatus(err))
	assert.Equal(t, "duplicate_record", apperror.Code(err))

	// Rollback: a failure after CreateUser inside WithTx leaves no user.
	rollbackMobile := mobile(50)
	err = repo.WithTx(ctx, func(txRepo Repository) error {
		if err := txRepo.CreateUser(ctx, &User{Mobile: rollbackMobile, PasswordHash: "x"}); err != nil {
			return err
		}
		return errors.New("boom")
	})
	require.Error(t, err)
	_, err = repo.GetUserByMobile(ctx, rollbackMobile)
	require.ErrorIs(t, err, ErrUserNotFound)

	// Triggers: privileged membership requires a real email.
	privilegedMobile := mobile(60)
	var privilegedID int64
	err = pool.QueryRow(ctx, `
		INSERT INTO users (email, mobile, password_hash)
		VALUES ($1, $2, 'x') RETURNING id`,
		fmt.Sprintf("trigger-%s@example.org", privilegedMobile), privilegedMobile).Scan(&privilegedID)
	require.NoError(t, err)
	createdUserIDs = append(createdUserIDs, privilegedID)

	var superuserRoleID int64
	err = pool.QueryRow(ctx, `SELECT id FROM roles WHERE name = 'tenant_superuser' AND scope = 'tenant'`).Scan(&superuserRoleID)
	require.NoError(t, err, "seeded roles missing from test database")

	// Mobile-only user cannot become a tenant member.
	_, err = pool.Exec(ctx, `INSERT INTO tenant_members (user_id, role_id) VALUES ($1, $2)`, createdUserIDs[0], superuserRoleID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "has no email")

	// An email alone is not enough: unverified accounts are rejected too.
	_, err = pool.Exec(ctx, `INSERT INTO tenant_members (user_id, role_id) VALUES ($1, $2)`, privilegedID, superuserRoleID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is not verified")

	// Once verified (via any method), membership succeeds. A manual stamp
	// must name the voucher (human_only check), and never oneself.
	_, err = pool.Exec(ctx, `UPDATE users SET verified_at = now(), verified_via = 'manual', verified_by = $2 WHERE id = $1`, privilegedID, createdUserIDs[0])
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `INSERT INTO tenant_members (user_id, role_id) VALUES ($1, $2)`, privilegedID, superuserRoleID)
	require.NoError(t, err)

	// Clearing email or verification afterwards is rejected.
	_, err = pool.Exec(ctx, `UPDATE users SET email = NULL WHERE id = $1`, privilegedID)
	require.Error(t, err)

	_, err = pool.Exec(ctx, `UPDATE users SET email = '' WHERE id = $1`, privilegedID)
	require.Error(t, err)

	_, err = pool.Exec(ctx, `UPDATE users SET verified_at = NULL, verified_via = NULL, verified_by = NULL WHERE id = $1`, privilegedID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires an email and a verified account")
}

// TestVerifyEmailPostgres exercises code redemption against a real migrated
// Postgres: wrong-code attempt counting, single-use consumption, the
// verified_via=email stamp, and the resulting login.
func TestVerifyEmailPostgres(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	repo := NewRepository(pool)
	tokens := authpkg.NewTokenService(testJWTSecret, time.Minute)
	service := NewService(repo, tokens, time.Hour, mailer.LoggingMailer{}, testOTPSecret)

	mobile := fmt.Sprintf("9%09d", time.Now().UnixNano()%900_000_000+500)
	email := fmt.Sprintf("redeem-%s@example.org", mobile)
	_, err = service.Register(ctx, RegisterRequest{Email: email, Mobile: mobile, Password: testRegistrationPassword})
	require.NoError(t, err)

	user, err := repo.GetUserByMobile(ctx, mobile)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM volunteers WHERE user_id = $1`, user.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, user.ID)
	})

	// Seed a token with a known code; as the latest active token it is the
	// one redemption considers (registration's own code went to the log
	// mailer).
	const code = "123456"
	tokenHash := authpkg.HashOTP(testOTPSecret, email, code)
	require.NoError(t, repo.CreateEmailVerificationToken(ctx, user.ID, email, tokenHash, time.Now().Add(10*time.Minute)))

	// Wrong code: generic error, attempt counted, token not burned.
	_, err = service.VerifyEmail(ctx, VerifyEmailRequest{Email: email, Code: "000000"})
	require.ErrorIs(t, err, ErrInvalidVerificationCode)
	var attempts int
	err = pool.QueryRow(ctx, `SELECT attempts FROM email_verification_tokens WHERE token_hash = $1`, tokenHash).Scan(&attempts)
	require.NoError(t, err)
	assert.Equal(t, 1, attempts)

	// Correct code: consumed, stamped verified_via=email, login unlocked.
	resp, err := service.VerifyEmail(ctx, VerifyEmailRequest{Email: email, Code: code})
	require.NoError(t, err)
	require.NotNil(t, resp.VerifiedVia)
	assert.Equal(t, "email", *resp.VerifiedVia)

	var usedAt *time.Time
	err = pool.QueryRow(ctx, `SELECT used_at FROM email_verification_tokens WHERE token_hash = $1`, tokenHash).Scan(&usedAt)
	require.NoError(t, err)
	assert.NotNil(t, usedAt)

	var verifiedVia string
	err = pool.QueryRow(ctx, `SELECT verified_via FROM users WHERE id = $1`, user.ID).Scan(&verifiedVia)
	require.NoError(t, err)
	assert.Equal(t, "email", verifiedVia)

	loginResp, err := service.Login(ctx, LoginRequest{Email: email, Password: testRegistrationPassword})
	require.NoError(t, err)
	assert.NotEmpty(t, loginResp.AccessToken)

	// Single-use: redeeming again fails.
	_, err = service.VerifyEmail(ctx, VerifyEmailRequest{Email: email, Code: code})
	require.ErrorIs(t, err, ErrInvalidVerificationCode)

	// Burn-at-limit against the real SQL: maxVerificationAttempts wrong
	// codes set used_at, after which even the correct code fails.
	burnMobile := fmt.Sprintf("9%09d", time.Now().UnixNano()%900_000_000+600)
	burnEmail := fmt.Sprintf("burn-%s@example.org", burnMobile)
	_, err = service.Register(ctx, RegisterRequest{Email: burnEmail, Mobile: burnMobile, Password: testRegistrationPassword})
	require.NoError(t, err)

	burnUser, err := repo.GetUserByMobile(ctx, burnMobile)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM volunteers WHERE user_id = $1`, burnUser.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, burnUser.ID)
	})

	burnHash := authpkg.HashOTP(testOTPSecret, burnEmail, code)
	require.NoError(t, repo.CreateEmailVerificationToken(ctx, burnUser.ID, burnEmail, burnHash, time.Now().Add(10*time.Minute)))

	for i := 0; i < maxVerificationAttempts; i++ {
		_, err = service.VerifyEmail(ctx, VerifyEmailRequest{Email: burnEmail, Code: "000000"})
		require.ErrorIs(t, err, ErrInvalidVerificationCode, "wrong attempt %d", i+1)
	}

	var burnAttempts int
	var burnUsedAt *time.Time
	err = pool.QueryRow(ctx, `SELECT attempts, used_at FROM email_verification_tokens WHERE token_hash = $1`, burnHash).Scan(&burnAttempts, &burnUsedAt)
	require.NoError(t, err)
	assert.Equal(t, maxVerificationAttempts, burnAttempts)
	assert.NotNil(t, burnUsedAt, "token must be burned at the attempt limit")

	_, err = service.VerifyEmail(ctx, VerifyEmailRequest{Email: burnEmail, Code: code})
	require.ErrorIs(t, err, ErrInvalidVerificationCode)

	var burnVerifiedAt *time.Time
	err = pool.QueryRow(ctx, `SELECT verified_at FROM users WHERE id = $1`, burnUser.ID).Scan(&burnVerifiedAt)
	require.NoError(t, err)
	assert.Nil(t, burnVerifiedAt)
}

// TestResendVerificationEmailPostgres exercises resend against a real
// migrated Postgres: previous code invalidated, exactly one active code,
// and the cooldown making an immediate second resend a no-op.
func TestResendVerificationEmailPostgres(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	repo := NewRepository(pool)
	tokens := authpkg.NewTokenService(testJWTSecret, time.Minute)
	service := NewService(repo, tokens, time.Hour, mailer.LoggingMailer{}, testOTPSecret)

	mobile := fmt.Sprintf("9%09d", time.Now().UnixNano()%900_000_000+700)
	email := fmt.Sprintf("resend-%s@example.org", mobile)
	_, err = service.Register(ctx, RegisterRequest{Email: email, Mobile: mobile, Password: testRegistrationPassword})
	require.NoError(t, err)

	user, err := repo.GetUserByMobile(ctx, mobile)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM volunteers WHERE user_id = $1`, user.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, user.ID)
	})

	activeTokenID := func() int64 {
		var id int64
		err := pool.QueryRow(ctx,
			`SELECT id FROM email_verification_tokens WHERE user_id = $1 AND used_at IS NULL AND expires_at > now()`, user.ID).Scan(&id)
		require.NoError(t, err)
		return id
	}

	// Age the registration code past the cooldown, then resend.
	_, err = pool.Exec(ctx, `UPDATE email_verification_tokens SET created_at = now() - interval '2 minutes' WHERE user_id = $1`, user.ID)
	require.NoError(t, err)
	registrationTokenID := activeTokenID()

	require.NoError(t, service.ResendVerificationEmail(ctx, email))

	var activeCount int
	err = pool.QueryRow(ctx,
		`SELECT count(*) FROM email_verification_tokens WHERE user_id = $1 AND used_at IS NULL AND expires_at > now()`, user.ID).Scan(&activeCount)
	require.NoError(t, err)
	assert.Equal(t, 1, activeCount, "exactly one active code after resend")

	var invalidated bool
	err = pool.QueryRow(ctx, `SELECT used_at IS NOT NULL FROM email_verification_tokens WHERE id = $1`, registrationTokenID).Scan(&invalidated)
	require.NoError(t, err)
	assert.True(t, invalidated, "registration code must be invalidated by resend")

	resentTokenID := activeTokenID()
	assert.NotEqual(t, registrationTokenID, resentTokenID)

	// Immediate second resend hits the cooldown: same active token.
	require.NoError(t, service.ResendVerificationEmail(ctx, email))
	assert.Equal(t, resentTokenID, activeTokenID())

	// Unknown accounts are a silent no-op.
	require.NoError(t, service.ResendVerificationEmail(ctx, "nobody@example.org"))

	// Rolling cap boundary against real SQL. The account already has 2
	// retained codes (registration + resend), so seed up to the boundary:
	// 9 total → the 10th is allowed; 10 total → the 11th is blocked.
	// Age everything past the cooldown (but inside the window) first.
	tokenCount := func() int {
		var n int
		require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM email_verification_tokens WHERE user_id = $1`, user.ID).Scan(&n))
		return n
	}
	seedCodes := func(target int) {
		for tokenCount() < target {
			hash := authpkg.HashOTP(testOTPSecret, email, fmt.Sprintf("%06d", 100000+tokenCount()))
			require.NoError(t, repo.CreateEmailVerificationToken(ctx, user.ID, email, hash, time.Now().Add(time.Hour)))
		}
		_, err := pool.Exec(ctx, `UPDATE email_verification_tokens SET created_at = now() - interval '2 minutes' WHERE user_id = $1`, user.ID)
		require.NoError(t, err)
	}

	seedCodes(maxVerificationCodesPerWindow - 1)
	require.Equal(t, maxVerificationCodesPerWindow-1, tokenCount())

	require.NoError(t, service.ResendVerificationEmail(ctx, email))
	assert.Equal(t, maxVerificationCodesPerWindow, tokenCount(), "the 10th code is issued")

	_, err = pool.Exec(ctx, `UPDATE email_verification_tokens SET created_at = now() - interval '2 minutes' WHERE user_id = $1`, user.ID)
	require.NoError(t, err)

	require.NoError(t, service.ResendVerificationEmail(ctx, email))
	assert.Equal(t, maxVerificationCodesPerWindow, tokenCount(), "cap reached: the 11th code is not issued")
}

// TestCreateEmailVerificationTokenDuplicatePostgres checks the repository's
// mapping of the token_hash unique violation (same email + code ⇒ same
// HMAC) to ErrEmailVerificationTokenConflict, which drives resend's retry.
func TestCreateEmailVerificationTokenDuplicatePostgres(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	repo := NewRepository(pool)

	mobile := fmt.Sprintf("9%09d", time.Now().UnixNano()%900_000_000+900)
	email := fmt.Sprintf("duplicate-hash-%s@example.org", mobile)
	user := &User{Email: email, Mobile: mobile, PasswordHash: "x"}
	require.NoError(t, repo.CreateUser(ctx, user))
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, user.ID)
	})

	hash := authpkg.HashOTP(testOTPSecret, email, "123456")
	require.NoError(t, repo.CreateEmailVerificationToken(ctx, user.ID, email, hash, time.Now().Add(time.Hour)))

	err = repo.CreateEmailVerificationToken(ctx, user.ID, email, hash, time.Now().Add(time.Hour))
	require.ErrorIs(t, err, ErrEmailVerificationTokenConflict, "duplicate token_hash must map to the retry sentinel")
}

// TestVerifyEmailExpiresDuringLockWaitPostgres checks consume-time expiry:
// a code that expires while the request waits on the user row lock must be
// rejected, and not consumed (used_at stays NULL).
func TestVerifyEmailExpiresDuringLockWaitPostgres(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	repo := NewRepository(pool)
	tokens := authpkg.NewTokenService(testJWTSecret, time.Minute)
	service := NewService(repo, tokens, time.Hour, mailer.LoggingMailer{}, testOTPSecret)

	mobile := fmt.Sprintf("9%09d", time.Now().UnixNano()%900_000_000+950)
	email := fmt.Sprintf("expiring-%s@example.org", mobile)
	_, err = service.Register(ctx, RegisterRequest{Email: email, Mobile: mobile, Password: testRegistrationPassword})
	require.NoError(t, err)

	user, err := repo.GetUserByMobile(ctx, mobile)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM volunteers WHERE user_id = $1`, user.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, user.ID)
	})

	// Token expires shortly after the request's pre-check passes; the lock
	// wait pushes consumption past the deadline.
	const code = "123456"
	tokenHash := authpkg.HashOTP(testOTPSecret, email, code)
	require.NoError(t, repo.CreateEmailVerificationToken(ctx, user.ID, email, tokenHash, time.Now().Add(300*time.Millisecond)))

	holder, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer holder.Rollback(context.Background())
	var lockedID int64
	require.NoError(t, holder.QueryRow(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, user.ID).Scan(&lockedID))

	result := make(chan error, 1)
	go func() {
		_, err := service.VerifyEmail(ctx, VerifyEmailRequest{Email: email, Code: code})
		result <- err
	}()
	// Let the request pass its pre-check and block on the lock, then wait
	// until the code is actually expired before releasing.
	time.Sleep(600 * time.Millisecond)
	require.NoError(t, holder.Commit(ctx))

	err = <-result
	require.ErrorIs(t, err, ErrInvalidVerificationCode, "an expired code must not be consumed after a lock wait")

	var usedAt *time.Time
	err = pool.QueryRow(ctx, `SELECT used_at FROM email_verification_tokens WHERE token_hash = $1`, tokenHash).Scan(&usedAt)
	require.NoError(t, err)
	assert.Nil(t, usedAt, "expired token must remain unconsumed")

	var verifiedAt *time.Time
	err = pool.QueryRow(ctx, `SELECT verified_at FROM users WHERE id = $1`, user.ID).Scan(&verifiedAt)
	require.NoError(t, err)
	assert.Nil(t, verifiedAt)
}

// TestVerifyEmailConcurrentPostgres races two redemptions of the same code:
// both requests pass their initial reads while an external transaction
// holds the user row lock, then exactly one may succeed and consume the
// token; the other gets the generic invalid-code error.
func TestVerifyEmailConcurrentPostgres(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	repo := NewRepository(pool)
	tokens := authpkg.NewTokenService(testJWTSecret, time.Minute)
	service := NewService(repo, tokens, time.Hour, mailer.LoggingMailer{}, testOTPSecret)

	mobile := fmt.Sprintf("9%09d", time.Now().UnixNano()%900_000_000+800)
	email := fmt.Sprintf("concurrent-%s@example.org", mobile)
	_, err = service.Register(ctx, RegisterRequest{Email: email, Mobile: mobile, Password: testRegistrationPassword})
	require.NoError(t, err)

	user, err := repo.GetUserByMobile(ctx, mobile)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM volunteers WHERE user_id = $1`, user.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, user.ID)
	})

	const code = "123456"
	tokenHash := authpkg.HashOTP(testOTPSecret, email, code)
	require.NoError(t, repo.CreateEmailVerificationToken(ctx, user.ID, email, tokenHash, time.Now().Add(10*time.Minute)))

	// Hold the user row lock so both requests pass their initial account
	// and token reads, then block inside their transactions.
	holder, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer holder.Rollback(context.Background())
	var lockedID int64
	require.NoError(t, holder.QueryRow(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, user.ID).Scan(&lockedID))

	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := service.VerifyEmail(ctx, VerifyEmailRequest{Email: email, Code: code})
			results <- err
		}()
	}
	time.Sleep(500 * time.Millisecond)
	require.NoError(t, holder.Commit(ctx))

	successes, failures := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrInvalidVerificationCode):
			failures++
		default:
			t.Fatalf("unexpected concurrent redemption error: %v", err)
		}
	}
	assert.Equal(t, 1, successes, "exactly one concurrent redemption may succeed")
	assert.Equal(t, 1, failures, "the losing redemption gets the generic error")

	var usedAt *time.Time
	err = pool.QueryRow(ctx, `SELECT used_at FROM email_verification_tokens WHERE token_hash = $1`, tokenHash).Scan(&usedAt)
	require.NoError(t, err)
	assert.NotNil(t, usedAt)

	var verifiedVia string
	err = pool.QueryRow(ctx, `SELECT verified_via FROM users WHERE id = $1`, user.ID).Scan(&verifiedVia)
	require.NoError(t, err)
	assert.Equal(t, "email", verifiedVia)
}

func TestPrivilegedMembershipConcurrencyPostgres(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	var superuserRoleID int64
	err = pool.QueryRow(ctx, `SELECT id FROM roles WHERE name = 'tenant_superuser' AND scope = 'tenant'`).Scan(&superuserRoleID)
	require.NoError(t, err, "seeded roles missing from test database")

	base := time.Now().UnixNano() % 900_000_000
	cases := []struct {
		name      string
		updateSQL string
	}{
		{
			name:      "clear email",
			updateSQL: `UPDATE users SET email = NULL WHERE id = $1`,
		},
		{
			name:      "clear verification",
			updateSQL: `UPDATE users SET verified_at = NULL, verified_via = NULL, verified_by = NULL WHERE id = $1`,
		},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mobile := fmt.Sprintf("9%09d", base+int64(i))
			var userID int64
			err := pool.QueryRow(ctx, `
				INSERT INTO users (email, mobile, password_hash, verified_at, verified_via)
				VALUES ($1, $2, 'x', now(), 'bootstrap') RETURNING id`,
				fmt.Sprintf("race-trigger-%s@example.org", mobile), mobile).Scan(&userID)
			require.NoError(t, err)
			t.Cleanup(func() {
				_, _ = pool.Exec(context.Background(), `DELETE FROM tenant_members WHERE user_id = $1`, userID)
				_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
			})

			tx, err := pool.Begin(ctx)
			require.NoError(t, err)
			defer tx.Rollback(context.Background())

			_, err = tx.Exec(ctx, `INSERT INTO tenant_members (user_id, role_id) VALUES ($1, $2)`, userID, superuserRoleID)
			require.NoError(t, err)

			done := make(chan error, 1)
			updateCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			go func() {
				_, err := pool.Exec(updateCtx, tc.updateSQL, userID)
				done <- err
			}()

			select {
			case err := <-done:
				t.Fatalf("privileged-field update completed before membership transaction committed: %v", err)
			case <-time.After(150 * time.Millisecond):
			}

			require.NoError(t, tx.Commit(ctx))
			select {
			case err := <-done:
				require.Error(t, err)
				assert.Contains(t, err.Error(), "requires an email and a verified account")
			case <-time.After(5 * time.Second):
				t.Fatal("privileged-field update did not complete after membership commit")
			}
		})
	}
}
