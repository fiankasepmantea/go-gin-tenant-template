package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"net/mail"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/user"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/auth"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/database"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/idgen"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/ratelimit"
	tenantctx "github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/tenant"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/whatsapp"
)

// What a one-time code (OTP) is for, and where it is sent.
const (
	PurposeForgot  = "forgot_password"
	PurposeChange  = "change_password"
	PurposeContact = "change_contact"

	ChannelEmail    = "email"
	ChannelWhatsApp = "whatsapp"

	otpMaxAttempts = 5
	otpDigits      = 6
)

var (
	// ErrInvalidOTP is returned for a code that is wrong, expired, used, or for the wrong destination. One error for
	// all of them, so that it tells nothing about the account.
	ErrInvalidOTP = errors.New("session: invalid code")
	// ErrNoDestination is returned when the user has no e-mail address or WhatsApp number for the chosen channel.
	ErrNoDestination = errors.New("session: no destination for this channel")
	// ErrBadChannel is returned for a channel other than email or whatsapp.
	ErrBadChannel = errors.New("session: unknown channel")
	// ErrBadContact is returned for an e-mail address or number that is not valid.
	ErrBadContact = errors.New("session: invalid e-mail address or number")
	// ErrOTPOff is returned when one-time codes are not set up.
	ErrOTPOff = errors.New("session: one-time codes are not enabled")
)

// OTPCode is one one-time code. Only a hash is stored.
type OTPCode struct {
	ID          string         `gorm:"column:otp_code_id;primaryKey"`
	Unique      int64          `gorm:"column:otp_code_unique;->"`
	TenantID    *string        `gorm:"column:tenant_id"`
	UserID      string         `gorm:"column:user_id"`
	Purpose     string         `gorm:"column:purpose"`
	Channel     string         `gorm:"column:channel"`
	Destination string         `gorm:"column:destination"`
	CodeHash    []byte         `gorm:"column:code_hash"`
	Attempts    int            `gorm:"column:attempts"`
	IPAddress   string         `gorm:"column:ip_address"`
	ExpiresAt   time.Time      `gorm:"column:expires_at"`
	UsedAt      *time.Time     `gorm:"column:used_at"`
	CreatedAt   time.Time      `gorm:"column:created_at"`
	UpdatedAt   time.Time      `gorm:"column:updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"column:deleted_at;index"`
}

func (*OTPCode) TableName() string { return "otp_codes" }

// OTPStore keeps the codes (*OTPRepository).
type OTPStore interface {
	Create(ctx context.Context, c *OTPCode) error
	Latest(ctx context.Context, userID, purpose string) (*OTPCode, error)
	AddAttempt(ctx context.Context, id string) error
	Consume(ctx context.Context, id string, at time.Time) (bool, error)
	Invalidate(ctx context.Context, userID, purpose string, at time.Time) error
}

// OTPNotice is what a user needs to read a code.
type OTPNotice struct {
	Channel     string
	Destination string
	Name        string
	Purpose     string
	Code        string
	ExpiresAt   time.Time
}

// OTPDeliverer sends the code (OTPNotifier). It must never log the code in production.
type OTPDeliverer interface {
	SendOTP(ctx context.Context, n OTPNotice) error
}

// ContactUpdater changes the e-mail address and number of a user (*user.Repository).
type ContactUpdater interface {
	UpdateContact(ctx context.Context, userID string, email, phone *string) error
}

// ---- store ----

// OTPRepository stores the codes. It runs in the transaction of database.InTenantTx; the tenant comes from the context
// (none for a platform admin).
type OTPRepository struct{ db *gorm.DB }

func NewOTPRepository(db *gorm.DB) *OTPRepository { return &OTPRepository{db: db} }

func (r *OTPRepository) scoped(ctx context.Context) *gorm.DB {
	conn := database.From(ctx, r.db)
	if id, ok := tenantctx.IDFrom(ctx); ok {
		return conn.Where("tenant_id = ?", id)
	}
	return conn.Where("tenant_id IS NULL")
}

func (r *OTPRepository) Create(ctx context.Context, c *OTPCode) error {
	if id, ok := tenantctx.IDFrom(ctx); ok {
		c.TenantID = &id
	} else {
		c.TenantID = nil
	}
	if err := database.From(ctx, r.db).Create(c).Error; err != nil {
		return fmt.Errorf("otp_codes: create: %w", err)
	}
	return nil
}

