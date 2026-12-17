package unit

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/database"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
)

// Repository reuses all core.Repository behavior (CRUD + automatic tenant filter).
type Repository struct {
	*core.Repository[Unit, *Unit]
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{core.NewRepository[Unit](db), db}
}

// CountUsers counts the users of the tenant in the context that belong to the unit. Deleted users do not count.
func (r *Repository) CountUsers(ctx context.Context, unitID string) (int64, error) {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return 0, core.ErrNoTenant
	}
	var n int64
	err := database.From(ctx, r.db).Table("users").
		Where("tenant_id = ? AND unit_id = ? AND deleted_at IS NULL", tid, unitID).
		Count(&n).Error
	return n, err
}

// CountBelow counts the units of the tenant whose code starts with the given code, the unit itself not included.
func (r *Repository) CountBelow(ctx context.Context, code string) (int64, error) {
	tid, ok := tenant.IDFrom(ctx)
	if !ok {
		return 0, core.ErrNoTenant
	}
	var n int64
	err := database.From(ctx, r.db).Table("units").
		Where("tenant_id = ? AND code LIKE ? AND code <> ? AND deleted_at IS NULL", tid, code+"%", code).
		Count(&n).Error
	return n, err
}

// FindByCode looks a unit up by its code in the tenant of the context.
func (r *Repository) FindByCode(ctx context.Context, code string) (*Unit, error) {
	conn, err := r.Conn(ctx)
	if err != nil {
		return nil, err
	}
	u := new(Unit)
	if err := conn.Where("code = ?", code).Take(u).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, core.ErrNotFound
		}
		return nil, err
	}
	return u, nil
}
