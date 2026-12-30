package user

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/scope"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/password"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/whatsapp"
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

// ErrOutsideUnit: the user making the request may only work with the users of their own unit and of the units
// below it (the group has user_visibility "unit"), and the request would put a user somewhere else.
var ErrOutsideUnit = errors.New("user: outside your unit")

// ErrUseCareerAction: a user without the full rights cannot change the unit, group, position or level with the
// plain edit; Transfer, Promote and Demote are separate permissions (POST /users/:id/transfer, /promote, /demote).
var ErrUseCareerAction = errors.New("user: moving or changing the level is a separate action")

// ErrWrongDirection: a promotion must lead to a higher level and a demotion to a lower one.
var ErrWrongDirection = errors.New("user: the new level is not in the direction of the action")

// ErrAboveRank: the user making the request may only give a level below their own (a superior, in the own unit)
// or up to their own (a member of a group that shows its own members).
var ErrAboveRank = errors.New("user: rank above your own")

// ErrPositionTaken: the position has a limit of holders per unit and the unit already has that many.
var ErrPositionTaken = errors.New("user: position already taken in this unit")

// visibilityTenant is the value of groups.user_visibility that shows every user of the tenant.
// The other allowed values are "group" (migration 000014) and "unit" (migration 000016).
const (
	visibilityTenant = "tenant"
	visibilityUnit   = "unit"
)

// Viewer is the user who makes a request and what they may see in the user list.
type Viewer struct {
	UserID  string
	GroupID *string // nil: no group
	// GroupIDs are all groups of the viewer: the primary one and the extra ones.
	GroupIDs []string
	// LowerGroupIDs (ByUnit only) are the groups below the viewer: a default level above 0 and under the rank of the
	// viewer. A superior works with the users of their own group and of these groups, never with a wider one.
	LowerGroupIDs []string
	Rank          int  // rank of the viewer in the group
	Limited       bool // true: only the users of GroupID with a rank up to Rank (and the viewer) are visible

	// ByUnit (always with Limited) means the group shows the own unit and the units below it instead of the
	// own group. UnitID and UnitCode are the unit of the viewer; no unit means the viewer sees only themselves.
	ByUnit   bool
	UnitID   *string
	UnitCode string
}

// widestVisibility combines the user_visibility of all groups of a user (a person with two roles): "tenant" beats
// "unit", which beats "group". A user without any group is limited to themselves.
func widestVisibility(all []string) (limited, byUnit bool) {
	limited = true
	for _, v := range all {
		switch v {
		case visibilityTenant:
			return false, false
		case visibilityUnit:
			byUnit = true
		}
	}
	return limited, byUnit
}

