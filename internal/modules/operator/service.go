// Package operator is the platform side of the product: the person who runs the installation (not a tenant)
// sets the contract of each tenant, sees who is due and suspends tenants whose contract ran out.
package operator

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/tenant"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/auth"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/database"
	tenantctx "github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
)

// Reasons stored with a suspension.
const (
	ReasonManual   = "manual"
	ReasonContract = "contract ended"
)

// MaxGraceDays is the longest grace period.
const MaxGraceDays = 365

// Tx runs fn in a transaction bound to a tenant on the database of that tenant.
type Tx func(ctx context.Context, level string, fn func(ctx context.Context) error) error

// Service manages the tenants of the installation.
type Service struct {
	db      *gorm.DB
	tx      Tx
	now     func() time.Time
	log     *slog.Logger
	onboard Onboarder // nil: tenants are created with tenantctl only
}

// NewService creates the service. tx must open the transaction on the database of the tenant (the router when
// tenants have dedicated databases). now and log may be nil.
func NewService(db *gorm.DB, tx Tx, now func() time.Time, log *slog.Logger) *Service {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{db: db, tx: tx, now: now, log: log}
}

// AdminInput is the first administrator of a new tenant.
type AdminInput struct {
	Username string `json:"username" binding:"required,min=3,max=64"`
	Email    string `json:"email" binding:"required,email,max=254"`
	Name     string `json:"name" binding:"required,max=100"`
	Password string `json:"password" binding:"required,max=1024"`
}

// Onboarder creates a tenant with everything it needs to be used on the first day: the tenant, a group "admin" with
// access to everything, and the first administrator in it. cli.Provisioner implements it.
type Onboarder interface {
	Onboard(ctx context.Context, code, name string, admin AdminInput) error
}

// WithOnboarder turns on creating tenants.
func (s *Service) WithOnboarder(o Onboarder) *Service {
	s.onboard = o
	return s
}

// ErrOnboardingOff is returned when creating tenants is not set up.
var ErrOnboardingOff = errors.New("operator: creating tenants is not enabled")

// View is a tenant with its contract, as the operator sees it.
type View struct {
	Code            string     `json:"code"`
	Name            string     `json:"name"`
	Status          string     `json:"status"`
	ContractAmount  *int64     `json:"contract_amount"`
	ContractStarts  *string    `json:"contract_starts_on"`
	ContractEnds    *string    `json:"contract_ends_on"`
	GraceDays       int        `json:"grace_days"`
	ContractNote    *string    `json:"contract_note"`
	DaysLeft        *int       `json:"days_left"`
	InGrace         bool       `json:"in_grace"`
	Overdue         bool       `json:"overdue"`
	SuspendedAt     *time.Time `json:"suspended_at"`
	SuspendedReason *string    `json:"suspended_reason"`
}

// ContractInput sets the contract of a tenant. Dates are YYYY-MM-DD; an empty date clears it. A nil pointer keeps
// the stored value.
type ContractInput struct {
	Amount    *int64  `json:"amount"`
	StartsOn  *string `json:"starts_on"`
	EndsOn    *string `json:"ends_on"`
	GraceDays *int    `json:"grace_days"`
	Note      *string `json:"note"`
}

// ErrInvalid is returned for input that cannot be used; the message says why.
var ErrInvalid = errors.New("invalid input")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

func (s *Service) view(t *tenant.Tenant) View {
	v := View{
		Code: t.Code, Name: t.Name, Status: t.Status, ContractAmount: t.ContractAmount, GraceDays: t.GraceDays,
		ContractNote: t.ContractNote, SuspendedAt: t.SuspendedAt, SuspendedReason: t.SuspendedReason,
	}
	if t.ContractStartsOn != nil {
		d := t.ContractStartsOn.UTC().Format(tenant.DateLayout)
		v.ContractStarts = &d
	}
	now := s.now()
	if t.ContractEndsOn != nil {
		d := t.ContractEndsOn.UTC().Format(tenant.DateLayout)
		v.ContractEnds = &d
		if n, ok := t.DaysLeft(now); ok {
			v.DaysLeft = &n
			v.InGrace = n < 0 && !t.Expired(now)
		}
	}
	v.Overdue = t.Expired(now)
	return v
}

// List returns every tenant, the ones that need attention first: overdue, then in grace, then by the end date.
func (s *Service) List(ctx context.Context) ([]View, error) {
	var ts []tenant.Tenant
	if err := database.From(ctx, s.db).Order("code").Find(&ts).Error; err != nil {
		return nil, fmt.Errorf("operator: list tenants: %w", err)
	}
	out := make([]View, 0, len(ts))
	for i := range ts {
		out = append(out, s.view(&ts[i]))
	}
	rank := func(v View) int {
		switch {
		case v.Overdue:
			return 0
		case v.InGrace:
			return 1
		default:
			return 2
		}
	}
	sortViews(out, rank)
	return out, nil
}

