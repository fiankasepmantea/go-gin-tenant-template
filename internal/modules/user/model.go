// Package user is the "user" business module. Platform admins are stored here too
// (Level=platform, TenantID=nil), see docs/adr/0002-platform-admin-and-app-version.md.
package user

import (
	"time"

	"gorm.io/gorm"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/auth"
)

type User struct {
	ID       string  `gorm:"column:user_id;primaryKey" json:"user_id"`
	Unique   int64   `gorm:"column:user_unique;->" json:"user_unique"`
	TenantID *string `gorm:"column:tenant_id" json:"tenant_id"`
	Level    string  `gorm:"column:level" json:"level"`
	GroupID  *string `gorm:"column:group_id" json:"group_id"`
	// GroupRank is the rank in the group, 0-1000. In a group whose members see only their own group, a user sees
	// the users of lower or equal rank.
	GroupRank int `gorm:"column:group_rank" json:"group_rank"`
	// ExtraGroups are the other groups of the user (a person with two roles). GroupID stays the primary group. It is
	// filled by the repository when users are read; it is not a column.
	ExtraGroups []GroupRef `gorm:"-" json:"extra_groups"`
	// UnitID is the unit (see the unit module) the user belongs to; nil means none.
	UnitID *string `gorm:"column:unit_id" json:"unit_id"`
	// UnitCode and UnitName are filled by the repository when users are read. They are not columns.
	UnitCode *string `gorm:"-" json:"unit_code"`
	UnitName *string `gorm:"-" json:"unit_name"`
	// PositionID is the job of the user (see the position module); nil means none. The level (GroupRank) comes from it
	// unless it was set by hand.
	PositionID *string `gorm:"column:position_id" json:"position_id"`
	// PositionName is filled by the repository when users are read. It is not a column.
	PositionName *string `gorm:"-" json:"position_name"`
	// AvatarFileID is the picture of the user: a file of the tenant (see the file module); nil means none. It is
	// set with PUT /users/:id/avatar, not with the update.
	AvatarFileID *string `gorm:"column:avatar_file_id" json:"avatar_file_id"`
	// CanManage tells whether the user who asked may edit, deactivate, delete or read the history of this user. It is
	// filled in lists and single reads for the user who asked; it is not a column.
	CanManage bool `gorm:"-" json:"can_manage"`
	// GroupName is filled by the repository when users are read (nil: no group). It is not a column.
	GroupName *string `gorm:"-" json:"group_name"`
	Username  string  `gorm:"column:username" json:"username"`
	Email     string  `gorm:"column:email" json:"email"`
	// Phone is the WhatsApp number in E.164 form (+628...), empty when none. It receives one-time codes.
	Phone        string         `gorm:"column:phone" json:"phone"`
	Name         string         `gorm:"column:name" json:"name"`
	PasswordHash string         `gorm:"column:password_hash" json:"-"`
	IsActive     bool           `gorm:"column:is_active" json:"is_active"`
	CreatedAt    time.Time      `gorm:"column:created_at" json:"created_at"`
	UpdatedAt    time.Time      `gorm:"column:updated_at" json:"updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

func (*User) TableName() string  { return "users" }
func (*User) PrimaryKey() string { return "user_id" }
func (u *User) GetID() string    { return u.ID }
func (u *User) SetID(id string)  { u.ID = id }

// SetTenantID is called by core.Repository.Create; the level of a regular user is always tenant.
func (u *User) SetTenantID(id string) {
	u.TenantID = &id
	u.Level = auth.LevelTenant
}

// GroupRef is a group of a user, with its name.
type GroupRef struct {
	ID   string `json:"group_id"`
	Name string `json:"name"`
}
