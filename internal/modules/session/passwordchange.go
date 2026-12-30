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
	ChangeReset = "reset"  // set with the e-mailed link of a forgot-password request
	ChangeAdmin = "admin"  // set by an administrator
)

// PasswordChange is one completed password change. password_resets keeps only the forgot-password requests; this
// table is the history of the changes that really happened, so the three ways can be told apart.
type PasswordChange struct {
	ID        string         `gorm:"column:password_change_id;primaryKey"`
	Unique    int64          `gorm:"column:password_change_unique;->"`
	TenantID  *string        `gorm:"column:tenant_id"` // nil for platform admins
	UserID    string         `gorm:"column:user_id"`
	ChangedBy *string        `gorm:"column:changed_by"` // nil when nobody signed in did it (reset by e-mail, CLI)
	Kind      string         `gorm:"column:kind"`
	IPAddress string         `gorm:"column:ip_address"`
	CreatedAt time.Time      `gorm:"column:created_at"`
	UpdatedAt time.Time      `gorm:"column:updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at;index"`
}

func (*PasswordChange) TableName() string { return "password_changes" }

// ChangeStore keeps the history of password changes (*ChangeRepository).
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
		return fmt.Errorf("password_changes: record: %w", err)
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
