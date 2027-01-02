package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database/sqlcgen"
)

var (
	ErrUserNotFound                   = apperror.NotFound("user_not_found", "user not found")
	ErrRefreshTokenNotFound           = apperror.NotFound("refresh_token_not_found", "refresh token not found")
	ErrEmailVerificationTokenNotFound = apperror.NotFound("email_verification_token_not_found", "email verification token not found")
	ErrUserAlreadyVerified            = apperror.Conflict("user_already_verified", "user is already verified")
	ErrEmailVerificationTokenConflict = apperror.Conflict("duplicate_record", "a record with the same key already exists")
)

type Repository interface {
	WithTx(ctx context.Context, fn func(Repository) error) error
	GetUserByEmail(ctx context.Context, email string) (*User, error)
	GetUserByMobile(ctx context.Context, mobile string) (*User, error)
	GetUserByID(ctx context.Context, id int64) (*User, error)
	LockUserForUpdate(ctx context.Context, userID int64) error
	CreateRefreshToken(ctx context.Context, token *RefreshToken) error
	GetRefreshTokenByHash(ctx context.Context, tokenHash string) (*RefreshToken, error)
	RevokeRefreshToken(ctx context.Context, id int64) error
	RevokeUserRefreshTokens(ctx context.Context, userID int64) error
	RevokeSessionRefreshTokens(ctx context.Context, sessionID uuid.UUID) error
	CreateUser(ctx context.Context, user *User) error
	CreateVolunteer(ctx context.Context, userID int64) error
	CreateEmailVerificationToken(ctx context.Context, userID int64, email string, tokenHash string, expiresAt time.Time) error
	GetLatestActiveEmailVerificationToken(ctx context.Context, userID int64, email string) (*EmailVerificationToken, error)
	GetLatestEmailVerificationToken(ctx context.Context, userID int64, email string) (*EmailVerificationToken, error)
	InvalidateEmailVerificationTokens(ctx context.Context, userID int64, email string) error
	CountEmailVerificationTokensSince(ctx context.Context, userID int64, email string, since time.Time) (int64, error)
	RecordFailedEmailVerificationAttempt(ctx context.Context, tokenID int64) error
	UseEmailVerificationToken(ctx context.Context, tokenID int64) error
	MarkUserVerified(ctx context.Context, userID int64) (*User, error)
}

type PostgresRepository struct {
	pool    *pgxpool.Pool
	queries *sqlcgen.Queries
}

func NewRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{
		pool:    pool,
		queries: sqlcgen.New(pool),
	}
}

func (r *PostgresRepository) WithTx(ctx context.Context, fn func(Repository) error) error {
	if r.pool == nil {
		return apperror.Internal("nested_transaction", "WithTx cannot be called inside an existing transaction")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())

	if err := fn(&PostgresRepository{queries: sqlcgen.New(tx)}); err != nil {
		return err
	}

	return database.TranslateError(tx.Commit(ctx))
}

func (r *PostgresRepository) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	row, err := r.queries.GetUserByEmail(ctx, database.NullableString(email))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, database.TranslateError(err)
	}
	return userFromRow(row), nil
}

func (r *PostgresRepository) GetUserByMobile(ctx context.Context, mobile string) (*User, error) {
	row, err := r.queries.GetUserByMobile(ctx, mobile)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, database.TranslateError(err)
	}
	return userFromRow(row), nil
}

func (r *PostgresRepository) GetUserByID(ctx context.Context, id int64) (*User, error) {
	row, err := r.queries.GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, database.TranslateError(err)
	}
	return userFromRow(row), nil
}

func (r *PostgresRepository) LockUserForUpdate(ctx context.Context, userID int64) error {
	if _, err := r.queries.LockUserForUpdate(ctx, userID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUserNotFound
		}
		return database.TranslateError(err)
	}
	return nil
}

func (r *PostgresRepository) CreateRefreshToken(ctx context.Context, token *RefreshToken) error {
	row, err := r.queries.CreateRefreshToken(ctx, sqlcgen.CreateRefreshTokenParams{
		UserID:    token.UserID,
		SessionID: token.SessionID,
		TokenHash: token.TokenHash,
		ExpiresAt: token.ExpiresAt,
	})
	if err != nil {
		return database.TranslateError(err)
	}
	token.ID = row.ID
	token.SessionID = row.SessionID
	return nil
}

