package position

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/database"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
)

// Repository reuses all core.Repository behavior (CRUD + automatic tenant filter).
type Repository struct {
	*core.Repository[Position, *Position]
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{core.NewRepository[Position](db), db}
}

// CountUsers counts the users of the tenant in the context that hold the position. Deleted users do not count.
func (r *Repository) CountUsers(ctx context.Context, positionID string) (int64, error) {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return 0, core.ErrNoTenant
	}
	var n int64
	err := database.From(ctx, r.db).Table("users").
		Where("tenant_id = ? AND position_id = ? AND deleted_at IS NULL", tid, positionID).
		Count(&n).Error
	return n, err
}

// SyncUsers sets the level (users.group_rank) of every user who holds the position, after the level of the
// position changed.
func (r *Repository) SyncUsers(ctx context.Context, positionID string, level int) error {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return core.ErrNoTenant
	}
	err := database.From(ctx, r.db).Table("users").
		Where("tenant_id = ? AND position_id = ? AND deleted_at IS NULL", tid, positionID).
		Updates(map[string]any{"group_rank": level}).Error
	if err != nil {
		return fmt.Errorf("positions: sync the level of the users: %w", err)
	}
	return nil
}

// FindByName looks a position up by name in the tenant of the context (case-insensitive, like the unique index).
func (r *Repository) FindByName(ctx context.Context, name string) (*Position, error) {
	conn, err := r.Conn(ctx)
	if err != nil {
		return nil, err
	}
	p := new(Position)
	if err := conn.Where("lower(name) = lower(?)", strings.TrimSpace(name)).Take(p).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.ErrNotFound
		}
		return nil, err
	}
	return p, nil
}
