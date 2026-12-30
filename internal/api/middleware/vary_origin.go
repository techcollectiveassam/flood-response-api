package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
)

// VaryOriginMiddleware adds Vary: Origin to public map responses when a CORS
// allowlist is configured. CORS middleware only emits Vary: Origin when the
// request carries Origin, so an origin-less cached response could otherwise be
// reused for cross-origin requests without Access-Control-Allow-Origin.
func VaryOriginMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/v1/map/") {
			addVaryToken(c.Writer.Header(), "Origin")
		}
		c.Next()
	}
}
