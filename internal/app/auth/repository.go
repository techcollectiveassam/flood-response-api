package auth

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database/sqlcgen"
)

var ErrUserNotFound = apperror.NotFound("user_not_found", "user not found")

type Repository interface {
	GetUserByEmail(ctx context.Context, email string) (*User, error)
	GetUserByMobile(ctx context.Context, mobile string) (*User, error)
}

type PostgresRepository struct {
	queries *sqlcgen.Queries
}

func NewRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{queries: sqlcgen.New(pool)}
}

func (r *PostgresRepository) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	row, err := r.queries.GetUserByEmail(ctx, email)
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

func userFromRow(row sqlcgen.User) *User {
	user := &User{
		ID:           row.ID,
		Email:        row.Email,
		Mobile:       row.Mobile,
		PasswordHash: row.PasswordHash,
		IsActive:     row.IsActive,
	}
	if row.DeletedAt.Valid {
		deletedAt := row.DeletedAt.Time
		user.DeletedAt = &deletedAt
	}
	if row.EmailVerifiedAt.Valid {
		verifiedAt := row.EmailVerifiedAt.Time
		user.EmailVerifiedAt = &verifiedAt
	}
	return user
}
