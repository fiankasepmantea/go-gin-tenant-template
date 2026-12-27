package unit

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/scope"
)

var codeRe = regexp.MustCompile(`^[0-9]{1,30}$`)

// Store is what the service needs from the data layer. *Repository satisfies it, and a test can pass a fake.
type Store interface {
	Create(ctx context.Context, e *Unit) error
	GetByID(ctx context.Context, id string) (*Unit, error)
	List(ctx context.Context, p core.ListParams) (core.Page[Unit], error)
	Update(ctx context.Context, id string, fields map[string]any) error
	Delete(ctx context.Context, id string) error
	CountUsers(ctx context.Context, unitID string) (int64, error)
	CountBelow(ctx context.Context, code string) (int64, error)
	// CountPrefix counts the units (the unit itself included) whose code starts with the prefix.
	CountPrefix(ctx context.Context, prefix string) (int64, error)
	// RenameCode changes the code of the unit with oldCode and of every unit below it: the part of their code that
	// is oldCode becomes newCode.
	RenameCode(ctx context.Context, oldCode, newCode string) error
}

// Service holds the business rules of units.
type Service struct {
	store Store
}

// NewService creates the service.
func NewService(store Store) *Service { return &Service{store: store} }

// Create stores a unit. The code is trimmed and must be digits only. It can be changed later (see Update), and
// the tree follows, because the tree is made of the codes.
func (s *Service) Create(ctx context.Context, u *Unit) error {
	u.Code = strings.TrimSpace(u.Code)
	u.Name = strings.TrimSpace(u.Name)
	if !codeRe.MatchString(u.Code) {
		return fmt.Errorf("%w: a unit code is 1 to 30 digits", core.ErrInvalidInput)
	}
	if v, ok := scope.Limit(ctx); ok && !scope.Below(v.UnitCode, u.Code) {
		return core.ErrForbidden // a unit is added only below the own unit
	}
	return s.store.Create(ctx, u)
}

// visible tells whether a limited viewer sees the unit with this code: the path from the top of the tree to their
// own unit, their own unit, and the units below it. Nothing beside or above that path.
func visible(v scope.Viewer, code string) bool {
	if v.UnitCode == "" {
		return false
	}
	return strings.HasPrefix(v.UnitCode, code) || strings.HasPrefix(code, v.UnitCode)
}

// GetByID reads a unit. A limited user does not see a unit outside their branch: it is reported as not found.
func (s *Service) GetByID(ctx context.Context, id string) (*Unit, error) {
	u, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	v, limited := scope.Limit(ctx)
	if limited && !visible(v, u.Code) {
		return nil, core.ErrNotFound
	}
	u.CanManage = !limited || scope.Below(v.UnitCode, u.Code)
	return u, nil
}

// List lists the units. A limited user sees the path from the top of the tree to their own unit and the units
// below it, so the list shows where they belong and nothing about the other branches.
func (s *Service) List(ctx context.Context, p core.ListParams) (core.Page[Unit], error) {
	if v, ok := scope.Limit(ctx); ok {
		if v.UnitCode == "" {
			p.Conditions = append(p.Conditions, core.Condition{SQL: "1 = 0"})
		} else {
			p.Conditions = append(p.Conditions, core.Condition{
				SQL:  "(units.code LIKE ? OR ? LIKE units.code || '%')",
				Args: []any{v.UnitCode + "%", v.UnitCode},
			})
		}
	}
	page, err := s.store.List(ctx, p)
	if err != nil {
		return page, err
	}
	v, limited := scope.Limit(ctx)
	for i := range page.Items {
		page.Items[i].CanManage = !limited || scope.Below(v.UnitCode, page.Items[i].Code)
	}
	return page, nil
}

// mayChange is an error unless the unit may be changed by the user of the request: a limited user changes only
// the units below their own.
func (s *Service) mayChange(ctx context.Context, u *Unit) error {
	v, ok := scope.Limit(ctx)
	if !ok {
		return nil
	}
	if !visible(v, u.Code) {
		return core.ErrNotFound
	}
	if !scope.Below(v.UnitCode, u.Code) {
		return core.ErrForbidden
	}
	return nil
}

// Update changes the given columns: the name and the code. A new code changes the code of every unit below too
// (the codes of the children start with the code of the parent, so the tree moves with it). The new code must not
// start with the old one or the other way round (that would put the unit under or over itself), must not be the
// start of another unit's code (that unit would become a child), and a limited user can only choose a code that is
// still below their own unit.
func (s *Service) Update(ctx context.Context, id string, fields map[string]any) error {
	var u *Unit
	if _, limited := scope.Limit(ctx); limited || fields["code"] != nil {
		var err error
		if u, err = s.store.GetByID(ctx, id); err != nil {
			return err
		}
		if err := s.mayChange(ctx, u); err != nil {
			return err
		}
	}
	if name, ok := fields["name"].(string); ok {
		fields["name"] = strings.TrimSpace(name)
	}
	if raw, ok := fields["code"]; ok {
		delete(fields, "code")
		code, _ := raw.(string)
		if err := s.changeCode(ctx, u, strings.TrimSpace(code)); err != nil {
			return err
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return s.store.Update(ctx, id, fields)
}

// changeCode gives the unit a new code and moves the units below it along. The same code is not a change.
func (s *Service) changeCode(ctx context.Context, u *Unit, code string) error {
	if !codeRe.MatchString(code) {
		return fmt.Errorf("%w: a unit code is 1 to 30 digits", core.ErrInvalidInput)
	}
	if code == u.Code {
		return nil
	}
	if strings.HasPrefix(code, u.Code) || strings.HasPrefix(u.Code, code) {
		return fmt.Errorf("%w: the new code cannot start with the old code or the other way round", core.ErrInvalidInput)
	}
	if v, ok := scope.Limit(ctx); ok && !scope.Below(v.UnitCode, code) {
		return core.ErrForbidden // the unit has to stay below the own unit
	}
	taken, err := s.store.CountPrefix(ctx, code)
	if err != nil {
		return err
	}
	if taken > 0 {
		return core.ErrConflict // the code is used, or it is the start of the code of another unit
	}
	return s.store.RenameCode(ctx, u.Code, code)
}

// Delete removes a unit that has no users and no units below it. Otherwise core.ErrInUse (409): the users would be
// left outside the tree, and the units below would hang without a parent.
func (s *Service) Delete(ctx context.Context, id string) error {
	u, err := s.store.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if err := s.mayChange(ctx, u); err != nil {
		return err
	}
	users, err := s.store.CountUsers(ctx, id)
	if err != nil {
		return err
	}
	below, err := s.store.CountBelow(ctx, u.Code)
	if err != nil {
		return err
	}
	if users > 0 || below > 0 {
		return core.ErrInUse
	}
	return s.store.Delete(ctx, id)
}