// Latest returns the newest code of the user for the purpose, used or not.
func (r *OTPRepository) Latest(ctx context.Context, userID, purpose string) (*OTPCode, error) {
	c := new(OTPCode)
	err := r.scoped(ctx).Where("user_id = ? AND purpose = ?", userID, purpose).Order("created_at DESC, otp_code_unique DESC").Take(c).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, core.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("otp_codes: latest: %w", err)
	}
	return c, nil
}

func (r *OTPRepository) AddAttempt(ctx context.Context, id string) error {
	err := r.scoped(ctx).Model(&OTPCode{}).Where("otp_code_id = ?", id).
		UpdateColumn("attempts", gorm.Expr("attempts + 1")).Error
	if err != nil {
		return fmt.Errorf("otp_codes: attempt: %w", err)
	}
	return nil
}

// Consume marks the code as used; true only for the call that did it (two requests with one code cannot both win).
func (r *OTPRepository) Consume(ctx context.Context, id string, at time.Time) (bool, error) {
	res := r.scoped(ctx).Model(&OTPCode{}).
		Where("otp_code_id = ? AND used_at IS NULL AND expires_at > ? AND attempts < ?", id, at, otpMaxAttempts).
		Update("used_at", at)
	if res.Error != nil {
		return false, fmt.Errorf("otp_codes: consume: %w", res.Error)
	}
	return res.RowsAffected == 1, nil
}

// Invalidate marks every unused code of the user for the purpose as used (a new code replaces the older ones).
func (r *OTPRepository) Invalidate(ctx context.Context, userID, purpose string, at time.Time) error {
	err := r.scoped(ctx).Model(&OTPCode{}).Where("user_id = ? AND purpose = ? AND used_at IS NULL", userID, purpose).
		Update("used_at", at).Error
	if err != nil {
		return fmt.Errorf("otp_codes: invalidate: %w", err)
	}
	return nil
}

// ---- helpers ----

func newOTPCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", fmt.Errorf("session: random code: %w", err)
	}
	return fmt.Sprintf("%0*d", otpDigits, n.Int64()), nil
}

func hashOTP(id, code string) []byte {
	h := sha256.Sum256([]byte(id + ":" + code))
	return h[:]
}

func (a *Account) otpOn() bool { return a.d.OTPs != nil && a.d.OTPSender != nil }

// destinationOf is where a channel reaches the user.
func destinationOf(u *user.User, channel string) (string, error) {
	var d string
	switch channel {
	case ChannelEmail:
		d = u.Email
	case ChannelWhatsApp:
		d = u.Phone
	default:
		return "", ErrBadChannel
	}
	if d == "" {
		return "", ErrNoDestination
	}
	return d, nil
}

// issue stores a new code (replacing the older ones) and returns the notice to send after the transaction commits.
func (a *Account) issue(ctx context.Context, u *user.User, purpose, channel, dest, ip string) (*OTPNotice, error) {
	now := a.d.Now()
	if err := a.d.OTPs.Invalidate(ctx, u.ID, purpose, now); err != nil {
		return nil, err
	}
	code, err := newOTPCode()
	if err != nil {
		return nil, err
	}
	row := &OTPCode{
		ID: idgen.New(), UserID: u.ID, Purpose: purpose, Channel: channel, Destination: dest,
		IPAddress: truncate(ip, 64), ExpiresAt: now.Add(a.d.OTPTTL),
	}
	row.CodeHash = hashOTP(row.ID, code)
	if err := a.d.OTPs.Create(ctx, row); err != nil {
		return nil, err
	}
	return &OTPNotice{Channel: channel, Destination: dest, Name: u.Name, Purpose: purpose, Code: code, ExpiresAt: row.ExpiresAt}, nil
}

func (a *Account) deliver(ctx context.Context, n OTPNotice) {
	bg := context.WithoutCancel(ctx)
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		ctx, cancel := context.WithTimeout(bg, 30*time.Second)
		defer cancel()
		if err := a.d.OTPSender.SendOTP(ctx, n); err != nil {
			a.d.Log.Error("could not send the one-time code", "channel", n.Channel, "error", err)
		}
	}()
}

