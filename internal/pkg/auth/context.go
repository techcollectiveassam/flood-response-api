package auth

import (
	"context"

	"github.com/gin-gonic/gin"
)

type Principal struct {
	UserID int64
}

type contextKey struct{}

var principalContextKey = contextKey{}

const ginPrincipalKey = "auth_principal"

func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey, principal)
}

func FromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalContextKey).(Principal)
	return principal, ok
}

func FromGinContext(c *gin.Context) (Principal, bool) {
	value, ok := c.Get(ginPrincipalKey)
	if !ok {
		return Principal{}, false
	}
	principal, ok := value.(Principal)
	return principal, ok
}
