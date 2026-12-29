//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// userAdmin logs in alice of tokoa as a member of a group that may use every endpoint.
func userAdmin(t *testing.T) (*rbacEnv, string) {
	t.Helper()
	e := setupRBAC(t)
	ctx := context.Background()
	e.sync(t)
	if _, err := e.prov.CreateGroup(ctx, "tokoa", "admin", ""); err != nil {
		t.Fatal(err)
	}
	if err := e.prov.SetUserGroup(ctx, "tokoa", "alice", "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.prov.GrantEndpoints(ctx, "tokoa", "admin", true, nil); err != nil {
		t.Fatal(err)
	}
	settle()
	return e, login(t, e.r, "/api/v1/auth/login", "tokoa", "alice", "password-of-alice-a")
}

func userID(t *testing.T, res apiResp) string {
	t.Helper()
	var u struct {
		ID string `json:"user_id"`
	}
	if err := json.Unmarshal(res.Body.Data, &u); err != nil || u.ID == "" {
		t.Fatalf("no user in response: %s", res.Raw)
	}
	return u.ID
}

func TestUsersAPI_Lifecycle(t *testing.T) {
	e, tok := userAdmin(t)
	const base = "/api/v1/users"

	res := call(t, e.r, http.MethodPost, base, tok,
		`{"username":"budi","email":"budi@a.test","name":"Budi","password":"a-long-enough-password"}`)
	if res.Status != 201 || strings.Contains(res.Raw, "password") {
		t.Fatalf("create: %d %s", res.Status, res.Raw)
	}
	id := userID(t, res)

	// the new user can log in, and only inside the own tenant
	budi := login(t, e.r, "/api/v1/auth/login", "tokoa", "budi", "a-long-enough-password")
	if res := call(t, e.r, http.MethodPost, "/api/v1/auth/login", "",
		`{"username":"budi","password":"a-long-enough-password"}`, "X-Tenant-Code", "tokob"); res.Status != 401 {
		t.Fatalf("login in the other tenant: %d", res.Status)
	}

	// duplicates (case-insensitive) are 409, a weak password is 422
	if res := call(t, e.r, http.MethodPost, base, tok,
		`{"username":"BUDI","email":"x@a.test","name":"B","password":"a-long-enough-password"}`); res.Status != 409 {
		t.Fatalf("duplicate: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, base, tok,
		`{"username":"siti","email":"siti@a.test","name":"Siti","password":"short"}`); res.Status != 422 {
		t.Fatalf("weak password: %d %s", res.Status, res.Raw)
	}
	// the same username is fine in the other tenant: alice exists in both
	if res := call(t, e.r, http.MethodGet, base+"?username=alice", tok, ""); res.Status != 200 ||
		strings.Count(res.Raw, `"alice"`) != 1 {
		t.Fatalf("list filter: %d %s", res.Status, res.Raw)
	}

	// a group of another tenant (or a random id) is refused
	if res := call(t, e.r, http.MethodPatch, base+"/"+id, tok,
		`{"group_id":"00000000-0000-7000-8000-000000000000"}`); res.Status != 422 {
		t.Fatalf("foreign group: %d %s", res.Status, res.Raw)
	}

	// admin sets a new password: old one stops working, sessions end
	if res := call(t, e.r, http.MethodPost, base+"/"+id+"/password", tok, `{"password":"another-long-password"}`); res.Status != 200 {
		t.Fatalf("set password: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, "/api/v1/auth/login", "",
		`{"username":"budi","password":"a-long-enough-password"}`, "X-Tenant-Code", "tokoa"); res.Status != 401 {
		t.Fatalf("old password: %d", res.Status)
	}
	_ = budi
	budi = login(t, e.r, "/api/v1/auth/login", "tokoa", "budi", "another-long-password")

	// patch: name changes, is_active=false locks the user out
	if res := call(t, e.r, http.MethodPatch, base+"/"+id, tok, `{"name":"Budi S"}`); res.Status != 200 || !strings.Contains(res.Raw, "Budi S") {
		t.Fatalf("patch: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, base+"/"+id, tok, `{}`); res.Status != 400 {
		t.Fatalf("empty patch: %d", res.Status)
	}
	if res := call(t, e.r, http.MethodPatch, base+"/"+id, tok, `{"is_active":false}`); res.Status != 200 {
		t.Fatalf("deactivate: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, base, budi, ""); res.Status != 401 {
		t.Fatalf("token of a deactivated user must stop working at refresh/login; access token status %d", res.Status)
	}
	if res := call(t, e.r, http.MethodPost, "/api/v1/auth/login", "",
		`{"username":"budi","password":"another-long-password"}`, "X-Tenant-Code", "tokoa"); res.Status != 401 {
		t.Fatalf("login of a deactivated user: %d", res.Status)
	}

	// delete
	if res := call(t, e.r, http.MethodDelete, base+"/"+id, tok, ""); res.Status != 200 {
		t.Fatalf("delete: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, base+"/"+id, tok, ""); res.Status != 404 {
		t.Fatalf("get after delete: %d", res.Status)
	}
}

func TestUsersAPI_TenantIsolationAndGuards(t *testing.T) {
	e, tok := userAdmin(t)
	const base = "/api/v1/users"

	// the user list of tokoa never shows tokob; alice of tokob cannot be reached by id either
	res := call(t, e.r, http.MethodGet, base, tok, "")
	if res.Status != 200 || strings.Contains(res.Raw, "alice@b.test") || strings.Contains(res.Raw, "root@x.test") {
		t.Fatalf("list leaks: %d %s", res.Status, res.Raw)
	}
	var alice string
	for _, u := range page2(t, res) {
		if u.Username == "alice" {
			alice = u.ID
		}
	}
	if alice == "" {
		t.Fatal("alice not listed")
	}
	// own account: neither deactivation nor deletion
	if res := call(t, e.r, http.MethodPatch, base+"/"+alice, tok, `{"is_active":false}`); res.Status != 403 {
		t.Fatalf("self deactivate: %d", res.Status)
	}
	if res := call(t, e.r, http.MethodDelete, base+"/"+alice, tok, ""); res.Status != 403 {
		t.Fatalf("self delete: %d", res.Status)
	}
	// not a uuid, unknown id
	if res := call(t, e.r, http.MethodGet, base+"/nope", tok, ""); res.Status != 404 {
		t.Fatalf("bad id: %d", res.Status)
	}
	// a member of a group without grants may not use the API
	if _, err := e.prov.CreateTenantUser(context.Background(), "tokoa", "carl", "carl@a.test", "Carl", "password-of-carl-aa"); err != nil {
		t.Fatal(err)
	}
	carl := login(t, e.r, "/api/v1/auth/login", "tokoa", "carl", "password-of-carl-aa")
	if res := call(t, e.r, http.MethodGet, base, carl, ""); res.Status != 403 {
		t.Fatalf("no grants: %d", res.Status)
	}
	// unauthenticated
	if res := call(t, e.r, http.MethodGet, base, "", ""); res.Status != 401 {
		t.Fatalf("anonymous: %d", res.Status)
	}
}

type listedUser struct {
	ID       string `json:"user_id"`
	Username string `json:"username"`
}

func page2(t *testing.T, res apiResp) []listedUser {
	t.Helper()
	var p struct {
		Data []listedUser `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Data, &p); err != nil {
		t.Fatalf("%v: %s", err, res.Raw)
	}
	return p.Data
}

func mustJSON(t *testing.T, raw []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
}

// A member of a group with user_visibility "group" sees only the users of the own group; users of another
// tenant never show up, even in a group with the same name. Everyone sees group_name.
func TestUsersAPI_GroupVisibility(t *testing.T) {
	e, admin := userAdmin(t)
	ctx := context.Background()
	const base = "/api/v1/users"
	read := []string{"GET /api/v1/users", "GET /api/v1/users/:id", "PATCH /api/v1/users/:id"}

	for _, tenantCode := range []string{"tokoa", "tokob"} {
		if _, err := e.prov.CreateGroupWith(ctx, tenantCode, "kasir", "", "group"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.prov.GrantEndpoints(ctx, tenantCode, "kasir", false, read); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []struct{ tenant, name string }{{"tokoa", "kasir1"}, {"tokoa", "kasir2"}, {"tokob", "kasir3"}} {
		if _, err := e.prov.CreateTenantUser(ctx, u.tenant, u.name, u.name+"@x.test", u.name, "password-of-"+u.name+"-aa"); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetUserGroup(ctx, u.tenant, u.name, "kasir"); err != nil {
			t.Fatal(err)
		}
	}
	settle()

	// the administrator (group "admin", visibility tenant) sees everyone, with the group name
	res := call(t, e.r, http.MethodGet, base, admin, "")
	if res.Status != 200 || !strings.Contains(res.Raw, `"group_name":"kasir"`) || !strings.Contains(res.Raw, `"group_name":"admin"`) {
		t.Fatalf("admin list: %d %s", res.Status, res.Raw)
	}
	names := map[string]string{}
	for _, u := range page2(t, res) {
		names[u.Username] = u.ID
	}
	for _, want := range []string{"alice", "kasir1", "kasir2"} {
		if names[want] == "" {
			t.Fatalf("admin does not see %s: %s", want, res.Raw)
		}
	}

	// kasir1 sees kasir1 and kasir2, not alice and not kasir3 of the other tenant
	kasir := login(t, e.r, "/api/v1/auth/login", "tokoa", "kasir1", "password-of-kasir1-aa")
	res = call(t, e.r, http.MethodGet, base, kasir, "")
	if res.Status != 200 {
		t.Fatalf("kasir list: %d %s", res.Status, res.Raw)
	}
	got := map[string]bool{}
	for _, u := range page2(t, res) {
		got[u.Username] = true
	}
	if len(got) != 2 || !got["kasir1"] || !got["kasir2"] {
		t.Fatalf("kasir sees %v: %s", got, res.Raw)
	}
	// a filter of the client cannot widen the list
	res = call(t, e.r, http.MethodGet, base+"?username=alice", kasir, "")
	if res.Status != 200 || strings.Contains(res.Raw, `"alice"`) {
		t.Fatalf("kasir filters for alice: %d %s", res.Status, res.Raw)
	}

	// by id: a mate yes, the administrator no (404, as if it did not exist), and no editing outside the group
	if res := call(t, e.r, http.MethodGet, base+"/"+names["kasir2"], kasir, ""); res.Status != 200 {
		t.Fatalf("get mate: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, base+"/"+names["alice"], kasir, ""); res.Status != 404 {
		t.Fatalf("get admin: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, base+"/"+names["alice"], kasir, `{"name":"x"}`); res.Status != 404 {
		t.Fatalf("patch admin: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, base+"/"+names["kasir2"], kasir, `{"group_id":""}`); res.Status != 403 {
		t.Fatalf("take a mate out of the group: %d %s", res.Status, res.Raw)
	}

	// the other tenant: kasir3 sees only kasir3
	other := login(t, e.r, "/api/v1/auth/login", "tokob", "kasir3", "password-of-kasir3-aa")
	res = call(t, e.r, http.MethodGet, base, other, "")
	if us := page2(t, res); res.Status != 200 || len(us) != 1 || us[0].Username != "kasir3" {
		t.Fatalf("other tenant list: %d %s", res.Status, res.Raw)
	}
}

// Inside a group that sees only itself, a manager sees the staff and the staff does not see the manager.
func TestUsersAPI_Hierarchy(t *testing.T) {
	e, admin := userAdmin(t)
	ctx := context.Background()
	const base = "/api/v1/users"

	if _, err := e.prov.CreateGroupWith(ctx, "tokoa", "finansial", "", "group"); err != nil {
		t.Fatal(err)
	}
	read := []string{"GET /api/v1/users", "GET /api/v1/users/:id", "PATCH /api/v1/users/:id"}
	if _, err := e.prov.GrantEndpoints(ctx, "tokoa", "finansial", false, read); err != nil {
		t.Fatal(err)
	}
	for name, rank := range map[string]int{"budi": 10, "dedi": 1, "agus": 1} {
		if _, err := e.prov.CreateTenantUser(ctx, "tokoa", name, name+"@x.test", name, "password-of-"+name+"-aa"); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetUserGroup(ctx, "tokoa", name, "finansial"); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetUserRank(ctx, "tokoa", name, rank); err != nil {
			t.Fatal(err)
		}
	}
	settle()

	ids := map[string]string{}
	for _, u := range page2(t, call(t, e.r, http.MethodGet, base+"?per_page=100", admin, "")) {
		ids[u.Username] = u.ID
	}
	usernames := func(token string) map[string]bool {
		res := call(t, e.r, http.MethodGet, base, token, "")
		if res.Status != 200 {
			t.Fatalf("list: %d %s", res.Status, res.Raw)
		}
		out := map[string]bool{}
		for _, u := range page2(t, res) {
			out[u.Username] = true
		}
		return out
	}

	budi := login(t, e.r, "/api/v1/auth/login", "tokoa", "budi", "password-of-budi-aa")
	if got := usernames(budi); len(got) != 3 || !got["budi"] || !got["dedi"] || !got["agus"] {
		t.Fatalf("manager sees %v", got)
	}
	dedi := login(t, e.r, "/api/v1/auth/login", "tokoa", "dedi", "password-of-dedi-aa")
	if got := usernames(dedi); len(got) != 2 || !got["dedi"] || !got["agus"] || got["budi"] {
		t.Fatalf("staff sees %v", got)
	}
	if res := call(t, e.r, http.MethodGet, base+"/"+ids["budi"], dedi, ""); res.Status != 404 {
		t.Fatalf("staff gets the manager: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, base+"/"+ids["budi"], dedi, `{"name":"x"}`); res.Status != 404 {
		t.Fatalf("staff edits the manager: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, base+"/"+ids["agus"], dedi, `{"group_rank":5}`); res.Status != 403 {
		t.Fatalf("staff lifts a peer above themselves: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, base+"/"+ids["dedi"], budi, ""); res.Status != 200 || !strings.Contains(res.Raw, `"group_rank":1`) {
		t.Fatalf("manager gets staff: %d %s", res.Status, res.Raw)
	}
}

// One tenant, one organisation: a user whose group has visibility "unit" sees the own unit and every unit below,
// never above or beside. The same holds for opening, editing and creating users.
func TestUsersAPI_UnitTree(t *testing.T) {
	e, admin := userAdmin(t)
	ctx := context.Background()
	const base = "/api/v1/users"

	if _, err := e.prov.CreateGroupWith(ctx, "tokoa", "komando", "", "unit"); err != nil {
		t.Fatal(err)
	}
	read := []string{"GET /api/v1/users", "GET /api/v1/users/:id", "POST /api/v1/users", "PATCH /api/v1/users/:id", "POST /api/v1/users/:id/transfer"}
	if _, err := e.prov.GrantEndpoints(ctx, "tokoa", "komando", false, read); err != nil {
		t.Fatal(err)
	}
	for _, un := range [][2]string{{"1", "Mabes"}, {"123", "Polda Jabar"}, {"124", "Polda Jateng"}, {"12345", "Polres Bandung"}, {"1234567", "Polsek Cibiru"}} {
		if _, err := e.prov.CreateUnit(ctx, "tokoa", un[0], un[1]); err != nil {
			t.Fatal(err)
		}
	}
	// a unit code is unique in the tenant, and digits only
	if _, err := e.prov.CreateUnit(ctx, "tokoa", "123", "Again"); err == nil {
		t.Fatal("a second unit with the same code must be refused")
	}
	if _, err := e.prov.CreateUnit(ctx, "tokoa", "12x", "Bad"); err == nil {
		t.Fatal("a unit code with letters must be refused")
	}
	members := map[string]string{"mabes": "1", "jabar": "123", "jateng": "124", "bandung": "12345", "cibiru": "1234567"}
	for name, code := range members {
		if _, err := e.prov.CreateTenantUser(ctx, "tokoa", name, name+"@x.test", name, "password-of-"+name+"-aa"); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetUserGroup(ctx, "tokoa", name, "komando"); err != nil {
			t.Fatal(err)
		}
		if err := e.prov.SetUserUnit(ctx, "tokoa", name, code); err != nil {
			t.Fatal(err)
		}
	}
	settle()

	ids := map[string]string{}
	for _, u := range page2(t, call(t, e.r, http.MethodGet, base+"?per_page=100", admin, "")) {
		ids[u.Username] = u.ID
	}
	usernames := func(token string) map[string]bool {
		res := call(t, e.r, http.MethodGet, base+"?per_page=100", token, "")
		if res.Status != 200 {
			t.Fatalf("list: %d %s", res.Status, res.Raw)
		}
		out := map[string]bool{}
		for _, u := range page2(t, res) {
			out[u.Username] = true
		}
		return out
	}
	login := func(name string) string {
		return login(t, e.r, "/api/v1/auth/login", "tokoa", name, "password-of-"+name+"-aa")
	}

	mabes, jabar, cibiru := login("mabes"), login("jabar"), login("cibiru")
	if got := usernames(mabes); len(got) != 5 {
		t.Fatalf("mabes sees %v, want everyone", got)
	}
	if got := usernames(jabar); len(got) != 3 || !got["jabar"] || !got["bandung"] || !got["cibiru"] {
		t.Fatalf("polda jabar sees %v, want itself and the units below", got)
	}
	if got := usernames(cibiru); len(got) != 1 || !got["cibiru"] {
		t.Fatalf("polsek cibiru sees %v, want only itself", got)
	}
	// a client cannot widen the list with its own filter
	if res := call(t, e.r, http.MethodGet, base+"?unit_id="+ids["mabes"], jabar, ""); res.Status != 200 || strings.Contains(res.Raw, `"username":"mabes"`) {
		t.Fatalf("filter widened the list: %d %s", res.Status, res.Raw)
	}

	// one user: below is visible and carries unit_code and unit_name, above and beside answer 404
	if res := call(t, e.r, http.MethodGet, base+"/"+ids["cibiru"], jabar, ""); res.Status != 200 ||
		!strings.Contains(res.Raw, `"unit_code":"1234567"`) || !strings.Contains(res.Raw, `"unit_name":"Polsek Cibiru"`) {
		t.Fatalf("polda gets polsek: %d %s", res.Status, res.Raw)
	}
	for _, name := range []string{"mabes", "jateng"} {
		if res := call(t, e.r, http.MethodGet, base+"/"+ids[name], jabar, ""); res.Status != 404 {
			t.Fatalf("polda jabar gets %s: %d %s", name, res.Status, res.Raw)
		}
		if res := call(t, e.r, http.MethodPatch, base+"/"+ids[name], jabar, `{"name":"x"}`); res.Status != 404 {
			t.Fatalf("polda jabar edits %s: %d %s", name, res.Status, res.Raw)
		}
	}
	if res := call(t, e.r, http.MethodGet, base+"/"+ids["bandung"], cibiru, ""); res.Status != 404 {
		t.Fatalf("polsek gets the polres above: %d %s", res.Status, res.Raw)
	}

	// units come from the administrator's list
	unitIDs := map[string]string{}
	var units struct {
		Data []struct {
			ID   string `json:"unit_id"`
			Code string `json:"code"`
		} `json:"data"`
	}
	res := call(t, e.r, http.MethodGet, "/api/v1/units?per_page=100", admin, "")
	if res.Status != 200 {
		t.Fatalf("units: %d %s", res.Status, res.Raw)
	}
	mustJSON(t, res.Body.Data, &units)
	for _, u := range units.Data {
		unitIDs[u.Code] = u.ID
	}
	if len(unitIDs) != 5 {
		t.Fatalf("units: %s", res.Raw)
	}
	// the commander may only move or create users in the own unit and below
	// the plain edit does not move anyone: that is the Transfer action, a permission of its own
	if res := call(t, e.r, http.MethodPatch, base+"/"+ids["bandung"], jabar, `{"unit_id":"`+unitIDs["1234567"]+`"}`); res.Status != 403 {
		t.Fatalf("move with the plain edit: %d %s", res.Status, res.Raw)
	}
	move := base + "/" + ids["bandung"] + "/transfer"
	if res := call(t, e.r, http.MethodPost, move, jabar, `{"unit_id":"`+unitIDs["1234567"]+`"}`); res.Status != 200 {
		t.Fatalf("move down: %d %s", res.Status, res.Raw)
	}
	for _, code := range []string{"1", "124"} {
		if res := call(t, e.r, http.MethodPost, move, jabar, `{"unit_id":"`+unitIDs[code]+`"}`); res.Status != 403 {
			t.Fatalf("move to %s: %d %s", code, res.Status, res.Raw)
		}
	}
	if res := call(t, e.r, http.MethodPost, move, jabar, `{}`); res.Status != 400 {
		t.Fatalf("move to nowhere: %d %s", res.Status, res.Raw)
	}
	newUser := func(name, unit string) string {
		return `{"username":"` + name + `","email":"` + name + `@x.test","name":"` + name + `","password":"password-of-` + name + `-aa","unit_id":"` + unit + `"}`
	}
	if res := call(t, e.r, http.MethodPost, base, jabar, newUser("anggota", unitIDs["12345"])); res.Status != 201 {
		t.Fatalf("create below: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, base, jabar, newUser("intruder", unitIDs["124"])); res.Status != 403 {
		t.Fatalf("create beside: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPost, base, jabar, newUser("sneak", unitIDs["1"])); res.Status != 403 {
		t.Fatalf("create above: %d %s", res.Status, res.Raw)
	}
	// a unit that has users or units below cannot be deleted
	if res := call(t, e.r, http.MethodDelete, "/api/v1/units/"+unitIDs["123"], admin, ""); res.Status != 409 {
		t.Fatalf("delete a unit with units below: %d %s", res.Status, res.Raw)
	}
}

// A person with two roles: the primary group plus extra groups. Permissions add up, a group that is still an
// extra group of someone cannot be deleted, and a user who is limited to their group cannot hand out groups.
func TestUsersAPI_ExtraGroups(t *testing.T) {
	e, admin := userAdmin(t)
	ctx := context.Background()
	const base = "/api/v1/users"

	reader, err := e.prov.CreateGroupWith(ctx, "tokoa", "membaca-user", "", "tenant")
	if err != nil {
		t.Fatal(err)
	}
	lister, err := e.prov.CreateGroupWith(ctx, "tokoa", "membaca-grup", "", "tenant")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.prov.GrantEndpoints(ctx, "tokoa", "membaca-user", false, []string{"GET /api/v1/users"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.prov.GrantEndpoints(ctx, "tokoa", "membaca-grup", false, []string{"GET /api/v1/groups"}); err != nil {
		t.Fatal(err)
	}

	// created with two roles through the API
	body := `{"username":"duahat","email":"duahat@x.test","name":"Dua Hat","password":"password-of-duahat-aa","group_id":"` +
		reader.ID + `","extra_group_ids":["` + lister.ID + `","` + reader.ID + `"]}`
	res := call(t, e.r, http.MethodPost, base, admin, body)
	if res.Status != 201 || !strings.Contains(res.Raw, `"name":"membaca-grup"`) || strings.Contains(res.Raw, `"extra_groups":[{"group_id":"`+reader.ID) {
		t.Fatalf("create: %d %s", res.Status, res.Raw)
	}
	// one role only
	if _, err := e.prov.CreateTenantUser(ctx, "tokoa", "satuhat", "satuhat@x.test", "Satu Hat", "password-of-satuhat-aa"); err != nil {
		t.Fatal(err)
	}
	if err := e.prov.SetUserGroup(ctx, "tokoa", "satuhat", "membaca-user"); err != nil {
		t.Fatal(err)
	}
	settle()

	two := login(t, e.r, "/api/v1/auth/login", "tokoa", "duahat", "password-of-duahat-aa")
	one := login(t, e.r, "/api/v1/auth/login", "tokoa", "satuhat", "password-of-satuhat-aa")
	for _, tc := range []struct {
		name, token, path string
		want              int
	}{
		{"two roles: first role", two, base, 200},
		{"two roles: second role", two, "/api/v1/groups", 200},
		{"one role: own role", one, base, 200},
		{"one role: the other role is not theirs", one, "/api/v1/groups", 403},
	} {
		if got := call(t, e.r, http.MethodGet, tc.path, tc.token, "").Status; got != tc.want {
			t.Errorf("%s: status %d, want %d", tc.name, got, tc.want)
		}
	}

	// the list and the single user carry the extra groups
	var id string
	for _, u := range page2(t, call(t, e.r, http.MethodGet, base+"?per_page=100", admin, "")) {
		if u.Username == "duahat" {
			id = u.ID
		}
	}
	if res := call(t, e.r, http.MethodGet, base+"/"+id, admin, ""); res.Status != 200 || !strings.Contains(res.Raw, `"extra_groups":[{"group_id":"`+lister.ID+`","name":"membaca-grup"}]`) {
		t.Fatalf("get: %d %s", res.Status, res.Raw)
	}

	// an extra group cannot be deleted while someone has it
	if res := call(t, e.r, http.MethodDelete, "/api/v1/groups/"+lister.ID, admin, ""); res.Status != 409 {
		t.Fatalf("delete an extra group: %d %s", res.Status, res.Raw)
	}
	// an unknown group is refused
	if res := call(t, e.r, http.MethodPatch, base+"/"+id, admin, `{"extra_group_ids":["00000000-0000-7000-8000-000000000000"]}`); res.Status != 400 {
		t.Fatalf("unknown group: %d %s", res.Status, res.Raw)
	}
	// removing them all (only extra_group_ids in the request) takes the second role away, and the group can go
	if res := call(t, e.r, http.MethodPatch, base+"/"+id, admin, `{"extra_group_ids":[]}`); res.Status != 200 || !strings.Contains(res.Raw, `"extra_groups":[]`) {
		t.Fatalf("clear: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodDelete, "/api/v1/groups/"+lister.ID, admin, ""); res.Status != 204 && res.Status != 200 {
		t.Fatalf("delete the group after: %d %s", res.Status, res.Raw)
	}

	// CLI path
	if err := e.prov.AddUserGroup(ctx, "tokoa", "satuhat", "membaca-user"); err == nil {
		t.Fatal("the primary group is not an extra group")
	}
}

// A move between units or groups leaves a history; the picture of a user is a file of the tenant, shown to the
// users who see that person; the default rank of a group fills the rank of a new member; text filters contain.
func TestUsersAPI_ProfileTransfersAndPicture(t *testing.T) {
	e, admin := userAdmin(t)
	ctx := context.Background()
	const base = "/api/v1/users"

	ga, err := e.prov.CreateGroupWith(ctx, "tokoa", "polres", "", "tenant")
	if err != nil {
		t.Fatal(err)
	}
	gb, err := e.prov.CreateGroupWith(ctx, "tokoa", "polsek", "", "tenant")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.prov.SetGroupDefaultRank(ctx, "tokoa", "polsek", 30); err != nil {
		t.Fatal(err)
	}
	if err := e.prov.SetGroupDefaultRank(ctx, "tokoa", "polsek", 5000); err == nil {
		t.Fatal("a default rank above 1000 must be refused")
	}
	settle()

	// the rank of a new member comes from the group when none is sent, and an explicit rank wins
	res := call(t, e.r, http.MethodPost, base, admin,
		`{"username":"andi","email":"andi@x.test","name":"Andi Satu","password":"password-of-andi-aaa","group_id":"`+gb.ID+`"}`)
	if res.Status != 201 || !strings.Contains(res.Raw, `"group_rank":30`) {
		t.Fatalf("default rank: %d %s", res.Status, res.Raw)
	}
	andi := userID(t, res)

	// ?q= looks in name, username, email and the name of the group
	for q, want := range map[string]bool{"ANDI": true, "satu": true, "x.test": true, "polsek": true, "polres": false, "zzz": false, "100%": false} {
		res = call(t, e.r, http.MethodGet, base+"?q="+url.QueryEscape(q), admin, "")
		if res.Status != 200 || strings.Contains(res.Raw, `"username":"andi"`) != want {
			t.Fatalf("search %q: want found=%v, got %d %s", q, want, res.Status, res.Raw)
		}
	}
	res = call(t, e.r, http.MethodPost, base, admin,
		`{"username":"budi2","email":"budi2@x.test","name":"Budi Dua","password":"password-of-budi-aaa","group_id":"`+gb.ID+`","group_rank":7}`)
	if res.Status != 201 || !strings.Contains(res.Raw, `"group_rank":7`) {
		t.Fatalf("explicit rank: %d %s", res.Status, res.Raw)
	}

	// text filters contain the text, ignoring case; % and _ are plain characters
	got := page2(t, call(t, e.r, http.MethodGet, base+"?name=SATU", admin, ""))
	if len(got) != 1 || got[0].Username != "andi" {
		t.Fatalf("contains filter: %+v", got)
	}
	if got := page2(t, call(t, e.r, http.MethodGet, base+"?username=%25", admin, "")); len(got) != 0 {
		t.Fatalf("a percent sign is not a wildcard: %+v", got)
	}

	// a move is recorded, newest first; nothing is recorded when neither group nor unit changes
	if res := call(t, e.r, http.MethodPatch, base+"/"+andi, admin, `{"name":"Andi Satu B"}`); res.Status != 200 {
		t.Fatalf("rename: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodPatch, base+"/"+andi, admin, `{"group_id":"`+ga.ID+`"}`); res.Status != 200 {
		t.Fatalf("move: %d %s", res.Status, res.Raw)
	}
	res = call(t, e.r, http.MethodGet, base+"/"+andi+"/transfers", admin, "")
	var moves []struct {
		From *string `json:"from_group_name"`
		To   *string `json:"to_group_name"`
	}
	mustJSON(t, res.Body.Data, &moves)
	if res.Status != 200 || len(moves) != 1 || moves[0].From == nil || *moves[0].From != "polsek" || moves[0].To == nil || *moves[0].To != "polres" {
		t.Fatalf("transfers: %d %s", res.Status, res.Raw)
	}

	// the picture: an image is kept, anything else is refused, the old picture goes when a new one is set
	body, ct := form(t, "me.png", pngBytes(64))
	res = call(t, e.r, http.MethodPut, base+"/"+andi+"/avatar", admin, body, "Content-Type", ct)
	if res.Status != 200 || !strings.Contains(res.Raw, `"avatar_file_id":"`) {
		t.Fatalf("set picture: %d %s", res.Status, res.Raw)
	}
	body, ct = form(t, "notes.txt", []byte("not an image at all"))
	if res := call(t, e.r, http.MethodPut, base+"/"+andi+"/avatar", admin, body, "Content-Type", ct); res.Status != 422 {
		t.Fatalf("text as picture: %d %s", res.Status, res.Raw)
	}
	body, ct = form(t, "doc.pdf", []byte("%PDF-1.4\n%fake"))
	if res := call(t, e.r, http.MethodPut, base+"/"+andi+"/avatar", admin, body, "Content-Type", ct); res.Status != 422 {
		t.Fatalf("pdf as picture: %d %s", res.Status, res.Raw)
	}
	img := e.raw(t, "/api/v1/auth/users/"+andi+"/avatar", admin)
	if img.Code != 200 || img.Header().Get("Content-Type") != "image/png" || img.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("read picture: %d %v", img.Code, img.Header())
	}

	// who am I
	me := call(t, e.r, http.MethodGet, "/api/v1/auth/profile", admin, "")
	if me.Status != 200 || !strings.Contains(me.Raw, `"username":"alice"`) {
		t.Fatalf("profile: %d %s", me.Status, me.Raw)
	}

	if res := call(t, e.r, http.MethodDelete, base+"/"+andi+"/avatar", admin, ""); res.Status != 200 || strings.Contains(res.Raw, `"avatar_file_id":"`) {
		t.Fatalf("remove picture: %d %s", res.Status, res.Raw)
	}
	if got := e.raw(t, "/api/v1/auth/users/"+andi+"/avatar", admin).Code; got != 404 {
		t.Fatalf("picture after removal: %d", got)
	}
}
