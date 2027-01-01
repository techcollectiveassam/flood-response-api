package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Environment string
	Port        string
	Database    DatabaseConfig
	Logger      LoggerConfig
	Pagination  PaginationConfig
	Sos         SosConfig
	Cors        CorsConfig
	Auth        AuthConfig
	Mailer      MailerConfig
}

type CorsConfig struct {
	AllowedOrigins []string
}

type AuthConfig struct {
	JWTSecret       string
	OTPSecret       string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	SecureCookies   bool
}

// MailerType selects how outgoing email is delivered (MAILER_TYPE).
type MailerType string

const (
	MailerLogging MailerType = "logging"
	MailerSMTP    MailerType = "smtp"
)

// MailerConfig selects how outgoing email is delivered. The remaining
// fields are used when Type is MailerSMTP.
type MailerConfig struct {
	Type           MailerType
	Host           string
	Port           int
	Username       string
	Password       string
	From           string
	AllowPlaintext bool
}

type SosConfig struct {
	DuplicateRadiusMeters float64
}

type PaginationConfig struct {
	DefaultPage  int
	DefaultLimit int
	MaxLimit     int
}

type LoggerConfig struct {
	Level  string
	Format string
}

type DatabaseConfig struct {
	Driver          string
	URL             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
	ConnectTimeout  time.Duration
}

func Load() (*Config, error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}

	databaseConfig, err := loadDatabaseConfig(databaseURL)
	if err != nil {
		return nil, err
	}

	loggerConfig, err := loadLoggerConfig()
	if err != nil {
		return nil, err
	}

	paginationConfig, err := loadPaginationConfig()
	if err != nil {
		return nil, err
	}

	sosConfig, err := loadSosConfig()
	if err != nil {
		return nil, err
	}

	authConfig, err := loadAuthConfig()
	if err != nil {
		return nil, err
	}

	mailerConfig, err := loadMailerConfig()
	if err != nil {
		return nil, err
	}

	return &Config{
		Environment: valueOrDefault("APP_ENV", "development"),
		Port:        valueOrDefault("PORT", "8080"),
		Database:    databaseConfig,
		Logger:      loggerConfig,
		Pagination:  paginationConfig,
		Sos:         sosConfig,
		Cors:        loadCorsConfig(),
		Auth:        authConfig,
		Mailer:      mailerConfig,
	}, nil
}

func loadAuthConfig() (AuthConfig, error) {
	secret := os.Getenv("JWT_SECRET")
	if strings.TrimSpace(secret) == "" {
		return AuthConfig{}, fmt.Errorf("JWT_SECRET is required")
	}
	if len(secret) < 32 {
		return AuthConfig{}, fmt.Errorf("JWT_SECRET must be at least 32 characters (generate with: openssl rand -hex 32)")
	}
	otpSecret := strings.TrimSpace(os.Getenv("OTP_SECRET"))
	if otpSecret == "" {
		return AuthConfig{}, fmt.Errorf("OTP_SECRET is required (generate with: openssl rand -hex 32)")
	} else if len(otpSecret) < 32 {
		return AuthConfig{}, fmt.Errorf("OTP_SECRET must be at least 32 characters (generate with: openssl rand -hex 32)")
	}
	ttl, err := durationValue("ACCESS_TOKEN_TTL", 15*time.Minute)
	if err != nil {
		return AuthConfig{}, err
	}
	if ttl < time.Second {
		return AuthConfig{}, fmt.Errorf("ACCESS_TOKEN_TTL must be at least 1s")
	}
	refreshTTL, err := durationValue("REFRESH_TOKEN_TTL", 7*24*time.Hour)
	if err != nil {
		return AuthConfig{}, err
	}
	if refreshTTL < time.Second {
		return AuthConfig{}, fmt.Errorf("REFRESH_TOKEN_TTL must be at least 1s")
	}
	return AuthConfig{
		JWTSecret:       secret,
		OTPSecret:       otpSecret,
		AccessTokenTTL:  ttl,
		RefreshTokenTTL: refreshTTL,
		SecureCookies:   valueOrDefault("APP_ENV", "development") != "development",
	}, nil
}

func loadMailerConfig() (MailerConfig, error) {
	port, err := intValue("SMTP_PORT", 587, 1)
	if err != nil {
		return MailerConfig{}, err
	}
	if port > 65535 {
		return MailerConfig{}, fmt.Errorf("SMTP_PORT must be at most 65535")
	}

	mailerType := MailerType(strings.ToLower(strings.TrimSpace(valueOrDefault("MAILER_TYPE", string(MailerLogging)))))
	if mailerType != MailerLogging && mailerType != MailerSMTP {
		return MailerConfig{}, fmt.Errorf("MAILER_TYPE must be %q or %q", MailerLogging, MailerSMTP)
	}
	host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	from := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if mailerType == MailerSMTP {
		if host == "" {
			return MailerConfig{}, fmt.Errorf("SMTP_HOST is required when MAILER_TYPE=smtp")
		}
		if from == "" {
			return MailerConfig{}, fmt.Errorf("SMTP_FROM is required when MAILER_TYPE=smtp")
		}
	} else if valueOrDefault("APP_ENV", "development") != "development" {
		// The logging mailer would leak email links into logs; fail loud instead.
		return MailerConfig{}, fmt.Errorf("MAILER_TYPE=smtp is required outside development")
	}
	if from == "" {
		from = "no-reply@flood-response-api"
	}

	allowPlaintext, err := boolValue("SMTP_ALLOW_PLAINTEXT", false)
	if err != nil {
		return MailerConfig{}, err
	}
	if allowPlaintext && valueOrDefault("APP_ENV", "development") != "development" {
		return MailerConfig{}, fmt.Errorf("SMTP_ALLOW_PLAINTEXT is only allowed in development")
	}

	return MailerConfig{
		Type:           mailerType,
		Host:           host,
		Port:           port,
		Username:       strings.TrimSpace(os.Getenv("SMTP_USERNAME")),
		Password:       os.Getenv("SMTP_PASSWORD"),
		From:           from,
		AllowPlaintext: allowPlaintext,
	}, nil
}

