//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"net/http"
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