// checkOTP compares code with the newest code of the user for the purpose. dest, when not empty, must be the
// destination the code was sent to. A wrong code counts as an attempt; after otpMaxAttempts the code is dead. On a
// match the code is consumed. ok false means "invalid code": the caller must NOT return an error from inside its
// transaction then (that would roll back the attempt), only after the commit.
func (a *Account) checkOTP(ctx context.Context, userID, purpose, code, dest string) (ok bool, err error) {
	now := a.d.Now()
	row, err := a.d.OTPs.Latest(ctx, userID, purpose)
	if errors.Is(err, core.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if row.UsedAt != nil || !now.Before(row.ExpiresAt) || row.Attempts >= otpMaxAttempts {
		return false, nil
	}
	if dest != "" && row.Destination != dest {
		return false, nil
	}
	code = strings.TrimSpace(code)
	if len(code) != otpDigits || subtle.ConstantTimeCompare(hashOTP(row.ID, code), row.CodeHash) != 1 {
		return false, a.d.OTPs.AddAttempt(ctx, row.ID)
	}
	used, err := a.d.OTPs.Consume(ctx, row.ID, now)
	if err != nil {
		return false, err
	}
	return used, nil
}

// ---- forgot password with a code ----

// OTPRequest asks for a code to reset a forgotten password.
type OTPRequest struct {
	TenantCode string
	Platform   bool
	Identifier string
	Channel    string
	IP         string
}

// RequestOTP sends a code to the e-mail address or WhatsApp number of the account. Like RequestReset it answers nil
// whether or not the account (or its number) exists; only a bad channel, the rate limit and infrastructure failures
// are errors.
func (a *Account) RequestOTP(ctx context.Context, in OTPRequest) error {
	if !a.otpOn() {
		return ErrOTPOff
	}
	if in.Channel != ChannelEmail && in.Channel != ChannelWhatsApp {
		return ErrBadChannel
	}
	kind := "tenant"
	if in.Platform {
		kind = "platform"
	}
	checks := a.checks("otp", kind, in.TenantCode, in.Identifier, in.IP)
	if wait, blocked := a.blocked(ctx, checks); blocked {
		return &RateLimitedError{RetryAfter: wait}
	}
	if a.d.Limiter != nil {
		a.d.Limiter.Hit(ctx, checks)
	}
	level, ctx2, ok, err := a.scopeFor(ctx, in.Platform, in.TenantCode)
	if err != nil || !ok {
		return err
	}
	ctx = ctx2

	var notice *OTPNotice
	err = a.d.Tx(ctx, level, func(ctx context.Context) error {
		u, err := a.findLogin(ctx, level, strings.TrimSpace(in.Identifier))
		if errors.Is(err, core.ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("session: find user: %w", err)
		}
		dest, derr := destinationOf(u, in.Channel)
		if !u.IsActive || derr != nil {
			return nil
		}
		notice, err = a.issue(ctx, u, PurposeForgot, in.Channel, dest, in.IP)
		return err
	})
	if err != nil {
		return err
	}
	if notice != nil {
		a.deliver(ctx, *notice)
	}
	return nil
}

// scopeFor finds the level and puts the tenant in the context. ok is false (with a nil error) when the tenant does not
// exist or is not usable: the caller answers as if nothing happened.
func (a *Account) scopeFor(ctx context.Context, platform bool, tenantCode string) (level string, out context.Context, ok bool, err error) {
	if platform {
		return auth.LevelPlatform, ctx, true, nil
	}
	code, valid := tenantctx.NormalizeCode(tenantCode)
	if !valid {
		return "", ctx, false, nil
	}
	t, err := a.d.Tenants.FindByCode(ctx, code)
	if errors.Is(err, core.ErrNotFound) || (err == nil && !t.Usable(a.d.Now())) {
		return "", ctx, false, nil
	}
	if err != nil {
		return "", ctx, false, fmt.Errorf("session: find tenant: %w", err)
	}
	return auth.LevelTenant, tenantctx.WithID(ctx, t.ID), true, nil
}

// OTPReset sets a new password with the code that RequestOTP sent.
type OTPReset struct {
	TenantCode  string
	Platform    bool
	Identifier  string
	Code        string
	NewPassword string
	IP          string
}

// ResetWithOTP checks the code and sets the new password; every session of the user ends. The code works once, and
// five wrong tries kill it.
func (a *Account) ResetWithOTP(ctx context.Context, in OTPReset) error {
	if !a.otpOn() {
		return ErrOTPOff
	}
	if err := checkNewPassword(in.NewPassword); err != nil {
		return err
	}
	kind := "tenant"
	if in.Platform {
		kind = "platform"
	}
	checks := []ratelimit.Check{
		{Key: "otp-reset:acct-ip:" + kind + "|" + strings.ToLower(in.TenantCode) + "|" + strings.ToLower(strings.TrimSpace(in.Identifier)) + "|" + in.IP, Limit: a.d.Limits.Attempts, Window: a.d.Limits.Window},
		{Key: "otp-reset:ip:" + in.IP, Limit: 6 * a.d.Limits.Attempts, Window: a.d.Limits.Window},
	}
	if wait, blocked := a.blocked(ctx, checks); blocked {
		return &RateLimitedError{RetryAfter: wait}
	}
	level, ctx, ok, err := a.scopeFor(ctx, in.Platform, in.TenantCode)
	if err != nil {
		return err
	}
	if !ok {
		a.hit(ctx, checks)
		return ErrInvalidOTP
	}

	bad := false
	err = a.d.Tx(ctx, level, func(ctx context.Context) error {
		u, err := a.findLogin(ctx, level, strings.TrimSpace(in.Identifier))
		if errors.Is(err, core.ErrNotFound) || (err == nil && !u.IsActive) {
			bad = true
			return nil
		}
		if err != nil {
			return fmt.Errorf("session: find user: %w", err)
		}
		valid, err := a.checkOTP(ctx, u.ID, PurposeForgot, in.Code, "")
		if err != nil {
			return err
		}
		if !valid {
			bad = true
			return nil
		}
		// after the code was checked (so nobody without a code learns anything). The error rolls the transaction
		// back: the code is not used up and the user can enter another password.
		if err := a.mustDiffer(u, in.NewPassword); err != nil {
			return err
		}
		hash, err := a.d.Hasher.Hash(in.NewPassword)
		if err != nil {
			return fmt.Errorf("session: hash password: %w", err)
		}
		return a.apply(ctx, u, hash, a.d.Now(), ChangeReset, in.IP)
	})
	if err == nil && bad {
		a.hit(ctx, checks)
		return ErrInvalidOTP
	}
	return err
}

func (a *Account) hit(ctx context.Context, checks []ratelimit.Check) {
	if a.d.Limiter != nil {
		a.d.Limiter.Hit(ctx, checks)
	}
}

// ---- code for a signed-in user ----

// Actor is the signed-in user, from the verified access token.
type Actor struct {
	UserID   string
	TenantID string // empty for a platform admin
	Level    string
}

func (a *Account) actorCtx(ctx context.Context, who Actor) context.Context {
	if who.Level == auth.LevelTenant {
		return tenantctx.WithID(ctx, who.TenantID)
	}
	return ctx
}

// RequestChangeOTP sends a code to the own e-mail address or number, to confirm a password change.
func (a *Account) RequestChangeOTP(ctx context.Context, who Actor, channel, ip string) error {
	if !a.otpOn() {
		return ErrOTPOff
	}
	checks := []ratelimit.Check{{Key: "otp-change:user:" + who.UserID, Limit: a.d.Limits.Attempts, Window: a.d.Limits.Window}}
	if wait, blocked := a.blocked(ctx, checks); blocked {
		return &RateLimitedError{RetryAfter: wait}
	}
	a.hit(ctx, checks)
	ctx = a.actorCtx(ctx, who)
	var notice *OTPNotice
	err := a.d.Tx(ctx, who.Level, func(ctx context.Context) error {
		u, err := a.findByID(ctx, who.Level, who.UserID)
		if errors.Is(err, core.ErrNotFound) || (err == nil && !u.IsActive) {
			return ErrAccountUnavailable
		}
		if err != nil {
			return fmt.Errorf("session: find user: %w", err)
		}
		dest, err := destinationOf(u, channel)
		if err != nil {
			return err
		}
		notice, err = a.issue(ctx, u, PurposeChange, channel, dest, ip)
		return err
	})
	if err != nil {
		return err
	}
	a.deliver(ctx, *notice)
	return nil
}

// RequestContactOTP sends a code to the NEW e-mail address or number, so that only its owner can attach it to the
// account. contact is what the user typed.
func (a *Account) RequestContactOTP(ctx context.Context, who Actor, channel, contact, ip string) error {
	if !a.otpOn() || a.d.Contacts == nil {
		return ErrOTPOff
	}
	if who.Level != auth.LevelTenant {
		return ErrBadContact
	}
	dest, err := normalizeContact(channel, contact)
	if err != nil {
		return err
	}
	checks := []ratelimit.Check{{Key: "otp-contact:user:" + who.UserID, Limit: a.d.Limits.Attempts, Window: a.d.Limits.Window}}
	if wait, blocked := a.blocked(ctx, checks); blocked {
		return &RateLimitedError{RetryAfter: wait}
	}
	a.hit(ctx, checks)
	ctx = a.actorCtx(ctx, who)
	var notice *OTPNotice
	err = a.d.Tx(ctx, who.Level, func(ctx context.Context) error {
		u, err := a.findByID(ctx, who.Level, who.UserID)
		if errors.Is(err, core.ErrNotFound) || (err == nil && !u.IsActive) {
			return ErrAccountUnavailable
		}
		if err != nil {
			return fmt.Errorf("session: find user: %w", err)
		}
		notice, err = a.issue(ctx, u, PurposeContact, channel, dest, ip)
		return err
	})
	if err != nil {
		return err
	}
	a.deliver(ctx, *notice)
	return nil
}

// normalizeContact validates an e-mail address (lowercased) or turns a number into E.164 form.
func normalizeContact(channel, v string) (string, error) {
	v = strings.TrimSpace(v)
	switch channel {
	case ChannelEmail:
		p, err := mail.ParseAddress(v)
		if err != nil || p.Name != "" || p.Address != v || strings.ContainsAny(v, "\r\n") || len(v) > 254 {
			return "", ErrBadContact
		}
		return strings.ToLower(v), nil
	case ChannelWhatsApp:
		n, ok := whatsapp.NormalizeNumber(v)
		if !ok {
			return "", ErrBadContact
		}
		return n, nil
	}
	return "", ErrBadChannel
}

// ContactInput is the new e-mail address or WhatsApp number (exactly one), with the code sent to it.
type ContactInput struct {
	Channel string
	Contact string
	Code    string
	IP      string
}

// ChangeContact sets the new e-mail address or number when the code sent to it is right. An address or number that
// another user has returns core.ErrConflict.
func (a *Account) ChangeContact(ctx context.Context, who Actor, in ContactInput) error {
	if !a.otpOn() || a.d.Contacts == nil {
		return ErrOTPOff
	}
	if who.Level != auth.LevelTenant {
		return ErrBadContact
	}
	dest, err := normalizeContact(in.Channel, in.Contact)
	if err != nil {
		return err
	}
	checks := []ratelimit.Check{{Key: "otp-contact-verify:user:" + who.UserID, Limit: a.d.Limits.Attempts, Window: a.d.Limits.Window}}
	if wait, blocked := a.blocked(ctx, checks); blocked {
		return &RateLimitedError{RetryAfter: wait}
	}
	ctx = a.actorCtx(ctx, who)
	bad := false
	err = a.d.Tx(ctx, who.Level, func(ctx context.Context) error {
		u, err := a.findByID(ctx, who.Level, who.UserID)
		if errors.Is(err, core.ErrNotFound) || (err == nil && !u.IsActive) {
			return ErrAccountUnavailable
		}
		if err != nil {
			return fmt.Errorf("session: find user: %w", err)
		}
		valid, err := a.checkOTP(ctx, u.ID, PurposeContact, in.Code, dest)
		if err != nil {
			return err
		}
		if !valid {
			bad = true
			return nil
		}
		var email, phone *string
		kind := ChangePhone
		if in.Channel == ChannelEmail {
			email, kind = &dest, ChangeEmail
		} else {
			phone = &dest
		}
		if err := a.d.Contacts.UpdateContact(ctx, u.ID, email, phone); err != nil {
			return err
		}
		return a.record(ctx, u.ID, kind, in.IP)
	})
	if err == nil && bad {
		a.hit(ctx, checks)
		return ErrInvalidOTP
	}
	if err == nil && a.d.Limiter != nil {
		a.d.Limiter.Reset(ctx, checks)
	}
	return err
}
