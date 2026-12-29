package middleware

import (
	"context"
	"errors"

	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/auth"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/response"
)

// TenantGate says whether the tenant of a signed-in user may be used now (active, contract not ended).
// *tenant.Gate implements it.
type TenantGate interface {
	Usable(ctx context.Context, tenantID string) (bool, error)
}

// TenantActive refuses every request of a user of a tenant that is suspended or whose contract ran out:
// 403 tenant_suspended, with the access tokens that are still valid. Clients answer it by going back to the login.
// Mount it right after Authenticate. A platform token has no tenant and passes. An unknown tenant is 401, and when
// the tenant cannot be read the request is refused (fail closed).
func TenantActive(g TenantGate) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := ClaimsFrom(c)
		if !ok {
			unauthorized(c)
			return
		}
		if claims.Level != auth.LevelTenant {
			return
		}
		usable, err := g.Usable(c.Request.Context(), claims.TenantID)
		switch {
		case errors.Is(err, core.ErrNotFound):
			unauthorized(c)
		case err != nil:
			response.Fail(c, err)
		case !usable:
			response.Abort(c, response.CodeTenantSuspended, "")
		}
	}
}

// Then runs first, and second only when first did not abort the request: two handlers as one.
func Then(first, second gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		first(c)
		if c.IsAborted() {
			return
		}
		second(c)
	}
}
