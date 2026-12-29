package auth

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/apperror"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/logging"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/response"
)

// PermissionProvider is satisfied directly by *sqlcgen.Queries
// (ListUserPermissionNames).
type PermissionProvider interface {
	ListUserPermissionNames(ctx context.Context, userID int64) ([]string, error)
}

func Authenticate(tokens *TokenService) gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, token, found := strings.Cut(c.GetHeader("Authorization"), " ")
		if !found || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" {
			response.Error(c, apperror.Unauthorized("unauthenticated", "authentication required"))
			c.Abort()
			return
		}
		principal, err := tokens.Parse(strings.TrimSpace(token))
		if err != nil {
			response.Error(c, apperror.Unauthorized("invalid_token", "invalid or expired token"))
			c.Abort()
			return
		}
		c.Set(ginPrincipalKey, principal)
		c.Request = c.Request.WithContext(WithPrincipal(c.Request.Context(), principal))
		c.Next()
	}
}

// RequirePermission allows the request only if the authenticated user holds
// permission. Permissions come from ListUserPermissionNames, which flattens
// tenant, volunteer, and ALL organization memberships with no organization
// attached — so this is only correct for deployment-wide permissions (e.g.
// command_center:view). Organization-scoped permissions (users:manage,
// roles:assign, organizations:update) must be enforced with
// ListUserOrganizationPermissionNames in the service layer, never here.
func RequirePermission(provider PermissionProvider, permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, ok := FromGinContext(c)
		if !ok {
			response.Error(c, apperror.Unauthorized("unauthenticated", "authentication required"))
			c.Abort()
			return
		}
		permissions, err := provider.ListUserPermissionNames(c.Request.Context(), principal.UserID)
		if err != nil {
			logging.FromContext(c.Request.Context()).Error("permission lookup failed", "user_id", principal.UserID, "error", err)
			response.Error(c, apperror.Internal("permission_lookup_failed", "failed to load permissions", err))
			c.Abort()
			return
		}
		for _, granted := range permissions {
			if granted == permission {
				c.Next()
				return
			}
		}
		response.Error(c, apperror.Forbidden("forbidden", "permission denied"))
		c.Abort()
	}
}
