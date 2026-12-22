package unit

import (
	"context"
	"errors"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/scope"
)

// Polsek Cibiru (1234567) sees the path 1, 12, 123 ... 123456 above it, itself and what is below. Polsek
// Buahbatu (1234568) is beside it and is not seen. Changing is only for units strictly below.
func TestService_LimitedViewer(t *testing.T) {
	ctx := context.Background()
	cibiru := scope.With(ctx, scope.Viewer{UserID: "a", Limited: true, UnitCode: "1234567"})
	polres := scope.With(ctx, scope.Viewer{UserID: "p", Limited: true, UnitCode: "12345"})
	nounit := scope.With(ctx, scope.Viewer{UserID: "n", Limited: true})
	admin := scope.With(ctx, scope.Viewer{UserID: "root"})

	t.Run("visible", func(t *testing.T) {
		v := scope.Viewer{Limited: true, UnitCode: "1234567"}
		for code, want := range map[string]bool{
			"1": true, "123": true, "12345": true, "1234567": true, "12345678": true,
			"1234568": false, "124": false, "2": false, "123456": true,
		} {
			if got := visible(v, code); got != want {
				t.Errorf("visible(%s) = %v, want %v", code, got, want)
			}
		}
		if visible(scope.Viewer{Limited: true}, "1") {
			t.Error("a user without a unit sees no unit")
		}
	})

	t.Run("list adds a condition for the branch", func(t *testing.T) {
		f := &fakeStore{}
		if _, err := NewService(f).List(cibiru, core.ListParams{}); err != nil {
			t.Fatal(err)
		}
		c := f.listed.Conditions
		if len(c) != 1 || c[0].Args[0] != "1234567%" || c[0].Args[1] != "1234567" {
			t.Errorf("conditions = %+v", c)
		}
		f = &fakeStore{}
		_, _ = NewService(f).List(nounit, core.ListParams{})
		if len(f.listed.Conditions) != 1 || f.listed.Conditions[0].SQL != "1 = 0" {
			t.Errorf("no unit, no list: %+v", f.listed.Conditions)
		}
		f = &fakeStore{}
		_, _ = NewService(f).List(admin, core.ListParams{})
		if len(f.listed.Conditions) != 0 {
			t.Errorf("administrator: %+v", f.listed.Conditions)
		}
	})

	t.Run("get: a unit beside is not found", func(t *testing.T) {
		f := &fakeStore{unit: &Unit{Code: "1234568"}}
		if _, err := NewService(f).GetByID(cibiru, "u"); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("beside: %v", err)
		}
		f.unit = &Unit{Code: "12345"}
		if _, err := NewService(f).GetByID(cibiru, "u"); err != nil {
			t.Errorf("above on the path: %v", err)
		}
	})

	t.Run("create, update and delete only below the own unit", func(t *testing.T) {
		tests := []struct {
			name  string
			ctx   context.Context
			code  string
			write error
		}{
			{"below", polres, "1234567", nil},
			{"the own unit", polres, "12345", core.ErrForbidden},
			{"above on the path", polres, "123", core.ErrForbidden},
			{"beside", polres, "124", core.ErrNotFound},
			{"a member of a polsek adds a sub-unit", cibiru, "12345670", nil},
		}
		for _, tc := range tests {
			f := &fakeStore{unit: &Unit{Code: tc.code}}
			s := NewService(f)
			if err := s.Update(tc.ctx, "u", map[string]any{"name": "x"}); !errors.Is(err, tc.write) {
				t.Errorf("%s: update %v, want %v", tc.name, err, tc.write)
			}
			if err := s.Delete(tc.ctx, "u"); !errors.Is(err, tc.write) {
				t.Errorf("%s: delete %v, want %v", tc.name, err, tc.write)
			}
		}
		s := NewService(&fakeStore{})
		if err := s.Create(polres, &Unit{Code: "1234569", Name: "x"}); err != nil {
			t.Errorf("create below: %v", err)
		}
		for _, code := range []string{"12345", "123", "124", "1"} {
			if err := s.Create(polres, &Unit{Code: code, Name: "x"}); !errors.Is(err, core.ErrForbidden) {
				t.Errorf("create %s: %v", code, err)
			}
		}
		if err := s.Create(nounit, &Unit{Code: "1", Name: "x"}); !errors.Is(err, core.ErrForbidden) {
			t.Errorf("a user without a unit adds none: %v", err)
		}
		if err := s.Create(admin, &Unit{Code: "1", Name: "Mabes"}); err != nil {
			t.Errorf("administrator: %v", err)
		}
	})
}
