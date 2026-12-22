package position

import (
	"context"
	"fmt"
	"strings"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/scope"
)

// Store is what the service needs from the data layer. *Repository satisfies it, and a test can pass a fake.
type Store interface {
	Create(ctx context.Context, e *Position) error
	GetByID(ctx context.Context, id string) (*Position, error)
	List(ctx context.Context, p core.ListParams) (core.Page[Position], error)
	Update(ctx context.Context, id string, fields map[string]any) error
	Delete(ctx context.Context, id string) error
	CountUsers(ctx context.Context, positionID string) (int64, error)
	SyncUsers(ctx context.Context, positionID string, level int) error
}

// Service holds the business rules of positions.
type Service struct {
	store Store
}

// NewService creates the service.
func NewService(store Store) *Service { return &Service{store: store} }

func checkLevel(level int) error {
	if level < 0 || level > MaxLevel {
		return fmt.Errorf("%w: the level is 0 to %d", core.ErrInvalidInput, MaxLevel)
	}
	return nil
}

// Create stores a position. The name is trimmed and cannot be empty.
func (s *Service) Create(ctx context.Context, p *Position) error {
	p.Name = strings.TrimSpace(p.Name)
	p.Description = strings.TrimSpace(p.Description)
	if p.Name == "" {
		return fmt.Errorf("%w: a position needs a name", core.ErrInvalidInput)
	}
	if err := checkLevel(p.Level); err != nil {
		return err
	}
	if v, ok := scope.Limit(ctx); ok && p.Level >= v.Rank {
		return core.ErrForbidden // nobody creates a position as senior as their own or above
	}
	return s.store.Create(ctx, p)
}

// GetByID reads a position. A user whose list is limited does not see a position above their own level: it is
// reported as not found.
func (s *Service) GetByID(ctx context.Context, id string) (*Position, error) {
	p, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	v, limited := scope.Limit(ctx)
	if limited && p.Level > v.Rank {
		return nil, core.ErrNotFound
	}
	p.CanManage = !limited || p.Level < v.Rank
	return p, nil
}

// List lists the positions. A limited user sees the positions up to their own level, nothing above.
func (s *Service) List(ctx context.Context, p core.ListParams) (core.Page[Position], error) {
	if v, ok := scope.Limit(ctx); ok {
		p.Conditions = append(p.Conditions, core.Condition{SQL: "positions.level <= ?", Args: []any{v.Rank}})
	}
	page, err := s.store.List(ctx, p)
	if err != nil {
		return page, err
	}
	v, limited := scope.Limit(ctx)
	for i := range page.Items {
		page.Items[i].CanManage = !limited || page.Items[i].Level < v.Rank
	}
	return page, nil
}

// mayChange is an error unless the position may be changed by the user of the request: a limited user changes
// only positions below their own level.
func (s *Service) mayChange(ctx context.Context, id string) error {
	v, ok := scope.Limit(ctx)
	if !ok {
		return nil
	}
	p, err := s.store.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if p.Level > v.Rank {
		return core.ErrNotFound
	}
	if p.Level >= v.Rank {
		return core.ErrForbidden
	}
	return nil
}

// Update changes the given columns. When the level changes, every user who holds the position gets the new level,
// so the position stays the one place that says how senior its holders are.
func (s *Service) Update(ctx context.Context, id string, fields map[string]any) error {
	if err := s.mayChange(ctx, id); err != nil {
		return err
	}
	if v, ok := scope.Limit(ctx); ok {
		if l, ok := fields["level"].(int); ok && l >= v.Rank {
			return core.ErrForbidden
		}
	}
	if name, ok := fields["name"].(string); ok {
		name = strings.TrimSpace(name)
		if name == "" {
			return fmt.Errorf("%w: a position needs a name", core.ErrInvalidInput)
		}
		fields["name"] = name
	}
	if d, ok := fields["description"].(string); ok {
		fields["description"] = strings.TrimSpace(d)
	}
	level, levelChanges := fields["level"].(int)
	if levelChanges {
		if err := checkLevel(level); err != nil {
			return err
		}
	}
	if err := s.store.Update(ctx, id, fields); err != nil {
		return err
	}
	if levelChanges {
		return s.store.SyncUsers(ctx, id, level)
	}
	return nil
}

// Delete removes a position nobody holds. Otherwise core.ErrInUse (409): the users would be left with a level
// that no position explains.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.mayChange(ctx, id); err != nil {
		return err
	}
	if _, ok := scope.Limit(ctx); !ok {
		if _, err := s.store.GetByID(ctx, id); err != nil {
			return err
		}
	}
	n, err := s.store.CountUsers(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return core.ErrInUse
	}
	return s.store.Delete(ctx, id)
}
