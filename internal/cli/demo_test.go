package cli

import (
	"regexp"
	"strings"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/group"
)

func TestDemoPlan(t *testing.T) {
	plan := demoPlan("demo")
	if len(plan) != 3 || plan[0].Code != "demo" || plan[1].Code != "demo-b" || plan[2].Code != "demo-mabes" {
		t.Fatalf("tenants: %+v", plan)
	}
	for _, tn := range plan {
		groups := map[string]demoGroup{}
		units := map[string]bool{}
		for _, un := range tn.Units {
			if !regexp.MustCompile(`^[0-9]{1,30}$`).MatchString(un.Code) || units[un.Code] {
				t.Errorf("%s: unit code %q is not unique digits", tn.Code, un.Code)
			}
			units[un.Code] = true
		}
		for _, g := range tn.Groups {
			if _, err := checkVisibility(g.Visibility); err != nil {
				t.Errorf("%s/%s: %v", tn.Code, g.Name, err)
			}
			if g.DefaultRank < 0 || g.DefaultRank > 1000 {
				t.Errorf("%s/%s: default rank %d is out of range", tn.Code, g.Name, g.DefaultRank)
			}
			if !g.All && len(g.Endpoints) == 0 {
				t.Errorf("%s/%s has no grants", tn.Code, g.Name)
			}
			for _, e := range g.Endpoints {
				if m, path, ok := strings.Cut(e, " "); !ok || m == "" || !strings.HasPrefix(path, "/api/v1/") {
					t.Errorf("%s/%s: endpoint %q is not \"METHOD /api/v1/...\"", tn.Code, g.Name, e)
				}
			}
			groups[g.Name] = g
		}
		held := map[string]bool{}
		names := map[string]bool{}
		for _, ps := range tn.Positions {
			if ps.Name == "" || ps.Level < 0 || ps.Level > 1000 || names[strings.ToLower(ps.Name)] {
				t.Errorf("%s: position %+v is empty, out of range or repeated", tn.Code, ps)
			}
			names[strings.ToLower(ps.Name)] = true
			for _, h := range ps.Holders {
				if held[h] {
					t.Errorf("%s: user %s holds two positions", tn.Code, h)
				}
				held[h] = true
				found := false
				for _, u := range tn.Users {
					if u.Username == h {
						found = true
						// the level of a user is the level of the position: the demo shows that, so they must agree
						if u.Rank != ps.Level {
							t.Errorf("%s: user %s has rank %d but position %s has level %d", tn.Code, h, u.Rank, ps.Name, ps.Level)
						}
					}
				}
				if !found {
					t.Errorf("%s: position %s is held by unknown user %q", tn.Code, ps.Name, h)
				}
			}
		}
		for _, u := range tn.Users {
			if len(u.Username) < 3 {
				t.Errorf("username %q is too short", u.Username)
			}
			if u.Rank < 0 || u.Rank > 1000 {
				t.Errorf("%s: rank %d is out of range", u.Username, u.Rank)
			}
			if _, ok := groups[u.Group]; !ok {
				t.Errorf("%s: user %s is in unknown group %q", tn.Code, u.Username, u.Group)
			}
			if u.UnitCode != "" && !units[u.UnitCode] {
				t.Errorf("%s: user %s is in unknown unit %q", tn.Code, u.Username, u.UnitCode)
			}
		}
	}
	// The hierarchy demo: the manager ranks above every staff member of the same group.
	manager, staff := -1, 1<<30
	for _, u := range plan[0].Users {
		switch {
		case u.Username == "budi":
			manager = u.Rank
		case u.Group == "finansial" && u.Rank < staff:
			staff = u.Rank
		}
	}
	if manager <= staff {
		t.Errorf("budi (rank %d) must rank above his staff (lowest %d)", manager, staff)
	}
	// The point of the demo: the same group name in two tenants, both limited to the own group.
	if plan[0].Groups[2].Name != "kasir" || plan[1].Groups[0].Name != "kasir" ||
		plan[0].Groups[2].Visibility != group.VisibilityGroup || plan[1].Groups[0].Visibility != group.VisibilityGroup {
		t.Error("both tenants must have a kasir group that sees only its own group")
	}
}

