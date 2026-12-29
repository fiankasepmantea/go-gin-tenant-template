package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/auth"
)

type fakeGate struct {
	usable bool
	err    error
	asked  int
}

func (f *fakeGate) Usable(context.Context, string) (bool, error) {
	f.asked++
	return f.usable, f.err
}

func gateStatus(t *testing.T, g *fakeGate, claims *auth.Claims) (int, bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	reached := false
	r.GET("/x", Then(Authenticate(staticParser{claims}), TenantActive(g)), func(c *gin.Context) {
		reached = true
		c.Status(http.StatusOK)
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/x", nil)
	req.Header.Set("Authorization", "Bearer t")
	r.ServeHTTP(w, req)
	return w.Code, reached
}

func TestTenantActive(t *testing.T) {
	tenantClaims := &auth.Claims{UserID: "u1", TenantID: "0198f6a0-0000-7000-8000-00000000000a", Level: auth.LevelTenant}
	for _, tc := range []struct {
		name    string
		gate    *fakeGate
		claims  *auth.Claims
		code    int
		reached bool
		asked   int
	}{
		{"usable tenant passes", &fakeGate{usable: true}, tenantClaims, http.StatusOK, true, 1},
		{"suspended tenant is refused", &fakeGate{usable: false}, tenantClaims, http.StatusForbidden, false, 1},
		{"unknown tenant is unauthorized", &fakeGate{err: core.ErrNotFound}, tenantClaims, http.StatusUnauthorized, false, 1},
		{"unreadable tenant fails closed", &fakeGate{err: errors.New("db down")}, tenantClaims, http.StatusInternalServerError, false, 1},
		{"platform token is not gated", &fakeGate{usable: false}, &auth.Claims{UserID: "p1", Level: auth.LevelPlatform}, http.StatusOK, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, reached := gateStatus(t, tc.gate, tc.claims)
			if code != tc.code || reached != tc.reached || tc.gate.asked != tc.asked {
				t.Fatalf("code=%d reached=%v asked=%d; want %d %v %d", code, reached, tc.gate.asked, tc.code, tc.reached, tc.asked)
			}
		})
	}
}
