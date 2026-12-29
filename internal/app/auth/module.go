package auth

import (
	"github.com/jackc/pgx/v5/pgxpool"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/config"
)

type Module struct {
	handler *Handler
	tokens  *authpkg.TokenService
}

func New(db *pgxpool.Pool, cfg config.AuthConfig) *Module {
	repository := NewRepository(db)
	tokens := authpkg.NewTokenService(cfg.JWTSecret, cfg.AccessTokenTTL)
	service := NewService(repository, tokens, cfg.RefreshTokenTTL)
	handler := NewHandler(service, cfg.SecureCookies)
	return &Module{handler: handler, tokens: tokens}
}