func TestCheckVisibility(t *testing.T) {
	for in, want := range map[string]string{"": "tenant", "tenant": "tenant", "group": "group", "unit": "unit"} {
		if got, err := checkVisibility(in); err != nil || got != want {
			t.Errorf("checkVisibility(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := checkVisibility("everyone"); err == nil {
		t.Error("an unknown visibility must be refused")
	}
}

// The organisation demo: every unit but Mabes has a parent whose code is a prefix of its own, and the two
// poldas are beside each other (neither code is a prefix of the other).
func TestDemoPlan_UnitTree(t *testing.T) {
	org := demoPlan("demo")[2]
	codes := map[string]string{}
	for _, u := range org.Units {
		codes[u.Code] = u.Name
	}
	for code := range codes {
		if code == "1" {
			continue
		}
		parent := false
		for other := range codes {
			if other != code && strings.HasPrefix(code, other) {
				parent = true
			}
		}
		if !parent {
			t.Errorf("unit %s has no unit above it", code)
		}
	}
	if strings.HasPrefix("124", "123") || strings.HasPrefix("123", "124") {
		t.Error("the two poldas must be beside each other")
	}
	for _, g := range org.Groups {
		if g.Name == "komando" && g.Visibility != group.VisibilityUnit {
			t.Error("komando must see by unit")
		}
	}
}

// The superiors of the organisation demo manage their people and their units from the console: every button of
// those screens needs a grant, otherwise it answers "no permission" (a bug that was found by clicking).
func TestDemoPlan_CommanderCanUseTheScreens(t *testing.T) {
	var komando demoGroup
	for _, g := range demoPlan("demo")[2].Groups {
		if g.Name == "komando" {
			komando = g
		}
	}
	have := map[string]bool{}
	for _, e := range komando.Endpoints {
		have[e] = true
	}
	for _, want := range []string{
		"GET /api/v1/users", "POST /api/v1/users", "PATCH /api/v1/users/:id", "DELETE /api/v1/users/:id", "POST /api/v1/users/import",
		"GET /api/v1/units", "POST /api/v1/units", "PATCH /api/v1/units/:id", "DELETE /api/v1/units/:id",
		"GET /api/v1/groups", "POST /api/v1/groups", "PATCH /api/v1/groups/:id", "DELETE /api/v1/groups/:id",
		"GET /api/v1/groups/import/template", "POST /api/v1/groups/import", "GET /api/v1/positions",
		"GET /api/v1/users/import/template", "GET /api/v1/units/import/template", "POST /api/v1/units/import",
		"GET /api/v1/positions/import/template", "POST /api/v1/positions/import",
	} {
		if !have[want] {
			t.Errorf("komando has no grant for %q", want)
		}
	}
	for e := range have {
		if strings.Contains(e, "/permissions") || strings.Contains(e, "rbac") {
			t.Errorf("komando must not decide permissions (the job of the administrator): %q", e)
		}
	}
}

// A Kapolsek adds and manages the members below but changes nothing of the structure: no import or structure buttons.
func TestDemoPlan_KapolsekManagesMembersOnly(t *testing.T) {
	org := demoPlan("demo")[2]
	var kap demoGroup
	for _, g := range org.Groups {
		if g.Name == "kapolsek" {
			kap = g
		}
	}
	if kap.Name == "" || kap.Visibility != group.VisibilityUnit || kap.DefaultRank >= 70 {
		t.Fatalf("the demo needs a kapolsek group that sees by unit, below the superiors: %+v", kap)
	}
	have := map[string]bool{}
	for _, e := range kap.Endpoints {
		have[e] = true
	}
	for _, want := range []string{"POST /api/v1/users", "PATCH /api/v1/users/:id", "DELETE /api/v1/users/:id", "GET /api/v1/users/:id/transfers"} {
		if !have[want] {
			t.Errorf("kapolsek has no grant for %q", want)
		}
	}
	for _, no := range []string{"POST /api/v1/users/import", "POST /api/v1/units", "POST /api/v1/positions", "POST /api/v1/groups"} {
		if have[no] {
			t.Errorf("kapolsek must not have %q", no)
		}
	}
	for _, u := range org.Users {
		if strings.HasPrefix(u.Username, "polsek") && u.Group != "kapolsek" {
			t.Errorf("%s is the head of a polsek and belongs to kapolsek, not %s", u.Username, u.Group)
		}
	}
}

// A member of a unit only reads: a button that changes something must not be granted, and the two members of the
// same polsek are peers (the demo of the rule "you manage only the levels below yours").
func TestDemoPlan_MemberOnlyReads(t *testing.T) {
	org := demoPlan("demo")[2]
	var anggota demoGroup
	for _, g := range org.Groups {
		if g.Name == "anggota" {
			anggota = g
		}
	}
	if anggota.Name == "" || anggota.Visibility != group.VisibilityUnit {
		t.Fatal("the organisation demo needs an anggota group that sees by unit")
	}
	for _, e := range anggota.Endpoints {
		if m, _, _ := strings.Cut(e, " "); m != "GET" && e != "PUT "+routeAvatar {
			t.Errorf("anggota must only read, but has %q", e)
		}
	}
	peers := 0
	for _, u := range org.Users {
		if u.Group == "anggota" && u.UnitCode == "1234567" && u.Rank == 10 {
			peers++
		}
	}
	if peers != 2 {
		t.Errorf("the demo needs two peers in Polsek Cibiru, found %d", peers)
	}
}

// The three numbers called level agree in the organisation demo, and every deputy sits below the head of the same
// kind: the group of a deputy has a lower default rank than the group of the head, so the head may manage it.
func TestDemoPlan_LadderIsConsistent(t *testing.T) {
	org := demoPlan("demo")[2]
	rank := map[string]int{}
	for _, g := range org.Groups {
		if g.Name == "admin" {
			continue
		}
		if g.DefaultRank <= 0 {
			t.Errorf("group %s needs a default rank for the ladder", g.Name)
		}
		for other, r := range rank {
			if r == g.DefaultRank {
				t.Errorf("groups %s and %s share the level %d", g.Name, other, r)
			}
		}
		rank[g.Name] = g.DefaultRank
	}
	for _, u := range org.Users {
		if u.Group != "admin" && u.Rank != rank[u.Group] {
			t.Errorf("user %s has rank %d, the group %s starts at %d", u.Username, u.Rank, u.Group, rank[u.Group])
		}
	}
	for _, pair := range [][2]string{{"kapolda", "wakapolda"}, {"kapolres", "wakapolres"}, {"kapolsek", "wakapolsek"}} {
		if rank[pair[0]] <= rank[pair[1]] {
			t.Errorf("%s (%d) must rank above its deputy %s (%d)", pair[0], rank[pair[0]], pair[1], rank[pair[1]])
		}
	}
	if rank["komando"] <= rank["kapolda"] || rank["wakapolda"] <= rank["kapolres"] || rank["wakapolres"] <= rank["kapolsek"] || rank["wakapolsek"] <= rank["anggota"] {
		t.Errorf("the ladder must run Mabes > Polda > Polres > Polsek > member: %v", rank)
	}
}

// A unit has one head but many deputies: the heads are one per unit, the deputies at most two, the members unlimited,
// and a deputy can add users from the console (the button needs the grant).
func TestDemoPlan_HeadsAreUniqueDeputiesAreMany(t *testing.T) {
	org := demoPlan("demo")[2]
	perUnit := map[string]int{} // unit + group -> holders
	for _, u := range org.Users {
		perUnit[u.UnitCode+"/"+u.Group]++
	}
	for _, g := range []string{"komando", "kapolda", "kapolres", "kapolsek"} {
		for key, n := range perUnit {
			if strings.HasSuffix(key, "/"+g) && n > 1 {
				t.Errorf("%s has %d holders: a head is one per unit", key, n)
			}
		}
	}
	if perUnit["1234568/wakapolsek"] < 2 {
		t.Error("the demo shows many deputies in one unit: Polsek Buahbatu needs two Wakapolsek")
	}
	for name, want := range map[string]int{"Kapolri": 1, "Kapolda": 1, "Kapolres": 1, "Kapolsek": 1, "Wakapolda": 2, "Wakapolres": 2, "Wakapolsek": 2, "Anggota": 0} {
		if demoMaxPerUnit[name] != want {
			t.Errorf("%s: at most %d per unit, the demo says %d", name, want, demoMaxPerUnit[name])
		}
	}
	for key, n := range perUnit {
		if strings.HasSuffix(key, "/wakapolsek") && n > demoMaxPerUnit["Wakapolsek"] {
			t.Errorf("%s has %d deputies, the limit is %d", key, n, demoMaxPerUnit["Wakapolsek"])
		}
	}
	have := map[string]bool{}
	for _, e := range deputyEndpoints() {
		have[e] = true
	}
	if !have["POST /api/v1/users"] || have["DELETE /api/v1/users/:id"] {
		t.Errorf("a deputy adds users but does not delete them: %v", deputyEndpoints())
	}
}

// Only the heads of units that have units below them (Mabes, Polda, Polres) move people and change levels: a Polsek
// and the deputies have no grant for Transfer, Promote or Demote.
func TestDemoPlan_OnlyHeadsMoveAndChangeLevels(t *testing.T) {
	grants := map[string]bool{}
	for _, g := range demoPlan("demo")[2].Groups {
		has := map[string]bool{}
		for _, e := range g.Endpoints {
			has[e] = true
		}
		all := has["POST "+routeTransfer] && has["POST "+routePromote] && has["POST "+routeDemote]
		none := !has["POST "+routeTransfer] && !has["POST "+routePromote] && !has["POST "+routeDemote]
		if !all && !none {
			t.Errorf("%s has some of the three actions only", g.Name)
		}
		grants[g.Name] = all
	}
	for _, name := range []string{"komando", "kapolda", "kapolres"} {
		if !grants[name] {
			t.Errorf("%s must be able to transfer, promote and demote", name)
		}
	}
	for _, name := range []string{"wakapolda", "wakapolres", "kapolsek", "wakapolsek", "anggota"} {
		if grants[name] {
			t.Errorf("%s must not transfer, promote or demote", name)
		}
	}
}

func TestDemoContact_EmailFor(t *testing.T) {
	for _, tc := range []struct{ email, user, want string }{
		{"me@gmail.com", "kapolda", "me+kapolda@gmail.com"},
		{" me@gmail.com ", "alice", "me+alice@gmail.com"},
		{"", "alice", ""},
		{"not an address", "alice", ""},
		{"@gmail.com", "alice", ""},
	} {
		if got := (DemoContact{Email: tc.email}).emailFor(tc.user); got != tc.want {
			t.Errorf("emailFor(%q, %q) = %q, want %q", tc.email, tc.user, got, tc.want)
		}
	}
}

func TestDemoEmail(t *testing.T) {
	if got := demoEmail("kapolri", "demo"); got != "kapolri@demo.example.com" {
		t.Errorf("demoEmail = %q", got)
	}
}
