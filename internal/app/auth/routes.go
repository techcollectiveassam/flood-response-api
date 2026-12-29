package auth

import "github.com/gin-gonic/gin"

func (m *Module) RegisterRoutes(rg *gin.RouterGroup) {
	rg.POST("/auth/login", m.handler.Login)
	rg.POST("/auth/refresh", m.handler.Refresh)
	rg.POST("/auth/logout", m.handler.Logout)
}
