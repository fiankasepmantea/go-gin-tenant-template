package user

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/password"
)

var (
	// ErrWeakPassword wraps the reason a password was refused (password.ErrTooShort or password.ErrTooLong).
	ErrWeakPassword = errors.New("user: password refused")
	// ErrOwnAccount: an administrator cannot deactivate or delete their own account, so a tenant cannot lose
	// its last administrator by accident.
	ErrOwnAccount = errors.New("user: not allowed on your own account")
	// ErrOutsideGroup: the user making the request may only work with the users of their own group (the group
	// has user_visibility "group"), and the request would put a user somewhere else.
	ErrOutsideGroup = errors.New("user: outside your group")
)

// ErrAboveRank: the user making the request may only give rank up to their own.
var ErrAboveRank = errors.New("user: rank above your own")

// visibilityTenant is the value of groups.user_visibility that shows every user of the tenant.
// The other allowed value is "group" (see migration 000014).
const visibilityTenant = "tenant"

// Viewer is the user who makes a request and what they may see in the user list.
type Viewer struct {
	UserID  string
	GroupID *string // nil: no group
	Rank    int     // rank of the viewer in the group
	Limited bool    // true: only the users of GroupID with a rank up to Rank (and the viewer) are visible
}

// sees tells whether the viewer may see the user. A viewer always sees themselves.
func (v Viewer) sees(u *User) bool {
	if !v.Limited || u.ID == v.UserID {
		return true
	}
	return v.GroupID != nil && u.GroupID != nil && *v.GroupID == *u.GroupID && u.GroupRank <= v.Rank
}

// sameGroup tells whether the group id of a request ("" meaning no group) is the group the user has now.
func sameGroup(requested string, current *string) bool {
	if current == nil {
		return requested == ""
	}
	return requested == *current
}

// restrict adds the limit of the viewer to the filters of a list request. Filters the client sent on the same
// columns are dropped, so a client cannot widen the list.
func (v Viewer) restrict(in []core.Filter) []core.Filter {
	out := make([]core.Filter, 0, len(in)+1)
	for _, f := range in {
		if f.Column != "group_id" && f.Column != "user_id" && f.Column != "group_rank" {
			out = append(out, f)
		}
	}
	if v.GroupID != nil {
		return append(out,
			core.Filter{Column: "group_id", Value: *v.GroupID},
			core.Filter{Column: "group_rank", Value: v.Rank, AtMost: true})
	}
	return append(out, core.Filter{Column: "user_id", Value: v.UserID})
}

// Store is what the service needs from the data layer. *Repository satisfies it, and a test can pass a fake.
type Store interface {
	Create(ctx context.Context, e *User) error
	GetByID(ctx context.Context, id string) (*User, error)
	List(ctx context.Context, p core.ListParams) (core.Page[User], error)
	Update(ctx context.Context, id string, fields map[string]any) error
	Delete(ctx context.Context, id string) error
	ViewerOf(ctx context.Context, userID string) (Viewer, error)
}

// Sessions ends the sessions of a user. *session.Repository satisfies it.
type Sessions interface {
	RevokeAllForUser(ctx context.Context, userID string, at time.Time) error
}

// Hasher hashes new passwords. *password.Hasher satisfies it.
type Hasher interface {
	Hash(plain string) (string, error)
}

// CreateInput is what is needed to create a user of the tenant in the context.
type CreateInput struct {
	Username  string
	Email     string
	Name      string
	Password  string
	GroupID   *string // nil: no group
	GroupRank *int    // nil: 0
	IsActive  *bool   // nil: active
}

// Changes are the fields of a user that can change; nil means "leave as is". GroupID "" removes the group.
type Changes struct {
	Email     *string
	Name      *string
	GroupID   *string
	GroupRank *int
	IsActive  *bool
}

// Service holds the business rules of the users of a tenant. The handler calls the service, the service calls
// the repository. The tenant comes from the context, never from the input.
type Service struct {
	store    Store
	sessions Sessions
	hasher   Hasher
	now      func() time.Time
}

// NewService creates the service.
func NewService(store Store, sessions Sessions, hasher Hasher) *Service {
	return &Service{store: store, sessions: sessions, hasher: hasher, now: time.Now}
}

func (s *Service) List(ctx context.Context, p core.ListParams) (core.Page[User], error) {
	return s.store.List(ctx, p)
}

func (s *Service) GetByID(ctx context.Context, id string) (*User, error) {
	return s.store.GetByID(ctx, id)
}

// ListVisible is List for the user actorID: when their group limits the list to its own members, only those
// users come back (a group_id filter sent by the client cannot widen it).
func (s *Service) ListVisible(ctx context.Context, actorID string, p core.ListParams) (core.Page[User], error) {
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return core.Page[User]{}, err
	}
	if v.Limited {
		p.Filters = v.restrict(p.Filters)
	}
	return s.store.List(ctx, p)
}

// GetVisible is GetByID for the user actorID. A user they may not see is reported as not found, the same as a
// user that does not exist.
func (s *Service) GetVisible(ctx context.Context, actorID, id string) (*User, error) {
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return nil, err
	}
	u, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !v.sees(u) {
		return nil, core.ErrNotFound
	}
	return u, nil
}

