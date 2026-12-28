package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database/sqlcgen"
)

// One-time CLI: creates the tenant superuser from
// BOOTSTRAP_ADMIN_EMAIL / BOOTSTRAP_ADMIN_MOBILE / BOOTSTRAP_ADMIN_PASSWORD.
// Deliberately no .env loading: the password must come from the real
// environment (shell / compose -e), never a file on disk.
// Run once per deployment; refuses to run again afterwards.
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bootstrap-admin:", err)
		os.Exit(1)
	}
}

func run() error {
	email := strings.TrimSpace(os.Getenv("BOOTSTRAP_ADMIN_EMAIL"))
	mobile := strings.TrimSpace(os.Getenv("BOOTSTRAP_ADMIN_MOBILE"))
	password := os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")

	var missing []string
	if email == "" {
		missing = append(missing, "BOOTSTRAP_ADMIN_EMAIL")
	}
	if mobile == "" {
		missing = append(missing, "BOOTSTRAP_ADMIN_MOBILE")
	}
	if password == "" {
		missing = append(missing, "BOOTSTRAP_ADMIN_PASSWORD")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	user, err := bootstrap(ctx, sqlcgen.New(pool).WithTx(tx), email, mobile, password)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	fmt.Printf("tenant superuser created: id=%d email=%s mobile=%s\n", user.ID, user.Email, user.Mobile)
	return nil
}
