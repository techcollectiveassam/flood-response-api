package auth

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/mailer"
)

// TestRefreshConcurrentRotationPostgres exercises rotation against a real,
// migrated Postgres (the fake repository cannot prove the conditional
// revoke is atomic). Run with:
//
//	AUTH_TEST_DATABASE_URL=postgres://... go test ./internal/app/auth/ -run TestRefreshConcurrentRotationPostgres
func TestRefreshConcurrentRotationPostgres(t *testing.T) {
	dsn := os.Getenv("AUTH_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("AUTH_TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	// Registered first so it runs last: cleanups below (registered later)
	// still have a live pool.
	t.Cleanup(pool.Close)

	mobile := fmt.Sprintf("9%09d", time.Now().UnixNano()%1_000_000_000)
	var userID int64
	err = pool.QueryRow(ctx, `
		INSERT INTO users (email, mobile, password_hash, verified_at, verified_via)
		VALUES ($1, $2, 'x', now(), 'bootstrap') RETURNING id`,
		"race-"+mobile+"@example.org", mobile).Scan(&userID)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID)
		assert.NoError(t, err)
	})

	rawToken := "concurrent-refresh-token-" + mobile
	_, err = pool.Exec(ctx, `
		INSERT INTO refresh_tokens (user_id, token_hash, expires_at)
		VALUES ($1, $2, now() + interval '1 hour')`,
		userID, authpkg.HashOpaqueToken(rawToken))
	require.NoError(t, err)

	service := NewService(NewRepository(pool), authpkg.NewTokenService(testJWTSecret, time.Minute), time.Hour, mailer.LoggingMailer{}, testOTPSecret)

	var wg sync.WaitGroup
	results := make([]*LoginResponse, 2)
	errs := make([]error, 2)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = service.Refresh(ctx, rawToken)
		}(i)
	}
	wg.Wait()

	winner := -1
	for i, err := range errs {
		if err == nil {
			require.Equal(t, -1, winner, "both concurrent refreshes succeeded")
			winner = i
		} else {
			require.ErrorIs(t, err, ErrInvalidRefreshToken)
		}
	}
	require.NotEqual(t, -1, winner, "no concurrent refresh succeeded")
	require.NotEmpty(t, results[winner].refreshToken)

	// The presented token must end up revoked by the winning rotation.
	var revoked bool
	err = pool.QueryRow(ctx,
		`SELECT revoked_at IS NOT NULL FROM refresh_tokens WHERE token_hash = $1`,
		authpkg.HashOpaqueToken(rawToken)).Scan(&revoked)
	require.NoError(t, err)
	assert.True(t, revoked)
}
