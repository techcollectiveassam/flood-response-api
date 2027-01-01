package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Load requires JWT_SECRET and OTP_SECRET; set defaults so unrelated env
// tests stay focused.
func TestMain(m *testing.M) {
	os.Setenv("JWT_SECRET", "test-secret-for-config-tests-0123456789")
	os.Setenv("OTP_SECRET", "test-otp-secret-for-config-tests-0123456789")
	os.Exit(m.Run())
}

func TestLoadUsesDatabaseDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("DATABASE_DRIVER", "")
	t.Setenv("DATABASE_MAX_OPEN_CONNS", "")
	t.Setenv("DATABASE_MAX_IDLE_CONNS", "")
	t.Setenv("DATABASE_CONN_MAX_LIFETIME", "")
	t.Setenv("DATABASE_CONN_MAX_IDLE_TIME", "")
	t.Setenv("DATABASE_CONNECT_TIMEOUT", "")

	configuration, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if configuration.Database.Driver != "postgres" {
		t.Errorf("Driver = %q, want postgres", configuration.Database.Driver)
	}
	if configuration.Database.MaxOpenConns != 10 {
		t.Errorf("MaxOpenConns = %d, want 10", configuration.Database.MaxOpenConns)
	}
	if configuration.Database.MaxIdleConns != 5 {
		t.Errorf("MaxIdleConns = %d, want 5", configuration.Database.MaxIdleConns)
	}
	if configuration.Database.ConnMaxLifetime != 30*time.Minute {
		t.Errorf("ConnMaxLifetime = %s, want 30m", configuration.Database.ConnMaxLifetime)
	}
	if configuration.Database.ConnMaxIdleTime != 5*time.Minute {
		t.Errorf("ConnMaxIdleTime = %s, want 5m", configuration.Database.ConnMaxIdleTime)
	}
	if configuration.Database.ConnectTimeout != 5*time.Second {
		t.Errorf("ConnectTimeout = %s, want 5s", configuration.Database.ConnectTimeout)
	}
	if configuration.Pagination.DefaultPage != 1 {
		t.Errorf("DefaultPage = %d, want 1", configuration.Pagination.DefaultPage)
	}
	if configuration.Pagination.DefaultLimit != 20 {
		t.Errorf("DefaultLimit = %d, want 20", configuration.Pagination.DefaultLimit)
	}
	if configuration.Pagination.MaxLimit != 100 {
		t.Errorf("MaxLimit = %d, want 100", configuration.Pagination.MaxLimit)
	}
}

func TestLoadRejectsInvalidDatabasePoolSize(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("DATABASE_MAX_OPEN_CONNS", "invalid")

	_, err := Load()
	if err == nil {
		t.Fatal("Load() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "DATABASE_MAX_OPEN_CONNS") {
		t.Errorf("Load() error = %q, want DATABASE_MAX_OPEN_CONNS", err)
	}
}

func TestLoadUsesSosDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("SOS_DUPLICATE_RADIUS_METERS", "")

	configuration, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if configuration.Sos.DuplicateRadiusMeters != 100 {
		t.Errorf("DuplicateRadiusMeters = %g, want 100", configuration.Sos.DuplicateRadiusMeters)
	}
}

func TestLoadReadsSosRadius(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("SOS_DUPLICATE_RADIUS_METERS", "250")

	configuration, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if configuration.Sos.DuplicateRadiusMeters != 250 {
		t.Errorf("DuplicateRadiusMeters = %g, want 250", configuration.Sos.DuplicateRadiusMeters)
	}
}

