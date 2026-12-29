package user

import (
	"context"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/password"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
)

type fakeStore struct {
	created *User
	changed map[string]any
	deleted string
	err     error
	listed  core.ListParams
	viewer  Viewer            // what ViewerOf returns; the zero value sees everyone
	users   map[string]*User  // GetByID returns these; any other id gives a plain active user
	units   map[string]string // unit id -> code, for UnitCodeOf
	extra   []string          // what SetExtraGroups was last given
	extraOn bool              // SetExtraGroups was called

	defaults  map[string]int // group id -> default rank, for DefaultRankOf
	positions map[string]int // position id -> level, for PositionLevelOf
	moves     []*Transfer    // what RecordTransfer was given
	recordErr error          // what RecordTransfer returns
	taken     bool           // what PositionTaken returns
	takenFor  [][3]string    // the position, unit and user that PositionTaken was asked about
}

func (f *fakeStore) PositionTaken(_ context.Context, positionID, unitID, exceptUserID string) (bool, error) {
	f.takenFor = append(f.takenFor, [3]string{positionID, unitID, exceptUserID})
	return f.taken, f.err
}

func (f *fakeStore) PositionLevelOf(_ context.Context, id string) (int, error) {
	level, ok := f.positions[id]
	if !ok {
		return 0, core.ErrInvalidInput
	}
	return level, f.err
}
func (f *fakeStore) DefaultRankOf(_ context.Context, id string) (int, error) {
	return f.defaults[id], f.err
}
func (f *fakeStore) RecordTransfer(_ context.Context, t *Transfer) error {
	f.moves = append(f.moves, t)
	return f.recordErr
}
func (f *fakeStore) ListTransfers(context.Context, string) ([]Transfer, error) { return nil, f.err }

