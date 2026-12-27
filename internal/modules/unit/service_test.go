package unit

import (
	"context"
	"errors"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/scope"
)

type fakeStore struct {
	listed  core.ListParams
	created *Unit
	changed map[string]any
	deleted bool
	unit    *Unit
	users   int64
	below   int64
	prefix  int64    // what CountPrefix returns
	renamed []string // old and new code of RenameCode, when it was called
}

func (f *fakeStore) Create(_ context.Context, e *Unit) error { f.created = e; return nil }
func (f *fakeStore) GetByID(context.Context, string) (*Unit, error) {
	if f.unit == nil {
		return nil, core.ErrNotFound
	}
	return f.unit, nil
}
func (f *fakeStore) List(_ context.Context, p core.ListParams) (core.Page[Unit], error) {
	f.listed = p
	return core.Page[Unit]{}, nil
}
func (f *fakeStore) Update(_ context.Context, _ string, fields map[string]any) error {
	f.changed = fields
	return nil
}
func (f *fakeStore) Delete(context.Context, string) error               { f.deleted = true; return nil }
func (f *fakeStore) CountUsers(context.Context, string) (int64, error)  { return f.users, nil }
func (f *fakeStore) CountBelow(context.Context, string) (int64, error)  { return f.below, nil }
func (f *fakeStore) CountPrefix(context.Context, string) (int64, error) { return f.prefix, nil }
func (f *fakeStore) RenameCode(_ context.Context, oldCode, newCode string) error {
	f.renamed = []string{oldCode, newCode}
	return nil
}

func TestService_Create(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		code    string
		wantErr bool
		want    string
	}{
		{"digits", "123", false, "123"},
		{"trimmed", " 12345 ", false, "12345"},
		{"longest", "123456789012345678901234567890", false, "123456789012345678901234567890"},
		{"empty", "", true, ""},
		{"too long", "1234567890123456789012345678901", true, ""},
		{"letters", "12a", true, ""},
		{"dot", "1.2", true, ""},
		{"minus", "-1", true, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeStore{}
			err := NewService(f).Create(ctx, &Unit{Code: tc.code, Name: "  Mabes  "})
			if tc.wantErr {
				if !errors.Is(err, core.ErrInvalidInput) || f.created != nil {
					t.Fatalf("err = %v, created = %+v, want ErrInvalidInput and nothing stored", err, f.created)
				}
				return
			}
			if err != nil || f.created.Code != tc.want || f.created.Name != "Mabes" {
				t.Fatalf("err = %v, created = %+v", err, f.created)
			}
		})
	}
}

func TestService_UpdateTrimsTheName(t *testing.T) {
	f := &fakeStore{}
	if err := NewService(f).Update(context.Background(), "id", map[string]any{"name": " Polda Jabar "}); err != nil {
		t.Fatal(err)
	}
	if f.changed["name"] != "Polda Jabar" {
		t.Errorf("changed = %v", f.changed)
	}
}

func TestService_Delete(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name  string
		unit  *Unit
		users int64
		below int64
		want  error
		gone  bool
	}{
		{"empty leaf", &Unit{Code: "1234567"}, 0, 0, nil, true},
		{"has users", &Unit{Code: "1234567"}, 2, 0, core.ErrInUse, false},
		{"has units below", &Unit{Code: "123"}, 0, 3, core.ErrInUse, false},
		{"does not exist", nil, 0, 0, core.ErrNotFound, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeStore{unit: tc.unit, users: tc.users, below: tc.below}
			if err := NewService(f).Delete(ctx, "id"); !errors.Is(err, tc.want) || f.deleted != tc.gone {
				t.Errorf("err = %v, deleted = %v", err, f.deleted)
			}
		})
	}
}

// A unit can get a new code: the units below follow (the store renames them in one statement), the new code must
// stay free and apart from the old one, and a limited user keeps the unit below their own.
func TestService_UpdateCode(t *testing.T) {
	ctx := context.Background()
	polda := scope.With(ctx, scope.Viewer{UserID: "p", Limited: true, UnitCode: "123"})
	tests := []struct {
		name    string
		ctx     context.Context
		code    string
		prefix  int64
		want    error
		renamed []string
	}{
		{"fix a typo of the last digit", ctx, "1234569", 0, nil, []string{"1234568", "1234569"}},
		{"trimmed", ctx, " 1234569 ", 0, nil, []string{"1234568", "1234569"}},
		{"the same code is not a change", ctx, "1234568", 0, nil, nil},
		{"letters", ctx, "12a", 0, core.ErrInvalidInput, nil},
		{"empty", ctx, " ", 0, core.ErrInvalidInput, nil},
		{"under itself", ctx, "12345681", 0, core.ErrInvalidInput, nil},
		{"over itself", ctx, "123456", 0, core.ErrInvalidInput, nil},
		{"taken, or the start of another code", ctx, "1234569", 1, core.ErrConflict, nil},
		{"a limited user keeps it below the own unit", polda, "1244568", 0, core.ErrForbidden, nil},
		{"a limited user may rename below", polda, "1239999", 0, nil, []string{"1234568", "1239999"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeStore{unit: &Unit{Code: "1234568"}, prefix: tc.prefix}
			fields := map[string]any{"code": tc.code}
			err := NewService(f).Update(tc.ctx, "id", fields)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(f.renamed) != len(tc.renamed) || (len(tc.renamed) == 2 && (f.renamed[0] != tc.renamed[0] || f.renamed[1] != tc.renamed[1])) {
				t.Errorf("renamed = %v, want %v", f.renamed, tc.renamed)
			}
			if f.changed != nil {
				t.Errorf("only the code was sent, the other columns stay: %v", f.changed)
			}
		})
	}

	t.Run("the name and the code together", func(t *testing.T) {
		f := &fakeStore{unit: &Unit{Code: "1234568"}}
		err := NewService(f).Update(ctx, "id", map[string]any{"code": "1234569", "name": " Polsek Baru "})
		if err != nil || f.changed["name"] != "Polsek Baru" || len(f.renamed) != 2 {
			t.Errorf("err = %v, changed = %v, renamed = %v", err, f.changed, f.renamed)
		}
		if _, still := f.changed["code"]; still {
			t.Error("the code is changed by RenameCode, not by the plain update")
		}
	})
}
