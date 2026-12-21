package position

import (
	"context"
	"fmt"
	"strings"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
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
	return s.store.Create(ctx, p)
}

func (s *Service) GetByID(ctx context.Context, id string) (*Position, error) {
	return s.store.GetByID(ctx, id)
}

func (s *Service) List(ctx context.Context, p core.ListParams) (core.Page[Position], error) {
	return s.store.List(ctx, p)
}

// Update changes the given columns. When the level changes, every user who holds the position gets the new level,
// so the position stays the one place that says how senior its holders are.
func (s *Service) Update(ctx context.Context, id string, fields map[string]any) error {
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
	if _, err := s.store.GetByID(ctx, id); err != nil {
		return err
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
