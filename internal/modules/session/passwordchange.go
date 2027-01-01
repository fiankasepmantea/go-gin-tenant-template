package session

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/database"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/idgen"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
)

// Kinds of password change.
const (
	ChangeSelf  = "change" // the user changed it while signed in
	ChangeReset = "reset"  // forgot password, finished with the e-mailed link or a one-time code
	ChangeAdmin = "admin"  // set by an administrator
	ChangeEmail = "email"  // the user changed the e-mail address (with a one-time code)
	ChangePhone = "phone"  // the user changed the WhatsApp number (with a one-time code)
)

// PasswordChange is one completed change of the sign-in data: a password (change, reset, admin) or the e-mail
// address or number. One table, password_changes_resets, holds all of them and Kind tells them apart.
// password_resets is not a history: it only holds the one-time links that wait to be used.
type PasswordChange struct {
	ID        string         `gorm:"column:password_change_reset_id;primaryKey"`
	Unique    int64          `gorm:"column:password_change_reset_unique;->"`
	TenantID  *string        `gorm:"column:tenant_id"` // nil for platform admins
	UserID    string         `gorm:"column:user_id"`
	ChangedBy *string        `gorm:"column:changed_by"` // the user who did it (the user themselves, or the administrator)
	Kind      string         `gorm:"column:kind"`
	IPAddress string         `gorm:"column:ip_address"`
	CreatedAt time.Time      `gorm:"column:created_at"`
	UpdatedAt time.Time      `gorm:"column:updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index"`
}

func (*PasswordChange) TableName() string { return "password_changes_resets" }

// ChangeStore keeps the history of password and contact changes (*ChangeRepository).
type ChangeStore interface {
	Record(ctx context.Context, c *PasswordChange) error
}

// ChangeRepository stores PasswordChange rows. It runs in the transaction of database.InTenantTx, like the other
// repositories of this package; the tenant comes from the context.
type ChangeRepository struct {
	db *gorm.DB
}

func NewChangeRepository(db *gorm.DB) *ChangeRepository { return &ChangeRepository{db: db} }

// Record stores one change. The tenant of the context is the tenant of the row (none for a platform admin).
func (r *ChangeRepository) Record(ctx context.Context, c *PasswordChange) error {
	if c.ID == "" {
		c.ID = idgen.New()
	}
	if id, ok := tenant.IDFrom(ctx); ok {
		c.TenantID = &id
	} else {
		c.TenantID = nil
	}
	if err := database.From(ctx, r.db).Create(c).Error; err != nil {
		return fmt.Errorf("password_changes_resets: record: %w", err)
	}
	return nil
}

// RecordFor records a change of the password of userID of the given kind (the user package calls it for the
// changes by an administrator). changedBy may be empty.
func (r *ChangeRepository) RecordFor(ctx context.Context, userID, changedBy, kind, ip string) error {
	c := &PasswordChange{UserID: userID, Kind: kind, IPAddress: truncate(ip, 64)}
	if changedBy != "" {
		c.ChangedBy = &changedBy
	}
	return r.Record(ctx, c)
}
