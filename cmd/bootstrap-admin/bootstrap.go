package main

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database/sqlcgen"
)

const minPasswordLength = 12

var errAlreadyBootstrapped = errors.New("tenant superuser already exists; bootstrap already done")

type querier interface {
	ExistsTenantSuperuser(ctx context.Context) (bool, error)
	GetRoleByNameAndScope(ctx context.Context, arg sqlcgen.GetRoleByNameAndScopeParams) (sqlcgen.Role, error)
	CreateUser(ctx context.Context, arg sqlcgen.CreateUserParams) (sqlcgen.User, error)
	CreateTenantMember(ctx context.Context, arg sqlcgen.CreateTenantMemberParams) (sqlcgen.TenantMember, error)
}

// bootstrap creates the single tenant superuser. q must be transactional
// (see main) so a failure cannot leave a user without its membership. The
// superuser's email is treated as verified by construction: an operator with
// shell/DB access created the account deliberately (login increment must
// honor this rather than requiring a verification token for this user).
func bootstrap(ctx context.Context, q querier, email, mobile, password string) (sqlcgen.User, error) {
	email, mobile, err := normalizeBootstrapInput(email, mobile)
	if err != nil {
		return sqlcgen.User{}, err
	}
	if len(password) < minPasswordLength || strings.TrimSpace(password) == "" {
		return sqlcgen.User{}, fmt.Errorf("password must be at least %d characters and not all whitespace", minPasswordLength)
	}

	exists, err := q.ExistsTenantSuperuser(ctx)
	if err != nil {
		return sqlcgen.User{}, fmt.Errorf("check existing tenant superuser: %w", err)
	}
	if exists {
		return sqlcgen.User{}, errAlreadyBootstrapped
	}

	role, err := q.GetRoleByNameAndScope(ctx, sqlcgen.GetRoleByNameAndScopeParams{
		Name:  "tenant_superuser",
		Scope: sqlcgen.RoleScopeTenant,
	})
	if err != nil {
		return sqlcgen.User{}, fmt.Errorf("find tenant_superuser role (have migrations run?): %w", err)
	}

	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		return sqlcgen.User{}, fmt.Errorf("hash password: %w", err)
	}

	user, err := q.CreateUser(ctx, sqlcgen.CreateUserParams{
		Email:        email,
		Mobile:       mobile,
		PasswordHash: passwordHash,
	})
	if err != nil {
		return sqlcgen.User{}, fmt.Errorf("create user: %w", err)
	}

	if _, err := q.CreateTenantMember(ctx, sqlcgen.CreateTenantMemberParams{
		UserID: user.ID,
		RoleID: role.ID,
	}); err != nil {
		// Concurrent runs can both pass the exists check; the DB trigger
		// rejects the loser with 23505. Report it like a sequential re-run.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return sqlcgen.User{}, errAlreadyBootstrapped
		}
		return sqlcgen.User{}, fmt.Errorf("create tenant member: %w", err)
	}

	return user, nil
}

// Column limits mirror users.email VARCHAR(255) / users.mobile VARCHAR(20).
// Email is lowercased because login lookups (GetUserByEmail) are
// case-sensitive; every later increment must normalize the same way.
func normalizeBootstrapInput(email, mobile string) (string, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if len(email) == 0 || len(email) > 255 {
		return "", "", fmt.Errorf("email is required and must be at most 255 characters")
	}
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		return "", "", fmt.Errorf("email is not a valid email address")
	}

	mobile = strings.TrimSpace(mobile)
	if len(mobile) == 0 || len(mobile) > 20 {
		return "", "", fmt.Errorf("mobile is required and must be at most 20 characters")
	}

	return email, mobile, nil
}
