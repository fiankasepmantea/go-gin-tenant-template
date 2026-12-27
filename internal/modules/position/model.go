// Package position is the "position" business module: the master list of the jobs of a tenant, each with
// a level from 0 to 1000 (higher is more senior). A user holds one position, and the level of the user is the level
// of the position. Companies and agencies use it the same way.
package position

import (
	"time"

	"gorm.io/gorm"
)

// MaxLevel is the highest level; the levels 0 to MaxLevel are valid.
const MaxLevel = 1000

type Position struct {
	ID          string `gorm:"column:position_id;primaryKey" json:"position_id"`
	Unique      int64  `gorm:"column:position_unique;->" json:"position_unique"`
	TenantID    string `gorm:"column:tenant_id" json:"tenant_id"`
	Name        string `gorm:"column:name" json:"name"`
	Level       int    `gorm:"column:level" json:"level"`
	Description string `gorm:"column:description" json:"description"`
	// UniquePerUnit: only one user of a unit can hold the position (the head of a unit: Kapolri, Kapolda, Kapolres,
	// Kapolsek). A position without it, like a deputy, has any number of holders.
	UniquePerUnit bool `gorm:"column:unique_per_unit" json:"unique_per_unit"`
	// CanManage tells whether the user who asked may edit or delete the position (only a tenant-wide user, or a
	// level below the own one). It is filled for lists and single reads; it is not a column.
	CanManage bool           `gorm:"-" json:"can_manage"`
	CreatedAt time.Time      `gorm:"column:created_at" json:"created_at"`
	UpdatedAt time.Time      `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (*Position) TableName() string       { return "positions" }
func (*Position) PrimaryKey() string      { return "position_id" }
func (p *Position) GetID() string         { return p.ID }
func (p *Position) SetID(id string)       { p.ID = id }
func (p *Position) SetTenantID(id string) { p.TenantID = id }
