package auth

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database/sqlcgen"
)

var (
	ErrUserNotFound         = apperror.NotFound("user_not_found", "user not found")
	ErrRefreshTokenNotFound = apperror.NotFound("refresh_token_not_found", "refresh token not found")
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
	return database.TranslateError(err)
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
