package cli

import (
	"strings"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/group"
)

func TestDemoPlan(t *testing.T) {
	plan := demoPlan("demo")
	if len(plan) != 2 || plan[0].Code != "demo" || plan[1].Code != "demo-b" {
		t.Fatalf("tenants: %+v", plan)
	}
	for _, tn := range plan {
		groups := map[string]demoGroup{}
		for _, g := range tn.Groups {
			if _, err := checkVisibility(g.Visibility); err != nil {
				t.Errorf("%s/%s: %v", tn.Code, g.Name, err)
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
	for in, want := range map[string]string{"": "tenant", "tenant": "tenant", "group": "group"} {
		if got, err := checkVisibility(in); err != nil || got != want {
			t.Errorf("checkVisibility(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := checkVisibility("everyone"); err == nil {
		t.Error("an unknown visibility must be refused")
	}
}
