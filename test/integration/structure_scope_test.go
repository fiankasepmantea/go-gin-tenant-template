//go:build integration

package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// Two members (A and B) of one polsek are peers: they see each other but change nothing of each other. They see
// only their own branch of the units, only their own group and the positions up to their own level, and they
// change none of them. Whoever sits above manages what is below.
func TestStructureScope_PeersAndBranches(t *testing.T) {
	e, admin := userAdmin(t)
	ctx := context.Background()
	const users = "/api/v1/users"

	// units: 1 Mabes, 12 Polda, 123 Polsek Cibiru, 124 Polsek Buahbatu (beside), 1234 a unit below Cibiru
	for _, u := range [][2]string{{"1", "Mabes"}, {"12", "Polda"}, {"123", "Cibiru"}, {"124", "Buahbatu"}} {
		if _, err := e.prov.CreateUnit(ctx, "tokoa", u[0], u[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.prov.CreateGroupWith(ctx, "tokoa", "anggota", "", "unit"); err != nil {
		t.Fatal(err)
	}
	// the member has every button granted on purpose: the services must still refuse what is not theirs
	if _, err := e.prov.GrantEndpoints(ctx, "tokoa", "anggota", false, []string{
		"GET /api/v1/users", "GET /api/v1/users/:id", "PATCH /api/v1/users/:id", "DELETE /api/v1/users/:id",
		"GET /api/v1/users/:id/transfers", "GET /api/v1/groups", "POST /api/v1/groups", "PATCH /api/v1/groups/:id",
		"GET /api/v1/groups/:id/permissions", "GET /api/v1/units", "POST /api/v1/units", "PATCH /api/v1/units/:id",
		"DELETE /api/v1/units/:id", "GET /api/v1/positions", "POST /api/v1/positions", "PATCH /api/v1/positions/:id",
		"DELETE /api/v1/positions/:id",
	}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct{ name, unit string }{{"anggota-a", "123"}, {"anggota-b", "123"}, {"anggota-c", "124"}} {
		if _, err := e.prov.CreateTenantUser(ctx, "tokoa", m.name, m.name+"@x.test", m.name, "password-of-"+m.name+"-aa"); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetUserGroup(ctx, "tokoa", m.name, "anggota"); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetUserRank(ctx, "tokoa", m.name, 10); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetUserUnit(ctx, "tokoa", m.name, m.unit); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{`{"name":"Anggota","level":10,"description":"Member"}`, `{"name":"Komandan","level":50}`, `{"name":"Staf","level":5}`} {
		if res := call(t, e.r, http.MethodPost, "/api/v1/positions", admin, p); res.Status != 201 {
			t.Fatalf("position: %d %s", res.Status, res.Raw)
		}
	}
	settle()

	ids := map[string]string{}
	for _, u := range page2(t, call(t, e.r, http.MethodGet, users+"?per_page=100", admin, "")) {
		ids[u.Username] = u.ID
	}
	a := login(t, e.r, "/api/v1/auth/login", "tokoa", "anggota-a", "password-of-anggota-a-aa")

	// users: A sees B (same unit, same level) but cannot change them, read their history or delete them
	res := call(t, e.r, http.MethodGet, users+"/"+ids["anggota-b"], a, "")
	if res.Status != 200 || !strings.Contains(res.Raw, `"can_manage":false`) {
		t.Fatalf("A gets B: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, users+"/"+ids["anggota-b"], a, `{"name":"x"}`); res.Status != 403 {
		t.Fatalf("A edits B: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, users+"/"+ids["anggota-b"], a, `{"is_active":false}`); res.Status != 403 {
		t.Fatalf("A deactivates B: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, users+"/"+ids["anggota-b"]+"/transfers", a, ""); res.Status != 403 {
		t.Fatalf("A reads the history of B: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodDelete, users+"/"+ids["anggota-b"], a, ""); res.Status != 403 {
		t.Fatalf("A deletes B: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, users+"/"+ids["anggota-a"], a, ""); res.Status != 200 || !strings.Contains(res.Raw, `"can_manage":true`) {
		t.Fatalf("A gets A: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, users+"/"+ids["anggota-c"], a, ""); res.Status != 404 {
		t.Fatalf("A gets C of the unit beside: %d %s", res.Status, res.Raw)
	}
	// the administrator sits above everybody
	if res := call(t, e.r, http.MethodPatch, users+"/"+ids["anggota-b"], admin, `{"name":"Bee"}`); res.Status != 200 {
		t.Fatalf("administrator edits B: %d %s", res.Status, res.Raw)
	}

	// groups: only the own one, and none can be created, changed or opened for permissions
	res = call(t, e.r, http.MethodGet, "/api/v1/groups?per_page=100", a, "")
	if res.Status != 200 || strings.Count(res.Raw, `"group_id"`) != 1 || !strings.Contains(res.Raw, `"name":"anggota"`) {
		t.Fatalf("A lists groups: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, "/api/v1/groups", a, `{"name":"mine"}`); res.Status != 403 {
		t.Fatalf("A creates a group: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, "/api/v1/groups/"+ids["anggota-a"]+"/permissions", a, ""); res.Status != 403 && res.Status != 404 {
		t.Fatalf("A opens permissions: %d %s", res.Status, res.Raw)
	}

	// units: the path 1, 12, 123 and what is below; never 124. Changing: only below the own unit.
	res = call(t, e.r, http.MethodGet, "/api/v1/units?per_page=100", a, "")
	if res.Status != 200 || strings.Count(res.Raw, `"unit_id"`) != 3 || strings.Contains(res.Raw, `"code":"124"`) {
		t.Fatalf("A lists units: %d %s", res.Status, res.Raw)
	}
	if !strings.Contains(res.Raw, `"can_manage":false`) {
		t.Fatalf("the units on the path cannot be managed: %s", res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, "/api/v1/units", a, `{"code":"124","name":"x"}`); res.Status != 403 {
		t.Fatalf("A adds a unit beside: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, "/api/v1/units", a, `{"code":"1234","name":"Pos"}`); res.Status != 201 {
		t.Fatalf("A adds a unit below: %d %s", res.Status, res.Raw)
	}

	// positions: up to level 10 (Anggota, Staf), not Komandan; no change of the own level or above
	res = call(t, e.r, http.MethodGet, "/api/v1/positions?per_page=100", a, "")
	if res.Status != 200 || strings.Contains(res.Raw, `"name":"Komandan"`) || !strings.Contains(res.Raw, `"name":"Anggota"`) || !strings.Contains(res.Raw, `"name":"Staf"`) {
		t.Fatalf("A lists positions: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, "/api/v1/positions", a, `{"name":"Boss","level":10}`); res.Status != 403 {
		t.Fatalf("A creates a position at the own level: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, "/api/v1/positions", a, `{"name":"Magang","level":2}`); res.Status != 201 {
		t.Fatalf("A creates a position below: %d %s", res.Status, res.Raw)
	}

	// the screens learn what to show: the permissions of the signed-in user
	res = call(t, e.r, http.MethodGet, "/api/v1/auth/permissions", a, "")
	if res.Status != 200 || !strings.Contains(res.Raw, `"GET /api/v1/users"`) || strings.Contains(res.Raw, `"GET /api/v1/rbac/endpoints"`) {
		t.Fatalf("permissions: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, "/api/v1/auth/permissions", "", ""); res.Status != 401 {
		t.Fatalf("permissions without a token: %d", res.Status)
	}
}

// Groups, units and positions are imported from a sheet by the users who see the whole tenant.
func TestStructureScope_Import(t *testing.T) {
	e, admin := userAdmin(t)

	for _, tc := range []struct{ path, header, good, bad string }{
		{"/api/v1/groups/import", "name,description,user_visibility,default_rank", "Kasir,Cashier,group,3", "Kasir,,nobody,3"},
		{"/api/v1/units/import", "code,name", "7,Pusat\n71,Cabang", "7x,Pusat"},
		{"/api/v1/positions/import", "name,level,description", "Staf,5,Staff", "Staf,9999,Staff"},
	} {
		w := e.raw(t, tc.path+"/template", admin)
		if w.Code != 200 || w.Body.Len() == 0 {
			t.Fatalf("%s template: %d", tc.path, w.Code)
		}
		bad := sheet(t, append([]string{tc.header}, strings.Split(tc.bad, "\n")...)...)
		body, ct := form(t, "x.xlsx", bad)
		if res := call(t, e.r, http.MethodPost, tc.path, admin, body, "Content-Type", ct); res.Status != 422 && res.Status != 400 {
			t.Fatalf("%s bad rows: %d %s", tc.path, res.Status, res.Raw)
		}
		good := sheet(t, append([]string{tc.header}, strings.Split(tc.good, "\n")...)...)
		body, ct = form(t, "x.xlsx", good)
		res := call(t, e.r, http.MethodPost, tc.path+"?dry_run=true", admin, body, "Content-Type", ct)
		if res.Status != 200 || !strings.Contains(res.Raw, `"created":0`) {
			t.Fatalf("%s dry run: %d %s", tc.path, res.Status, res.Raw)
		}
		body, ct = form(t, "x.xlsx", good)
		res = call(t, e.r, http.MethodPost, tc.path, admin, body, "Content-Type", ct)
		if res.Status != 200 || strings.Contains(res.Raw, `"created":0`) {
			t.Fatalf("%s import: %d %s", tc.path, res.Status, res.Raw)
		}
		// the same file again: the names are taken, nothing changes
		body, ct = form(t, "x.xlsx", good)
		if res := call(t, e.r, http.MethodPost, tc.path, admin, body, "Content-Type", ct); res.Status == 200 {
			t.Fatalf("%s imported twice: %s", tc.path, res.Raw)
		}
	}
	if res := call(t, e.r, http.MethodGet, "/api/v1/positions", admin, ""); !strings.Contains(res.Raw, `"description":"Staff"`) {
		t.Fatalf("the description is kept: %s", res.Raw)
	}
}