func (f *fakeStore) SetExtraGroups(_ context.Context, _ string, ids []string) error {
	f.extra, f.extraOn = ids, true
	return f.err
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
func (f *fakeStore) UnitCodeOf(_ context.Context, id string) (string, error) {
	if code, ok := f.units[id]; ok {
		return code, nil
	}
	return "", core.ErrNotFound
}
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

type fakePasswordLog struct{ userID, by, kind string }

func (f *fakePasswordLog) RecordFor(_ context.Context, userID, changedBy, kind, _ string) error {
	f.userID, f.by, f.kind = userID, changedBy, kind
	return nil
}

func TestService_SetPasswordIsRecordedAsAdmin(t *testing.T) {
	s, _, _ := newSvc()
	log := &fakePasswordLog{}
	s.WithPasswordLog(log)
	if err := s.SetPassword(context.Background(), "u2", "another-long-password"); err != nil {
		t.Fatal(err)
	}
	if log.userID != "u2" || log.kind != "admin" || log.by != "" {
		t.Fatalf("log = %+v", log)
	}
	if err := s.SetPassword(context.Background(), "u2", "short"); !errors.Is(err, ErrWeakPassword) || log.kind != "admin" {
		t.Fatalf("a refused password must not be recorded again: %v", err)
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
func intp(n int) *int       { return &n }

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
		st.viewer = Viewer{UserID: "me", GroupID: mine, Rank: 5, Limited: true}
		st.users = map[string]*User{
			"mate":     {ID: "mate", GroupID: mine}, // a lower level than the viewer
			"peer":     {ID: "peer", GroupID: mine, GroupRank: 5},
			"boss":     {ID: "boss", GroupID: mine, GroupRank: 5},
			"stranger": {ID: "stranger", GroupID: other},
			"nogroup":  {ID: "nogroup"},
		}
		st.users["boss"].GroupRank = 5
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

	t.Run("a peer cannot be changed, deleted or read the history of", func(t *testing.T) {
		s, st := setup()
		on := true
		if _, err := s.Update(ctx, "me", "peer", Changes{IsActive: &on}); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("update peer: %v", err)
		}
		if err := s.Delete(ctx, "me", "peer"); !errors.Is(err, ErrOutsideGroup) || st.deleted != "" {
			t.Errorf("delete peer: %v", err)
		}
		if err := s.SetPasswordAs(ctx, "me", "peer", "a-long-enough-password"); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("password of a peer: %v", err)
		}
		if _, err := s.TransfersAs(ctx, "me", "peer"); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("history of a peer: %v", err)
		}
		// the viewer still sees the peer, and reads their own history
		if _, err := s.GetVisible(ctx, "me", "peer"); err != nil {
			t.Errorf("see a peer: %v", err)
		}
		if _, err := s.TransfersAs(ctx, "me", "me"); err != nil {
			t.Errorf("own history: %v", err)
		}
	})

	t.Run("can_manage tells which users the viewer may change", func(t *testing.T) {
		s, _ := setup()
		if u, err := s.GetVisible(ctx, "me", "mate"); err != nil || !u.CanManage {
			t.Errorf("a lower level: %+v %v", u, err)
		}
		if u, err := s.GetVisible(ctx, "me", "peer"); err != nil || u.CanManage {
			t.Errorf("a peer: %+v %v", u, err)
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
		st.viewer = Viewer{UserID: "me", GroupID: mine, Rank: 5, Limited: true}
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
		change error // nil: the viewer may change the user (a peer is seen but not changed)
	}{
		{"manager sees staff", manager, "dedi", nil, nil},
		{"manager sees themselves", manager, "budi", nil, nil},
		{"staff sees a peer but cannot change them", staff, "agus", nil, ErrOutsideGroup},
		{"staff sees themselves", staff, "dedi", nil, nil},
		{"staff does not see the manager", staff, "budi", core.ErrNotFound, core.ErrNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := setup(tc.viewer)
			if _, err := s.GetVisible(ctx, tc.viewer.UserID, tc.target); !errors.Is(err, tc.want) {
				t.Errorf("get: err = %v, want %v", err, tc.want)
			}
			// editing and deleting need a level above the user: from above you manage, beside you only look
			on := true
			if _, err := s.Update(ctx, tc.viewer.UserID, tc.target, Changes{IsActive: &on}); !errors.Is(err, tc.change) {
				t.Errorf("update: err = %v, want %v", err, tc.change)
			}
			if tc.target != tc.viewer.UserID {
				if err := s.SetPasswordAs(ctx, tc.viewer.UserID, tc.target, "a-long-enough-password"); !errors.Is(err, tc.change) {
					t.Errorf("password: err = %v, want %v", err, tc.change)
				}
			}
		})
	}

	t.Run("nobody can be given a rank above the own", func(t *testing.T) {
		s := setup(staff)
		for _, r := range []int{2, 10, 1000} {
			if _, err := s.Update(ctx, "dedi", "dedi", Changes{GroupRank: &r}); !errors.Is(err, ErrAboveRank) {
				t.Errorf("lift self to %d: err = %v, want ErrAboveRank", r, err)
			}
			if _, err := s.CreateAs(ctx, "dedi", CreateInput{Username: "new", Password: "a-long-enough-password", GroupRank: &r}); !errors.Is(err, ErrAboveRank) {
				t.Errorf("create at %d: err = %v, want ErrAboveRank", r, err)
			}
		}
		same := 1
		if _, err := s.Update(ctx, "dedi", "dedi", Changes{GroupRank: &same}); err != nil {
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

// Units: a superior sees their own unit and every unit below, never above or beside.
func TestService_Units(t *testing.T) {
	ctx := context.Background()
	kom := strp("kom")
	unit := func(code string) *string { return &code }
	// Mabes 1, Polda Jabar 123, Polda Jateng 124, Polres Bandung 12345, Polsek Cibiru 1234567.
	setup := func(viewer Viewer) (*Service, *fakeStore) {
		s, st, _ := newSvc()
		st.viewer = viewer
		st.units = map[string]string{"u1": "1", "u123": "123", "u124": "124", "u12345": "12345", "u1234567": "1234567"}
		st.users = map[string]*User{
			"mabes":   {ID: "mabes", GroupID: kom, GroupRank: 5, UnitID: strp("u1"), UnitCode: unit("1")},
			"jabar":   {ID: "jabar", GroupID: kom, GroupRank: 5, UnitID: strp("u123"), UnitCode: unit("123")},
			"jabar2":  {ID: "jabar2", GroupID: kom, GroupRank: 1, UnitID: strp("u123"), UnitCode: unit("123")},
			"jateng":  {ID: "jateng", GroupID: kom, GroupRank: 5, UnitID: strp("u124"), UnitCode: unit("124")},
			"bandung": {ID: "bandung", GroupID: kom, GroupRank: 5, UnitID: strp("u12345"), UnitCode: unit("12345")},
			"cibiru":  {ID: "cibiru", GroupID: kom, GroupRank: 5, UnitID: strp("u1234567"), UnitCode: unit("1234567")},
			"jabar3":  {ID: "jabar3", GroupID: kom, GroupRank: 5, UnitID: strp("u123"), UnitCode: unit("123")}, // a peer of jabar
			"nounit":  {ID: "nounit", GroupID: kom},
		}
		return s, st
	}
	viewer := func(id, unitID, code string, rank int) Viewer {
		return Viewer{UserID: id, GroupID: kom, Rank: rank, Limited: true, ByUnit: true, UnitID: strp(unitID), UnitCode: code}
	}
	mabes := viewer("mabes", "u1", "1", 5)
	jabar := viewer("jabar", "u123", "123", 5)
	jabarStaff := viewer("jabar2", "u123", "123", 1)
	cibiru := viewer("cibiru", "u1234567", "1234567", 5)

	tests := []struct {
		name   string
		viewer Viewer
		target string
		want   error
	}{
		{"mabes sees every unit below", mabes, "cibiru", nil},
		{"mabes sees polda jateng", mabes, "jateng", nil},
		{"polda jabar sees polres bandung", jabar, "bandung", nil},
		{"polda jabar sees polsek cibiru", jabar, "cibiru", nil},
		{"polda jabar does not see mabes", jabar, "mabes", core.ErrNotFound},
		{"polda jabar does not see polda jateng", jabar, "jateng", core.ErrNotFound},
		{"polsek does not see the polres above", cibiru, "bandung", core.ErrNotFound},
		{"polsek does not see the polda above", cibiru, "jabar", core.ErrNotFound},
		{"a peer of the same unit with a lower rank is seen", jabar, "jabar2", nil},
		{"a peer of the same unit with a higher rank is not", jabarStaff, "jabar", core.ErrNotFound},
		{"a user without a unit is not seen", jabar, "nounit", core.ErrNotFound},
		{"a viewer sees themselves", cibiru, "cibiru", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := setup(tc.viewer)
			if _, err := s.GetVisible(ctx, tc.viewer.UserID, tc.target); !errors.Is(err, tc.want) {
				t.Errorf("get: err = %v, want %v", err, tc.want)
			}
			on := true
			if _, err := s.Update(ctx, tc.viewer.UserID, tc.target, Changes{IsActive: &on}); !errors.Is(err, tc.want) {
				t.Errorf("update: err = %v, want %v", err, tc.want)
			}
		})
	}

	t.Run("list: a condition limits the unit; the filters of the client only narrow it and are kept", func(t *testing.T) {
		tctx := tenant.WithID(ctx, "t1")
		s, st := setup(jabar)
		_, err := s.ListVisible(tctx, "jabar", core.ListParams{Filters: []core.Filter{
			{Column: "unit_id", Value: "u1"}, {Column: "group_id", Value: "x"}, {Column: "name", Value: "a"}}})
		if err != nil {
			t.Fatal(err)
		}
		if len(st.listed.Conditions) != 1 {
			t.Fatalf("conditions = %+v, want one", st.listed.Conditions)
		}
		// the condition is joined with AND, so a group or a unit asked for by the client cannot widen the list
		want := []core.Filter{{Column: "unit_id", Value: "u1"}, {Column: "group_id", Value: "x"}, {Column: "name", Value: "a"}}
		if len(st.listed.Filters) != len(want) {
			t.Fatalf("filters = %+v, want %+v", st.listed.Filters, want)
		}
		for i, f := range want {
			if st.listed.Filters[i] != f {
				t.Errorf("filter %d = %+v, want %+v", i, st.listed.Filters[i], f)
			}
		}
		args := st.listed.Conditions[0].Args
		if args[len(args)-2] != "123%" || args[len(args)-1] != "123" {
			t.Errorf("args = %v, want the prefix of 123", args)
		}
	})

	t.Run("list: a viewer without a unit sees only themselves", func(t *testing.T) {
		s, st := setup(Viewer{UserID: "x", GroupID: kom, Limited: true, ByUnit: true})
		if _, err := s.ListVisible(tenant.WithID(ctx, "t1"), "x", core.ListParams{}); err != nil {
			t.Fatal(err)
		}
		if len(st.listed.Conditions) != 0 || len(st.listed.Filters) != 1 || st.listed.Filters[0].Column != "user_id" {
			t.Errorf("listed = %+v", st.listed)
		}
	})

	t.Run("create: own unit by default, units below allowed, others refused", func(t *testing.T) {
		in := CreateInput{Username: "new", Password: "a-long-enough-password"}
		s, st := setup(jabar)
		if _, err := s.CreateAs(ctx, "jabar", in); err != nil || st.created.UnitID == nil || *st.created.UnitID != "u123" {
			t.Fatalf("default unit: %v %+v", err, st.created)
		}
		below := in
		below.UnitID = strp("u1234567")
		if _, err := s.CreateAs(ctx, "jabar", below); err != nil {
			t.Errorf("unit below: %v", err)
		}
		for _, id := range []string{"u1", "u124", "missing"} {
			bad := in
			bad.UnitID = strp(id)
			if _, err := s.CreateAs(ctx, "jabar", bad); !errors.Is(err, ErrOutsideUnit) {
				t.Errorf("unit %s: err = %v, want ErrOutsideUnit", id, err)
			}
		}
		r := 9
		high := in
		high.GroupRank = &r
		if _, err := s.CreateAs(ctx, "jabar", high); !errors.Is(err, ErrAboveRank) {
			t.Errorf("rank above own in the own unit: %v", err)
		}
		peer := in
		peer.GroupRank = intp(5)
		if _, err := s.CreateAs(ctx, "jabar", peer); !errors.Is(err, ErrAboveRank) {
			t.Errorf("a peer in the own unit cannot be managed, so it is refused: %v", err)
		}
		high.UnitID = strp("u12345")
		if _, err := s.CreateAs(ctx, "jabar", high); !errors.Is(err, ErrAboveRank) {
			t.Errorf("a level above the own is refused in a unit below too: %v", err)
		}
		peer.UnitID = strp("u12345")
		if _, err := s.CreateAs(ctx, "jabar", peer); !errors.Is(err, ErrAboveRank) {
			t.Errorf("a peer is refused in a unit below too: %v", err)
		}
		low := in
		low.GroupRank = intp(3)
		low.UnitID = strp("u12345")
		if _, err := s.CreateAs(ctx, "jabar", low); err != nil {
			t.Errorf("a level below the own is fine in a unit below: %v", err)
		}
		own := in
		own.GroupID = kom // the group of the viewer is the group of the peers
		own.GroupRank = intp(3)
		if _, err := s.CreateAs(ctx, "jabar", own); !errors.Is(err, ErrAboveRank) {
			t.Errorf("the own group is not offered for a new user: %v", err)
		}
	})

	t.Run("update: a unit can move down, never up or sideways, nor out", func(t *testing.T) {
		s, _ := setup(jabar)
		if _, err := s.Update(ctx, "jabar", "bandung", Changes{UnitID: strp("u1234567")}); err != nil {
			t.Errorf("move down: %v", err)
		}
		if _, err := s.Update(ctx, "jabar", "bandung", Changes{UnitID: strp("u12345")}); err != nil {
			t.Errorf("same unit sent back: %v", err)
		}
		for _, id := range []string{"u1", "u124", ""} {
			if _, err := s.Update(ctx, "jabar", "bandung", Changes{UnitID: strp(id)}); !errors.Is(err, ErrOutsideUnit) {
				t.Errorf("unit %q: err = %v, want ErrOutsideUnit", id, err)
			}
		}
		if _, err := s.Update(ctx, "jabar", "jabar", Changes{UnitID: strp("u1")}); !errors.Is(err, ErrOutsideUnit) {
			t.Errorf("lift self: %v", err)
		}
		r := 9
		if _, err := s.Update(ctx, "jabar", "jabar2", Changes{GroupRank: &r}); !errors.Is(err, ErrAboveRank) {
			t.Errorf("rank above own in the own unit: %v", err)
		}
		if _, err := s.Update(ctx, "jabar", "bandung", Changes{GroupRank: &r}); !errors.Is(err, ErrAboveRank) {
			t.Errorf("rank above own in a unit below: %v", err)
		}
		same := 5
		if _, err := s.Update(ctx, "jabar", "bandung", Changes{GroupRank: &same}); !errors.Is(err, ErrAboveRank) {
			t.Errorf("a level equal to the own makes a peer: %v", err)
		}
		below := 3
		if _, err := s.Update(ctx, "jabar", "bandung", Changes{GroupRank: &below}); err != nil {
			t.Errorf("rank below own in a unit below: %v", err)
		}
		if _, err := s.Update(ctx, "jabar", "jabar", Changes{GroupRank: &same}); err != nil {
			t.Errorf("the own level sent back by the own profile form: %v", err)
		}
		if _, err := s.Update(ctx, "jabar", "bandung", Changes{GroupID: kom}); err != nil {
			t.Errorf("the group sent back unchanged is not a move: %v", err)
		}
		// a staff member keeps the own rank and unit when only the name changes
		s2, _ := setup(jabarStaff)
		if _, err := s2.Update(ctx, "jabar2", "jabar2", Changes{Name: strp("Jabar Dua")}); err != nil {
			t.Errorf("own profile: %v", err)
		}
	})

	t.Run("a superior cannot change a user of another group below", func(t *testing.T) {
		s, st := setup(jabar)
		admin := strp("admin")
		st.users["bandung"].GroupID = admin
		if _, err := s.GetVisible(ctx, "jabar", "bandung"); err != nil {
			t.Errorf("reading is allowed: %v", err)
		}
		if _, err := s.Update(ctx, "jabar", "bandung", Changes{Name: strp("x")}); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("update: %v", err)
		}
		if err := s.SetPasswordAs(ctx, "jabar", "bandung", "a-long-enough-password"); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("password: %v", err)
		}
		if err := s.Delete(ctx, "jabar", "bandung"); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("delete: %v", err)
		}
	})

	t.Run("a viewer without a unit may edit their own profile", func(t *testing.T) {
		s, _ := setup(Viewer{UserID: "nounit", GroupID: kom, Limited: true, ByUnit: true})
		if _, err := s.Update(ctx, "nounit", "nounit", Changes{Name: strp("New"), UnitID: strp("")}); err != nil {
			t.Errorf("own profile: %v", err)
		}
		if _, err := s.Update(ctx, "nounit", "nounit", Changes{UnitID: strp("u1")}); !errors.Is(err, ErrOutsideUnit) {
			t.Errorf("give themselves a unit: %v", err)
		}
	})

	t.Run("group-limited viewers cannot touch units", func(t *testing.T) {
		s, st, _ := newSvc()
		st.viewer = Viewer{UserID: "me", GroupID: kom, Limited: true}
		st.users = map[string]*User{"me": {ID: "me", GroupID: kom}}
		if _, err := s.Update(ctx, "me", "me", Changes{UnitID: strp("u1")}); !errors.Is(err, ErrOutsideUnit) {
			t.Errorf("update: %v", err)
		}
		if _, err := s.Update(ctx, "me", "me", Changes{UnitID: strp("")}); err != nil {
			t.Errorf("no unit sent back: %v", err)
		}
		if _, err := s.CreateAs(ctx, "me", CreateInput{Username: "n", Password: "a-long-enough-password", UnitID: strp("u1")}); !errors.Is(err, ErrOutsideUnit) {
			t.Errorf("create: %v", err)
		}
	})

	t.Run("a superior sees a peer of the same unit but changes only lower levels and units below", func(t *testing.T) {
		s, st := setup(jabar)
		if u, err := s.GetVisible(ctx, "jabar", "jabar3"); err != nil || u.CanManage {
			t.Errorf("peer: %+v %v", u, err)
		}
		on := true
		if _, err := s.Update(ctx, "jabar", "jabar3", Changes{IsActive: &on}); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("update peer: %v", err)
		}
		if err := s.Delete(ctx, "jabar", "jabar3"); !errors.Is(err, ErrOutsideGroup) || st.deleted != "" {
			t.Errorf("delete peer: %v", err)
		}
		if _, err := s.TransfersAs(ctx, "jabar", "jabar3"); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("history of a peer: %v", err)
		}
		if u, err := s.GetVisible(ctx, "jabar", "bandung"); err != nil || !u.CanManage {
			t.Errorf("a unit below: %+v %v", u, err)
		}
	})

	t.Run("import: a superior may, a member of a group that sees only its own may not", func(t *testing.T) {
		s, _ := setup(jabar)
		if err := s.CanImport(ctx, "jabar"); err != nil {
			t.Errorf("superior: %v", err)
		}
		s2, st, _ := newSvc()
		st.viewer = Viewer{UserID: "me", GroupID: kom, Limited: true}
		if err := s2.CanImport(ctx, "me"); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("member: %v", err)
		}
	})
}