func loadCorsConfig() CorsConfig {
	return CorsConfig{AllowedOrigins: listValue("CORS_ALLOWED_ORIGINS")}
}

func loadSosConfig() (SosConfig, error) {
	radius, err := floatValue("SOS_DUPLICATE_RADIUS_METERS", 100, 0)
	if err != nil {
		return SosConfig{}, err
	}

	return SosConfig{DuplicateRadiusMeters: radius}, nil
}

func loadDatabaseConfig(databaseURL string) (DatabaseConfig, error) {
	maxOpenConns, err := intValue("DATABASE_MAX_OPEN_CONNS", 10, 1)
	if err != nil {
		return DatabaseConfig{}, err
	}

	maxIdleConns, err := intValue("DATABASE_MAX_IDLE_CONNS", 5, 0)
	if err != nil {
		return DatabaseConfig{}, err
	}
	if maxIdleConns > maxOpenConns {
		return DatabaseConfig{}, fmt.Errorf("DATABASE_MAX_IDLE_CONNS cannot exceed DATABASE_MAX_OPEN_CONNS")
	}

	maxLifetime, err := durationValue("DATABASE_CONN_MAX_LIFETIME", 30*time.Minute)
	if err != nil {
		return DatabaseConfig{}, err
	}

	maxIdleTime, err := durationValue("DATABASE_CONN_MAX_IDLE_TIME", 5*time.Minute)
	if err != nil {
		return DatabaseConfig{}, err
	}

	connectTimeout, err := durationValue("DATABASE_CONNECT_TIMEOUT", 5*time.Second)
	if err != nil {
		return DatabaseConfig{}, err
	}

	return DatabaseConfig{
		Driver:          valueOrDefault("DATABASE_DRIVER", "postgres"),
		URL:             databaseURL,
		MaxOpenConns:    maxOpenConns,
		MaxIdleConns:    maxIdleConns,
		ConnMaxLifetime: maxLifetime,
		ConnMaxIdleTime: maxIdleTime,
		ConnectTimeout:  connectTimeout,
	}, nil
}

func loadPaginationConfig() (PaginationConfig, error) {
	defaultPage, err := intValue("PAGINATION_DEFAULT_PAGE", 1, 1)
	if err != nil {
		return PaginationConfig{}, err
	}

	defaultLimit, err := intValue("PAGINATION_DEFAULT_LIMIT", 20, 1)
	if err != nil {
		return PaginationConfig{}, err
	}

	maxLimit, err := intValue("PAGINATION_MAX_LIMIT", 100, 1)
	if err != nil {
		return PaginationConfig{}, err
	}
	if maxLimit < defaultLimit {
		return PaginationConfig{}, fmt.Errorf("PAGINATION_MAX_LIMIT cannot be less than PAGINATION_DEFAULT_LIMIT")
	}

	return PaginationConfig{
		DefaultPage:  defaultPage,
		DefaultLimit: defaultLimit,
		MaxLimit:     maxLimit,
	}, nil
}

func valueOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}

	return fallback
}

func listValue(key string) []string {
	var values []string
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			values = append(values, item)
		}
	}

	return values
}

func boolValue(key string, fallback bool) (bool, error) {
	value := valueOrDefault(key, strconv.FormatBool(fallback))
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", key)
	}

	return parsed, nil
}

func intValue(key string, fallback, min int) (int, error) {
	value := valueOrDefault(key, strconv.Itoa(fallback))
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < min {
		return 0, fmt.Errorf("%s must be an integer greater than or equal to %d", key, min)
	}

	return parsed, nil
}

func floatValue(key string, fallback, min float64) (float64, error) {
	value := valueOrDefault(key, strconv.FormatFloat(fallback, 'f', -1, 64))
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || parsed < min {
		return 0, fmt.Errorf("%s must be a number greater than or equal to %g", key, min)
	}

	return parsed, nil
}

func durationValue(key string, fallback time.Duration) (time.Duration, error) {
	value := valueOrDefault(key, fallback.String())
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration, for example 30s or 5m", key)
	}

	return parsed, nil
}

var validLogLevels = map[string]bool{
	"debug": true, "info": true, "warn": true, "error": true,
}

var validLogFormats = map[string]bool{
	"json": true, "text": true,
}

func loadLoggerConfig() (LoggerConfig, error) {
	level := strings.ToLower(valueOrDefault("LOG_LEVEL", "info"))
	if !validLogLevels[level] {
		return LoggerConfig{}, fmt.Errorf("LOG_LEVEL must be one of: debug, info, warn, error")
	}

	format := strings.ToLower(valueOrDefault("LOG_FORMAT", "json"))
	if !validLogFormats[format] {
		return LoggerConfig{}, fmt.Errorf("LOG_FORMAT must be one of: json, text")
	}

	return LoggerConfig{Level: level, Format: format}, nil
}