func TestLoadRejectsInvalidSosRadius(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("SOS_DUPLICATE_RADIUS_METERS", "invalid")

	_, err := Load()
	if err == nil {
		t.Fatal("Load() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "SOS_DUPLICATE_RADIUS_METERS") {
		t.Errorf("Load() error = %q, want SOS_DUPLICATE_RADIUS_METERS", err)
	}
}

func TestLoadRejectsMaxLimitBelowDefaultLimit(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("PAGINATION_DEFAULT_LIMIT", "50")
	t.Setenv("PAGINATION_MAX_LIMIT", "25")

	_, err := Load()
	if err == nil {
		t.Fatal("Load() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "PAGINATION_MAX_LIMIT") {
		t.Errorf("Load() error = %q, want PAGINATION_MAX_LIMIT", err)
	}
}

func TestLoadCorsDefaultsToNoOrigins(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")

	configuration, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if len(configuration.Cors.AllowedOrigins) != 0 {
		t.Errorf("AllowedOrigins = %v, want none", configuration.Cors.AllowedOrigins)
	}
}

func TestLoadReadsCorsAllowedOrigins(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("CORS_ALLOWED_ORIGINS", " https://app.example.org, https://admin.example.org ,,")

	configuration, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	want := []string{"https://app.example.org", "https://admin.example.org"}
	if len(configuration.Cors.AllowedOrigins) != len(want) {
		t.Fatalf("AllowedOrigins = %v, want %v", configuration.Cors.AllowedOrigins, want)
	}
	for i := range want {
		if configuration.Cors.AllowedOrigins[i] != want[i] {
			t.Errorf("AllowedOrigins[%d] = %q, want %q", i, configuration.Cors.AllowedOrigins[i], want[i])
		}
	}
}

func TestLoadRequiresJWTSecret(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("JWT_SECRET", "")

	_, err := Load()
	if err == nil {
		t.Fatal("Load() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "JWT_SECRET") {
		t.Errorf("Load() error = %q, want it to mention JWT_SECRET", err)
	}
}

func TestLoadUsesAuthDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("JWT_SECRET", "config-test-jwt-secret-value-0123")
	t.Setenv("OTP_SECRET", "config-test-otp-secret-value-0123456789")
	t.Setenv("APP_ENV", "")
	t.Setenv("ACCESS_TOKEN_TTL", "")
	t.Setenv("REFRESH_TOKEN_TTL", "")
	t.Setenv("MAILER_TYPE", "")
	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_PORT", "")
	t.Setenv("SMTP_FROM", "")

	configuration, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if configuration.Auth.JWTSecret != "config-test-jwt-secret-value-0123" {
		t.Errorf("Auth.JWTSecret = %q, want the JWT_SECRET value", configuration.Auth.JWTSecret)
	}
	if configuration.Auth.OTPSecret != "config-test-otp-secret-value-0123456789" {
		t.Errorf("Auth.OTPSecret = %q, want the OTP_SECRET value", configuration.Auth.OTPSecret)
	}
	if configuration.Auth.AccessTokenTTL != 15*time.Minute {
		t.Errorf("Auth.AccessTokenTTL = %s, want 15m", configuration.Auth.AccessTokenTTL)
	}
	if configuration.Auth.RefreshTokenTTL != 7*24*time.Hour {
		t.Errorf("Auth.RefreshTokenTTL = %s, want 168h", configuration.Auth.RefreshTokenTTL)
	}
	if configuration.Auth.SecureCookies {
		t.Error("Auth.SecureCookies = true, want false in development")
	}
	if configuration.Mailer.Host != "" || configuration.Mailer.Port != 587 {
		t.Errorf("Mailer = %q/%d, want empty host and port 587 by default", configuration.Mailer.Host, configuration.Mailer.Port)
	}
	if configuration.Mailer.From != "no-reply@flood-response-api" {
		t.Errorf("Mailer.From = %q, want local default", configuration.Mailer.From)
	}
	if configuration.Mailer.Type != "logging" {
		t.Errorf("Mailer.Type = %q, want logging by default", configuration.Mailer.Type)
	}
}

func TestLoadReadsAccessTokenTTL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("ACCESS_TOKEN_TTL", "5m")

	configuration, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if configuration.Auth.AccessTokenTTL != 5*time.Minute {
		t.Errorf("Auth.AccessTokenTTL = %s, want 5m", configuration.Auth.AccessTokenTTL)
	}
}

func TestLoadReadsRefreshTokenTTLAndSecureCookies(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("APP_ENV", "production")
	t.Setenv("REFRESH_TOKEN_TTL", "48h")
	t.Setenv("MAILER_TYPE", " SMTP ")
	t.Setenv("SMTP_HOST", "smtp.example.org")
	t.Setenv("SMTP_PORT", "2525")
	t.Setenv("SMTP_USERNAME", "mailer")
	t.Setenv("SMTP_PASSWORD", "s3cret")
	t.Setenv("SMTP_FROM", " flood@example.org ")

	configuration, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if configuration.Auth.RefreshTokenTTL != 48*time.Hour {
		t.Errorf("Auth.RefreshTokenTTL = %s, want 48h", configuration.Auth.RefreshTokenTTL)
	}
	if !configuration.Auth.SecureCookies {
		t.Error("Auth.SecureCookies = false, want true outside development")
	}
	if configuration.Mailer.Type != "smtp" {
		t.Errorf("Mailer.Type = %q, want smtp (from trimmed/lowercased MAILER_TYPE)", configuration.Mailer.Type)
	}
	if configuration.Mailer.Host != "smtp.example.org" || configuration.Mailer.Port != 2525 || configuration.Mailer.Username != "mailer" || configuration.Mailer.Password != "s3cret" || configuration.Mailer.From != "flood@example.org" {
		t.Errorf("Mailer = %q/%d/%q/%q/%q, want smtp.example.org/2525/mailer/s3cret/flood@example.org (from trimmed)", configuration.Mailer.Host, configuration.Mailer.Port, configuration.Mailer.Username, configuration.Mailer.Password, configuration.Mailer.From)
	}
}

func TestLoadAllowsSMTPPlaintextOnlyInDevelopment(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("APP_ENV", "development")
	t.Setenv("MAILER_TYPE", "smtp")
	t.Setenv("SMTP_HOST", "mailpit")
	t.Setenv("SMTP_FROM", "flood@example.org")
	t.Setenv("SMTP_ALLOW_PLAINTEXT", "true")

	configuration, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if !configuration.Mailer.AllowPlaintext {
		t.Error("Mailer.AllowPlaintext = false, want true in development")
	}

	t.Setenv("APP_ENV", "production")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "SMTP_ALLOW_PLAINTEXT") {
		t.Fatalf("Load() with SMTP_ALLOW_PLAINTEXT in production error = %v, want SMTP_ALLOW_PLAINTEXT error", err)
	}
}

