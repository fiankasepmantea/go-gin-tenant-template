package group

import (
	"context"
	"slices"
	"strings"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/scope"
)

// Store is what the service needs from the data layer. *Repository satisfies it, and a test can pass a fake.
type Store interface {
	Create(ctx context.Context, e *Group) error
	GetByID(ctx context.Context, id string) (*Group, error)
	List(ctx context.Context, p core.ListParams) (core.Page[Group], error)
	Update(ctx context.Context, id string, fields map[string]any) error
	Delete(ctx context.Context, id string) error
	CountUsers(ctx context.Context, groupID string) (int64, error)
}

// Service holds the business rules of groups. The handler calls the service, the service calls the repository.
type Service struct {
	store Store
}

// NewService creates the service.
func NewService(store Store) *Service { return &Service{store: store} }

// Create stores a group. The name is trimmed: the unique index compares names without case, and a name with
// spaces around it would be a different group that looks the same.
func (s *Service) Create(ctx context.Context, g *Group) error {
	if _, ok := scope.Limit(ctx); ok {
		return core.ErrForbidden
	}
	g.Name = strings.TrimSpace(g.Name)
	if g.UserVisibility == "" {
		g.UserVisibility = VisibilityTenant
	}
	return s.store.Create(ctx, g)
}

// GetByID reads a group. A limited user sees only their own groups: any other is reported as not found.
func (s *Service) GetByID(ctx context.Context, id string) (*Group, error) {
	if v, ok := scope.Limit(ctx); ok && !slices.Contains(v.GroupIDs, id) {
		return nil, core.ErrNotFound
	}
	g, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	_, limited := scope.Limit(ctx)
	g.CanManage = !limited
	return g, nil
}

// List lists the groups. A limited user sees only their own groups (the primary one and the extra ones).
func (s *Service) List(ctx context.Context, p core.ListParams) (core.Page[Group], error) {
	if v, ok := scope.Limit(ctx); ok {
		if len(v.GroupIDs) == 0 {
			p.Conditions = append(p.Conditions, core.Condition{SQL: "1 = 0"})
		} else {
			p.Conditions = append(p.Conditions, core.Condition{SQL: "groups.group_id IN ?", Args: []any{v.GroupIDs}})
		}
	}
	page, err := s.store.List(ctx, p)
	if err != nil {
		return page, err
	}
	_, limited := scope.Limit(ctx)
	for i := range page.Items {
		page.Items[i].CanManage = !limited
	}
	return page, nil
}

// Update changes the given columns (the same trimming as Create).
func (s *Service) Update(ctx context.Context, id string, fields map[string]any) error {
	if _, ok := scope.Limit(ctx); ok {
		return core.ErrForbidden
	}
	if name, ok := fields["name"].(string); ok {
		fields["name"] = strings.TrimSpace(name)
	}
	return s.store.Update(ctx, id, fields)
}

// Delete removes a group that has no users. A group that still has users is refused with core.ErrInUse (409):
// the users would be left without permissions, and the console would not know it. Move or delete them first.
// The check and the delete run in the same request transaction; a user added in the very same moment is the
// only case that slips through, and it ends up like any user of a deleted group (no permissions).
func (s *Service) Delete(ctx context.Context, id string) error {
	if _, ok := scope.Limit(ctx); ok {
		return core.ErrForbidden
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
