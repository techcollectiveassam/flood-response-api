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
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database/sqlcgen"
)

var testTenantMeta = TenantMeta{Name: "Test Tenant"}

type fakeQuerier struct {
	exists        bool
	existsErr     error
	roleErr       error
	createUserErr error
	memberErr     error
	tenantErr     error
	markErr       error

	userParams    sqlcgen.CreateUserParams
	memberParams  sqlcgen.CreateTenantMemberParams
	tenantParams  sqlcgen.CreateTenantParams
	userCreated   bool
	memberCalled  bool
	tenantCreated bool
	existsCalled  bool
	markCalled    bool
	markedUserID  int64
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

func (f *fakeQuerier) MarkUserVerified(_ context.Context, arg sqlcgen.MarkUserVerifiedParams) (sqlcgen.User, error) {
	if f.markErr != nil {
		return sqlcgen.User{}, f.markErr
	}
	f.markCalled = true
	f.markedUserID = arg.ID
	verifiedEmail := "admin@example.org"
	return sqlcgen.User{ID: arg.ID, Email: &verifiedEmail}, nil
}

func (f *fakeQuerier) CreateTenantMember(_ context.Context, arg sqlcgen.CreateTenantMemberParams) (sqlcgen.TenantMember, error) {
	if f.memberErr != nil {
		return sqlcgen.TenantMember{}, f.memberErr
	}
	f.memberParams = arg
	f.memberCalled = true
	return sqlcgen.TenantMember{UserID: arg.UserID, RoleID: arg.RoleID}, nil
}

func (f *fakeQuerier) CreateTenant(_ context.Context, arg sqlcgen.CreateTenantParams) (sqlcgen.Tenant, error) {
	if f.tenantErr != nil {
		return sqlcgen.Tenant{}, f.tenantErr
	}
	f.tenantParams = arg
	f.tenantCreated = true
	return sqlcgen.Tenant{ID: 7, Name: arg.Name, Description: arg.Description, ContactEmail: arg.ContactEmail, ContactNo: arg.ContactNo}, nil
}

func TestBootstrapCreatesSuperuser(t *testing.T) {
	fake := &fakeQuerier{}
	tenantMeta := TenantMeta{
		Name:         " Test Tenant ",
		Description:  " Flood relief coordination ",
		ContactEmail: " HQ@Example.ORG ",
		ContactNo:    " 0361-2731234 ",
	}

	user, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3cret-password", tenantMeta)
	require.NoError(t, err)

	assert.Equal(t, int64(99), user.ID)
	assert.Equal(t, "admin@example.org", database.TextValue(fake.userParams.Email))
	assert.Equal(t, "9876543210", fake.userParams.Mobile)
	assert.NotEqual(t, "s3cret-password", fake.userParams.PasswordHash)
	assert.True(t, auth.VerifyPassword(fake.userParams.PasswordHash, "s3cret-password"))
	assert.True(t, fake.memberCalled)
	assert.Equal(t, int64(99), fake.memberParams.UserID)
	assert.Equal(t, int64(1), fake.memberParams.RoleID)
	assert.True(t, fake.markCalled)
	assert.Equal(t, int64(99), fake.markedUserID)
	assert.True(t, fake.tenantCreated)
	assert.Equal(t, "Test Tenant", fake.tenantParams.Name)
	require.NotNil(t, fake.tenantParams.Description)
	assert.Equal(t, "Flood relief coordination", *fake.tenantParams.Description)
	require.NotNil(t, fake.tenantParams.ContactEmail)
	assert.Equal(t, "hq@example.org", *fake.tenantParams.ContactEmail)
	require.NotNil(t, fake.tenantParams.ContactNo)
	assert.Equal(t, "0361-2731234", *fake.tenantParams.ContactNo)
}

func TestBootstrapRefusesSecondRun(t *testing.T) {
	fake := &fakeQuerier{exists: true}

	_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3cret-password", testTenantMeta)
	require.ErrorIs(t, err, errAlreadyBootstrapped)
	assert.False(t, fake.userCreated)
	assert.False(t, fake.memberCalled)
}

func TestBootstrapFailsWhenRoleMissing(t *testing.T) {
	fake := &fakeQuerier{roleErr: errors.New("no rows")}

	_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3cret-password", testTenantMeta)
	require.Error(t, err)
	assert.False(t, fake.userCreated)
}

func TestBootstrapRejectsEmptyPassword(t *testing.T) {
	fake := &fakeQuerier{}

	_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "", testTenantMeta)
	require.Error(t, err)
	assert.False(t, fake.userCreated)
}

