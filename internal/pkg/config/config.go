package config

import (
	"fmt"
	"net/url"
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
}

type CorsConfig struct {
	AllowedOrigins []string
}

type AuthConfig struct {
	JWTSecret       string
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
	SecureCookies   bool
	// PublicURL is the frontend base URL used to build email links
	// (e.g. https://app.example.org).
	PublicURL string
	// SMTP settings for account email (e.g. verification links). Empty
	// SMTPHost means no SMTP server is configured and the auth module
	// falls back to logging links instead of sending them.
	SMTPHost     string
	SMTPPort     int
	SMTPUsername string
	SMTPPassword string
	SMTPFrom     string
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

	return &Config{
		Environment: valueOrDefault("APP_ENV", "development"),
		Port:        valueOrDefault("PORT", "8080"),
		Database:    databaseConfig,
		Logger:      loggerConfig,
		Pagination:  paginationConfig,
		Sos:         sosConfig,
		Cors:        loadCorsConfig(),
		Auth:        authConfig,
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
	smtpPort, err := intValue("SMTP_PORT", 587, 1)
	if err != nil {
		return AuthConfig{}, err
	}
	if smtpPort > 65535 {
		return AuthConfig{}, fmt.Errorf("SMTP_PORT must be at most 65535")
	}

	publicURL := strings.TrimRight(strings.TrimSpace(valueOrDefault("PUBLIC_URL", "http://localhost:3000")), "/")
	if parsed, parseErr := url.Parse(publicURL); parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return AuthConfig{}, fmt.Errorf("PUBLIC_URL must be a valid http(s) URL")
	}

	environment := valueOrDefault("APP_ENV", "development")
	smtpHost := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	smtpFrom := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if environment != "development" {
		// Without SMTP the log mailer would leak verification links into
		// logs; fail loud instead.
		if smtpHost == "" {
			return AuthConfig{}, fmt.Errorf("SMTP_HOST is required outside development")
		}
		if smtpFrom == "" {
			return AuthConfig{}, fmt.Errorf("SMTP_FROM is required outside development")
		}
	}
	if smtpFrom == "" {
		smtpFrom = "no-reply@flood-response-api"
	}

	return AuthConfig{
		JWTSecret:       secret,
		AccessTokenTTL:  ttl,
		RefreshTokenTTL: refreshTTL,
		SecureCookies:   environment != "development",
		PublicURL:       publicURL,
		SMTPHost:        smtpHost,
		SMTPPort:        smtpPort,
		SMTPUsername:    strings.TrimSpace(os.Getenv("SMTP_USERNAME")),
		SMTPPassword:    os.Getenv("SMTP_PASSWORD"),
		SMTPFrom:        smtpFrom,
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
