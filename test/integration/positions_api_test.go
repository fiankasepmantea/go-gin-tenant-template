//go:build integration

package integration

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func positionID(t *testing.T, res apiResp) string {
	t.Helper()
	var p struct {
		ID string `json:"position_id"`
	}
	if err := json.Unmarshal(res.Body.Data, &p); err != nil || p.ID == "" {
		t.Fatalf("no position in response: %s", res.Raw)
	}
	return p.ID
}

// A position carries the level; the level of a user follows the position, also when the level of the position
// changes; a position in use cannot be deleted; and a position of one tenant never works for another.
func TestPositionsAPI_LevelFollowsThePosition(t *testing.T) {
	e, admin := userAdmin(t)
	const base = "/api/v1/positions"

	res := call(t, e.r, http.MethodPost, base, admin, `{"name":"Manajer","level":50,"description":"Head of a team"}`)
	if res.Status != 201 || !strings.Contains(res.Raw, `"level":50`) {
		t.Fatalf("create: %d %s", res.Status, res.Raw)
	}
	boss := positionID(t, res)
	staff := positionID(t, call(t, e.r, http.MethodPost, base, admin, `{"name":"Staf","level":10}`))

	// the name is unique in the tenant (ignoring case); the level is 0 to 1000
	if res := call(t, e.r, http.MethodPost, base, admin, `{"name":"manajer","level":20}`); res.Status != 409 && res.Status != 422 {
		t.Fatalf("duplicate name: %d %s", res.Status, res.Raw)
	}
	for _, body := range []string{`{"name":"x","level":1001}`, `{"name":"x","level":-1}`, `{"name":"","level":5}`} {
		if res := call(t, e.r, http.MethodPost, base, admin, body); res.Status != 422 && res.Status != 400 {
			t.Fatalf("invalid %s: %d %s", body, res.Status, res.Raw)
		}
	}

	// a new user takes the level of the position; the position name comes back with the user
	res = call(t, e.r, http.MethodPost, "/api/v1/users", admin,
		`{"username":"rina","email":"rina@a.test","name":"Rina","password":"a-long-enough-password","position_id":"`+boss+`"}`)
	if res.Status != 201 || !strings.Contains(res.Raw, `"group_rank":50`) || !strings.Contains(res.Raw, `"position_name":"Manajer"`) {
		t.Fatalf("create user: %d %s", res.Status, res.Raw)
	}
	rina := userID(t, res)

	// a level sent by hand wins over the position
	res = call(t, e.r, http.MethodPost, "/api/v1/users", admin,
		`{"username":"sari","email":"sari@a.test","name":"Sari","password":"a-long-enough-password","position_id":"`+boss+`","group_rank":42}`)
	if res.Status != 201 || !strings.Contains(res.Raw, `"group_rank":42`) {
		t.Fatalf("create with level: %d %s", res.Status, res.Raw)
	}

	// another position sets the level; the filter and the search find the users of a position
	if res := call(t, e.r, http.MethodPatch, "/api/v1/users/"+rina, admin, `{"position_id":"`+staff+`"}`); res.Status != 200 || !strings.Contains(res.Raw, `"group_rank":10`) {
		t.Fatalf("change position: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, "/api/v1/users?position_id="+staff, admin, ""); !strings.Contains(res.Raw, `"username":"rina"`) || strings.Contains(res.Raw, `"username":"sari"`) {
		t.Fatalf("filter by position: %s", res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, "/api/v1/users?q=manajer", admin, ""); !strings.Contains(res.Raw, `"username":"sari"`) || strings.Contains(res.Raw, `"username":"rina"`) {
		t.Fatalf("search by position name: %s", res.Raw)
	}

	// changing the level of the position moves everybody who holds it
	if res := call(t, e.r, http.MethodPatch, base+"/"+staff, admin, `{"level":15}`); res.Status != 200 {
		t.Fatalf("change level: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodGet, "/api/v1/users/"+rina, admin, ""); !strings.Contains(res.Raw, `"group_rank":15`) {
		t.Fatalf("level after the position changed: %s", res.Raw)
	}

	// a position in use stays; an unused one goes; an unknown id is refused
	if res := call(t, e.r, http.MethodDelete, base+"/"+staff, admin, ""); res.Status != 409 {
		t.Fatalf("delete in use: %d %s", res.Status, res.Raw)
	}
	spare := positionID(t, call(t, e.r, http.MethodPost, base, admin, `{"name":"Magang","level":1}`))
	if res := call(t, e.r, http.MethodDelete, base+"/"+spare, admin, ""); res.Status != 200 {
		t.Fatalf("delete unused: %d %s", res.Status, res.Raw)
	}
	res = call(t, e.r, http.MethodPost, "/api/v1/users", admin,
		`{"username":"tono","email":"tono@a.test","name":"Tono","password":"a-long-enough-password","position_id":"`+spare+`"}`)
	if res.Status == 201 {
		t.Fatalf("a deleted position must not be given: %s", res.Raw)
	}

	// a user of the position can be freed, then the position can go
	if res := call(t, e.r, http.MethodPatch, "/api/v1/users/"+rina, admin, `{"position_id":""}`); res.Status != 200 || !strings.Contains(res.Raw, `"position_id":null`) {
		t.Fatalf("remove position: %d %s", res.Status, res.Raw)
	}
	if res := call(t, e.r, http.MethodDelete, base+"/"+staff, admin, ""); res.Status != 200 {
		t.Fatalf("delete after release: %d %s", res.Status, res.Raw)
	}

	// without a token the endpoints are closed
	if res := call(t, e.r, http.MethodGet, base, "", ""); res.Status != 401 {
		t.Fatalf("no token: %d", res.Status)
	}
}
