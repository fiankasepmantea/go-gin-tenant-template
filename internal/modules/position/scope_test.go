package position

import (
	"context"
	"errors"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/scope"
)

// A member (level 10) sees the positions up to the own level and changes only the ones below it.
func TestService_LimitedViewer(t *testing.T) {
	member := scope.With(context.Background(), scope.Viewer{UserID: "a", Limited: true, Rank: 10})
	admin := scope.With(context.Background(), scope.Viewer{UserID: "root"})

	t.Run("list is limited to the own level", func(t *testing.T) {
		f := &fakeStore{}
		if _, err := NewService(f).List(member, core.ListParams{}); err != nil {
			t.Fatal(err)
		}
		if len(f.listed.Conditions) != 1 || f.listed.Conditions[0].Args[0] != 10 {
			t.Errorf("conditions = %+v", f.listed.Conditions)
		}
		f = &fakeStore{}
		_, _ = NewService(f).List(admin, core.ListParams{})
		if len(f.listed.Conditions) != 0 {
			t.Errorf("an administrator is not limited: %+v", f.listed.Conditions)
		}
	})

	tests := []struct {
		name  string
		level int // the level of the position in the store
		get   error
		write error
	}{
		{"below", 5, nil, nil},
		{"the same level", 10, nil, core.ErrForbidden},
		{"above", 50, core.ErrNotFound, core.ErrNotFound},
	}
	for _, tc := range tests {
		t.Run("a position "+tc.name, func(t *testing.T) {
			f := &fakeStore{exists: true, level: tc.level}
			s := NewService(f)
			if _, err := s.GetByID(member, "p"); !errors.Is(err, tc.get) {
				t.Errorf("get: %v, want %v", err, tc.get)
			}
			name := "x"
			if err := s.Update(member, "p", map[string]any{"name": name}); !errors.Is(err, tc.write) {
				t.Errorf("update: %v, want %v", err, tc.write)
			}
			if err := s.Delete(member, "p"); !errors.Is(err, tc.write) {
				t.Errorf("delete: %v, want %v", err, tc.write)
			}
		})
	}

	t.Run("create and raise only below the own level", func(t *testing.T) {
		f := &fakeStore{exists: true, level: 5}
		s := NewService(f)
		if err := s.Create(member, &Position{Name: "Staf", Level: 9}); err != nil {
			t.Errorf("below: %v", err)
		}
		for _, l := range []int{10, 11, 1000} {
			if err := s.Create(member, &Position{Name: "Boss", Level: l}); !errors.Is(err, core.ErrForbidden) {
				t.Errorf("create at %d: %v", l, err)
			}
			if err := s.Update(member, "p", map[string]any{"level": l}); !errors.Is(err, core.ErrForbidden) {
				t.Errorf("raise to %d: %v", l, err)
			}
		}
		if err := s.Create(admin, &Position{Name: "Direktur", Level: 1000}); err != nil {
			t.Errorf("administrator: %v", err)
		}
	})
}
