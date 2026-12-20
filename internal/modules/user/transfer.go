package user

import (
	"time"

	"gorm.io/gorm"
)

// Transfer is one move of a user between units or groups: who changed it, when, and from where to where. The
// names are copies, so the history stays readable after a unit or a group is renamed or deleted. A nil name is
// "none".
type Transfer struct {
	ID            string    `gorm:"column:user_transfer_id;primaryKey" json:"user_transfer_id"`
	Unique        int64     `gorm:"column:user_transfer_unique;->" json:"user_transfer_unique"`
	TenantID      string    `gorm:"column:tenant_id" json:"-"`
	UserID        string    `gorm:"column:user_id" json:"user_id"`
	ChangedBy     *string   `gorm:"column:changed_by" json:"changed_by"`
	FromUnitCode  *string   `gorm:"column:from_unit_code" json:"from_unit_code"`
	FromUnitName  *string   `gorm:"column:from_unit_name" json:"from_unit_name"`
	ToUnitCode    *string   `gorm:"column:to_unit_code" json:"to_unit_code"`
	ToUnitName    *string   `gorm:"column:to_unit_name" json:"to_unit_name"`
	FromGroupName *string   `gorm:"column:from_group_name" json:"from_group_name"`
	ToGroupName   *string   `gorm:"column:to_group_name" json:"to_group_name"`
	CreatedAt     time.Time `gorm:"column:created_at" json:"created_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at" json:"updated_at"`
	// DeletedAt is the soft delete every table has. A move is history and is never deleted by the application.
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
}

// TableName is the table of the history.
func (Transfer) TableName() string { return "user_transfers" }

// transferOf describes the move from before to after, or returns false when neither the unit nor the primary
// group changed. changedBy and at are the actor and the time.
func transferOf(before, after *User, changedBy string, at time.Time) (*Transfer, bool) {
	if sameID(before.UnitID, after.UnitID) && sameID(before.GroupID, after.GroupID) {
		return nil, false
	}
	t := &Transfer{
		UserID:        after.ID,
		FromUnitCode:  before.UnitCode,
		FromUnitName:  before.UnitName,
		ToUnitCode:    after.UnitCode,
		ToUnitName:    after.UnitName,
		FromGroupName: before.GroupName,
		ToGroupName:   after.GroupName,
		CreatedAt:     at,
	}
	if changedBy != "" {
		t.ChangedBy = &changedBy
	}
	return t, true
}

func sameID(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