func sortViews(v []View, rank func(View) int) {
	// insertion sort: stable, and the list is small (one row per customer)
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && less(v[j], v[j-1], rank); j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}

func less(a, b View, rank func(View) int) bool {
	if ra, rb := rank(a), rank(b); ra != rb {
		return ra < rb
	}
	switch {
	case a.ContractEnds != nil && b.ContractEnds != nil:
		return *a.ContractEnds < *b.ContractEnds
	case a.ContractEnds != nil:
		return true
	}
	return false
}

// Due returns the active tenants whose contract ends within days days (or already ended): the ones to call.
func (s *Service) Due(ctx context.Context, days int) ([]View, error) {
	all, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []View
	for _, v := range all {
		if v.Status == tenant.StatusActive && v.DaysLeft != nil && *v.DaysLeft <= days {
			out = append(out, v)
		}
	}
	return out, nil
}

func (s *Service) find(ctx context.Context, code string) (*tenant.Tenant, error) {
	c, ok := tenantctx.NormalizeCode(code)
	if !ok {
		return nil, invalid("tenant code")
	}
	t := new(tenant.Tenant)
	err := database.From(ctx, s.db).Where("code = ?", c).Take(t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, core.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("operator: find tenant: %w", err)
	}
	return t, nil
}

func parseDay(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	d, err := time.Parse(tenant.DateLayout, s)
	if err != nil {
		return nil, invalid("date %q must be YYYY-MM-DD", s)
	}
	return &d, nil
}

// SetContract changes the contract of a tenant and then brings its status in line with the new contract: a tenant
// that was suspended only because the contract ended resumes as soon as the contract is usable again, and an active
// tenant whose new contract already ran out is suspended at once. A tenant suspended by hand stays suspended; call
// Resume for it.
func (s *Service) SetContract(ctx context.Context, code string, in ContractInput) (*View, error) {
	t, err := s.find(ctx, code)
	if err != nil {
		return nil, err
	}
	if in.Amount != nil {
		if *in.Amount < 0 {
			return nil, invalid("amount must not be negative")
		}
		t.ContractAmount = in.Amount
	}
	if in.StartsOn != nil {
		d, err := parseDay(*in.StartsOn)
		if err != nil {
			return nil, err
		}
		t.ContractStartsOn = d
	}
	if in.EndsOn != nil {
		d, err := parseDay(*in.EndsOn)
		if err != nil {
			return nil, err
		}
		t.ContractEndsOn = d
	}
	if in.GraceDays != nil {
		if *in.GraceDays < 0 || *in.GraceDays > MaxGraceDays {
			return nil, invalid("grace_days must be between 0 and %d", MaxGraceDays)
		}
		t.GraceDays = *in.GraceDays
	}
	if in.Note != nil {
		n := strings.TrimSpace(*in.Note)
		if len(n) > 1000 {
			return nil, invalid("note is longer than 1000 characters")
		}
		if n == "" {
			t.ContractNote = nil
		} else {
			t.ContractNote = &n
		}
	}
	if t.ContractStartsOn != nil && t.ContractEndsOn != nil && t.ContractEndsOn.Before(*t.ContractStartsOn) {
		return nil, invalid("ends_on is before starts_on")
	}
	err = database.From(ctx, s.db).Model(&tenant.Tenant{}).Where("tenant_id = ?", t.ID).Updates(map[string]any{
		"contract_amount": t.ContractAmount, "contract_starts_on": t.ContractStartsOn, "contract_ends_on": t.ContractEndsOn,
		"grace_days": t.GraceDays, "contract_note": t.ContractNote,
	}).Error
	if err != nil {
		return nil, fmt.Errorf("operator: set contract: %w", err)
	}
	if err := s.syncStatus(ctx, t); err != nil {
		return nil, err
	}
	v := s.view(t)
	return &v, nil
}

// syncStatus applies the contract to the status of t (already stored with its new contract) and updates t.
func (s *Service) syncStatus(ctx context.Context, t *tenant.Tenant) error {
	now := s.now()
	switch {
	case t.Status == tenant.StatusSuspended && t.SuspendedReason != nil && *t.SuspendedReason == ReasonContract && !t.Expired(now):
		if err := s.setStatus(ctx, t.Code, tenant.StatusActive, ""); err != nil {
			return err
		}
		t.Status, t.SuspendedAt, t.SuspendedReason = tenant.StatusActive, nil, nil
		s.log.Info("tenant resumed: contract renewed", "tenant", t.Code)
	case t.Status == tenant.StatusActive && t.Expired(now):
		if err := s.setStatus(ctx, t.Code, tenant.StatusSuspended, ReasonContract); err != nil {
			return err
		}
		reason, at := ReasonContract, now.UTC()
		t.Status, t.SuspendedAt, t.SuspendedReason = tenant.StatusSuspended, &at, &reason
		s.log.Info("tenant suspended: contract ended", "tenant", t.Code)
	}
	return nil
}

