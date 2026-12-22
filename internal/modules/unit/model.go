// Package unit is the "unit" business module: the organisation tree of a tenant (for example Mabes, Polda, Polres,
// Polsek). The tree is carried by the code: the code of a child starts with the code of its parent, so a unit and
// everything below it share the code as a prefix.
package unit

import (
	"time"

	"gorm.io/gorm"
)

type Unit struct {
	ID       string `gorm:"column:unit_id;primaryKey" json:"unit_id"`
	Unique   int64  `gorm:"column:unit_unique;->" json:"unit_unique"`
	TenantID string `gorm:"column:tenant_id" json:"tenant_id"`
	Code     string `gorm:"column:code" json:"code"`
	Name     string `gorm:"column:name" json:"name"`
	// CanManage tells whether the user who asked may edit or delete the unit (only a tenant-wide user, or a unit
	// below the own one). It is filled for lists and single reads; it is not a column.
	CanManage bool           `gorm:"-" json:"can_manage"`
	CreatedAt time.Time      `gorm:"column:created_at" json:"created_at"`
	UpdatedAt time.Time      `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (*Unit) TableName() string       { return "units" }
func (*Unit) PrimaryKey() string      { return "unit_id" }
func (u *Unit) GetID() string         { return u.ID }
func (u *Unit) SetID(id string)       { u.ID = id }
func (u *Unit) SetTenantID(id string) { u.TenantID = id }
