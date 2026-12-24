package group

import (
	"context"
	"errors"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/scope"
)

// groupsStore is a fakeStore that knows some groups.
type groupsStore struct {
	*fakeStore
	groups map[string]*Group
}

func (s groupsStore) GetByID(_ context.Context, id string) (*Group, error) {
	g, ok := s.groups[id]
	if !ok {
		return nil, core.ErrNotFound
	}
	c := *g
	return &c, nil
}

func newGroupsStore() groupsStore {
	return groupsStore{fakeStore: &fakeStore{}, groups: map[string]*Group{
		"admin":    {ID: "admin", Name: "admin", DefaultRank: 0},
		"komando":  {ID: "komando", Name: "komando", DefaultRank: 50},
		"anggota":  {ID: "anggota", Name: "anggota", DefaultRank: 10},
		"kapolsek": {ID: "kapolsek", Name: "kapolsek", DefaultRank: 40},
	}}
}

// A member (group visibility, not a commander) sees only the own groups and changes no group.
func TestService_MemberSeesOnlyOwnGroups(t *testing.T) {
	member := scope.With(context.Background(), scope.Viewer{UserID: "a", Limited: true, Rank: 10, GroupIDs: []string{"anggota", "g2"}})
	nobody := scope.With(context.Background(), scope.Viewer{UserID: "b", Limited: true})
	admin := scope.With(context.Background(), scope.Viewer{UserID: "root"})
	st := newGroupsStore()
	s := NewService(st)

	f := &fakeStore{}
	if _, err := NewService(f).List(member, core.ListParams{}); err != nil {
		t.Fatal(err)
	}
	if len(f.listed.Conditions) != 1 || f.listed.Conditions[0].SQL != "groups.group_id IN ?" {
		t.Errorf("conditions = %+v", f.listed.Conditions)
	}
	f = &fakeStore{}
	_, _ = NewService(f).List(nobody, core.ListParams{})
	if len(f.listed.Conditions) != 1 || f.listed.Conditions[0].SQL != "1 = 0" {
		t.Errorf("a user without a group sees no group: %+v", f.listed.Conditions)
	}
	f = &fakeStore{}
	_, _ = NewService(f).List(admin, core.ListParams{})
	if len(f.listed.Conditions) != 0 {
		t.Errorf("an administrator is not limited: %+v", f.listed.Conditions)
	}

	if _, err := s.GetByID(member, "komando"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("a group that is not theirs: %v", err)
	}
	g, err := s.GetByID(member, "anggota")
	if err != nil || g.CanManage {
		t.Errorf("the own group is readable but not changeable: %v %+v", err, g)
	}
	if err := s.Create(member, &Group{Name: "x", DefaultRank: 5}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("create: %v", err)
	}
	if err := s.Update(member, "anggota", map[string]any{"name": "x"}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("update own: %v", err)
	}
	if err := s.Update(member, "komando", map[string]any{"name": "x"}); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("update above: %v", err)
	}
	if err := s.Delete(member, "anggota"); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("delete: %v", err)
	}
	if err := s.Create(admin, &Group{Name: "x"}); err != nil {
		t.Errorf("administrator: %v", err)
	}
}

// A commander (level 50, group komando) sees the own group and the groups below, and manages only those below.
func TestService_CommanderManagesGroupsBelow(t *testing.T) {
	cmd := scope.With(context.Background(), scope.Viewer{UserID: "m", Limited: true, ByUnit: true, Rank: 50, GroupIDs: []string{"komando"}})
	st := newGroupsStore()
	s := NewService(st)

	f := &fakeStore{}
	if _, err := NewService(f).List(cmd, core.ListParams{}); err != nil {
		t.Fatal(err)
	}
	if len(f.listed.Conditions) != 1 || f.listed.Conditions[0].Args[1] != 50 {
		t.Errorf("the list also shows the groups below level 50: %+v", f.listed.Conditions)
	}

	for _, tc := range []struct {
		name   string
		id     string
		wantOK bool
		manage bool
	}{
		{"group below", "anggota", true, true},
		{"own group", "komando", true, false},
		{"group without level (administrator)", "admin", false, false},
	} {
		g, err := s.GetByID(cmd, tc.id)
		if (err == nil) != tc.wantOK {
			t.Errorf("%s: err = %v", tc.name, err)
			continue
		}
		if err == nil && g.CanManage != tc.manage {
			t.Errorf("%s: can_manage = %v", tc.name, g.CanManage)
		}
	}

	if err := s.Update(cmd, "anggota", map[string]any{"name": "x"}); err != nil {
		t.Errorf("update below: %v", err)
	}
	if err := s.Update(cmd, "anggota", map[string]any{"default_rank": 50}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("a group cannot be lifted to the own level: %v", err)
	}
	if err := s.Update(cmd, "anggota", map[string]any{"user_visibility": VisibilityTenant}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("a group cannot show the whole tenant: %v", err)
	}
	if err := s.Update(cmd, "komando", map[string]any{"name": "x"}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("the own group stays: %v", err)
	}
	if err := s.Update(cmd, "admin", map[string]any{"name": "x"}); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("a group without level is not theirs: %v", err)
	}
	if err := s.Delete(cmd, "anggota"); err != nil {
		t.Errorf("delete below: %v", err)
	}
	if err := s.Delete(cmd, "komando"); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("delete own: %v", err)
	}

	g := &Group{Name: "taruna", DefaultRank: 20}
	if err := s.Create(cmd, g); err != nil || g.UserVisibility != VisibilityUnit {
		t.Errorf("create below: %v %+v", err, g)
	}
	if err := s.Create(cmd, &Group{Name: "x", DefaultRank: 50}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("create at the own level: %v", err)
	}
	if err := s.Create(cmd, &Group{Name: "x", DefaultRank: 0}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("create without level: %v", err)
	}
	if err := s.Create(cmd, &Group{Name: "x", DefaultRank: 20, UserVisibility: VisibilityTenant}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("create showing the tenant: %v", err)
	}
}