// requireVisible is ErrNotFound unless the viewer may see the user with this id.
func (s *Service) requireVisible(ctx context.Context, v Viewer, id string) error {
	if !v.Limited || v.UserID == id {
		return nil
	}
	u, err := s.store.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if !v.sees(u) {
		return core.ErrNotFound
	}
	return nil
}

// CanImport is ErrOutsideGroup for a user whose group limits the user list: an import creates users in any group.
func (s *Service) CanImport(ctx context.Context, actorID string) error {
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return err
	}
	if v.Limited {
		return ErrOutsideGroup
	}
	return nil
}

// CreateAs is Create for the user actorID. When their group limits the user list, the new user always joins
// that group: a group_id of another group is refused, and none means "my group".
func (s *Service) CreateAs(ctx context.Context, actorID string, in CreateInput) (*User, error) {
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if v.Limited {
		if v.GroupID == nil || (in.GroupID != nil && *in.GroupID != *v.GroupID) {
			return nil, ErrOutsideGroup
		}
		if in.GroupRank != nil && *in.GroupRank > v.Rank {
			return nil, ErrAboveRank
		}
		in.GroupID = v.GroupID
	}
	return s.Create(ctx, in)
}

// SetPasswordAs is SetPassword for the user actorID, who must be able to see the user.
func (s *Service) SetPasswordAs(ctx context.Context, actorID, id, plain string) error {
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return err
	}
	if err := s.requireVisible(ctx, v, id); err != nil {
		return err
	}
	return s.SetPassword(ctx, id, plain)
}

// Create checks the password policy, hashes the password and stores the user.
func (s *Service) Create(ctx context.Context, in CreateInput) (*User, error) {
	hash, err := s.hashNew(in.Password)
	if err != nil {
		return nil, err
	}
	u := &User{
		Username:     strings.TrimSpace(in.Username),
		Email:        strings.TrimSpace(in.Email),
		Name:         strings.TrimSpace(in.Name),
		PasswordHash: hash,
		GroupID:      in.GroupID,
		IsActive:     in.IsActive == nil || *in.IsActive,
	}
	if in.GroupRank != nil {
		u.GroupRank = *in.GroupRank
	}
	if err := s.store.Create(ctx, u); err != nil {
		return nil, err
	}
	return u, nil
}

// Update changes the given fields. Deactivating a user ends their sessions; the caller (actorID) cannot
// deactivate themselves.
func (s *Service) Update(ctx context.Context, actorID, id string, ch Changes) (*User, error) {
	deactivate := ch.IsActive != nil && !*ch.IsActive
	if deactivate && actorID == id {
		return nil, ErrOwnAccount
	}
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if v.Limited {
		target, err := s.store.GetByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if !v.sees(target) {
			return nil, core.ErrNotFound
		}
		// Such a user cannot move anyone (themselves included) to another group or out of it. Sending the
		// group the user has now is not a move: forms send the group back unchanged.
		if ch.GroupID != nil && !sameGroup(*ch.GroupID, target.GroupID) && (v.GroupID == nil || *ch.GroupID != *v.GroupID) {
			return nil, ErrOutsideGroup
		}
		// Nobody can be given a rank above the one the viewer has: that would let a user lift themselves.
		if ch.GroupRank != nil && *ch.GroupRank > v.Rank {
			return nil, ErrAboveRank
		}
	}
	fields := map[string]any{}
	if ch.Email != nil {
		fields["email"] = strings.TrimSpace(*ch.Email)
	}
	if ch.Name != nil {
		fields["name"] = strings.TrimSpace(*ch.Name)
	}
	if ch.GroupID != nil {
		if *ch.GroupID == "" {
			fields["group_id"] = nil
		} else {
			fields["group_id"] = *ch.GroupID
		}
	}
	if ch.GroupRank != nil {
		fields["group_rank"] = *ch.GroupRank
	}
	if ch.IsActive != nil {
		fields["is_active"] = *ch.IsActive
	}
	if err := s.store.Update(ctx, id, fields); err != nil {
		return nil, err
	}
	if deactivate {
		if err := s.sessions.RevokeAllForUser(ctx, id, s.now()); err != nil {
			return nil, err
		}
	}
	return s.store.GetByID(ctx, id)
}

// Delete deletes a user and ends their sessions. The caller (actorID) cannot delete themselves.
func (s *Service) Delete(ctx context.Context, actorID, id string) error {
	if actorID == id {
		return ErrOwnAccount
	}
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return err
	}
	if err := s.requireVisible(ctx, v, id); err != nil {
		return err
	}
	if err := s.store.Delete(ctx, id); err != nil {
		return err
	}
	return s.sessions.RevokeAllForUser(ctx, id, s.now())
}

// SetPassword lets an administrator set a new password. The sessions of the user end, so the old password (and
// anyone holding a token for it) stops working at once.
func (s *Service) SetPassword(ctx context.Context, id, plain string) error {
	hash, err := s.hashNew(plain)
	if err != nil {
		return err
	}
	if err := s.store.Update(ctx, id, map[string]any{"password_hash": hash}); err != nil {
		return err
	}
	return s.sessions.RevokeAllForUser(ctx, id, s.now())
}

func (s *Service) hashNew(plain string) (string, error) {
	if err := password.Validate(plain); err != nil {
		return "", fmt.Errorf("%w: %w", ErrWeakPassword, err)
	}
	hash, err := s.hasher.Hash(plain)
	if err != nil {
		return "", fmt.Errorf("user: hash password: %w", err)
	}
	return hash, nil
}
