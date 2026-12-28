package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database/sqlcgen"
)

type fakeQuerier struct {
	exists        bool
	existsErr     error
	roleErr       error
	createUserErr error
	memberErr     error

	userParams   sqlcgen.CreateUserParams
	memberParams sqlcgen.CreateTenantMemberParams
	userCreated  bool
	memberCalled bool
	existsCalled bool
}

func (f *fakeQuerier) ExistsTenantSuperuser(_ context.Context) (bool, error) {
	f.existsCalled = true
	return f.exists, f.existsErr
}

func (f *fakeQuerier) GetRoleByNameAndScope(_ context.Context, arg sqlcgen.GetRoleByNameAndScopeParams) (sqlcgen.Role, error) {
	if f.roleErr != nil {
		return sqlcgen.Role{}, f.roleErr
	}
	return sqlcgen.Role{ID: 1, Name: arg.Name, Scope: arg.Scope}, nil
}

func (f *fakeQuerier) CreateUser(_ context.Context, arg sqlcgen.CreateUserParams) (sqlcgen.User, error) {
	if f.createUserErr != nil {
		return sqlcgen.User{}, f.createUserErr
	}
	f.userParams = arg
	f.userCreated = true
	return sqlcgen.User{ID: 99, Email: arg.Email, Mobile: arg.Mobile, PasswordHash: arg.PasswordHash}, nil
}

func (f *fakeQuerier) CreateTenantMember(_ context.Context, arg sqlcgen.CreateTenantMemberParams) (sqlcgen.TenantMember, error) {
	if f.memberErr != nil {
		return sqlcgen.TenantMember{}, f.memberErr
	}
	f.memberParams = arg
	f.memberCalled = true
	return sqlcgen.TenantMember{UserID: arg.UserID, RoleID: arg.RoleID}, nil
}

func TestBootstrapCreatesSuperuser(t *testing.T) {
	fake := &fakeQuerier{}

	user, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3cret-password")
	require.NoError(t, err)

	assert.Equal(t, int64(99), user.ID)
	assert.Equal(t, "admin@example.org", fake.userParams.Email)
	assert.Equal(t, "9876543210", fake.userParams.Mobile)
	assert.NotEqual(t, "s3cret-password", fake.userParams.PasswordHash)
	assert.True(t, auth.VerifyPassword(fake.userParams.PasswordHash, "s3cret-password"))
	assert.True(t, fake.memberCalled)
	assert.Equal(t, int64(99), fake.memberParams.UserID)
	assert.Equal(t, int64(1), fake.memberParams.RoleID)
}

func TestBootstrapRefusesSecondRun(t *testing.T) {
	fake := &fakeQuerier{exists: true}

	_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3cret-password")
	require.ErrorIs(t, err, errAlreadyBootstrapped)
	assert.False(t, fake.userCreated)
	assert.False(t, fake.memberCalled)
}

func TestBootstrapFailsWhenRoleMissing(t *testing.T) {
	fake := &fakeQuerier{roleErr: errors.New("no rows")}

	_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3cret-password")
	require.Error(t, err)
	assert.False(t, fake.userCreated)
}

func TestBootstrapRejectsEmptyPassword(t *testing.T) {
	fake := &fakeQuerier{}

	_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "")
	require.Error(t, err)
	assert.False(t, fake.userCreated)
}

func TestBootstrapNormalizesEmailAndMobile(t *testing.T) {
	fake := &fakeQuerier{}

	_, err := bootstrap(context.Background(), fake, "  Admin@Example.ORG ", " 9876543210 ", "s3cret-password")
	require.NoError(t, err)
	assert.Equal(t, "admin@example.org", fake.userParams.Email)
	assert.Equal(t, "9876543210", fake.userParams.Mobile)
}

// Validation must fail before any DB query runs.
func TestBootstrapValidation(t *testing.T) {
	cases := map[string]struct {
		email, mobile, password string
	}{
		"invalid email":     {"not-an-email", "9876543210", "s3cret-password"},
		"email over 255":    {strings.Repeat("a", 245) + "@example.org", "9876543210", "s3cret-password"},
		"mobile over 20":    {"admin@example.org", "123456789012345678901", "s3cret-password"},
		"short password":    {"admin@example.org", "9876543210", "short-pw"},
		"whitespace passwd": {"admin@example.org", "9876543210", strings.Repeat(" ", 12)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &fakeQuerier{}
			_, err := bootstrap(context.Background(), fake, tc.email, tc.mobile, tc.password)
			require.Error(t, err)
			assert.False(t, fake.existsCalled)
			assert.False(t, fake.userCreated)
		})
	}
}

func TestBootstrapPropagatesQuerierErrors(t *testing.T) {
	ok := func() (*fakeQuerier, string, string, string) {
		return &fakeQuerier{}, "admin@example.org", "9876543210", "s3cret-password"
	}

	fake, email, mobile, password := ok()
	fake.existsErr = errors.New("db down")
	_, err := bootstrap(context.Background(), fake, email, mobile, password)
	require.ErrorContains(t, err, "check existing tenant superuser")
	assert.False(t, fake.userCreated)

	fake, email, mobile, password = ok()
	fake.createUserErr = errors.New("insert failed")
	_, err = bootstrap(context.Background(), fake, email, mobile, password)
	require.ErrorContains(t, err, "create user")
	assert.False(t, fake.memberCalled)

	fake, email, mobile, password = ok()
	fake.memberErr = errors.New("insert failed")
	_, err = bootstrap(context.Background(), fake, email, mobile, password)
	require.ErrorContains(t, err, "create tenant member")
	assert.False(t, errors.Is(err, errAlreadyBootstrapped))
}

func TestBootstrapMapsUniqueViolationToAlreadyBootstrapped(t *testing.T) {
	fake := &fakeQuerier{memberErr: &pgconn.PgError{Code: "23505"}}

	_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3cret-password")
	require.ErrorIs(t, err, errAlreadyBootstrapped)
}