// Suspend suspends a tenant: nobody can sign in, every refresh token is revoked, the data is kept.
func (s *Service) Suspend(ctx context.Context, code, reason string) error {
	return s.setStatus(ctx, code, tenant.StatusSuspended, reason)
}

// Resume makes a suspended tenant usable again.
func (s *Service) Resume(ctx context.Context, code string) error {
	return s.setStatus(ctx, code, tenant.StatusActive, "")
}

func (s *Service) setStatus(ctx context.Context, code, status, reason string) error {
	t, err := s.find(ctx, code)
	if err != nil {
		return err
	}
	fields := map[string]any{"status": status, "suspended_at": nil, "suspended_reason": nil}
	if status == tenant.StatusSuspended {
		if reason == "" {
			reason = ReasonManual
		}
		fields["suspended_at"] = s.now().UTC()
		fields["suspended_reason"] = reason
	}
	if err := database.From(ctx, s.db).Model(&tenant.Tenant{}).Where("tenant_id = ?", t.ID).Updates(fields).Error; err != nil {
		return fmt.Errorf("operator: set status: %w", err)
	}
	// The data side: the copy of the tenant row in a dedicated database (the same row when shared) and the sessions.
	return s.tx(tenantctx.WithID(ctx, t.ID), auth.LevelTenant, func(ctx context.Context) error {
		db := database.From(ctx, s.db)
		if err := db.Model(&tenant.Tenant{}).Where("tenant_id = ?", t.ID).Updates(fields).Error; err != nil {
			return err
		}
		if status == tenant.StatusSuspended {
			return db.Exec("UPDATE user_tokens SET revoked_at = now() WHERE revoked_at IS NULL").Error
		}
		return nil
	})
}

// Enforce suspends every active tenant whose contract and grace days ran out and returns their codes. Running it
// again does nothing new. Errors of single tenants do not stop the others; they are joined in the returned error.
func (s *Service) Enforce(ctx context.Context) ([]string, error) {
	var ts []tenant.Tenant
	err := database.From(ctx, s.db).Where("status = ? AND contract_ends_on IS NOT NULL", tenant.StatusActive).Find(&ts).Error
	if err != nil {
		return nil, fmt.Errorf("operator: enforce: %w", err)
	}
	now := s.now()
	var done []string
	var errs []error
	for i := range ts {
		if !ts[i].Expired(now) {
			continue
		}
		if err := s.setStatus(ctx, ts[i].Code, tenant.StatusSuspended, ReasonContract); err != nil {
			errs = append(errs, fmt.Errorf("tenant %q: %w", ts[i].Code, err))
			continue
		}
		s.log.Info("tenant suspended: contract ended", "tenant", ts[i].Code)
		done = append(done, ts[i].Code)
	}
	return done, errors.Join(errs...)
}

// Create makes a new active tenant with its first administrator and returns it.
func (s *Service) Create(ctx context.Context, code, name string, admin AdminInput) (*View, error) {
	if s.onboard == nil {
		return nil, ErrOnboardingOff
	}
	c, ok := tenantctx.NormalizeCode(code)
	if !ok || len(c) < 2 {
		return nil, invalid("tenant code must be 2-63 characters: lowercase letters, digits and hyphens, not starting or ending with a hyphen")
	}
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return nil, invalid("name must be 1-200 characters")
	}
	if err := s.onboard.Onboard(ctx, c, name, admin); err != nil {
		return nil, err
	}
	t, err := s.find(ctx, c)
	if err != nil {
		return nil, err
	}
	v := s.view(t)
	return &v, nil
}

// Rename changes the name of a tenant (the control row and its copy in the database of the tenant).
func (s *Service) Rename(ctx context.Context, code, name string) (*View, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return nil, invalid("name must be 1-200 characters")
	}
	t, err := s.find(ctx, code)
	if err != nil {
		return nil, err
	}
	if err := database.From(ctx, s.db).Model(&tenant.Tenant{}).Where("tenant_id = ?", t.ID).Update("name", name).Error; err != nil {
		return nil, fmt.Errorf("operator: rename: %w", err)
	}
	err = s.tx(tenantctx.WithID(ctx, t.ID), auth.LevelTenant, func(ctx context.Context) error {
		return database.From(ctx, s.db).Model(&tenant.Tenant{}).Where("tenant_id = ?", t.ID).Update("name", name).Error
	})
	if err != nil {
		return nil, fmt.Errorf("operator: rename: %w", err)
	}
	t.Name = name
	v := s.view(t)
	return &v, nil
}