func TestWidestVisibility(t *testing.T) {
	tests := []struct {
		name        string
		all         []string
		wantLimited bool
		wantByUnit  bool
	}{
		{"no group", nil, true, false},
		{"group only", []string{"group"}, true, false},
		{"unit only", []string{"unit"}, true, true},
		{"tenant only", []string{"tenant"}, false, false},
		{"tenant beats group", []string{"group", "tenant"}, false, false},
		{"tenant beats unit", []string{"unit", "tenant"}, false, false},
		{"unit beats group", []string{"group", "unit"}, true, true},
		{"unknown value is limited", []string{"x"}, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			limited, byUnit := widestVisibility(tc.all)
			if limited != tc.wantLimited || byUnit != tc.wantByUnit {
				t.Errorf("got limited=%v byUnit=%v, want %v %v", limited, byUnit, tc.wantLimited, tc.wantByUnit)
			}
		})
	}
}

func TestCleanGroupIDsAndSameGroupSet(t *testing.T) {
	primary := strp("p")
	got := cleanGroupIDs([]string{"a", "", "b", "a", "p"}, primary)
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("clean = %v, want [a b]", got)
	}
	if got := cleanGroupIDs(nil, nil); got == nil || len(got) != 0 {
		t.Errorf("clean(nil) = %v, want an empty list", got)
	}
	cur := []GroupRef{{ID: "a"}, {ID: "b"}}
	if !sameGroupSet([]string{"b", "a"}, cur) || sameGroupSet([]string{"a"}, cur) || sameGroupSet([]string{"a", "c"}, cur) {
		t.Error("sameGroupSet must compare as sets")
	}
	if !sameGroupSet(nil, nil) {
		t.Error("no groups equals no groups")
	}
}

