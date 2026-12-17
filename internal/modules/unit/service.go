package unit

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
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
}

// Service holds the business rules of units.
type Service struct {
	store Store
}

// NewService creates the service.
func NewService(store Store) *Service { return &Service{store: store} }

// Create stores a unit. The code is trimmed and must be digits only; it never changes afterwards, because the
// tree is made of the codes.
func (s *Service) Create(ctx context.Context, u *Unit) error {
	u.Code = strings.TrimSpace(u.Code)
	u.Name = strings.TrimSpace(u.Name)
	if !codeRe.MatchString(u.Code) {
		return fmt.Errorf("%w: a unit code is 1 to 30 digits", core.ErrInvalidInput)
	}
	return s.store.Create(ctx, u)
}

func (s *Service) GetByID(ctx context.Context, id string) (*Unit, error) {
	return s.store.GetByID(ctx, id)
}

func (s *Service) List(ctx context.Context, p core.ListParams) (core.Page[Unit], error) {
	return s.store.List(ctx, p)
}

// Update changes the given columns. Only the name can change (the handler offers nothing else).
func (s *Service) Update(ctx context.Context, id string, fields map[string]any) error {
	if name, ok := fields["name"].(string); ok {
		fields["name"] = strings.TrimSpace(name)
	}
	return s.store.Update(ctx, id, fields)
}

// Delete removes a unit that has no users and no units below it. Otherwise core.ErrInUse (409): the users would be
// left outside the tree, and the units below would hang without a parent.
func (s *Service) Delete(ctx context.Context, id string) error {
	u, err := s.store.GetByID(ctx, id)
	if err != nil {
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
