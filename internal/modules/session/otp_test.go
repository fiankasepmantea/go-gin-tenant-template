package session

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/auth"
)

type fakeOTPs struct {
	mu   sync.Mutex
	rows []*OTPCode
}

func (f *fakeOTPs) Create(_ context.Context, c *OTPCode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cp := *c
	f.rows = append(f.rows, &cp)
	return nil
}

func (f *fakeOTPs) Latest(_ context.Context, userID, purpose string) (*OTPCode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.rows) - 1; i >= 0; i-- {
		if r := f.rows[i]; r.UserID == userID && r.Purpose == purpose {
			cp := *r
			return &cp, nil
		}
	}
	return nil, core.ErrNotFound
}

func (f *fakeOTPs) find(id string) *OTPCode {
	for _, r := range f.rows {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func (f *fakeOTPs) AddAttempt(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.find(id).Attempts++
	return nil
}

func (f *fakeOTPs) Consume(_ context.Context, id string, at time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.find(id)
	if r == nil || r.UsedAt != nil || !at.Before(r.ExpiresAt) || r.Attempts >= otpMaxAttempts {
		return false, nil
	}
	r.UsedAt = &at
	return true, nil
}

func (f *fakeOTPs) Invalidate(_ context.Context, userID, purpose string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.rows {
		if r.UserID == userID && r.Purpose == purpose && r.UsedAt == nil {
			r.UsedAt = &at
		}
	}
	return nil
}

type fakeDeliverer struct {
	mu   sync.Mutex
	sent []OTPNotice
}

func (f *fakeDeliverer) SendOTP(_ context.Context, n OTPNotice) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, n)
	return nil
}

func (f *fakeDeliverer) last(t *testing.T) OTPNotice {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) == 0 {
		t.Fatal("no code was sent")
	}
	return f.sent[len(f.sent)-1]
}

type fakeContacts struct {
	email, phone *string
	conflict     bool
}

func (f *fakeContacts) UpdateContact(_ context.Context, _ string, email, phone *string) error {
	if f.conflict {
		return core.ErrConflict
	}
	f.email, f.phone = email, phone
	return nil
}

type otpFixture struct {
	*accountFixture
	otps     *fakeOTPs
	deliver  *fakeDeliverer
	contacts *fakeContacts
}

