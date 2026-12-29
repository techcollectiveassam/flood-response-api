package main

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database/sqlcgen"
)

const minPasswordLength = 12

// maxPasswordLength mirrors the login DTO limit (internal/app/auth):
// passwords longer than this could never authenticate over HTTP.
const maxPasswordLength = 1024

// TenantMeta is the single tenant's descriptive/contact details, stored in
// the tenants table. Contact fields are optional (empty means NULL); they
// are the tenant's public contacts, distinct from members' personal contacts.
type TenantMeta struct {
	Name         string
	Description  string
	ContactEmail string
	ContactNo    string
}

var errAlreadyBootstrapped = errors.New("tenant superuser already exists; bootstrap already done")

type querier interface {
	ExistsTenantSuperuser(ctx context.Context) (bool, error)
	GetRoleByNameAndScope(ctx context.Context, arg sqlcgen.GetRoleByNameAndScopeParams) (sqlcgen.Role, error)
	CreateUser(ctx context.Context, arg sqlcgen.CreateUserParams) (sqlcgen.User, error)
	UpdateUserEmailVerifiedAt(ctx context.Context, id int64) (sqlcgen.User, error)
	CreateTenantMember(ctx context.Context, arg sqlcgen.CreateTenantMemberParams) (sqlcgen.TenantMember, error)
	CreateTenant(ctx context.Context, arg sqlcgen.CreateTenantParams) (sqlcgen.Tenant, error)
}

// bootstrap creates the single tenant superuser. q must be transactional
// (see main) so a failure cannot leave a user without its membership. The
// superuser's email is marked verified below: an operator with shell/DB
// access created the account deliberately.
func bootstrap(ctx context.Context, q querier, email, mobile, password string, tenant TenantMeta) (sqlcgen.User, error) {
	email, mobile, err := normalizeBootstrapInput(email, mobile)
	if err != nil {
		return sqlcgen.User{}, err
	}
	tenantParams, err := normalizeTenantMeta(tenant)
	if err != nil {
		return sqlcgen.User{}, err
	}
	passwordRunes := utf8.RuneCountInString(password)
	if passwordRunes < minPasswordLength || passwordRunes > maxPasswordLength || strings.TrimSpace(password) == "" {
		return sqlcgen.User{}, fmt.Errorf("password must be between %d and %d characters and not all whitespace", minPasswordLength, maxPasswordLength)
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

	if _, err := q.CreateTenant(ctx, tenantParams); err != nil {
		return sqlcgen.User{}, fmt.Errorf("create tenant: %w", err)
	}

	user, err := q.CreateUser(ctx, sqlcgen.CreateUserParams{
		Email:        email,
		Mobile:       mobile,
		PasswordHash: passwordHash,
	})
	if err != nil {
		return sqlcgen.User{}, fmt.Errorf("create user: %w", err)
	}

	user, err = q.UpdateUserEmailVerifiedAt(ctx, user.ID)
	if err != nil {
		return sqlcgen.User{}, fmt.Errorf("mark superuser email verified: %w", err)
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
	if utf8.RuneCountInString(email) == 0 || utf8.RuneCountInString(email) > 255 {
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

// Column limits mirror the tenants table (name/contact_email VARCHAR(255),
// contact_no VARCHAR(32)). Optional fields become NULL when empty.
func normalizeTenantMeta(meta TenantMeta) (sqlcgen.CreateTenantParams, error) {
	name := strings.TrimSpace(meta.Name)
	if utf8.RuneCountInString(name) == 0 || utf8.RuneCountInString(name) > 255 {
		return sqlcgen.CreateTenantParams{}, fmt.Errorf("tenant name is required and must be at most 255 characters")
	}

	params := sqlcgen.CreateTenantParams{Name: name}
	if description := strings.TrimSpace(meta.Description); description != "" {
		params.Description = &description
	}
	if contactEmail := strings.ToLower(strings.TrimSpace(meta.ContactEmail)); contactEmail != "" {
		if utf8.RuneCountInString(contactEmail) > 255 {
			return sqlcgen.CreateTenantParams{}, fmt.Errorf("tenant contact email must be at most 255 characters")
		}
		if addr, err := mail.ParseAddress(contactEmail); err != nil || addr.Address != contactEmail {
			return sqlcgen.CreateTenantParams{}, fmt.Errorf("tenant contact email is not a valid email address")
		}
		params.ContactEmail = &contactEmail
	}
	if contactNo := strings.TrimSpace(meta.ContactNo); contactNo != "" {
		if len(contactNo) > 32 {
			return sqlcgen.CreateTenantParams{}, fmt.Errorf("tenant contact number must be at most 32 characters")
		}
		params.ContactNo = &contactNo
	}
	return params, nil
}
