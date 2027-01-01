package api

import (
	"log/slog"
	"net/http"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/techcollectiveassam/flood-response-api/internal/api/middleware"
	"github.com/techcollectiveassam/flood-response-api/internal/app"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/validation"
)

func NewRouter(features *app.Features, logger *slog.Logger, allowedOrigins []string) *gin.Engine {
	router := gin.New()
	router.Use(middleware.LoggingMiddleware(logger))
	if len(allowedOrigins) > 0 {
		router.Use(cors.New(cors.Config{
			AllowOrigins:     allowedOrigins,
			AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodOptions},
			AllowHeaders:     []string{"Content-Type", "If-None-Match", "Authorization"},
			ExposeHeaders:    []string{"ETag"},
			AllowCredentials: true,
		}))
		router.Use(middleware.VaryOriginMiddleware())
	}
	// CORS must run before gzip: CORS replaces the Vary header when it sets
	// Vary: Origin, and gzip then appends Accept-Encoding to it.
	router.Use(middleware.GzipMiddleware(), gin.Recovery())
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {
		validation.RegisterJSONTagNames(v)
	}
	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	v1 := router.Group("/api/v1")
	authGroup := v1.Group("")
	authGroup.Use(middleware.SessionOriginMiddleware(allowedOrigins))
	features.Auth.RegisterRoutes(authGroup)
	features.AffectedArea.RegisterRoutes(v1)
	features.CommandCenter.RegisterRoutes(v1)
	features.Disaster.RegisterRoutes(v1)
	features.ReliefRequest.RegisterRoutes(v1)
	features.SOS.RegisterRoutes(v1)

	return router
}