func TestService_ExtraGroups(t *testing.T) {
	ctx := context.Background()
	g := strp("g1")

	t.Run("create stores them without the primary group", func(t *testing.T) {
		s, st, _ := newSvc()
		_, err := s.Create(ctx, CreateInput{Username: "ani", Password: "a-long-enough-password", GroupID: g, ExtraGroupIDs: []string{"g1", "g2", "g2", "g3"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(st.extra) != 2 || st.extra[0] != "g2" || st.extra[1] != "g3" {
			t.Errorf("extra = %v, want [g2 g3]", st.extra)
		}
	})

	t.Run("create without them does not touch them", func(t *testing.T) {
		s, st, _ := newSvc()
		if _, err := s.Create(ctx, CreateInput{Username: "ani", Password: "a-long-enough-password"}); err != nil || st.extraOn {
			t.Errorf("err = %v, called = %v", err, st.extraOn)
		}
	})

	t.Run("update replaces, clears, or leaves them", func(t *testing.T) {
		s, st, _ := newSvc()
		if _, err := s.Update(ctx, "admin", "u1", Changes{ExtraGroupIDs: []string{"g2"}}); err != nil || st.extra[0] != "g2" || st.changed != nil {
			t.Errorf("replace: err = %v extra = %v changed = %v", err, st.extra, st.changed)
		}
		if _, err := s.Update(ctx, "admin", "u1", Changes{ExtraGroupIDs: []string{}}); err != nil || !st.extraOn || len(st.extra) != 0 {
			t.Errorf("clear: err = %v extra = %v", err, st.extra)
		}
		st.extraOn = false
		name := "New"
		if _, err := s.Update(ctx, "admin", "u1", Changes{Name: &name}); err != nil || st.extraOn {
			t.Errorf("leave: err = %v called = %v", err, st.extraOn)
		}
	})

	t.Run("a limited viewer cannot hand out groups, but can send them back unchanged", func(t *testing.T) {
		s, st, _ := newSvc()
		st.viewer = Viewer{UserID: "me", GroupID: g, Rank: 5, Limited: true}
		st.users = map[string]*User{
			"me":   {ID: "me", GroupID: g},
			"mate": {ID: "mate", GroupID: g, ExtraGroups: []GroupRef{{ID: "g2"}}},
		}
		if _, err := s.CreateAs(ctx, "me", CreateInput{Username: "n", Password: "a-long-enough-password", ExtraGroupIDs: []string{"g2"}}); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("create: %v", err)
		}
		if _, err := s.Update(ctx, "me", "mate", Changes{ExtraGroupIDs: []string{"g2", "g9"}}); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("add: %v", err)
		}
		if _, err := s.Update(ctx, "me", "mate", Changes{ExtraGroupIDs: []string{}}); !errors.Is(err, ErrOutsideGroup) {
			t.Errorf("clear: %v", err)
		}
		if _, err := s.Update(ctx, "me", "mate", Changes{ExtraGroupIDs: []string{"g2"}}); err != nil {
			t.Errorf("unchanged: %v", err)
		}
	})
}

func TestService_DefaultRank(t *testing.T) {
	ctx := context.Background()
	g := strp("g1")
	in := func(rank *int) CreateInput {
		return CreateInput{Username: "ani", Password: "a-long-enough-password", GroupID: g, GroupRank: rank}
	}
	five, thirty := 5, 30

	t.Run("a new user starts with the default rank of the group", func(t *testing.T) {
		s, st, _ := newSvc()
		st.defaults = map[string]int{"g1": 30}
		if _, err := s.CreateAs(ctx, "admin", in(nil)); err != nil || st.created.GroupRank != 30 {
			t.Errorf("err = %v, rank = %v, want 30", err, st.created)
		}
	})
	t.Run("a rank that is sent wins", func(t *testing.T) {
		s, st, _ := newSvc()
		st.defaults = map[string]int{"g1": 30}
		if _, err := s.CreateAs(ctx, "admin", in(&five)); err != nil || st.created.GroupRank != 5 {
			t.Errorf("err = %v, created = %+v, want rank 5", err, st.created)
		}
	})
	t.Run("without a group the rank is 0", func(t *testing.T) {
		s, st, _ := newSvc()
		st.defaults = map[string]int{"g1": 30}
		if _, err := s.CreateAs(ctx, "admin", CreateInput{Username: "ani", Password: "a-long-enough-password"}); err != nil || st.created.GroupRank != 0 {
			t.Errorf("err = %v, created = %+v, want rank 0", err, st.created)
		}
	})
	t.Run("a creator cannot give more than their own rank: neither the default of the group nor a rank that is sent", func(t *testing.T) {
		s, st, _ := newSvc()
		st.viewer = Viewer{UserID: "me", GroupID: g, Rank: 10, Limited: true}
		st.defaults = map[string]int{"g1": 30}
		if _, err := s.CreateAs(ctx, "me", in(nil)); !errors.Is(err, ErrAboveRank) || st.created != nil {
			t.Errorf("default: err = %v, created = %+v, want ErrAboveRank and nobody created", err, st.created)
		}
		if _, err := s.CreateAs(ctx, "me", in(&thirty)); !errors.Is(err, ErrAboveRank) {
			t.Errorf("sent: err = %v, want ErrAboveRank", err)
		}
	})
}

func TestService_PositionLevel(t *testing.T) {
	ctx := context.Background()
	g, boss, staff := strp("g1"), strp("p-boss"), strp("p-staff")
	positions := map[string]int{"p-boss": 50, "p-staff": 10}
	create := func(pos *string, rank *int) CreateInput {
		return CreateInput{Username: "ani", Password: "a-long-enough-password", GroupID: g, GroupRank: rank, PositionID: pos}
	}
	nine := 9

	t.Run("the level of a new user is the level of the position, before the default of the group", func(t *testing.T) {
		s, st, _ := newSvc()
		st.positions, st.defaults = positions, map[string]int{"g1": 30}
		if _, err := s.CreateAs(ctx, "admin", create(boss, nil)); err != nil || st.created.GroupRank != 50 || *st.created.PositionID != "p-boss" {
			t.Errorf("err = %v, created = %+v, want level 50 and the position", err, st.created)
		}
	})
	t.Run("a level that is sent wins over the position", func(t *testing.T) {
		s, st, _ := newSvc()
		st.positions = positions
		if _, err := s.CreateAs(ctx, "admin", create(boss, &nine)); err != nil || st.created.GroupRank != 9 {
			t.Errorf("err = %v, created = %+v, want level 9", err, st.created)
		}
	})
	t.Run("an unknown position is invalid input", func(t *testing.T) {
		s, st, _ := newSvc()
		st.positions = positions
		if _, err := s.CreateAs(ctx, "admin", create(strp("nope"), nil)); !errors.Is(err, core.ErrInvalidInput) || st.created != nil {
			t.Errorf("err = %v, created = %v, want ErrInvalidInput and nothing created", err, st.created)
		}
	})
	t.Run("a creator cannot give the level of a position above their own", func(t *testing.T) {
		s, st, _ := newSvc()
		st.positions = positions
		st.viewer = Viewer{UserID: "me", GroupID: g, Rank: 20, Limited: true}
		if _, err := s.CreateAs(ctx, "me", create(boss, nil)); !errors.Is(err, ErrAboveRank) || st.created != nil {
			t.Errorf("err = %v, created = %+v, want ErrAboveRank and nobody created", err, st.created)
		}
		if _, err := s.CreateAs(ctx, "me", create(staff, nil)); err != nil || st.created.GroupRank != 10 {
			t.Errorf("a position below: err = %v, created = %+v, want level 10", err, st.created)
		}
	})
	t.Run("another position on update sets the level; the same position leaves it; a level that is sent wins", func(t *testing.T) {
		s, st, _ := newSvc()
		st.positions = positions
		st.users = map[string]*User{"u1": {ID: "u1", PositionID: staff, GroupRank: 3, IsActive: true}}
		if _, err := s.Update(ctx, "admin", "u1", Changes{PositionID: boss}); err != nil || st.changed["group_rank"] != 50 || st.changed["position_id"] != "p-boss" {
			t.Errorf("other: err = %v, changed = %v, want group_rank 50", err, st.changed)
		}
		if _, err := s.Update(ctx, "admin", "u1", Changes{PositionID: staff, Name: strp("Ani")}); err != nil {
			t.Fatal(err)
		}
		if _, ok := st.changed["group_rank"]; ok {
			t.Errorf("same position: changed = %v, the level set by hand must stay", st.changed)
		}
		if _, err := s.Update(ctx, "admin", "u1", Changes{PositionID: boss, GroupRank: &nine}); err != nil || st.changed["group_rank"] != 9 {
			t.Errorf("sent: err = %v, changed = %v, want group_rank 9", err, st.changed)
		}
	})
	t.Run("an empty position id removes the position", func(t *testing.T) {
		s, st, _ := newSvc()
		st.positions = positions
		st.users = map[string]*User{"u1": {ID: "u1", PositionID: staff, IsActive: true}}
		if _, err := s.Update(ctx, "admin", "u1", Changes{PositionID: strp("")}); err != nil {
			t.Fatal(err)
		}
		if v, ok := st.changed["position_id"]; !ok || v != nil {
			t.Errorf("changed = %v, want position_id nil", st.changed)
		}
	})
}

// movingStore returns the queued users from GetByID, one per call, then the last one again.
type movingStore struct {
	*fakeStore
	queue []*User
}

func (m *movingStore) GetByID(_ context.Context, _ string) (*User, error) {
	u := m.queue[0]
	if len(m.queue) > 1 {
		m.queue = m.queue[1:]
	}
	return u, nil
}

func TestService_RecordsTransfers(t *testing.T) {
	ctx := context.Background()
	u1, u2 := strp("unit-1"), strp("unit-2")
	code1, name1, code2, name2 := strp("12345"), strp("Polres Bandung"), strp("1245678"), strp("Polsek Banyumanik")
	before := &User{ID: "u1", UnitID: u1, UnitCode: code1, UnitName: name1}
	after := &User{ID: "u1", UnitID: u2, UnitCode: code2, UnitName: name2}
	newMoving := func(queue ...*User) (*Service, *movingStore) {
		ms := &movingStore{fakeStore: &fakeStore{}, queue: queue}
		return NewService(ms, &fakeSessions{}, fakeHasher{}), ms
	}

	t.Run("a new unit is written to the history", func(t *testing.T) {
		s, ms := newMoving(before, after)
		if _, err := s.Update(ctx, "admin", "u1", Changes{UnitID: u2}); err != nil {
			t.Fatal(err)
		}
		if len(ms.moves) != 1 {
			t.Fatalf("moves = %d, want 1", len(ms.moves))
		}
		m := ms.moves[0]
		if *m.FromUnitCode != "12345" || *m.ToUnitCode != "1245678" || *m.ToUnitName != "Polsek Banyumanik" || m.ChangedBy == nil || *m.ChangedBy != "admin" || m.UserID != "u1" {
			t.Errorf("move = %+v", m)
		}
	})
	t.Run("the same unit sent back is not a move", func(t *testing.T) {
		s, ms := newMoving(before, before)
		if _, err := s.Update(ctx, "admin", "u1", Changes{UnitID: u1}); err != nil || len(ms.moves) != 0 {
			t.Errorf("err = %v, moves = %d, want none", err, len(ms.moves))
		}
	})
	t.Run("a change of name only is not a move", func(t *testing.T) {
		s, ms := newMoving(before)
		name := "New"
		if _, err := s.Update(ctx, "admin", "u1", Changes{Name: &name}); err != nil || len(ms.moves) != 0 {
			t.Errorf("err = %v, moves = %d, want none", err, len(ms.moves))
		}
	})
	t.Run("a failure to write the history fails the update", func(t *testing.T) {
		s, ms := newMoving(before, after)
		ms.recordErr = errors.New("db down")
		if _, err := s.Update(ctx, "admin", "u1", Changes{UnitID: u2}); !errors.Is(err, ms.recordErr) {
			t.Error("want an error")
		}
	})
}

func TestTransferOf(t *testing.T) {
	g1, g2 := strp("g1"), strp("g2")
	at := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name          string
		before, after *User
		moved         bool
	}{
		{"nothing changed", &User{ID: "u"}, &User{ID: "u"}, false},
		{"group changed", &User{ID: "u", GroupID: g1}, &User{ID: "u", GroupID: g2}, true},
		{"group removed", &User{ID: "u", GroupID: g1}, &User{ID: "u"}, true},
		{"unit given", &User{ID: "u"}, &User{ID: "u", UnitID: g1}, true},
		{"same group", &User{ID: "u", GroupID: g1}, &User{ID: "u", GroupID: strp("g1")}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, moved := transferOf(tt.before, tt.after, "actor", "", at)
			if moved != tt.moved {
				t.Fatalf("moved = %v, want %v", moved, tt.moved)
			}
			if moved && (got.UserID != "u" || got.ChangedBy == nil || *got.ChangedBy != "actor" || !got.CreatedAt.Equal(at)) {
				t.Errorf("transfer = %+v", got)
			}
		})
	}
	if got, _ := transferOf(&User{ID: "u"}, &User{ID: "u", UnitID: g1}, "", "", at); got.ChangedBy != nil {
		t.Error("without an actor, ChangedBy must stay nil")
	}
}

