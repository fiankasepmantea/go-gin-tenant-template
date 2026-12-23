package unit

import (
	"context"
	"errors"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
)

type fakeStore struct {
	listed  core.ListParams
	created *Unit
	changed map[string]any
	deleted bool
	unit    *Unit
	users   int64
	below   int64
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
func (f *fakeStore) Delete(context.Context, string) error              { f.deleted = true; return nil }
func (f *fakeStore) CountUsers(context.Context, string) (int64, error) { return f.users, nil }
func (f *fakeStore) CountBelow(context.Context, string) (int64, error) { return f.below, nil }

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
