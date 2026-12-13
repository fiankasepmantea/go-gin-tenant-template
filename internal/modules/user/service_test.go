package user

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/password"
)

type fakeStore struct {
	created *User
	changed map[string]any
	deleted string
	err     error
	listed  core.ListParams
	viewer  Viewer           // what ViewerOf returns; the zero value sees everyone
	users   map[string]*User // GetByID returns these; any other id gives a plain active user
}

func (f *fakeStore) Create(_ context.Context, e *User) error { f.created = e; return f.err }
func (f *fakeStore) GetByID(_ context.Context, id string) (*User, error) {
	if u, ok := f.users[id]; ok {
		return u, f.err
	}
	return &User{ID: id, IsActive: true}, f.err
}
func (f *fakeStore) List(_ context.Context, p core.ListParams) (core.Page[User], error) {
	f.listed = p
	return core.Page[User]{}, nil
}
func (f *fakeStore) ViewerOf(context.Context, string) (Viewer, error) { return f.viewer, nil }
func (f *fakeStore) Update(_ context.Context, _ string, fields map[string]any) error {
	f.changed = fields
	return f.err
}
func (f *fakeStore) Delete(_ context.Context, id string) error { f.deleted = id; return f.err }

type fakeSessions struct{ revoked []string }

func (f *fakeSessions) RevokeAllForUser(_ context.Context, id string, _ time.Time) error {
	f.revoked = append(f.revoked, id)
	return nil
}

type fakeHasher struct{}

func (fakeHasher) Hash(plain string) (string, error) { return "hash:" + plain, nil }

func newSvc() (*Service, *fakeStore, *fakeSessions) {
	st, se := &fakeStore{}, &fakeSessions{}
	return NewService(st, se, fakeHasher{}), st, se
}

func TestService_Create(t *testing.T) {
	s, st, _ := newSvc()
	ctx := context.Background()

	u, err := s.Create(ctx, CreateInput{Username: " budi ", Email: " b@x.test ", Name: " Budi ", Password: "a-long-enough-password"})
	if err != nil {
		t.Fatal(err)
	}
	if u.Username != "budi" || u.Email != "b@x.test" || u.Name != "Budi" || !u.IsActive || u.PasswordHash != "hash:a-long-enough-password" {
		t.Fatalf("user: %+v", u)
	}
	if st.created != u {
		t.Fatal("the user was not stored")
	}

	off := false
	if u, _ := s.Create(ctx, CreateInput{Username: "x", Password: "a-long-enough-password", IsActive: &off}); u.IsActive {
		t.Fatal("is_active=false must be kept")
	}

	for _, pw := range []string{"short", strings.Repeat("a", password.MaxLength+1)} {
		st.created = nil
		if _, err := s.Create(ctx, CreateInput{Username: "x", Password: pw}); !errors.Is(err, ErrWeakPassword) || st.created != nil {
			t.Fatalf("password of %d characters: %v", len(pw), err)
		}
	}
}

func TestService_UpdateEndsSessionsOnlyWhenDeactivating(t *testing.T) {
	s, st, se := newSvc()
	ctx := context.Background()
	on, off, empty := true, false, ""
	name := " Budi S "

	if _, err := s.Update(ctx, "admin", "u1", Changes{Name: &name, IsActive: &on}); err != nil {
		t.Fatal(err)
	}
	if st.changed["name"] != "Budi S" || len(se.revoked) != 0 {
		t.Fatalf("changed=%v revoked=%v", st.changed, se.revoked)
	}
	if _, err := s.Update(ctx, "admin", "u1", Changes{GroupID: &empty}); err != nil {
		t.Fatal(err)
	}
	if v, ok := st.changed["group_id"]; !ok || v != nil {
		t.Fatalf(`group_id "" must become NULL: %v`, st.changed)
	}
	if _, err := s.Update(ctx, "admin", "u1", Changes{IsActive: &off}); err != nil {
		t.Fatal(err)
	}
	if len(se.revoked) != 1 || se.revoked[0] != "u1" {
		t.Fatalf("revoked = %v", se.revoked)
	}
}

