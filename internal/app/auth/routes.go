package auth

import (
	"github.com/gin-gonic/gin"
	authpkg "github.com/techcollectiveassam/flood-response-api/internal/pkg/auth"
)

func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	rg.POST("/auth/register", m.handler.Register)
	rg.POST("/auth/verify-email", m.handler.VerifyEmail)
	rg.POST("/auth/resend-verification-email", m.handler.ResendVerificationEmail)
	rg.POST("/auth/login", m.handler.Login)
	rg.POST("/auth/refresh", m.handler.Refresh)
	rg.POST("/auth/logout", m.handler.Logout)

	protected := rg.Group("", authpkg.Authenticate(m.tokens))
	protected.GET("/auth/me", m.handler.GetCurrentUser)
}
