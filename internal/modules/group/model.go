// Package group is the "group" business module (roles such as admin, finance) within a single tenant.
package group

import (
	"time"

	"gorm.io/gorm"
)

// What a member of a group sees in the user list (Group.UserVisibility).
const (
	VisibilityTenant = "tenant" // every user of the tenant
	VisibilityGroup  = "group"  // only the users of the same group
	VisibilityUnit   = "unit"   // the users of the own unit and of the units below it (see the unit module)
)

type Group struct {
	ID string `gorm:"column:group_id;primaryKey" json:"group_id"`
	// CanManage is false for a limited user, who cannot change any group. Filled for lists and single reads.
	CanManage   bool   `gorm:"-" json:"can_manage"`
	Unique      int64  `gorm:"column:group_unique;->" json:"group_unique"`
	TenantID    string `gorm:"column:tenant_id" json:"tenant_id"`
	Name        string `gorm:"column:name" json:"name"`
	Description string `gorm:"column:description" json:"description"`
	// UserVisibility is VisibilityTenant, VisibilityGroup or VisibilityUnit. The default tag keeps a Group built without it valid.
	UserVisibility string `gorm:"column:user_visibility;default:tenant" json:"user_visibility"`
	// DefaultRank (0-1000) is the rank a new user of the group starts with; the form of a user fills it in.
	DefaultRank int            `gorm:"column:default_rank" json:"default_rank"`
	CreatedAt   time.Time      `gorm:"column:created_at" json:"created_at"`
	UpdatedAt   time.Time      `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (*Group) TableName() string       { return "groups" }
func (*Group) PrimaryKey() string      { return "group_id" }
func (g *Group) GetID() string         { return g.ID }
func (g *Group) SetID(id string)       { g.ID = id }
func (g *Group) SetTenantID(id string) { g.TenantID = id }