func TestService_NotOnYourOwnAccount(t *testing.T) {
	s, st, se := newSvc()
	ctx := context.Background()
	off := false
	if _, err := s.Update(ctx, "me", "me", Changes{IsActive: &off}); !errors.Is(err, ErrOwnAccount) || st.changed != nil {
		t.Fatalf("deactivate self: %v", err)
	}
	if err := s.Delete(ctx, "me", "me"); !errors.Is(err, ErrOwnAccount) || st.deleted != "" {
		t.Fatalf("delete self: %v", err)
	}
	// changing your own name is fine
	name := "New"
	if _, err := s.Update(ctx, "me", "me", Changes{Name: &name}); err != nil {
		t.Fatal(err)
	}
	if len(se.revoked) != 0 {
		t.Fatalf("revoked = %v", se.revoked)
	}
}

func TestService_DeleteAndSetPasswordEndSessions(t *testing.T) {
	s, st, se := newSvc()
	ctx := context.Background()
	if err := s.Delete(ctx, "admin", "u1"); err != nil || st.deleted != "u1" {
		t.Fatalf("delete: %v", err)
	}
	if err := s.SetPassword(ctx, "u2", "another-long-password"); err != nil {
		t.Fatal(err)
	}
	if st.changed["password_hash"] != "hash:another-long-password" {
		t.Fatalf("changed = %v", st.changed)
	}
	if len(se.revoked) != 2 {
		t.Fatalf("revoked = %v", se.revoked)
	}
	if err := s.SetPassword(ctx, "u2", "short"); !errors.Is(err, ErrWeakPassword) || len(se.revoked) != 2 {
		t.Fatalf("weak password: %v", err)
	}
}

func TestService_StoreErrorsPass(t *testing.T) {
	s, st, se := newSvc()
	st.err = core.ErrNotFound
	if err := s.Delete(context.Background(), "a", "b"); !errors.Is(err, core.ErrNotFound) || len(se.revoked) != 0 {
		t.Fatalf("a failed delete must not revoke: %v %v", err, se.revoked)
	}
}

func strp(s string) *string { return &s }