// The kind of a history entry: a move of unit or group is a transfer, otherwise the level says promotion or demotion.
func TestTransferOf_Kind(t *testing.T) {
	at := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	p1, p2 := strp("p1"), strp("p2")
	n1, n2 := strp("Wakapolsek"), strp("Kapolsek")
	tests := []struct {
		name          string
		before, after *User
		moved         bool
		kind          string
	}{
		{"a promotion", &User{ID: "u", PositionID: p1, PositionName: n1, GroupRank: 40}, &User{ID: "u", PositionID: p2, PositionName: n2, GroupRank: 50}, true, KindPromotion},
		{"a demotion", &User{ID: "u", PositionID: p2, PositionName: n2, GroupRank: 50}, &User{ID: "u", PositionID: p1, PositionName: n1, GroupRank: 40}, true, KindDemotion},
		{"the level changed by hand", &User{ID: "u", GroupRank: 10}, &User{ID: "u", GroupRank: 20}, true, KindPromotion},
		{"another position at the same level", &User{ID: "u", PositionID: p1, GroupRank: 40}, &User{ID: "u", PositionID: p2, GroupRank: 40}, true, KindPosition},
		{"a unit change wins over a level change", &User{ID: "u", UnitID: p1, GroupRank: 40}, &User{ID: "u", UnitID: p2, GroupRank: 50}, true, KindTransfer},
		{"a group change is a transfer", &User{ID: "u", GroupID: p1}, &User{ID: "u", GroupID: p2}, true, KindTransfer},
		{"nothing changed", &User{ID: "u", PositionID: p1, GroupRank: 40}, &User{ID: "u", PositionID: p1, GroupRank: 40}, false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, moved := transferOf(tt.before, tt.after, "actor", "", at)
			if moved != tt.moved {
				t.Fatalf("moved = %v, want %v", moved, tt.moved)
			}
			if !moved {
				return
			}
			if got.Kind != tt.kind || got.FromRank == nil || got.ToRank == nil || *got.FromRank != tt.before.GroupRank || *got.ToRank != tt.after.GroupRank {
				t.Errorf("transfer = %+v, want kind %s and the two levels", got, tt.kind)
			}
		})
	}
}

