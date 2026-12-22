package group

import (
	"context"
	"errors"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/scope"
)

// A limited user sees only the own groups and cannot create, change or delete any group.
func TestService_LimitedViewer(t *testing.T) {
	member := scope.With(context.Background(), scope.Viewer{UserID: "a", Limited: true, GroupIDs: []string{"g1", "g2"}})
	nobody := scope.With(context.Background(), scope.Viewer{UserID: "b", Limited: true})
	admin := scope.With(context.Background(), scope.Viewer{UserID: "root"})
	s := NewService(&fakeStore{})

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

	if _, err := s.GetByID(member, "g9"); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("a group that is not theirs: %v", err)
	}
	if err := s.Create(member, &Group{Name: "x"}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("create: %v", err)
	}
	if err := s.Update(member, "g1", map[string]any{"name": "x"}); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("update: %v", err)
	}
	if err := s.Delete(member, "g1"); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("delete: %v", err)
	}
	if err := s.Create(admin, &Group{Name: "x"}); err != nil {
		t.Errorf("administrator: %v", err)
	}
}