func TestService_ListVisible(t *testing.T) {
	tests := []struct {
		name   string
		viewer Viewer
		in     []core.Filter
		want   []core.Filter
	}{
		{"not limited: filters untouched", Viewer{UserID: "me"}, []core.Filter{{Column: "name", Value: "a"}}, []core.Filter{{Column: "name", Value: "a"}}},
		{"limited: own group added", Viewer{UserID: "me", GroupID: strp("g1"), Limited: true}, nil,
			[]core.Filter{{Column: "group_id", Value: "g1"}, {Column: "group_rank", Value: 0, AtMost: true}}},
		{"limited: a manager sees up to the own rank", Viewer{UserID: "me", GroupID: strp("g1"), Rank: 10, Limited: true}, nil,
			[]core.Filter{{Column: "group_id", Value: "g1"}, {Column: "group_rank", Value: 10, AtMost: true}}},
		{"limited: a group_id of the client is replaced", Viewer{UserID: "me", GroupID: strp("g1"), Limited: true},
			[]core.Filter{{Column: "group_id", Value: "g2"}, {Column: "name", Value: "a"}},
			[]core.Filter{{Column: "name", Value: "a"}, {Column: "group_id", Value: "g1"}, {Column: "group_rank", Value: 0, AtMost: true}}},
		{"limited without a group: only me", Viewer{UserID: "me", Limited: true}, []core.Filter{{Column: "user_id", Value: "other"}},
			[]core.Filter{{Column: "user_id", Value: "me"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, st, _ := newSvc()
			st.viewer = tc.viewer
			if _, err := s.ListVisible(context.Background(), "me", core.ListParams{Filters: tc.in}); err != nil {
				t.Fatal(err)
			}
			if len(st.listed.Filters) != len(tc.want) {
				t.Fatalf("filters = %+v, want %+v", st.listed.Filters, tc.want)
			}
			for i, f := range tc.want {
				if st.listed.Filters[i] != f {
					t.Errorf("filter %d = %+v, want %+v", i, st.listed.Filters[i], f)
				}
			}
		})
	}
}

func TestService_LimitedViewer(t *testing.T) {
	ctx := context.Background()
	mine, other := strp("g1"), strp("g2")
	setup := func() (*Service, *fakeStore) {
		s, st, _ := newSvc()
		st.viewer = Viewer{UserID: "me", GroupID: mine, Limited: true}
		st.users = map[string]*User{
			"mate":     {ID: "mate", GroupID: mine},
			"stranger": {ID: "stranger", GroupID: other},
			"nogroup":  {ID: "nogroup"},
		}
		return s, st
	}

	t.Run("get: same group and self are visible, others are not found", func(t *testing.T) {
		s, _ := setup()
		for _, id := range []string{"mate", "me"} {
			if _, err := s.GetVisible(ctx, "me", id); err != nil {
				t.Errorf("%s: %v", id, err)
			}
		}
		for _, id := range []string{"stranger", "nogroup"} {
			if _, err := s.GetVisible(ctx, "me", id); !errors.Is(err, core.ErrNotFound) {
				t.Errorf("%s: err = %v, want ErrNotFound", id, err)
			}
		}
	})

	t.Run("update and delete: only users of the own group", func(t *testing.T) {
		s, st := setup()
		on := true
		if _, err := s.Update(ctx, "me", "mate", Changes{IsActive: &on}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Update(ctx, "me", "stranger", Changes{IsActive: &on}); !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("update stranger: %v", err)
		}
		if err := s.Delete(ctx, "me", "stranger"); !errors.Is(err, core.ErrNotFound) || st.deleted != "" {
			t.Fatalf("delete stranger: %v (deleted %q)", err, st.deleted)
		}
		if err := s.Delete(ctx, "me", "mate"); err != nil || st.deleted != "mate" {
			t.Fatalf("delete mate: %v", err)
		}
	})

	t.Run("update: no moving to another group or out of the group", func(t *testing.T) {
		s, _ := setup()
		for _, g := range []string{"g2", ""} {
			if _, err := s.Update(ctx, "me", "mate", Changes{GroupID: strp(g)}); !errors.Is(err, ErrOutsideGroup) {
				t.Errorf("group %q: err = %v, want ErrOutsideGroup", g, err)
			}
		}
		if _, err := s.Update(ctx, "me", "mate", Changes{GroupID: mine}); err != nil {
			t.Errorf("own group: %v", err)
		}
	})

	t.Run("update: sending the group the user has now is not a move", func(t *testing.T) {
		s, st := setup()
		st.viewer = Viewer{UserID: "me", Limited: true} // no group of their own
		st.users["me"] = &User{ID: "me"}
		if _, err := s.Update(ctx, "me", "me", Changes{GroupID: strp("")}); err != nil {
			t.Errorf("own profile, still no group: %v", err)
		}
		st.viewer = Viewer{UserID: "me", GroupID: mine, Limited: true}
		st.users["mate"] = &User{ID: "mate", GroupID: mine}
		if _, err := s.Update(ctx, "me", "mate", Changes{GroupID: strp("g1")}); err != nil {
			t.Errorf("same group sent back: %v", err)
		}
	})

	t.Run("create: always in the own group", func(t *testing.T) {
		s, st := setup()
		in := CreateInput{Username: "new", Password: "a-long-enough-password"}
		u, err := s.CreateAs(ctx, "me", in)
		if err != nil || u.GroupID == nil || *u.GroupID != "g1" || st.created != u {
			t.Fatalf("no group sent: %v %+v", err, u)
		}
		in.GroupID = other
		if _, err := s.CreateAs(ctx, "me", in); !errors.Is(err, ErrOutsideGroup) {
			t.Fatalf("other group: %v", err)
		}
	})

	t.Run("password and import", func(t *testing.T) {
		s, _ := setup()
		if err := s.SetPasswordAs(ctx, "me", "stranger", "a-long-enough-password"); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("password of a stranger: %v", err)
		}
		if err := s.SetPasswordAs(ctx, "me", "mate", "a-long-enough-password"); err != nil {
			t.Errorf("password of a mate: %v", err)
		}
		if err := s.CanImport(ctx, "me"); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("import: %v", err)
		}
	})
}

