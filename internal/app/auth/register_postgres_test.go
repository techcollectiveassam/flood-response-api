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