func newOTPFixture(t *testing.T, requireOnChange bool) *otpFixture {
	t.Helper()
	f := newFixture(t)
	f.alice.Email = "alice@a.test"
	f.alice.Name = "Alice A"
	f.alice.Phone = "+6281234567890"
	now := f.now
	of := &otpFixture{otps: &fakeOTPs{}, deliver: &fakeDeliverer{}, contacts: &fakeContacts{}}
	af := &accountFixture{fixture: f, resets: &fakeResets{rows: map[string]*PasswordReset{}}, changes: &fakeChanges{}, notify: &fakeNotifier{}, clock: &now}
	acct, err := NewAccount(AccountDeps{
		Tx:      func(ctx context.Context, _ string, fn func(context.Context) error) error { return fn(ctx) },
		Tenants: fakeTenants{"tokoa": f.tenantA, "tokob": f.tenantB}, Users: f.users, Tokens: f.tokens,
		Resets: af.resets, Changes: af.changes, Hasher: f.hasher, Notifier: af.notify,
		OTPs: of.otps, OTPSender: of.deliver, RequireOTPOnChange: requireOnChange, Contacts: of.contacts,
		Limits: Limits{Attempts: 3, Window: time.Minute},
		Now:    func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	af.acct = acct
	of.accountFixture = af
	return of
}

func (o *otpFixture) ask(t *testing.T, channel string) {
	t.Helper()
	if err := o.acct.RequestOTP(context.Background(), OTPRequest{TenantCode: "tokoa", Identifier: "alice", Channel: channel, IP: "10.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	o.acct.Wait()
}

func (o *otpFixture) reset(code string) error {
	return o.acct.ResetWithOTP(context.Background(), OTPReset{TenantCode: "tokoa", Identifier: "alice", Code: code, NewPassword: newPassword, IP: "10.0.0.1"})
}

func TestOTP_ForgotPasswordByEmailAndWhatsApp(t *testing.T) {
	for _, tc := range []struct{ channel, dest string }{
		{ChannelEmail, "alice@a.test"},
		{ChannelWhatsApp, "+6281234567890"},
	} {
		t.Run(tc.channel, func(t *testing.T) {
			o := newOTPFixture(t, false)
			o.ask(t, tc.channel)
			n := o.deliver.last(t)
			if n.Channel != tc.channel || n.Destination != tc.dest || len(n.Code) != 6 || n.Purpose != PurposeForgot {
				t.Fatalf("notice = %+v", n)
			}
			for _, r := range o.otps.rows {
				if string(r.CodeHash) == n.Code {
					t.Fatal("the code must not be stored in the clear")
				}
			}
			if err := o.reset(n.Code); err != nil {
				t.Fatal(err)
			}
			if _, err := o.svc.Login(context.Background(), LoginInput{TenantCode: "tokoa", Username: "alice", Password: newPassword}); err != nil {
				t.Fatalf("login with the new password: %v", err)
			}
			if len(o.changes.rows) != 1 || o.changes.rows[0].Kind != ChangeReset {
				t.Fatalf("history = %+v", o.changes.rows)
			}
			if by := o.changes.rows[0].ChangedBy; by == nil || *by != o.alice.ID {
				t.Fatalf("the user who reset the password must be in changed_by: %+v", o.changes.rows[0])
			}
			if err := o.reset(n.Code); !errors.Is(err, ErrInvalidOTP) {
				t.Fatalf("a code works once: %v", err)
			}
		})
	}
}

func TestOTP_ResetWithTheCurrentPasswordIsRefused(t *testing.T) {
	for _, channel := range []string{ChannelEmail, ChannelWhatsApp} {
		t.Run(channel, func(t *testing.T) {
			o := newOTPFixture(t, false)
			o.ask(t, channel)
			n := o.deliver.last(t)
			err := o.acct.ResetWithOTP(context.Background(), OTPReset{TenantCode: "tokoa", Identifier: "alice", Code: n.Code, NewPassword: alicePassword, IP: "10.0.0.1"})
			if !errors.Is(err, ErrWeakPassword) {
				t.Fatalf("the current password as the new one: %v", err)
			}
			if len(o.changes.rows) != 0 {
				t.Fatalf("a refused reset must not be recorded: %+v", o.changes.rows)
			}
		})
	}
}

func TestOTP_RequestIsSilentForUnknownOrWithoutDestination(t *testing.T) {
	o := newOTPFixture(t, false)
	o.alice.Phone = ""
	if err := o.acct.RequestOTP(context.Background(), OTPRequest{TenantCode: "tokoa", Identifier: "alice", Channel: ChannelWhatsApp}); err != nil {
		t.Fatalf("no number: %v", err)
	}
	if err := o.acct.RequestOTP(context.Background(), OTPRequest{TenantCode: "tokoa", Identifier: "nobody", Channel: ChannelEmail}); err != nil {
		t.Fatalf("unknown user: %v", err)
	}
	if err := o.acct.RequestOTP(context.Background(), OTPRequest{TenantCode: "nope", Identifier: "alice", Channel: ChannelEmail}); err != nil {
		t.Fatalf("unknown tenant: %v", err)
	}
	o.acct.Wait()
	if len(o.deliver.sent) != 0 || len(o.otps.rows) != 0 {
		t.Fatal("nothing may be sent or stored")
	}
	if err := o.acct.RequestOTP(context.Background(), OTPRequest{TenantCode: "tokoa", Identifier: "alice", Channel: "sms"}); !errors.Is(err, ErrBadChannel) {
		t.Fatalf("bad channel: %v", err)
	}
}

func TestOTP_WrongCodesKillTheCode(t *testing.T) {
	o := newOTPFixture(t, false)
	o.ask(t, ChannelEmail)
	good := o.deliver.last(t).Code
	wrong := "000000"
	if good == wrong {
		wrong = "111111"
	}
	// the account limiter is off in this fixture, so only the attempts of the code count
	for i := 0; i < otpMaxAttempts; i++ {
		if err := o.reset(wrong); !errors.Is(err, ErrInvalidOTP) {
			t.Fatalf("try %d: %v", i, err)
		}
	}
	if err := o.reset(good); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("the right code after %d wrong tries must be refused: %v", otpMaxAttempts, err)
	}
}

func TestOTP_ExpiredAndReplaced(t *testing.T) {
	o := newOTPFixture(t, false)
	o.ask(t, ChannelEmail)
	first := o.deliver.last(t).Code
	o.ask(t, ChannelEmail)
	second := o.deliver.last(t).Code
	if first != second {
		if err := o.reset(first); !errors.Is(err, ErrInvalidOTP) {
			t.Fatalf("a new code replaces the older one: %v", err)
		}
	}
	*o.clock = o.clock.Add(11 * time.Minute)
	if err := o.reset(second); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("an expired code: %v", err)
	}
}

func TestOTP_ChangePasswordNeedsTheCodeWhenRequired(t *testing.T) {
	o := newOTPFixture(t, true)
	ctx := context.Background()
	who := Actor{UserID: o.alice.ID, TenantID: o.tenantA.ID, Level: auth.LevelTenant}
	in := ChangeInput{UserID: who.UserID, TenantID: who.TenantID, Level: who.Level, Current: alicePassword, New: newPassword, IP: "10.0.0.1"}

	if err := o.acct.ChangePassword(ctx, in); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("without a code: %v", err)
	}
	if err := o.acct.RequestChangeOTP(ctx, who, ChannelEmail, "10.0.0.1"); err != nil {
		t.Fatal(err)
	}
	o.acct.Wait()
	in.OTP = o.deliver.last(t).Code
	if err := o.acct.ChangePassword(ctx, in); err != nil {
		t.Fatal(err)
	}
	if len(o.changes.rows) != 1 || o.changes.rows[0].Kind != ChangeSelf {
		t.Fatalf("history = %+v", o.changes.rows)
	}
	o.alice.Phone = ""
	if err := o.acct.RequestChangeOTP(ctx, who, ChannelWhatsApp, ""); !errors.Is(err, ErrNoDestination) {
		t.Fatalf("no number: %v", err)
	}
}

func TestOTP_ChangePasswordWithoutRequirementIgnoresCodes(t *testing.T) {
	o := newOTPFixture(t, false)
	in := ChangeInput{UserID: o.alice.ID, TenantID: o.tenantA.ID, Level: auth.LevelTenant, Current: alicePassword, New: newPassword}
	if err := o.acct.ChangePassword(context.Background(), in); err != nil {
		t.Fatal(err)
	}
}

func TestOTP_ChangeContact(t *testing.T) {
	o := newOTPFixture(t, false)
	ctx := context.Background()
	who := Actor{UserID: o.alice.ID, TenantID: o.tenantA.ID, Level: auth.LevelTenant}

	if err := o.acct.RequestContactOTP(ctx, who, ChannelWhatsApp, "0812-9999-0000", ""); err != nil {
		t.Fatal(err)
	}
	o.acct.Wait()
	n := o.deliver.last(t)
	if n.Destination != "+6281299990000" || n.Purpose != PurposeContact {
		t.Fatalf("the code goes to the NEW number: %+v", n)
	}
	// a code for one number does not confirm another
	if err := o.acct.ChangeContact(ctx, who, ContactInput{Channel: ChannelWhatsApp, Contact: "0812-1111-2222", Code: n.Code}); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("other number: %v", err)
	}
	if err := o.acct.ChangeContact(ctx, who, ContactInput{Channel: ChannelWhatsApp, Contact: "+62 812 9999 0000", Code: n.Code}); err != nil {
		t.Fatal(err)
	}
	if o.contacts.phone == nil || *o.contacts.phone != "+6281299990000" || o.contacts.email != nil {
		t.Fatalf("contacts = %+v %+v", o.contacts.email, o.contacts.phone)
	}
	if len(o.changes.rows) != 1 || o.changes.rows[0].Kind != ChangePhone || o.changes.rows[0].UserID != o.alice.ID ||
		o.changes.rows[0].ChangedBy == nil || *o.changes.rows[0].ChangedBy != o.alice.ID {
		t.Fatalf("history of the number change = %+v", o.changes.rows)
	}

	// e-mail: normalized, and a taken address is a conflict
	if err := o.acct.RequestContactOTP(ctx, who, ChannelEmail, "New@A.test", ""); err != nil {
		t.Fatal(err)
	}
	o.acct.Wait()
	n = o.deliver.last(t)
	o.contacts.conflict = true
	if err := o.acct.ChangeContact(ctx, who, ContactInput{Channel: ChannelEmail, Contact: "new@a.test", Code: n.Code}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("taken address: %v", err)
	}
	if len(o.changes.rows) != 1 {
		t.Fatalf("a refused change must not be recorded: %+v", o.changes.rows)
	}
	o.contacts.conflict = false
	if err := o.acct.RequestContactOTP(ctx, who, ChannelEmail, "new@a.test", ""); err != nil {
		t.Fatal(err)
	}
	o.acct.Wait()
	n = o.deliver.last(t)
	if err := o.acct.ChangeContact(ctx, who, ContactInput{Channel: ChannelEmail, Contact: "new@a.test", Code: n.Code}); err != nil {
		t.Fatal(err)
	}
	if len(o.changes.rows) != 2 || o.changes.rows[1].Kind != ChangeEmail {
		t.Fatalf("history of the e-mail change = %+v", o.changes.rows)
	}
	for _, bad := range []struct{ ch, v string }{{ChannelEmail, "not an address"}, {ChannelWhatsApp, "12"}, {"sms", "x"}} {
		if err := o.acct.RequestContactOTP(ctx, who, bad.ch, bad.v, ""); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
	if err := o.acct.RequestContactOTP(ctx, Actor{UserID: "p", Level: auth.LevelPlatform}, ChannelEmail, "a@b.test", ""); !errors.Is(err, ErrBadContact) {
		t.Errorf("platform admins: %v", err)
	}
}

func TestOTP_OffWithoutDependencies(t *testing.T) {
	a := newAccountFixture(t, false)
	if err := a.acct.RequestOTP(context.Background(), OTPRequest{TenantCode: "tokoa", Identifier: "alice", Channel: ChannelEmail}); !errors.Is(err, ErrOTPOff) {
		t.Fatalf("err = %v", err)
	}
}