func TestService_UnlimitedViewerSeesEveryone(t *testing.T) {
	ctx := context.Background()
	s, st, _ := newSvc()
	st.viewer = Viewer{UserID: "admin"}
	st.users = map[string]*User{"x": {ID: "x", GroupID: strp("g9")}}
	if _, err := s.GetVisible(ctx, "admin", "x"); err != nil {
		t.Errorf("get: %v", err)
	}
	if _, err := s.CreateAs(ctx, "admin", CreateInput{Username: "n", Password: "a-long-enough-password", GroupID: strp("g9")}); err != nil {
		t.Errorf("create: %v", err)
	}
	if err := s.CanImport(ctx, "admin"); err != nil {
		t.Errorf("import: %v", err)
	}
}

// A manager sees the staff of the group, the staff does not see the manager, equal ranks see each other.
func TestService_Hierarchy(t *testing.T) {
	ctx := context.Background()
	fin := strp("fin")
	setup := func(viewer Viewer) *Service {
		s, st, _ := newSvc()
		st.viewer = viewer
		st.users = map[string]*User{
			"budi": {ID: "budi", GroupID: fin, GroupRank: 10},
			"dedi": {ID: "dedi", GroupID: fin, GroupRank: 1},
			"agus": {ID: "agus", GroupID: fin, GroupRank: 1},
		}
		return s
	}
	manager := Viewer{UserID: "budi", GroupID: fin, Rank: 10, Limited: true}
	staff := Viewer{UserID: "dedi", GroupID: fin, Rank: 1, Limited: true}

	tests := []struct {
		name   string
		viewer Viewer
		target string
		want   error // nil: visible
	}{
		{"manager sees staff", manager, "dedi", nil},
		{"manager sees themselves", manager, "budi", nil},
		{"staff sees a peer", staff, "agus", nil},
		{"staff sees themselves", staff, "dedi", nil},
		{"staff does not see the manager", staff, "budi", core.ErrNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := setup(tc.viewer)
			if _, err := s.GetVisible(ctx, tc.viewer.UserID, tc.target); !errors.Is(err, tc.want) {
				t.Errorf("get: err = %v, want %v", err, tc.want)
			}
			// editing and deleting follow what is visible
			on := true
			if _, err := s.Update(ctx, tc.viewer.UserID, tc.target, Changes{IsActive: &on}); !errors.Is(err, tc.want) {
				t.Errorf("update: err = %v, want %v", err, tc.want)
			}
			if tc.target != tc.viewer.UserID {
				if err := s.SetPasswordAs(ctx, tc.viewer.UserID, tc.target, "a-long-enough-password"); !errors.Is(err, tc.want) {
					t.Errorf("password: err = %v, want %v", err, tc.want)
				}
			}
		})
	}

	t.Run("nobody can be given a rank above the own", func(t *testing.T) {
		s := setup(staff)
		for _, r := range []int{2, 10, 1000} {
			if _, err := s.Update(ctx, "dedi", "agus", Changes{GroupRank: &r}); !errors.Is(err, ErrAboveRank) {
				t.Errorf("update to %d: err = %v, want ErrAboveRank", r, err)
			}
			if _, err := s.Update(ctx, "dedi", "dedi", Changes{GroupRank: &r}); !errors.Is(err, ErrAboveRank) {
				t.Errorf("lift self to %d: err = %v, want ErrAboveRank", r, err)
			}
			if _, err := s.CreateAs(ctx, "dedi", CreateInput{Username: "new", Password: "a-long-enough-password", GroupRank: &r}); !errors.Is(err, ErrAboveRank) {
				t.Errorf("create at %d: err = %v, want ErrAboveRank", r, err)
			}
		}
		same := 1
		if _, err := s.Update(ctx, "dedi", "agus", Changes{GroupRank: &same}); err != nil {
			t.Errorf("same rank: %v", err)
		}
	})

	t.Run("a manager can rank the staff and an administrator any rank", func(t *testing.T) {
		r := 5
		if _, err := setup(manager).Update(ctx, "budi", "dedi", Changes{GroupRank: &r}); err != nil {
			t.Errorf("manager: %v", err)
		}
		high := 900
		if _, err := setup(Viewer{UserID: "admin"}).Update(ctx, "admin", "dedi", Changes{GroupRank: &high}); err != nil {
			t.Errorf("administrator: %v", err)
		}
	})
}
