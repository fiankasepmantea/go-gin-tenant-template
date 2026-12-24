package operator

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/ratelimit"
)

func newRouter(t *testing.T, key string, lim *ratelimit.Limiter) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h, err := NewHandler(nil, KeyHash(key), lim)
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	h.RegisterRoutes(r.Group("/api/v1"))
	return r
}

func call(r http.Handler, auth, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestAuthenticate(t *testing.T) {
	r := newRouter(t, "secret-key", nil)
	tests := []struct {
		name, auth, path string
		want             int
	}{
		{"no header", "", "/api/v1/operator/tenants/due", http.StatusUnauthorized},
		{"wrong key", "Bearer nope", "/api/v1/operator/tenants/due", http.StatusUnauthorized},
		{"not bearer", "secret-key", "/api/v1/operator/tenants/due", http.StatusUnauthorized},
		{"right key reaches the handler", "Bearer secret-key", "/api/v1/operator/tenants/due?within=abc", http.StatusBadRequest},
		{"negative within", "Bearer secret-key", "/api/v1/operator/tenants/due?within=-1", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := call(r, tt.auth, tt.path).Code; got != tt.want {
				t.Errorf("status = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestAuthenticate_BlocksAfterTooManyWrongKeys(t *testing.T) {
	lim := ratelimit.New(ratelimit.NewMemoryStore(nil), nil)
	r := newRouter(t, "secret-key", lim)
	for i := 0; i < failedLimit; i++ {
		if got := call(r, "Bearer wrong", "/api/v1/operator/tenants/due").Code; got != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d", i, got)
		}
	}
	w := call(r, "Bearer secret-key", "/api/v1/operator/tenants/due?within=x")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429 even with the right key", w.Code)
	}
	if n, err := strconv.Atoi(w.Header().Get("Retry-After")); err != nil || n < 1 {
		t.Errorf("Retry-After = %q", w.Header().Get("Retry-After"))
	}
}

func TestNewHandler_RejectsBadHash(t *testing.T) {
	for _, h := range []string{"", "abc", KeyHash("k")[:63], KeyHash("k")[:63] + "z"} {
		if _, err := NewHandler(nil, h, nil); err == nil {
			t.Errorf("NewHandler(%q) = nil error", h)
		}
	}
}

func TestSort(t *testing.T) {
	d := func(s string) *string { return &s }
	vs := []View{
		{Code: "c", ContractEnds: d("2027-03-01")},
		{Code: "a", ContractEnds: d("2027-01-01")},
		{Code: "none"},
		{Code: "grace", InGrace: true, ContractEnds: d("2026-12-20")},
		{Code: "late", Overdue: true, ContractEnds: d("2026-11-01")},
	}
	sortViews(vs, func(v View) int {
		switch {
		case v.Overdue:
			return 0
		case v.InGrace:
			return 1
		}
		return 2
	})
	want := []string{"late", "grace", "a", "c", "none"}
	for i, v := range vs {
		if v.Code != want[i] {
			t.Fatalf("order = %v at %d, want %v", v.Code, i, want)
		}
	}
}