func TestBootstrapNormalizesEmailAndMobile(t *testing.T) {
	fake := &fakeQuerier{}

	_, err := bootstrap(context.Background(), fake, "  Admin@Example.ORG ", " 9876543210 ", "s3cret-password", testTenantMeta)
	require.NoError(t, err)
	assert.Equal(t, "admin@example.org", database.TextValue(fake.userParams.Email))
	assert.Equal(t, "9876543210", fake.userParams.Mobile)
}

// Validation must fail before any DB query runs.
func TestBootstrapValidation(t *testing.T) {
	cases := map[string]struct {
		email, mobile, password string
	}{
		"invalid email":      {"not-an-email", "9876543210", "s3cret-password"},
		"email over 255":     {strings.Repeat("a", 245) + "@example.org", "9876543210", "s3cret-password"},
		"mobile over 20":     {"admin@example.org", "123456789012345678901", "s3cret-password"},
		"short password":     {"admin@example.org", "9876543210", "short-pw"},
		"whitespace passwd":  {"admin@example.org", "9876543210", strings.Repeat(" ", 12)},
		"password over 1024": {"admin@example.org", "9876543210", strings.Repeat("a", 1025)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &fakeQuerier{}
			_, err := bootstrap(context.Background(), fake, tc.email, tc.mobile, tc.password, testTenantMeta)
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
	_, err := bootstrap(context.Background(), fake, email, mobile, password, testTenantMeta)
	require.ErrorContains(t, err, "check existing tenant superuser")
	assert.False(t, fake.userCreated)

	fake, email, mobile, password = ok()
	fake.createUserErr = errors.New("insert failed")
	_, err = bootstrap(context.Background(), fake, email, mobile, password, testTenantMeta)
	require.ErrorContains(t, err, "create user")
	assert.False(t, fake.memberCalled)

	fake, email, mobile, password = ok()
	fake.memberErr = errors.New("insert failed")
	_, err = bootstrap(context.Background(), fake, email, mobile, password, testTenantMeta)
	require.ErrorContains(t, err, "create tenant member")
	assert.False(t, errors.Is(err, errAlreadyBootstrapped))

	fake, email, mobile, password = ok()
	fake.tenantErr = errors.New("insert failed")
	_, err = bootstrap(context.Background(), fake, email, mobile, password, testTenantMeta)
	require.ErrorContains(t, err, "create tenant")
	assert.False(t, fake.userCreated)

	fake, email, mobile, password = ok()
	fake.markErr = errors.New("update failed")
	_, err = bootstrap(context.Background(), fake, email, mobile, password, testTenantMeta)
	require.ErrorContains(t, err, "mark superuser verified")
	assert.False(t, fake.memberCalled)
}

func TestBootstrapMapsUniqueViolationToAlreadyBootstrapped(t *testing.T) {
	fake := &fakeQuerier{memberErr: &pgconn.PgError{Code: "23505"}}

	_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3cret-password", testTenantMeta)
	require.ErrorIs(t, err, errAlreadyBootstrapped)
}

func TestBootstrapTenantValidation(t *testing.T) {
	cases := map[string]TenantMeta{
		"empty name":             {},
		"name over 255":          {Name: strings.Repeat("a", 256)},
		"invalid contact email":  {Name: "Test Tenant", ContactEmail: "not-an-email"},
		"contact email over 255": {Name: "Test Tenant", ContactEmail: strings.Repeat("a", 245) + "@example.org"},
		"contact number over 32": {Name: "Test Tenant", ContactNo: strings.Repeat("1", 33)},
	}
	for name, meta := range cases {
		t.Run(name, func(t *testing.T) {
			fake := &fakeQuerier{}
			_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3crit-password", meta)
			require.Error(t, err)
			assert.False(t, fake.existsCalled)
			assert.False(t, fake.tenantCreated)
		})
	}
}

func TestBootstrapTenantOptionalFieldsAreNil(t *testing.T) {
	fake := &fakeQuerier{}

	_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3cret-password", TenantMeta{Name: "Test Tenant"})
	require.NoError(t, err)
	assert.True(t, fake.tenantCreated)
	assert.Nil(t, fake.tenantParams.Description)
	assert.Nil(t, fake.tenantParams.ContactEmail)
	assert.Nil(t, fake.tenantParams.ContactNo)
}

func TestBootstrapTenantNameCountsRunes(t *testing.T) {
	fake := &fakeQuerier{}
	name := strings.Repeat("ক", 100) // 100 runes, 300 bytes — within VARCHAR(255)

	_, err := bootstrap(context.Background(), fake, "admin@example.org", "9876543210", "s3cret-password", TenantMeta{Name: name})
	require.NoError(t, err)
	assert.Equal(t, name, fake.tenantParams.Name)
}