func (r *PostgresRepository) GetRefreshTokenByHash(ctx context.Context, tokenHash string) (*RefreshToken, error) {
	row, err := r.queries.GetRefreshTokenByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrRefreshTokenNotFound
		}
		return nil, database.TranslateError(err)
	}
	token := &RefreshToken{
		ID:        row.ID,
		UserID:    row.UserID,
		SessionID: row.SessionID,
		TokenHash: row.TokenHash,
		ExpiresAt: row.ExpiresAt,
	}
	if row.RevokedAt.Valid {
		revokedAt := row.RevokedAt.Time
		token.RevokedAt = &revokedAt
	}
	return token, nil
}

func (r *PostgresRepository) RevokeRefreshToken(ctx context.Context, id int64) error {
	if _, err := r.queries.RevokeRefreshToken(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrRefreshTokenNotFound
		}
		return database.TranslateError(err)
	}
	return nil
}

func (r *PostgresRepository) RevokeUserRefreshTokens(ctx context.Context, userID int64) error {
	return database.TranslateError(r.queries.RevokeUserRefreshTokens(ctx, userID))
}

func (r *PostgresRepository) RevokeSessionRefreshTokens(ctx context.Context, sessionID uuid.UUID) error {
	return database.TranslateError(r.queries.RevokeSessionRefreshTokens(ctx, sessionID))
}

func (r *PostgresRepository) CreateUser(ctx context.Context, user *User) error {
	row, err := r.queries.CreateUser(ctx, sqlcgen.CreateUserParams{
		Email:        database.NullableString(user.Email),
		Mobile:       user.Mobile,
		PasswordHash: user.PasswordHash,
	})
	if err != nil {
		return database.TranslateError(err)
	}
	user.ID = row.ID
	user.IsActive = row.IsActive
	user.VerifiedAt = database.FromTimestamptz(row.VerifiedAt)
	if row.VerifiedVia != nil {
		via := string(*row.VerifiedVia)
		user.VerifiedVia = &via
	}
	user.VerifiedBy = row.VerifiedBy
	return nil
}

func (r *PostgresRepository) CreateVolunteer(ctx context.Context, userID int64) error {
	// INSERT ... RETURNING never yields ErrNoRows; a missing user surfaces
	// as a foreign-key violation via TranslateError.
	if _, err := r.queries.CreateVolunteer(ctx, userID); err != nil {
		return database.TranslateError(err)
	}
	return nil
}

