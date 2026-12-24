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

// A commander (group komando, level 50, in unit 1) manages the members of the groups below their level in the
// units below, adds and changes those groups, and never a group without a level (the administrator group).
func TestStructureScope_Commander(t *testing.T) {
	e, admin := userAdmin(t)
	ctx := context.Background()
	const users = "/api/v1/users"

	for _, u := range [][2]string{{"1", "Mabes"}, {"12", "Polda"}, {"123", "Cibiru"}} {
		if _, err := e.prov.CreateUnit(ctx, "tokoa", u[0], u[1]); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []struct {
		name string
		rank int
	}{{"komando", 50}, {"anggota", 10}} {
		if _, err := e.prov.CreateGroupWith(ctx, "tokoa", g.name, "", "unit"); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetGroupDefaultRank(ctx, "tokoa", g.name, g.rank); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.prov.GrantEndpoints(ctx, "tokoa", "komando", false, []string{
		"GET /api/v1/users", "GET /api/v1/users/:id", "POST /api/v1/users", "PATCH /api/v1/users/:id", "DELETE /api/v1/users/:id",
		"GET /api/v1/users/:id/transfers", "GET /api/v1/groups", "POST /api/v1/groups", "PATCH /api/v1/groups/:id",
		"DELETE /api/v1/groups/:id", "GET /api/v1/units", "GET /api/v1/positions",
	}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct{ name, group, unit string }{{"mabes", "komando", "1"}, {"anggota-a", "anggota", "123"}} {
		if _, err := e.prov.CreateTenantUser(ctx, "tokoa", m.name, m.name+"@x.test", m.name, "password-of-"+m.name+"-aa"); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetUserGroup(ctx, "tokoa", m.name, m.group); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetUserUnit(ctx, "tokoa", m.name, m.unit); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.prov.SetUserRank(ctx, "tokoa", "mabes", 50); err != nil {
		t.Fatal(err)
	}
	if err := e.prov.SetUserRank(ctx, "tokoa", "anggota-a", 10); err != nil {
		t.Fatal(err)
	}
	settle()

	ids := map[string]string{}
	for _, u := range page2(t, call(t, e.r, http.MethodGet, users+"?per_page=100", admin, "")) {
		ids[u.Username] = u.ID
	}
	groupIDs := map[string]string{}
	res := call(t, e.r, http.MethodGet, "/api/v1/groups?per_page=100", admin, "")
	for _, name := range []string{"komando", "anggota"} {
		i := strings.Index(res.Raw, `"name":"`+name+`"`)
		if i < 0 {
			t.Fatalf("group %s: %s", name, res.Raw)
		}
		j := strings.LastIndex(res.Raw[:i], `"group_id":"`) + len(`"group_id":"`)
		groupIDs[name] = res.Raw[j : j+36]
	}
	m := login(t, e.r, "/api/v1/auth/login", "tokoa", "mabes", "password-of-mabes-aa")

	// the member of another group, in a unit below, is the commander's to manage
	res = call(t, e.r, http.MethodGet, users+"/"+ids["anggota-a"], m, "")
	if res.Status != 200 || !strings.Contains(res.Raw, `"can_manage":true`) {
		t.Fatalf("mabes gets the member: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, users+"/"+ids["anggota-a"], m, `{"name":"Alpha"}`); res.Status != 200 {
		t.Fatalf("mabes edits the member: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, users+"/"+ids["anggota-a"], m, `{"is_active":false}`); res.Status != 200 {
		t.Fatalf("mabes deactivates the member: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, users+"/"+ids["anggota-a"]+"/transfers", m, ""); res.Status != 200 {
		t.Fatalf("mabes reads the history of the member: %d %s", res.Status, res.Raw)
	}
	// a user of a group without a level (the administrator) is not theirs, and not even visible beside the tree
	if res := call(t, e.r, http.MethodPatch, users+"/"+ids["alice"], m, `{"name":"x"}`); res.Status == 200 {
		t.Fatalf("mabes edits the administrator: %d %s", res.Status, res.Raw)
	}
	// a new user of the group below, in a unit below
	units := call(t, e.r, http.MethodGet, "/api/v1/units?per_page=100", m, "")
	i := strings.Index(units.Raw, `"code":"123"`)
	if i < 0 {
		t.Fatalf("units: %s", units.Raw)
	}
	j := strings.LastIndex(units.Raw[:i], `"unit_id":"`) + len(`"unit_id":"`)
	body := `{"username":"anggota-d","email":"d@x.test","name":"D","password":"password-of-d-aaaaa","group_id":"` + groupIDs["anggota"] + `","unit_id":"` + units.Raw[j:j+36] + `"}`
	if res := call(t, e.r, http.MethodPost, users, m, body); res.Status != 201 {
		t.Fatalf("mabes adds a member: %d %s", res.Status, res.Raw)
	}
	// ... but not a user of the own group in the unit of a peer level: a group above or without level is refused
	body = strings.Replace(body, groupIDs["anggota"], "00000000-0000-7000-8000-000000000000", 1)
	body = strings.Replace(body, "anggota-d", "anggota-e", 1)
	body = strings.Replace(body, "d@x.test", "e@x.test", 1)
	if res := call(t, e.r, http.MethodPost, users, m, body); res.Status == 201 {
		t.Fatalf("mabes adds a user to an unknown group: %s", res.Raw)
	}

	// groups: the own one and the one below, never the administrator group; only the one below is changeable
	res = call(t, e.r, http.MethodGet, "/api/v1/groups?per_page=100", m, "")
	if res.Status != 200 || !strings.Contains(res.Raw, `"name":"anggota"`) || !strings.Contains(res.Raw, `"name":"komando"`) || strings.Contains(res.Raw, `"name":"admin"`) {
		t.Fatalf("mabes lists groups: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, "/api/v1/groups/"+groupIDs["anggota"], m, `{"description":"members"}`); res.Status != 200 {
		t.Fatalf("mabes edits the group below: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, "/api/v1/groups/"+groupIDs["komando"], m, `{"description":"x"}`); res.Status != 403 {
		t.Fatalf("mabes edits the own group: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, "/api/v1/groups", m, `{"name":"taruna","default_rank":20}`); res.Status != 201 {
		t.Fatalf("mabes adds a group below: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, "/api/v1/groups", m, `{"name":"rival","default_rank":50}`); res.Status != 403 {
		t.Fatalf("mabes adds a group at the own level: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodDelete, "/api/v1/groups/"+groupIDs["anggota"], m, ""); res.Status != 409 {
		t.Fatalf("mabes deletes a group that has users: %d %s", res.Status, res.Raw)
	}
}