// cleanGroupIDs removes empty and repeated ids and the id of the primary group (it is not an extra group).
func cleanGroupIDs(ids []string, primary *string) []string {
	out := make([]string, 0, len(ids))
	seen := map[string]bool{}
	if primary != nil {
		seen[*primary] = true
	}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// sameGroupSet tells whether the requested extra groups are the ones the user has now (order does not matter).
// Forms send the groups back unchanged, which is not a change.
func sameGroupSet(requested []string, current []GroupRef) bool {
	want := map[string]bool{}
	for _, id := range requested {
		want[id] = true
	}
	if len(want) != len(current) {
		return false
	}
	for _, g := range current {
		if !want[g.ID] {
			return false
		}
	}
	return true
}

// mayUseGroup tells whether a limited viewer may work with the users of a group (see them managed, add users to
// it, move users into it): the own group, and for a superior also the groups below.
func (v Viewer) mayUseGroup(id string) bool {
	if v.GroupID != nil && *v.GroupID == id {
		return true
	}
	return v.ByUnit && slices.Contains(v.LowerGroupIDs, id)
}

// below tells whether code is the code of a unit strictly below the viewer's unit: the viewer's code is a
// proper prefix of it ("123" is above "12345").
func (v Viewer) below(code string) bool {
	return v.UnitCode != "" && len(code) > len(v.UnitCode) && strings.HasPrefix(code, v.UnitCode)
}

// seesByUnit is sees for a viewer whose group shows units: everything below the own unit, and the users of the
// own unit with a rank up to the viewer's. Nothing above or beside.
func (v Viewer) seesByUnit(u *User) bool {
	if v.UnitCode == "" || u.UnitCode == nil {
		return false
	}
	if *u.UnitCode == v.UnitCode {
		return u.GroupRank <= v.Rank
	}
	return v.below(*u.UnitCode)
}

// mayChange tells whether a limited viewer may change (edit, delete, reset the password of, read the history of)
// a user they can see. The rule is the one of a hierarchy: from above you manage everything below, never a peer
// and never someone above.
//   - A viewer whose group shows units manages the users of their own group and of the groups below it (see
//     mayUseGroup) in the units below their own unit, and the users of their own unit with a lower level.
//     Otherwise a superior could reset the password of an administrator who sits in a unit below.
//   - A viewer whose group shows its own members manages the members with a lower level.
//
// Everybody may change themselves (the rules for what they may change are in Update).
func (v Viewer) mayChange(u *User) bool {
	if !v.Limited || u.ID == v.UserID {
		return true
	}
	if v.ByUnit {
		if u.GroupID == nil || !v.mayUseGroup(*u.GroupID) || v.UnitCode == "" || u.UnitCode == nil {
			return false
		}
		if *u.UnitCode == v.UnitCode {
			return u.GroupRank < v.Rank
		}
		return v.below(*u.UnitCode)
	}
	return u.GroupRank < v.Rank
}

// sameUnit tells whether the unit id of a request ("" meaning no unit) is the unit the user has now.
func sameUnit(requested string, current *string) bool {
	if current == nil {
		return requested == ""
	}
	return requested == *current
}

// sees tells whether the viewer may see the user. A viewer always sees themselves.
func (v Viewer) sees(u *User) bool {
	if !v.Limited || u.ID == v.UserID {
		return true
	}
	if v.ByUnit {
		return v.seesByUnit(u)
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

// restrictByUnit is the unit version of restrict: a condition that keeps the viewer, the users of the own unit
// with a rank up to the viewer's, and every user of a unit below. The condition is added with AND, so the filters
// of the client (a group, a unit, a rank) only narrow the list further and are kept: a superior can ask for "the
// users of this group" or "of this unit below me". Only user_id is dropped, as the fallback below decides it.
// A viewer without a unit sees only themselves.
func (v Viewer) restrictByUnit(ctx context.Context, p core.ListParams) (core.ListParams, error) {
	kept := make([]core.Filter, 0, len(p.Filters))
	for _, f := range p.Filters {
		if f.Column != "user_id" {
			kept = append(kept, f)
		}
	}
	p.Filters = kept
	if v.UnitID == nil || v.UnitCode == "" {
		p.Filters = append(p.Filters, core.Filter{Column: "user_id", Value: v.UserID})
		return p, nil
	}
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return p, core.ErrNoTenant
	}
	p.Conditions = append(p.Conditions, core.Condition{
		SQL: "(users.user_id = ? OR (users.unit_id = ? AND users.group_rank <= ?) OR users.unit_id IN " +
			"(SELECT unit_id FROM units WHERE tenant_id = ? AND code LIKE ? AND code <> ? AND deleted_at IS NULL))",
		Args: []any{v.UserID, *v.UnitID, v.Rank, tid, v.UnitCode + "%", v.UnitCode},
	})
	return p, nil
}

// Store is what the service needs from the data layer. *Repository satisfies it, and a test can pass a fake.
type Store interface {
	Create(ctx context.Context, e *User) error
	GetByID(ctx context.Context, id string) (*User, error)
	List(ctx context.Context, p core.ListParams) (core.Page[User], error)
	Update(ctx context.Context, id string, fields map[string]any) error
	Delete(ctx context.Context, id string) error
	ViewerOf(ctx context.Context, userID string) (Viewer, error)
	// SetExtraGroups makes the extra groups of a user exactly the given groups (core.ErrInvalidInput for a group
	// that does not exist in the tenant).
	SetExtraGroups(ctx context.Context, userID string, groupIDs []string) error
	// UnitCodeOf is the code of a unit of the tenant, or core.ErrNotFound.
	UnitCodeOf(ctx context.Context, unitID string) (string, error)
	// PositionLevelOf is the level of a position of the tenant (core.ErrInvalidInput when it does not exist).
	PositionLevelOf(ctx context.Context, positionID string) (int, error)
	// PositionTaken tells whether the position has a limit of holders per unit and the unit already has that many
	// (not counting exceptUserID).
	PositionTaken(ctx context.Context, positionID, unitID, exceptUserID string) (bool, error)
	// DefaultRankOf is the rank a new user of the group starts with (0 for an unknown group).
	DefaultRankOf(ctx context.Context, groupID string) (int, error)
	// RecordTransfer stores one move of a user; ListTransfers lists them, newest first.
	RecordTransfer(ctx context.Context, t *Transfer) error
	ListTransfers(ctx context.Context, userID string) ([]Transfer, error)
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
	Phone     string // WhatsApp number in any common form; stored as +62...
	Name      string
	Password  string
	GroupID   *string // nil: no group
	GroupRank *int    // nil: 0
	UnitID    *string // nil: no unit (a user of a unit-limited group gets the unit of the creator)
	// PositionID is the job of the user; without GroupRank the level is the level of the position.
	PositionID *string
	// ExtraGroupIDs are more groups for a person with two roles; the permissions of all groups add up.
	ExtraGroupIDs []string
	IsActive      *bool // nil: active
}

// Changes are the fields of a user that can change; nil means "leave as is". GroupID and UnitID "" remove the
// group and the unit.
type Changes struct {
	Email     *string
	Phone     *string // "" removes the number
	Name      *string
	GroupID   *string
	GroupRank *int
	UnitID    *string
	// PositionID "" removes the position; a position other than the current one also sets the level, unless GroupRank is given.
	PositionID *string
	// ExtraGroupIDs nil leaves the extra groups as they are; an empty list removes them all.
	ExtraGroupIDs []string
	IsActive      *bool
}

// Service holds the business rules of the users of a tenant. The handler calls the service, the service calls
// the repository. The tenant comes from the context, never from the input.
type Service struct {
	changes  PasswordLog // nil: password changes by an administrator are not recorded
	store    Store
	sessions Sessions
	hasher   Hasher
	pictures Pictures // nil: pictures are off
	now      func() time.Time
}

// PasswordLog records that an administrator set the password of a user. session.ChangeRepository satisfies it.
type PasswordLog interface {
	RecordFor(ctx context.Context, userID, changedBy, kind, ip string) error
}

// WithPasswordLog turns on the history of the passwords set by an administrator.
func (s *Service) WithPasswordLog(l PasswordLog) *Service {
	s.changes = l
	return s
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
	switch {
	case v.ByUnit:
		if p, err = v.restrictByUnit(ctx, p); err != nil {
			return core.Page[User]{}, err
		}
	case v.Limited:
		p.Filters = v.restrict(p.Filters)
	}
	if p.Search != "" {
		tid, ok := tenant.IDFrom(ctx)
		if !ok {
			return core.Page[User]{}, core.ErrNoTenant
		}
		like := core.LikePattern(p.Search)
		p.Conditions = append(p.Conditions, core.Condition{
			SQL: `(users.name ILIKE ? ESCAPE '\' OR users.username ILIKE ? ESCAPE '\' OR users.email ILIKE ? ESCAPE '\'` +
				` OR users.unit_id IN (SELECT unit_id FROM units WHERE tenant_id = ? AND deleted_at IS NULL AND name ILIKE ? ESCAPE '\')` +
				` OR users.group_id IN (SELECT group_id FROM groups WHERE tenant_id = ? AND deleted_at IS NULL AND name ILIKE ? ESCAPE '\')` +
				` OR users.position_id IN (SELECT position_id FROM positions WHERE tenant_id = ? AND deleted_at IS NULL AND name ILIKE ? ESCAPE '\'))`,
			Args: []any{like, like, like, tid, like, tid, like, tid, like},
		})
	}
	page, err := s.store.List(ctx, p)
	if err != nil {
		return page, err
	}
	for i := range page.Items {
		page.Items[i].CanManage = v.mayChange(&page.Items[i])
	}
	return page, nil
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
	u.CanManage = v.mayChange(u)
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
	if !v.mayChange(u) {
		return ErrOutsideGroup
	}
	return nil
}

// CanImport is an error for a user whose group shows only its own members: an import is for the users who sit
// above others, the ones who see units. Such a user imports into their own group and the units from their own
// unit down (ImportAs); a user who sees the whole tenant imports anywhere.
func (s *Service) CanImport(ctx context.Context, actorID string) error {
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return err
	}
	if v.Limited && !v.ByUnit {
		return ErrOutsideGroup
	}
	return nil
}

// unitAllowed tells whether a viewer whose group shows units may put a user in the unit: their own unit, or one
// below it. A unit that does not exist counts as outside, so the answer does not reveal which ids exist.
func (s *Service) unitAllowed(ctx context.Context, v Viewer, unitID string) (bool, error) {
	if v.UnitID == nil {
		return false, nil
	}
	if unitID == *v.UnitID {
		return true, nil
	}
	code, err := s.store.UnitCodeOf(ctx, unitID)
	if errors.Is(err, core.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return v.below(code), nil
}

// CreateAs is Create for the user actorID. When their group limits the user list, the new user always joins
// that group: a group_id of another group is refused, and none means "my group". For a viewer whose group shows
// units, the new user also gets a unit of the viewer or below it (none means "my unit").
func (s *Service) CreateAs(ctx context.Context, actorID string, in CreateInput) (*User, error) {
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return nil, err
	}
	// No rank sent: the user starts with the level of the position, or the default level of the group. That level
	// is checked like a level that was sent: a creator never silently gives less than the form said (that made a
	// "deputy" with the level of the chief, who could then not be managed).
	if in.GroupRank == nil && in.PositionID != nil && *in.PositionID != "" {
		r, err := s.store.PositionLevelOf(ctx, *in.PositionID)
		if err != nil {
			return nil, err
		}
		in.GroupRank = &r
	}
	if in.GroupRank == nil {
		gid := in.GroupID
		if v.Limited && gid == nil {
			gid = v.GroupID
		}
		if gid != nil {
			r, err := s.store.DefaultRankOf(ctx, *gid)
			if err != nil {
				return nil, err
			}
			in.GroupRank = &r
		}
	}
	if v.Limited {
		if v.GroupID == nil || (in.GroupID != nil && !v.mayUseGroup(*in.GroupID)) {
			return nil, ErrOutsideGroup
		}
		// More groups mean more permissions: only a user who sees the whole tenant may hand them out.
		if len(in.ExtraGroupIDs) > 0 {
			return nil, ErrOutsideGroup
		}
		// The group of a new user is one below the viewer's own: the own group is the group of the peers.
		if v.ByUnit && in.GroupID != nil && v.GroupID != nil && *in.GroupID == *v.GroupID {
			return nil, ErrAboveRank
		}
		if in.GroupID == nil {
			in.GroupID = v.GroupID
		}
		if v.ByUnit {
			if v.UnitID == nil {
				return nil, ErrOutsideUnit
			}
			unit := v.UnitID
			if in.UnitID != nil {
				ok, err := s.unitAllowed(ctx, v, *in.UnitID)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, ErrOutsideUnit
				}
				unit = in.UnitID
			}
			in.UnitID = unit
			// A new user is always below the viewer, in the own unit and in the units below: a peer, or someone
			// above, could not be managed by them.
			if in.GroupRank != nil && *in.GroupRank >= v.Rank && v.Rank > 0 {
				return nil, ErrAboveRank
			}
		} else {
			if in.UnitID != nil {
				return nil, ErrOutsideUnit
			}
			if in.GroupRank != nil && *in.GroupRank > v.Rank {
				return nil, ErrAboveRank
			}
		}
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
	return s.setPassword(ctx, actorID, id, plain)
}

// Create checks the password policy, hashes the password and stores the user.
func (s *Service) Create(ctx context.Context, in CreateInput) (*User, error) {
	if err := s.checkPositionFree(ctx, in.PositionID, in.UnitID, ""); err != nil {
		return nil, err
	}
	hash, err := s.hashNew(in.Password)
	if err != nil {
		return nil, err
	}
	phone, err := normalizePhone(in.Phone)
	if err != nil {
		return nil, err
	}
	u := &User{
		Username:     strings.TrimSpace(in.Username),
		Email:        strings.TrimSpace(in.Email),
		Phone:        phone,
		Name:         strings.TrimSpace(in.Name),
		PasswordHash: hash,
		GroupID:      in.GroupID,
		UnitID:       in.UnitID,
		PositionID:   in.PositionID,
		IsActive:     in.IsActive == nil || *in.IsActive,
	}
	if in.GroupRank != nil {
		u.GroupRank = *in.GroupRank
	}
	if err := s.store.Create(ctx, u); err != nil {
		return nil, err
	}
	if extra := cleanGroupIDs(in.ExtraGroupIDs, in.GroupID); len(extra) > 0 {
		if err := s.store.SetExtraGroups(ctx, u.ID, extra); err != nil {
			return nil, err
		}
	}
	return u, nil
}

// checkPositionFree is ErrPositionTaken when the position has a limit of holders per unit and the unit already
// has that many (not counting exceptUserID). Nothing to check without a position or without a unit.
func (s *Service) checkPositionFree(ctx context.Context, positionID, unitID *string, exceptUserID string) error {
	if positionID == nil || *positionID == "" || unitID == nil || *unitID == "" {
		return nil
	}
	taken, err := s.store.PositionTaken(ctx, *positionID, *unitID, exceptUserID)
	if err != nil {
		return err
	}
	if taken {
		return ErrPositionTaken
	}
	return nil
}

// UpdateProfile is Update for the plain edit (PATCH /users/:id). A user with limits cannot change the unit, group,
// position or level this way: that is Transfer, Promote or Demote, each its own permission. Values that are sent
// back unchanged (forms do that) are not a change.
func (s *Service) UpdateProfile(ctx context.Context, actorID, id string, ch Changes) (*User, error) {
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if !v.Limited || (ch.UnitID == nil && ch.GroupID == nil && ch.PositionID == nil && ch.GroupRank == nil) {
		return s.Update(ctx, actorID, id, ch)
	}
	target, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !v.sees(target) {
		return nil, core.ErrNotFound
	}
	if ch.UnitID != nil && !sameUnit(*ch.UnitID, target.UnitID) ||
		ch.GroupID != nil && !sameGroup(*ch.GroupID, target.GroupID) ||
		ch.PositionID != nil && !sameID(positionOrNil(*ch.PositionID), target.PositionID) ||
		ch.GroupRank != nil && *ch.GroupRank != target.GroupRank {
		return nil, ErrUseCareerAction
	}
	ch.UnitID, ch.GroupID, ch.PositionID, ch.GroupRank = nil, nil, nil, nil
	return s.Update(ctx, actorID, id, ch)
}

func positionOrNil(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

// Move is the action Transfer: another unit and/or group. Nothing else changes (the level stays).
func (s *Service) Move(ctx context.Context, actorID, id string, unitID, groupID *string) (*User, error) {
	if unitID == nil && groupID == nil {
		return nil, core.ErrInvalidInput
	}
	return s.update(ctx, actorID, id, Changes{UnitID: unitID, GroupID: groupID}, KindTransfer)
}

// ChangeLevel is the action Promote (up true) or Demote: a new position whose level is above, or below, the level
// the user has now; the level of the user follows the position. groupID is optional (the group that goes with the
// new level).
func (s *Service) ChangeLevel(ctx context.Context, actorID, id, positionID string, groupID *string, up bool) (*User, error) {
	if positionID == "" {
		return nil, core.ErrInvalidInput
	}
	target, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	level, err := s.store.PositionLevelOf(ctx, positionID)
	if err != nil {
		return nil, err
	}
	if up && level <= target.GroupRank || !up && level >= target.GroupRank {
		return nil, ErrWrongDirection
	}
	kind := KindDemotion
	if up {
		kind = KindPromotion
	}
	return s.update(ctx, actorID, id, Changes{PositionID: &positionID, GroupID: groupID}, kind)
}

// Update changes the given fields. Deactivating a user ends their sessions; the caller (actorID) cannot
// deactivate themselves.
func (s *Service) Update(ctx context.Context, actorID, id string, ch Changes) (*User, error) {
	return s.update(ctx, actorID, id, ch, "")
}

// update is Update with the kind of the history row: "" derives it from what changed, the actions Transfer,
// Promote and Demote say it (a promotion that also gives another group is still a promotion).
func (s *Service) update(ctx context.Context, actorID, id string, ch Changes, kind string) (*User, error) {
	deactivate := ch.IsActive != nil && !*ch.IsActive
	if deactivate && actorID == id {
		return nil, ErrOwnAccount
	}
	if err := s.levelFromPosition(ctx, id, &ch); err != nil {
		return nil, err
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
		if !v.mayChange(target) {
			return nil, ErrOutsideGroup
		}
		// The extra groups can be sent back unchanged (forms do), but not changed: that hands out permissions.
		if ch.ExtraGroupIDs != nil && !sameGroupSet(cleanGroupIDs(ch.ExtraGroupIDs, target.GroupID), target.ExtraGroups) {
			return nil, ErrOutsideGroup
		}
		// Such a user cannot move anyone (themselves included) to another group or out of it. Sending the
		// group the user has now is not a move: forms send the group back unchanged.
		if ch.GroupID != nil && !sameGroup(*ch.GroupID, target.GroupID) && !v.mayUseGroup(*ch.GroupID) {
			return nil, ErrOutsideGroup
		}
		// A user is moved to a group below the viewer's own, never to the own group (the group of the peers).
		if v.ByUnit && ch.GroupID != nil && !sameGroup(*ch.GroupID, target.GroupID) && v.GroupID != nil && *ch.GroupID == *v.GroupID {
			return nil, ErrAboveRank
		}
		if v.ByUnit {
			if err := s.checkUnitChange(ctx, v, target, ch); err != nil {
				return nil, err
			}
		} else {
			// Nobody can be given a rank above the one the viewer has: that would let a user lift themselves.
			if ch.GroupRank != nil && *ch.GroupRank > v.Rank {
				return nil, ErrAboveRank
			}
			// Without units in their group, such a user cannot move anyone to another unit either.
			if ch.UnitID != nil && !sameUnit(*ch.UnitID, target.UnitID) {
				return nil, ErrOutsideUnit
			}
		}
	}
	// A change of unit, group, position or level is written to the history of the user, so the old state is read
	// first.
	var before *User
	if ch.UnitID != nil || ch.GroupID != nil || ch.PositionID != nil || ch.GroupRank != nil {
		if before, err = s.store.GetByID(ctx, id); err != nil {
			return nil, err
		}
		if err := s.checkPositionChange(ctx, before, ch); err != nil {
			return nil, err
		}
	}
	fields := map[string]any{}
	if ch.Email != nil {
		fields["email"] = strings.TrimSpace(*ch.Email)
	}
	if ch.Phone != nil {
		p, err := normalizePhone(*ch.Phone)
		if err != nil {
			return nil, err
		}
		fields["phone"] = p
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
	if ch.PositionID != nil {
		if *ch.PositionID == "" {
			fields["position_id"] = nil
		} else {
			fields["position_id"] = *ch.PositionID
		}
	}
	if ch.UnitID != nil {
		if *ch.UnitID == "" {
			fields["unit_id"] = nil
		} else {
			fields["unit_id"] = *ch.UnitID
		}
	}
	if ch.IsActive != nil {
		fields["is_active"] = *ch.IsActive
	}
	// Only extra groups in the request: there is no column to update, and an update without fields is an error.
	if len(fields) > 0 || ch.ExtraGroupIDs == nil {
		if err := s.store.Update(ctx, id, fields); err != nil {
			return nil, err
		}
	} else if _, err := s.store.GetByID(ctx, id); err != nil {
		return nil, err // an unknown or deleted user is a 404, not a foreign key error
	}
	if ch.ExtraGroupIDs != nil {
		var primary *string
		if ch.GroupID != nil && *ch.GroupID != "" {
			primary = ch.GroupID
		}
		if err := s.store.SetExtraGroups(ctx, id, cleanGroupIDs(ch.ExtraGroupIDs, primary)); err != nil {
			return nil, err
		}
	}
	if deactivate {
		if err := s.sessions.RevokeAllForUser(ctx, id, s.now()); err != nil {
			return nil, err
		}
	}
	after, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if before != nil {
		if t, moved := transferOf(before, after, actorID, kind, s.now()); moved {
			if err := s.store.RecordTransfer(ctx, t); err != nil {
				return nil, err
			}
		}
	}
	return after, nil
}

// checkPositionChange is ErrPositionTaken when the change leaves the user in a unit with a position of one holder
// per unit that another user of the unit already has. Only a change of the position or of the unit is checked.
func (s *Service) checkPositionChange(ctx context.Context, before *User, ch Changes) error {
	if ch.PositionID == nil && ch.UnitID == nil {
		return nil
	}
	position, unit := before.PositionID, before.UnitID
	if ch.PositionID != nil {
		position = ch.PositionID
		if *ch.PositionID == "" {
			position = nil
		}
	}
	if ch.UnitID != nil {
		unit = ch.UnitID
		if *ch.UnitID == "" {
			unit = nil
		}
	}
	if sameID(position, before.PositionID) && sameID(unit, before.UnitID) {
		return nil
	}
	return s.checkPositionFree(ctx, position, unit, before.ID)
}

// levelFromPosition gives a user who gets another position the level of that position, unless the request sets the
// level itself. A form sends the position back unchanged on every save: that is not a change, so a level set by
// hand stays.
func (s *Service) levelFromPosition(ctx context.Context, id string, ch *Changes) error {
	if ch.PositionID == nil || *ch.PositionID == "" || ch.GroupRank != nil {
		return nil
	}
	target, err := s.store.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if target.PositionID != nil && *target.PositionID == *ch.PositionID {
		return nil
	}
	level, err := s.store.PositionLevelOf(ctx, *ch.PositionID)
	if err != nil {
		return err
	}
	ch.GroupRank = &level
	return nil
}

// checkUnitChange applies the rules of a viewer whose group shows units to an update of a visible user: the user
// stays in the viewer's unit or below it, never leaves every unit, and nobody who ends up in the viewer's own
// unit has a rank above the viewer's (that would let a user lift themselves or a subordinate past them).
func (s *Service) checkUnitChange(ctx context.Context, v Viewer, target *User, ch Changes) error {
	if v.UnitID == nil {
		// Only possible for the viewer themselves: they see nobody else. They may edit their profile, not the unit.
		if ch.UnitID != nil && !sameUnit(*ch.UnitID, target.UnitID) {
			return ErrOutsideUnit
		}
		if ch.GroupRank != nil && *ch.GroupRank > v.Rank {
			return ErrAboveRank
		}
		return nil
	}
	// Nobody is given a level at or above the viewer's own, in the own unit or below it. The viewer keeps their
	// own level when they save their own profile.
	rank := target.GroupRank
	if ch.GroupRank != nil {
		rank = *ch.GroupRank
	}
	tooHigh := rank > v.Rank || (target.ID != v.UserID && rank >= v.Rank)
	if ch.GroupRank != nil && tooHigh {
		return ErrAboveRank
	}
	result := target.UnitID
	if ch.UnitID != nil && !sameUnit(*ch.UnitID, target.UnitID) {
		if *ch.UnitID == "" {
			return ErrOutsideUnit
		}
		ok, err := s.unitAllowed(ctx, v, *ch.UnitID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrOutsideUnit
		}
		result = ch.UnitID
	}
	if result != nil && *result == *v.UnitID && tooHigh {
		return ErrAboveRank
	}
	return nil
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
	return s.setPassword(ctx, "", id, plain)
}

func (s *Service) setPassword(ctx context.Context, actorID, id, plain string) error {
	hash, err := s.hashNew(plain)
	if err != nil {
		return err
	}
	if err := s.store.Update(ctx, id, map[string]any{"password_hash": hash}); err != nil {
		return err
	}
	if s.changes != nil {
		if err := s.changes.RecordFor(ctx, id, actorID, "admin", ""); err != nil {
			return err
		}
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

// ScopeOf describes the user actorID for the modules of the structure (groups, units, positions): which level
// and groups they have and where they sit in the unit tree. It is the resolver of scope.Middleware.
func (s *Service) ScopeOf(ctx context.Context, actorID string) (scope.Viewer, error) {
	v, err := s.store.ViewerOf(ctx, actorID)
	if err != nil {
		return scope.Viewer{}, err
	}
	return scope.Viewer{
		UserID:   v.UserID,
		Limited:  v.Limited,
		Rank:     v.Rank,
		GroupIDs: v.GroupIDs,
		UnitCode: v.UnitCode,
		ByUnit:   v.ByUnit,
	}, nil
}

// ErrInvalidPhone is returned for a WhatsApp number that cannot be turned into E.164 form.
var ErrInvalidPhone = errors.New("user: invalid WhatsApp number")

// normalizePhone turns a typed number into +62... form; empty stays empty.
func normalizePhone(v string) (string, error) {
	if strings.TrimSpace(v) == "" {
		return "", nil
	}
	n, ok := whatsapp.NormalizeNumber(v)
	if !ok {
		return "", ErrInvalidPhone
	}
	return n, nil
}
