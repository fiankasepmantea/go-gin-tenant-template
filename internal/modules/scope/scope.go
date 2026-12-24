// Package scope tells the modules of the structure (groups, units, positions) who is asking, so that each list
// and each change can follow one rule: from above you see and manage everything below, from below you see and
// manage nothing above.
//
// The viewer is resolved once per request by Middleware and carried in the request context. Code that runs
// without a request (the CLI, the provisioner, tests of a service alone) has no viewer in the context, and that
// means no limit.
package scope

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/middleware"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/transport/rest/response"
)

// Viewer is the user who makes the request, as far as the structure is concerned.
type Viewer struct {
	UserID string
	// Limited is false for a user who sees the whole tenant (an administrator). Every other field is then unused.
	Limited bool
	// Rank is the level of the user, 0-1000.
	Rank int
	// GroupIDs are all groups of the user: the primary one and the extra ones.
	GroupIDs []string
	// UnitCode is the code of the unit of the user; "" means no unit.
	UnitCode string
	// ByUnit is true when the widest group of the user shows units (a commander) instead of only its own members.
	ByUnit bool
}

// Resolver finds the viewer for a user id. It runs inside the request transaction.
type Resolver func(ctx context.Context, userID string) (Viewer, error)

type ctxKey struct{}

// With returns ctx carrying the viewer.
func With(ctx context.Context, v Viewer) context.Context { return context.WithValue(ctx, ctxKey{}, v) }

// From returns the viewer of the request. ok is false when there is none: the caller is then not limited.
func From(ctx context.Context) (Viewer, bool) {
	v, ok := ctx.Value(ctxKey{}).(Viewer)
	return v, ok
}

// Limit returns the viewer when the request must be limited, and false when it must not (no viewer, or a viewer
// who sees the whole tenant).
func Limit(ctx context.Context) (Viewer, bool) {
	v, ok := From(ctx)
	return v, ok && v.Limited
}

// Middleware puts the viewer in the request context. Mount it after Authenticate and TenantTx. A token without a
// tenant (a platform admin) is not limited.
func Middleware(r Resolver) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := middleware.ClaimsFrom(c)
		if !ok {
			c.Next()
			return
		}
		ctx := c.Request.Context()
		if _, ok := tenant.IDFrom(ctx); !ok {
			c.Next()
			return
		}
		v, err := r(ctx, claims.UserID)
		if err != nil {
			response.Fail(c, err)
			c.Abort()
			return
		}
		c.Request = c.Request.WithContext(With(ctx, v))
		c.Next()
	}
}

// Ancestors returns the codes that are a proper prefix of code: the path from the top of the tree down to the
// parent of the unit.
func Ancestors(code string) []string {
	out := make([]string, 0, len(code))
	for n := 1; n < len(code); n++ {
		out = append(out, code[:n])
	}
	return out
}

// Below tells whether code is a unit strictly below own.
func Below(own, code string) bool {
	return own != "" && len(code) > len(own) && strings.HasPrefix(code, own)
}
