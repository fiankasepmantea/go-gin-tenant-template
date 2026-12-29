package user

import (
	"time"

	"gorm.io/gorm"
)

// Kinds of a history entry (Transfer.Kind).
const (
	// KindTransfer: the user moved to another unit or group ("mutasi").
	KindTransfer = "transfer"
	// KindPromotion: the level went up ("naik jabatan").
	KindPromotion = "promotion"
	// KindDemotion: the level went down ("turun jabatan").
	KindDemotion = "demotion"
	// KindPosition: only the position changed, the level stayed.
	KindPosition = "position"
)

// Transfer is one change in the career of a user: who changed it, when, and from where to where (unit, group,
// position and level). The names are copies, so the history stays readable after a unit, a group or a position is
// renamed or deleted. A nil name is "none". The name of the table is a historical one.
type Transfer struct {
	ID               string    `gorm:"column:user_transfer_id;primaryKey" json:"user_transfer_id"`
	Unique           int64     `gorm:"column:user_transfer_unique;->" json:"user_transfer_unique"`
	TenantID         string    `gorm:"column:tenant_id" json:"-"`
	UserID           string    `gorm:"column:user_id" json:"user_id"`
	ChangedBy        *string   `gorm:"column:changed_by" json:"changed_by"`
	Kind             string    `gorm:"column:kind" json:"kind"`
	FromUnitCode     *string   `gorm:"column:from_unit_code" json:"from_unit_code"`
	FromUnitName     *string   `gorm:"column:from_unit_name" json:"from_unit_name"`
	ToUnitCode       *string   `gorm:"column:to_unit_code" json:"to_unit_code"`
	ToUnitName       *string   `gorm:"column:to_unit_name" json:"to_unit_name"`
	FromGroupName    *string   `gorm:"column:from_group_name" json:"from_group_name"`
	ToGroupName      *string   `gorm:"column:to_group_name" json:"to_group_name"`
	FromPositionName *string   `gorm:"column:from_position_name" json:"from_position_name"`
	ToPositionName   *string   `gorm:"column:to_position_name" json:"to_position_name"`
	FromRank         *int      `gorm:"column:from_rank" json:"from_rank"`
	ToRank           *int      `gorm:"column:to_rank" json:"to_rank"`
	CreatedAt        time.Time `gorm:"column:created_at" json:"created_at"`
	UpdatedAt        time.Time `gorm:"column:updated_at" json:"updated_at"`
	// DeletedAt is the soft delete every table has. A change is history and is never deleted by the application.
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index" json:"-"`
	// ChangedByName is the name of ChangedBy, filled when the history is listed; it is not a column.
	ChangedByName *string `gorm:"-" json:"changed_by_name"`
}

// TableName is the table of the history.
func (Transfer) TableName() string { return "user_transfers" }

// transferOf describes the change from before to after, or returns false when neither the unit, the primary group,
// the position nor the level changed. changedBy and at are the actor and the time. A kind that is given (by the
// actions Transfer, Promote and Demote) is used as it is. Otherwise the kind is "transfer" when the unit or the group
// changed, then "promotion" or "demotion" when the level changed, otherwise "position".
func transferOf(before, after *User, changedBy, given string, at time.Time) (*Transfer, bool) {
	moved := !sameID(before.UnitID, after.UnitID) || !sameID(before.GroupID, after.GroupID)
	if !moved && !sameID(before.PositionID, after.PositionID) {
		moved = true
	}
	if !moved && before.GroupRank == after.GroupRank {
		return nil, false
	}
	kind := KindPosition
	switch {
	case !sameID(before.UnitID, after.UnitID) || !sameID(before.GroupID, after.GroupID):
		kind = KindTransfer
	case after.GroupRank > before.GroupRank:
		kind = KindPromotion
	case after.GroupRank < before.GroupRank:
		kind = KindDemotion
	}
	if given != "" {
		kind = given
	}
	from, to := before.GroupRank, after.GroupRank
	t := &Transfer{
		UserID:           after.ID,
		Kind:             kind,
		FromUnitCode:     before.UnitCode,
		FromUnitName:     before.UnitName,
		ToUnitCode:       after.UnitCode,
		ToUnitName:       after.UnitName,
		FromGroupName:    before.GroupName,
		ToGroupName:      after.GroupName,
		FromPositionName: before.PositionName,
		ToPositionName:   after.PositionName,
		FromRank:         &from,
		ToRank:           &to,
		CreatedAt:        at,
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
