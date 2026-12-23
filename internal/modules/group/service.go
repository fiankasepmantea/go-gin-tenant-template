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

// below tells whether a limited viewer who sees units (a commander) manages the group: its default level is above
// 0 and under the rank of the viewer. A group without a level (an administrator group, say) is never below anyone,
// and the own group is never below the viewer: it is the viewer's peer level.
func below(v scope.Viewer, rank int) bool {
	return v.ByUnit && rank > 0 && rank < v.Rank
}

// mayChange is an error unless the group may be changed by the user of the request: only a commander changes
// groups, and only those below the own level. The permissions of a group (the rbac module) stay with the users
// who see the whole tenant.
func mayChange(v scope.Viewer, g *Group) error {
	if slices.Contains(v.GroupIDs, g.ID) && !below(v, g.DefaultRank) {
		return core.ErrForbidden
	}
	if !below(v, g.DefaultRank) {
		return core.ErrNotFound
	}
	return nil
}

// Create stores a group. The name is trimmed: the unique index compares names without case, and a name with
// spaces around it would be a different group that looks the same. A commander adds only a group below their own
// level, and never one that shows the whole tenant.
func (s *Service) Create(ctx context.Context, g *Group) error {
	g.Name = strings.TrimSpace(g.Name)
	if v, ok := scope.Limit(ctx); ok {
		if !below(v, g.DefaultRank) {
			return core.ErrForbidden
		}
		if g.UserVisibility == "" {
			g.UserVisibility = VisibilityUnit
		}
		if g.UserVisibility == VisibilityTenant {
			return core.ErrForbidden
		}
	}
	if g.UserVisibility == "" {
		g.UserVisibility = VisibilityTenant
	}
	return s.store.Create(ctx, g)
}

// GetByID reads a group. A limited user sees their own groups and, for a commander, the groups below: any other
// is reported as not found.
func (s *Service) GetByID(ctx context.Context, id string) (*Group, error) {
	g, err := s.store.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	v, limited := scope.Limit(ctx)
	if limited && !slices.Contains(v.GroupIDs, id) && !below(v, g.DefaultRank) {
		return nil, core.ErrNotFound
	}
	g.CanManage = !limited || below(v, g.DefaultRank)
	return g, nil
}

// List lists the groups. A limited user sees their own groups (the primary one and the extra ones) and, for a
// commander, the groups below the own level.
func (s *Service) List(ctx context.Context, p core.ListParams) (core.Page[Group], error) {
	if v, ok := scope.Limit(ctx); ok {
		switch {
		case len(v.GroupIDs) == 0 && !v.ByUnit:
			p.Conditions = append(p.Conditions, core.Condition{SQL: "1 = 0"})
		case v.ByUnit:
			ids := v.GroupIDs
			if len(ids) == 0 {
				ids = []string{"00000000-0000-0000-0000-000000000000"}
			}
			p.Conditions = append(p.Conditions, core.Condition{
				SQL:  "(groups.group_id IN ? OR (groups.default_rank > 0 AND groups.default_rank < ?))",
				Args: []any{ids, v.Rank},
			})
		default:
			p.Conditions = append(p.Conditions, core.Condition{SQL: "groups.group_id IN ?", Args: []any{v.GroupIDs}})
		}
	}
	page, err := s.store.List(ctx, p)
	if err != nil {
		return page, err
	}
	v, limited := scope.Limit(ctx)
	for i := range page.Items {
		page.Items[i].CanManage = !limited || below(v, page.Items[i].DefaultRank)
	}
	return page, nil
}

// Update changes the given columns (the same trimming as Create). A commander changes only a group below their
// own level, keeps it below, and cannot make it show the whole tenant.
func (s *Service) Update(ctx context.Context, id string, fields map[string]any) error {
	if v, ok := scope.Limit(ctx); ok {
		g, err := s.store.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if err := mayChange(v, g); err != nil {
			return err
		}
		if r, ok := fields["default_rank"].(int); ok && !below(v, r) {
			return core.ErrForbidden
		}
		if vis, ok := fields["user_visibility"].(string); ok && vis == VisibilityTenant {
			return core.ErrForbidden
		}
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
	if v, ok := scope.Limit(ctx); ok {
		g, err := s.store.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if err := mayChange(v, g); err != nil {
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