func (r *PostgresRepository) CreateEmailVerificationToken(ctx context.Context, userID int64, email string, tokenHash string, expiresAt time.Time) error {
	_, err := r.queries.CreateEmailVerificationToken(ctx, sqlcgen.CreateEmailVerificationTokenParams{
		UserID:    &userID,
		Email:     email,
		Purpose:   sqlcgen.EmailVerificationPurposeRegistration,
		TokenHash: tokenHash,
		ExpiresAt: expiresAt,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "email_verification_tokens_token_hash_key" {
			return ErrEmailVerificationTokenConflict
		}
	}
	return database.TranslateError(err)
}

func (r *PostgresRepository) CountEmailVerificationTokensSince(ctx context.Context, userID int64, email string, since time.Time) (int64, error) {
	count, err := r.queries.CountEmailVerificationTokensSince(ctx, sqlcgen.CountEmailVerificationTokensSinceParams{
		UserID:    &userID,
		Email:     email,
		Purpose:   sqlcgen.EmailVerificationPurposeRegistration,
		CreatedAt: since,
	})
	if err != nil {
		return 0, database.TranslateError(err)
	}
	return count, nil
}

func (r *PostgresRepository) GetLatestActiveEmailVerificationToken(ctx context.Context, userID int64, email string) (*EmailVerificationToken, error) {
	row, err := r.queries.GetLatestActiveEmailVerificationToken(ctx, sqlcgen.GetLatestActiveEmailVerificationTokenParams{
		UserID:  &userID,
		Email:   email,
		Purpose: sqlcgen.EmailVerificationPurposeRegistration,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrEmailVerificationTokenNotFound
		}
		return nil, database.TranslateError(err)
	}
	return emailVerificationTokenFromRow(row), nil
}

func (r *PostgresRepository) GetLatestEmailVerificationToken(ctx context.Context, userID int64, email string) (*EmailVerificationToken, error) {
	row, err := r.queries.GetLatestEmailVerificationToken(ctx, sqlcgen.GetLatestEmailVerificationTokenParams{
		UserID:  &userID,
		Email:   email,
		Purpose: sqlcgen.EmailVerificationPurposeRegistration,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrEmailVerificationTokenNotFound
		}
		return nil, database.TranslateError(err)
	}
	return emailVerificationTokenFromRow(row), nil
}

func (r *PostgresRepository) InvalidateEmailVerificationTokens(ctx context.Context, userID int64, email string) error {
	err := r.queries.InvalidateEmailVerificationTokens(ctx, sqlcgen.InvalidateEmailVerificationTokensParams{
		UserID:  &userID,
		Email:   email,
		Purpose: sqlcgen.EmailVerificationPurposeRegistration,
	})
	return database.TranslateError(err)
}

// RecordFailedEmailVerificationAttempt increments the token's attempt
// counter and burns it (sets used_at) once the count reaches
// maxVerificationAttempts, all in one atomic update.
func (r *PostgresRepository) RecordFailedEmailVerificationAttempt(ctx context.Context, tokenID int64) error {
	_, err := r.queries.RecordFailedEmailVerificationAttempt(ctx, sqlcgen.RecordFailedEmailVerificationAttemptParams{
		ID:       tokenID,
		Attempts: maxVerificationAttempts,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrEmailVerificationTokenNotFound
		}
		return database.TranslateError(err)
	}
	return nil
}

func (r *PostgresRepository) UseEmailVerificationToken(ctx context.Context, tokenID int64) error {
	_, err := r.queries.UseEmailVerificationToken(ctx, sqlcgen.UseEmailVerificationTokenParams{
		ID:      tokenID,
		Purpose: sqlcgen.EmailVerificationPurposeRegistration,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrEmailVerificationTokenNotFound
		}
		return database.TranslateError(err)
	}
	return nil
}

// MarkUserVerified stamps the account verified via email. First
// verification wins (the SQL is conditional on verified_at IS NULL), so an
// already-verified user surfaces as ErrUserAlreadyVerified.
func (r *PostgresRepository) MarkUserVerified(ctx context.Context, userID int64) (*User, error) {
	via := sqlcgen.UserVerifiedViaEmail
	row, err := r.queries.MarkUserVerified(ctx, sqlcgen.MarkUserVerifiedParams{
		ID:          userID,
		VerifiedVia: &via,
		VerifiedBy:  nil,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserAlreadyVerified
		}
		return nil, database.TranslateError(err)
	}
	return userFromRow(row), nil
}

func emailVerificationTokenFromRow(row sqlcgen.EmailVerificationToken) *EmailVerificationToken {
	return &EmailVerificationToken{
		ID:        row.ID,
		UserID:    row.UserID,
		Email:     row.Email,
		TokenHash: row.TokenHash,
		ExpiresAt: row.ExpiresAt,
		UsedAt:    database.FromTimestamptz(row.UsedAt),
		Attempts:  row.Attempts,
		CreatedAt: row.CreatedAt,
	}
}

func userFromRow(row sqlcgen.User) *User {
	user := &User{
		ID:           row.ID,
		Email:        database.TextValue(row.Email),
		Mobile:       row.Mobile,
		PasswordHash: row.PasswordHash,
		IsActive:     row.IsActive,
	}
	user.DeletedAt = database.FromTimestamptz(row.DeletedAt)
	user.VerifiedAt = database.FromTimestamptz(row.VerifiedAt)
	if row.VerifiedVia != nil {
		via := string(*row.VerifiedVia)
		user.VerifiedVia = &via
	}
	user.VerifiedBy = row.VerifiedBy
	return user
}