// A position with one holder per unit (the head of a unit) cannot be given to a second user of the same unit, by
// adding a user, by changing the position or by moving the user into the unit; the user who holds it already can
// be saved again.
func TestService_PositionTaken(t *testing.T) {
	ctx := context.Background()
	pos, unit := strp("p-kapolsek"), strp("u1")
	in := CreateInput{Username: "baru", Password: "a-long-enough-password", PositionID: pos, UnitID: unit}

	t.Run("create is refused when the unit has its holder", func(t *testing.T) {
		s, st, _ := newSvc()
		st.taken = true
		st.positions = map[string]int{"p-kapolsek": 50}
		if _, err := s.Create(ctx, in); !errors.Is(err, ErrPositionTaken) || st.created != nil {
			t.Fatalf("err = %v, created = %+v", err, st.created)
		}
	})
	t.Run("create is fine when the position is free, or there is no unit or no position", func(t *testing.T) {
		s, st, _ := newSvc()
		if _, err := s.Create(ctx, in); err != nil || len(st.takenFor) != 1 {
			t.Fatalf("free: err = %v, asked = %v", err, st.takenFor)
		}
		st.taken = true
		for name, c := range map[string]CreateInput{
			"no unit":     {Username: "a1", Password: "a-long-enough-password", PositionID: pos},
			"no position": {Username: "a2", Password: "a-long-enough-password", UnitID: unit},
		} {
			if _, err := s.Create(ctx, c); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
	t.Run("a new position or a move into the unit is checked, the same values sent back are not", func(t *testing.T) {
		s, st, _ := newSvc()
		st.users = map[string]*User{"u1": {ID: "u1", UnitID: unit, PositionID: strp("p-waka")}}
		st.positions = map[string]int{"p-kapolsek": 50}
		st.taken = true
		if _, err := s.Update(ctx, "admin", "u1", Changes{PositionID: pos}); !errors.Is(err, ErrPositionTaken) {
			t.Errorf("promotion into a taken position: %v", err)
		}
		if len(st.takenFor) != 1 || st.takenFor[0] != [3]string{"p-kapolsek", "u1", "u1"} {
			t.Errorf("asked about %v, want the position, the unit and the user themselves left out", st.takenFor)
		}
		st.users["u1"] = &User{ID: "u1", UnitID: strp("u2"), PositionID: pos}
		if _, err := s.Update(ctx, "admin", "u1", Changes{UnitID: unit}); !errors.Is(err, ErrPositionTaken) {
			t.Errorf("a move into a unit that has its holder: %v", err)
		}
		st.takenFor = nil
		st.users["u1"] = &User{ID: "u1", UnitID: unit, PositionID: pos}
		if _, err := s.Update(ctx, "admin", "u1", Changes{PositionID: pos, UnitID: unit}); err != nil || len(st.takenFor) != 0 {
			t.Errorf("the same position and unit sent back: err = %v, asked = %v", err, st.takenFor)
		}
	})
}

// fakePictures keeps pictures in memory.
type fakePictures struct {
	stored   []string // file ids handed out
	removed  []string
	notImage bool
	counter  int
}

func (f *fakePictures) Store(_ context.Context, _, _ string, content io.Reader) (string, error) {
	if _, err := io.ReadAll(content); err != nil {
		return "", err
	}
	if f.notImage {
		return "", ErrNotImage
	}
	f.counter++
	id := "file-" + strconv.Itoa(f.counter)
	f.stored = append(f.stored, id)
	return id, nil
}

func (f *fakePictures) Open(_ context.Context, id string) (string, int64, io.ReadCloser, error) {
	if !slices.Contains(f.stored, id) {
		return "", 0, nil, core.ErrNotFound
	}
	return "image/png", 3, io.NopCloser(strings.NewReader("png")), nil
}

func (f *fakePictures) Remove(_ context.Context, id string) error {
	f.removed = append(f.removed, id)
	return nil
}

func TestService_Pictures(t *testing.T) {
	ctx := context.Background()
	g := strp("g1")

	t.Run("without pictures configured everything says so", func(t *testing.T) {
		s, _, _ := newSvc()
		if _, err := s.SetPictureAs(ctx, "admin", "u1", "a.png", strings.NewReader("x")); !errors.Is(err, ErrNoPictures) {
			t.Errorf("set: err = %v", err)
		}
		if _, err := s.OpenPictureAs(ctx, "admin", "u1"); !errors.Is(err, ErrNoPictures) {
			t.Errorf("open: err = %v", err)
		}
	})

	t.Run("a new picture is stored, set on the user and replaces the old one", func(t *testing.T) {
		s, st, _ := newSvc()
		fp := &fakePictures{}
		s.WithPictures(fp)
		st.users = map[string]*User{"u1": {ID: "u1", AvatarFileID: strp("old-file")}}
		if _, err := s.SetPictureAs(ctx, "admin", "u1", "a.png", strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
		if st.changed["avatar_file_id"] != "file-1" {
			t.Errorf("changed = %v", st.changed)
		}
		if len(fp.removed) != 1 || fp.removed[0] != "old-file" {
			t.Errorf("removed = %v, want [old-file]", fp.removed)
		}
	})

	t.Run("a file that is not an image changes nothing", func(t *testing.T) {
		s, st, _ := newSvc()
		s.WithPictures(&fakePictures{notImage: true})
		if _, err := s.SetPictureAs(ctx, "admin", "u1", "a.pdf", strings.NewReader("x")); !errors.Is(err, ErrNotImage) {
			t.Errorf("err = %v, want ErrNotImage", err)
		}
		if st.changed != nil {
			t.Errorf("changed = %v, want nothing", st.changed)
		}
	})

	t.Run("when the user cannot be updated the new picture is removed again", func(t *testing.T) {
		_, st, _ := newSvc()
		fp := &fakePictures{}
		st.users = map[string]*User{"u1": {ID: "u1"}}
		boom := errors.New("db down")
		ws := &failingUpdate{fakeStore: st, err: boom}
		s2 := NewService(ws, &fakeSessions{}, fakeHasher{}).WithPictures(fp)
		if _, err := s2.SetPictureAs(ctx, "admin", "u1", "a.png", strings.NewReader("x")); !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
		if len(fp.removed) != 1 || fp.removed[0] != "file-1" {
			t.Errorf("removed = %v, want [file-1]", fp.removed)
		}
	})

	t.Run("a limited viewer cannot change the picture of a user of another group, or see one they do not see", func(t *testing.T) {
		s, st, _ := newSvc()
		s.WithPictures(&fakePictures{})
		st.viewer = Viewer{UserID: "me", GroupID: g, Rank: 5, Limited: true}
		st.users = map[string]*User{"other": {ID: "other", GroupID: strp("g2"), AvatarFileID: strp("file-9")}}
		if _, err := s.SetPictureAs(ctx, "me", "other", "a.png", strings.NewReader("x")); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("set: err = %v, want not found", err)
		}
		if _, err := s.OpenPictureAs(ctx, "me", "other"); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("open: err = %v, want not found", err)
		}
	})

	t.Run("open gives the picture, or not found when there is none", func(t *testing.T) {
		s, st, _ := newSvc()
		fp := &fakePictures{stored: []string{"file-1"}}
		s.WithPictures(fp)
		st.users = map[string]*User{"with": {ID: "with", AvatarFileID: strp("file-1")}, "without": {ID: "without"}}
		p, err := s.OpenPictureAs(ctx, "admin", "with")
		if err != nil || p.ContentType != "image/png" || p.Size != 3 {
			t.Fatalf("p = %+v, err = %v", p, err)
		}
		_ = p.Content.Close()
		if _, err := s.OpenPictureAs(ctx, "admin", "without"); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("err = %v, want not found", err)
		}
	})

	t.Run("remove clears the column and deletes the file", func(t *testing.T) {
		s, st, _ := newSvc()
		fp := &fakePictures{}
		s.WithPictures(fp)
		st.users = map[string]*User{"u1": {ID: "u1", AvatarFileID: strp("file-1")}}
		if _, err := s.RemovePictureAs(ctx, "admin", "u1"); err != nil {
			t.Fatal(err)
		}
		if v, ok := st.changed["avatar_file_id"]; !ok || v != nil {
			t.Errorf("changed = %v, want avatar_file_id nil", st.changed)
		}
		if len(fp.removed) != 1 || fp.removed[0] != "file-1" {
			t.Errorf("removed = %v", fp.removed)
		}
	})
}

// failingUpdate is a fakeStore whose Update fails.
type failingUpdate struct {
	*fakeStore
	err error
}

func (f *failingUpdate) Update(context.Context, string, map[string]any) error { return f.err }

// A superior manages the users of the groups below their own level, in the units below, and nobody of a group
// above or without a level.
func TestViewer_MayChangeAcrossGroups(t *testing.T) {
	strp := func(s string) *string { return &s }
	cmd := Viewer{UserID: "m", GroupID: strp("komando"), Rank: 50, Limited: true, ByUnit: true, UnitCode: "1", LowerGroupIDs: []string{"anggota"}}
	for _, tc := range []struct {
		name string
		u    User
		want bool
	}{
		{"member below, unit below", User{ID: "a", GroupID: strp("anggota"), GroupRank: 10, UnitCode: strp("1234567")}, true},
		{"superior of the same group below", User{ID: "c", GroupID: strp("komando"), GroupRank: 50, UnitCode: strp("123")}, true},
		{"member of the own unit, lower level", User{ID: "a2", GroupID: strp("anggota"), GroupRank: 10, UnitCode: strp("1")}, true},
		{"group without level", User{ID: "x", GroupID: strp("admin"), GroupRank: 0, UnitCode: strp("123")}, false},
		{"peer in the own unit", User{ID: "p", GroupID: strp("komando"), GroupRank: 50, UnitCode: strp("1")}, false},
		{"no group", User{ID: "n", UnitCode: strp("123")}, false},
	} {
		if got := cmd.mayChange(&tc.u); got != tc.want {
			t.Errorf("%s: mayChange = %v, want %v", tc.name, got, tc.want)
		}
	}
	member := Viewer{UserID: "a", GroupID: strp("anggota"), Rank: 10, Limited: true, ByUnit: false}
	if member.mayUseGroup("komando") || !member.mayUseGroup("anggota") {
		t.Error("a member works with the own group only")
	}
}

// The plain edit does not move anyone for a user with limits: Transfer, Promote and Demote are permissions of their
// own. The values that a form sends back unchanged are not a change.
func TestService_UpdateProfile(t *testing.T) {
	ctx := context.Background()
	newLimited := func() (*Service, *fakeStore) {
		s, st, _ := newSvc()
		st.viewer = Viewer{UserID: "me", Limited: true, GroupID: strp("g1"), Rank: 50}
		st.users = map[string]*User{"me": {ID: "me", GroupID: strp("g1"), UnitID: strp("u1"), PositionID: strp("p1"), GroupRank: 50}}
		return s, st
	}
	for name, ch := range map[string]Changes{
		"another group":    {GroupID: strp("g2")},
		"another unit":     {UnitID: strp("u2")},
		"another position": {PositionID: strp("p2")},
		"another level":    {GroupRank: intp(40)},
		"no unit":          {UnitID: strp("")},
	} {
		s, _ := newLimited()
		if _, err := s.UpdateProfile(ctx, "me", "me", ch); !errors.Is(err, ErrUseCareerAction) {
			t.Errorf("%s: err = %v, want ErrUseCareerAction", name, err)
		}
	}
	t.Run("the same values sent back are not a change", func(t *testing.T) {
		s, st := newLimited()
		ch := Changes{Name: strp("Me"), GroupID: strp("g1"), UnitID: strp("u1"), PositionID: strp("p1"), GroupRank: intp(50)}
		if _, err := s.UpdateProfile(ctx, "me", "me", ch); err != nil {
			t.Fatal(err)
		}
		if len(st.changed) != 1 || st.changed["name"] != "Me" {
			t.Errorf("only the name is written, got %v", st.changed)
		}
	})
	t.Run("a user with every right is not limited", func(t *testing.T) {
		s, st, _ := newSvc()
		st.users = map[string]*User{"u1": {ID: "u1", GroupID: strp("g1")}}
		if _, err := s.UpdateProfile(ctx, "admin", "u1", Changes{GroupID: strp("g2")}); err != nil || st.changed["group_id"] != "g2" {
			t.Errorf("err = %v, changed = %v", err, st.changed)
		}
	})
}

func TestService_MoveAndChangeLevel(t *testing.T) {
	ctx := context.Background()
	setup := func() (*Service, *fakeStore) {
		s, st, _ := newSvc()
		st.users = map[string]*User{"u1": {ID: "u1", GroupRank: 20}}
		st.positions = map[string]int{"p-up": 50, "p-down": 10, "p-same": 20}
		return s, st
	}
	t.Run("a move needs a unit or a group and writes only those", func(t *testing.T) {
		s, st := setup()
		if _, err := s.Move(ctx, "admin", "u1", nil, nil); !errors.Is(err, core.ErrInvalidInput) {
			t.Errorf("nothing to move: %v", err)
		}
		if _, err := s.Move(ctx, "admin", "u1", strp("u2"), nil); err != nil {
			t.Fatal(err)
		}
		if len(st.changed) != 1 || st.changed["unit_id"] != "u2" {
			t.Errorf("changed = %v", st.changed)
		}
	})
	for _, tc := range []struct {
		name     string
		position string
		up       bool
		err      error
	}{
		{"promote to a higher level", "p-up", true, nil},
		{"promote to a lower level", "p-down", true, ErrWrongDirection},
		{"promote to the same level", "p-same", true, ErrWrongDirection},
		{"demote to a lower level", "p-down", false, nil},
		{"demote to a higher level", "p-up", false, ErrWrongDirection},
		{"demote to the same level", "p-same", false, ErrWrongDirection},
		{"no position", "", true, core.ErrInvalidInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, st := setup()
			_, err := s.ChangeLevel(ctx, "admin", "u1", tc.position, nil, tc.up)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if tc.err == nil && st.changed["position_id"] != tc.position {
				t.Errorf("changed = %v", st.changed)
			}
			if tc.err != nil && st.changed != nil {
				t.Errorf("nothing is written on an error, got %v", st.changed)
			}
		})
	}
}

