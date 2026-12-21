package app

import (
	"slices"
	"testing"
)

// The list of routes is what `tenantctl endpoint sync` writes into the endpoints table, so a change here is a
// change of the public surface of the API: it must be deliberate.
func TestRoutes(t *testing.T) {
	var got []string
	for _, r := range Routes(Modules(Deps{})) {
		got = append(got, r.Method+" "+r.Path)
	}
	for _, want := range []string{
		"POST /api/v1/auth/login",
		"GET /api/v1/units",
		"POST /api/v1/units",
		"DELETE /api/v1/units/:id",
		"GET /api/v1/positions",
		"POST /api/v1/positions",
		"PATCH /api/v1/positions/:id",
		"DELETE /api/v1/positions/:id",
		"GET /api/v1/groups",
		"POST /api/v1/groups",
		"GET /api/v1/groups/:id",
		"PATCH /api/v1/groups/:id",
		"DELETE /api/v1/groups/:id",
		"GET /api/v1/groups/:id/permissions",
		"PUT /api/v1/groups/:id/permissions",
		"PUT /api/v1/users/:id/avatar",
		"DELETE /api/v1/users/:id/avatar",
		"GET /api/v1/users/:id/transfers",
		"GET /api/v1/rbac/endpoints",
		"GET /api/v1/public/tenants/:code/branding",
		"GET /api/v1/public/tenants/:code/logo",
		"GET /api/v1/tenant",
		"PUT /api/v1/tenant/logo",
		"DELETE /api/v1/tenant/logo",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("missing route %q in %v", want, got)
		}
	}
}
