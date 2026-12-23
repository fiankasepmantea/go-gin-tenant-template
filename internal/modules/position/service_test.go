package position

import (
	"context"
	"errors"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
)

type fakeStore struct {
	listed   core.ListParams
	created  *Position
	changed  map[string]any
	deleted  bool
	exists   bool
	level    int // the level of the position GetByID returns
	users    int64
	synced   bool
	syncedTo int
}

func (f *fakeStore) Create(_ context.Context, e *Position) error { f.created = e; return nil }
func (f *fakeStore) GetByID(context.Context, string) (*Position, error) {
	if !f.exists {
		return nil, core.ErrNotFound
	}
	return &Position{Level: f.level}, nil
}
func (f *fakeStore) List(_ context.Context, p core.ListParams) (core.Page[Position], error) {
	f.listed = p
	return core.Page[Position]{}, nil
}
func (f *fakeStore) Update(_ context.Context, _ string, fields map[string]any) error {
	f.changed = fields
	return nil
}
func (f *fakeStore) Delete(context.Context, string) error              { f.deleted = true; return nil }
func (f *fakeStore) CountUsers(context.Context, string) (int64, error) { return f.users, nil }
func (f *fakeStore) SyncUsers(_ context.Context, _ string, level int) error {
	f.synced, f.syncedTo = true, level
	return nil
}

func TestService_Create(t *testing.T) {
	tests := []struct {
		name    string
		in      Position
		wantErr bool
	}{
		{"ok", Position{Name: "  Manajer ", Level: 50}, false},
		{"lowest level", Position{Name: "Staf", Level: 0}, false},
		{"highest level", Position{Name: "Direktur", Level: 1000}, false},
		{"empty name", Position{Name: "   ", Level: 10}, true},
		{"negative level", Position{Name: "x", Level: -1}, true},
		{"level too high", Position{Name: "x", Level: 1001}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeStore{}
			p := tc.in
			err := NewService(f).Create(context.Background(), &p)
			if tc.wantErr {
				if !errors.Is(err, core.ErrInvalidInput) || f.created != nil {
					t.Fatalf("err = %v, created = %v, want ErrInvalidInput and nothing stored", err, f.created)
				}
				return
			}
			if err != nil || f.created == nil || f.created.Name != trimmed(tc.in.Name) {
				t.Fatalf("err = %v, created = %+v", err, f.created)
			}
		})
	}
}

func trimmed(s string) string {
	for len(s) > 0 && s[0] == ' ' {
		s = s[1:]
	}
	for len(s) > 0 && s[len(s)-1] == ' ' {
		s = s[:len(s)-1]
	}
	return s
}

func TestService_UpdateSyncsTheUsersWhenTheLevelChanges(t *testing.T) {
	ctx := context.Background()
	f := &fakeStore{}
	s := NewService(f)
	if err := s.Update(ctx, "p1", map[string]any{"name": " Kepala "}); err != nil || f.synced || f.changed["name"] != "Kepala" {
		t.Fatalf("name only: err = %v, synced = %v, changed = %v", err, f.synced, f.changed)
	}
	if err := s.Update(ctx, "p1", map[string]any{"level": 70}); err != nil || !f.synced || f.syncedTo != 70 {
		t.Fatalf("level: err = %v, synced = %v to %d, want the users at 70", err, f.synced, f.syncedTo)
	}
	f.changed, f.synced = nil, false
	if err := s.Update(ctx, "p1", map[string]any{"level": 5000}); !errors.Is(err, core.ErrInvalidInput) || f.changed != nil || f.synced {
		t.Fatalf("out of range: err = %v, changed = %v, synced = %v", err, f.changed, f.synced)
	}
	if err := s.Update(ctx, "p1", map[string]any{"name": "  "}); !errors.Is(err, core.ErrInvalidInput) {
		t.Fatalf("empty name: err = %v, want ErrInvalidInput", err)
	}
}

func TestService_Delete(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		store   fakeStore
		wantErr error
		deleted bool
	}{
		{"unknown", fakeStore{}, core.ErrNotFound, false},
		{"unused", fakeStore{exists: true}, nil, true},
		{"held by users", fakeStore{exists: true, users: 2}, core.ErrInUse, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.store
			err := NewService(&f).Delete(ctx, "p1")
			if !errors.Is(err, tc.wantErr) || f.deleted != tc.deleted {
				t.Fatalf("err = %v, deleted = %v, want %v and %v", err, f.deleted, tc.wantErr, tc.deleted)
			}
		})
	}
}
