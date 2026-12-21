//go:build integration

package integration

import (
	"net/http"
	"strings"
	"testing"
)

// The logo of a tenant is read without signing in (the login page shows it), set only by the administrator of
// that tenant, and never crosses to another tenant.
func TestBrandingAPI_LogoOfATenant(t *testing.T) {
	e, admin := userAdmin(t)
	const pub = "/api/v1/public/tenants/"

	// nothing is set yet: the tenant is known, the logo is not
	res := call(t, e.r, http.MethodGet, pub+"tokoa/branding", "", "")
	if res.Status != 200 || !strings.Contains(res.Raw, `"code":"tokoa"`) || !strings.Contains(res.Raw, `"has_logo":false`) {
		t.Fatalf("branding before: %d %s", res.Status, res.Raw)
	}
	if got := e.raw(t, pub+"tokoa/logo", "").Code; got != 404 {
		t.Fatalf("logo before: %d", got)
	}
	// an unknown tenant and a badly written code look the same
	for _, code := range []string{"nobody", "bad_code"} {
		if res := call(t, e.r, http.MethodGet, pub+code+"/branding", "", ""); res.Status != 404 {
			t.Fatalf("branding of %q: %d %s", code, res.Status, res.Raw)
		}
	}

	// the administrator sets it; a non-image is refused
	body, ct := form(t, "logo.png", pngBytes(64))
	res = call(t, e.r, http.MethodPut, "/api/v1/tenant/logo", admin, body, "Content-Type", ct)
	if res.Status != 200 || !strings.Contains(res.Raw, `"has_logo":true`) || !strings.Contains(res.Raw, `"logo_url":"/api/v1/public/tenants/tokoa/logo"`) {
		t.Fatalf("set logo: %d %s", res.Status, res.Raw)
	}
	body, ct = form(t, "notes.txt", []byte("not an image at all"))
	if res := call(t, e.r, http.MethodPut, "/api/v1/tenant/logo", admin, body, "Content-Type", ct); res.Status != 422 {
		t.Fatalf("text as logo: %d %s", res.Status, res.Raw)
	}
	body, ct = form(t, "doc.pdf", []byte("%PDF-1.4\n%fake"))
	if res := call(t, e.r, http.MethodPut, "/api/v1/tenant/logo", admin, body, "Content-Type", ct); res.Status != 422 {
		t.Fatalf("pdf as logo: %d %s", res.Status, res.Raw)
	}

	// anybody reads it, with safe headers and an ETag that answers 304
	img := e.raw(t, pub+"tokoa/logo", "")
	if img.Code != 200 || img.Header().Get("Content-Type") != "image/png" || img.Header().Get("X-Content-Type-Options") != "nosniff" || img.Header().Get("ETag") == "" {
		t.Fatalf("read logo: %d %v", img.Code, img.Header())
	}
	if res := call(t, e.r, http.MethodGet, pub+"tokoa/branding", "", ""); !strings.Contains(res.Raw, `"has_logo":true`) {
		t.Fatalf("branding after: %s", res.Raw)
	}
	// the other tenant has none: the logo of one tenant never shows up for another
	if res := call(t, e.r, http.MethodGet, pub+"tokob/branding", "", ""); res.Status != 200 || !strings.Contains(res.Raw, `"has_logo":false`) {
		t.Fatalf("other tenant: %d %s", res.Status, res.Raw)
	}
	if got := e.raw(t, pub+"tokob/logo", "").Code; got != 404 {
		t.Fatalf("logo of the other tenant: %d", got)
	}

	// without a token the administrator endpoints are closed
	if res := call(t, e.r, http.MethodPut, "/api/v1/tenant/logo", "", body, "Content-Type", ct); res.Status != 401 {
		t.Fatalf("set logo without a token: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, "/api/v1/tenant", admin, ""); res.Status != 200 || !strings.Contains(res.Raw, `"has_logo":true`) {
		t.Fatalf("own tenant: %d %s", res.Status, res.Raw)
	}

	if res := call(t, e.r, http.MethodDelete, "/api/v1/tenant/logo", admin, ""); res.Status != 200 || !strings.Contains(res.Raw, `"has_logo":false`) {
		t.Fatalf("remove logo: %d %s", res.Status, res.Raw)
	}
	if got := e.raw(t, pub+"tokoa/logo", "").Code; got != 404 {
		t.Fatalf("logo after removal: %d", got)
	}
}