// switchStore returns the user as it was until something is written, and as it is after that.
type switchStore struct {
	*fakeStore
	before, after *User
}

func (m *switchStore) GetByID(context.Context, string) (*User, error) {
	if m.changed != nil {
		return m.after, nil
	}
	return m.before, nil
}

// The history says what the action was, also when the action changes more than its own field: a promotion that
// gives another group is a promotion, not a transfer.
func TestService_ActionKindInHistory(t *testing.T) {
	ctx := context.Background()
	g1, g2, u1 := strp("g1"), strp("g2"), strp("unit-1")
	mk := func() (*Service, *switchStore) {
		fs := &fakeStore{positions: map[string]int{"p-up": 50, "p-down": 10}}
		ms := &switchStore{
			fakeStore: fs,
			before:    &User{ID: "u1", UnitID: u1, GroupID: g1, GroupRank: 30},
			after:     &User{ID: "u1", UnitID: u1, GroupID: g2, GroupRank: 50},
		}
		return NewService(ms, &fakeSessions{}, fakeHasher{}), ms
	}
	t.Run("promote with another group", func(t *testing.T) {
		s, ms := mk()
		if _, err := s.ChangeLevel(ctx, "admin", "u1", "p-up", g2, true); err != nil {
			t.Fatal(err)
		}
		if len(ms.moves) != 1 || ms.moves[0].Kind != KindPromotion {
			t.Errorf("moves = %+v, want one promotion", ms.moves)
		}
	})
	t.Run("demote with another group", func(t *testing.T) {
		s, ms := mk()
		ms.before, ms.after = ms.after, ms.before
		if _, err := s.ChangeLevel(ctx, "admin", "u1", "p-down", g1, false); err != nil {
			t.Fatal(err)
		}
		if len(ms.moves) != 1 || ms.moves[0].Kind != KindDemotion {
			t.Errorf("moves = %+v, want one demotion", ms.moves)
		}
	})
	t.Run("transfer", func(t *testing.T) {
		s, ms := mk()
		if _, err := s.Move(ctx, "admin", "u1", nil, g2); err != nil {
			t.Fatal(err)
		}
		if len(ms.moves) != 1 || ms.moves[0].Kind != KindTransfer {
			t.Errorf("moves = %+v, want one transfer", ms.moves)
		}
	})
}