func TestLoadRejectsInvalidSMTPPort(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")

	for _, port := range []string{"0", "not-a-port", "70000"} {
		t.Setenv("SMTP_PORT", port)
		_, err := Load()
		if err == nil {
			t.Fatalf("Load() with SMTP_PORT=%q error = nil, want an error", port)
		}
		if !strings.Contains(err.Error(), "SMTP_PORT") {
			t.Errorf("Load() error = %q, want it to mention SMTP_PORT", err)
		}
	}
}

func TestLoadRejectsInvalidRefreshTokenTTL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")

	for _, ttl := range []string{"0s", "500ms", "not-a-duration"} {
		t.Setenv("REFRESH_TOKEN_TTL", ttl)
		_, err := Load()
		if err == nil {
			t.Fatalf("Load() with REFRESH_TOKEN_TTL=%q error = nil, want an error", ttl)
		}
		if !strings.Contains(err.Error(), "REFRESH_TOKEN_TTL") {
			t.Errorf("Load() error = %q, want it to mention REFRESH_TOKEN_TTL", err)
		}
	}
}

func TestLoadReadsOTPSecret(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("JWT_SECRET", "config-test-jwt-secret-value-0123")

	for _, raw := range []string{"", "   "} {
		t.Setenv("OTP_SECRET", raw)
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "OTP_SECRET") {
			t.Fatalf("Load() with OTP_SECRET=%q error = %v, want OTP_SECRET error", raw, err)
		}
	}

	t.Setenv("OTP_SECRET", "distinct-otp-secret-value-for-tests-0123456789")
	configuration, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if configuration.Auth.OTPSecret != "distinct-otp-secret-value-for-tests-0123456789" {
		t.Errorf("Auth.OTPSecret = %q, want the OTP_SECRET value", configuration.Auth.OTPSecret)
	}

	t.Setenv("OTP_SECRET", "short")
	_, err = Load()
	if err == nil || !strings.Contains(err.Error(), "OTP_SECRET") {
		t.Fatalf("Load() with short OTP_SECRET error = %v, want OTP_SECRET error", err)
	}
}

func TestLoadRejectsShortOrWhitespaceJWTSecret(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")

	for _, secret := range []string{"   ", "short"} {
		t.Setenv("JWT_SECRET", secret)
		_, err := Load()
		if err == nil {
			t.Fatalf("Load() with JWT_SECRET=%q error = nil, want an error", secret)
		}
		if !strings.Contains(err.Error(), "JWT_SECRET") {
			t.Errorf("Load() error = %q, want it to mention JWT_SECRET", err)
		}
	}
}

func TestLoadRejectsInvalidAccessTokenTTL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")

	for _, ttl := range []string{"0s", "500ms"} {
		t.Setenv("ACCESS_TOKEN_TTL", ttl)
		_, err := Load()
		if err == nil {
			t.Fatalf("Load() with ACCESS_TOKEN_TTL=%q error = nil, want an error", ttl)
		}
		if !strings.Contains(err.Error(), "ACCESS_TOKEN_TTL") {
			t.Errorf("Load() error = %q, want it to mention ACCESS_TOKEN_TTL", err)
		}
	}
}

func TestLoadRejectsInvalidMailerType(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")

	for _, mailerType := range []string{"file", "logg"} {
		t.Setenv("MAILER_TYPE", mailerType)
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "MAILER_TYPE") {
			t.Fatalf("Load() with MAILER_TYPE=%q error = %v, want MAILER_TYPE error", mailerType, err)
		}
	}
}

func TestLoadRejectsMissingSMTPOutsideDevelopment(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://user:password@db:5432/flood_response?sslmode=disable")
	t.Setenv("APP_ENV", "production")
	t.Setenv("MAILER_TYPE", "smtp")

	t.Setenv("SMTP_HOST", "")
	t.Setenv("SMTP_FROM", "flood@example.org")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "SMTP_HOST") {
		t.Fatalf("Load() without SMTP_HOST in production error = %v, want SMTP_HOST error", err)
	}

	t.Setenv("SMTP_HOST", "smtp.example.org")
	t.Setenv("SMTP_FROM", "  ")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "SMTP_FROM") {
		t.Fatalf("Load() without SMTP_FROM in production error = %v, want SMTP_FROM error", err)
	}

	t.Setenv("MAILER_TYPE", "logging")
	t.Setenv("SMTP_FROM", "flood@example.org")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "MAILER_TYPE") {
		t.Fatalf("Load() with MAILER_TYPE=logging in production error = %v, want MAILER_TYPE error", err)
	}
}
