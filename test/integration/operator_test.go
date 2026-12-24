//go:build integration

package integration

import (
	"context"
	"errors"
	"testing"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/operator"
	"github.com/fiankasepmantea/go-gin-tenant-template/internal/modules/session"
)

func TestOperator_ContractLifecycle(t *testing.T) {
	a := setupAuth(t)
	a.seed(t)
	ctx := context.Background()
	ops := a.prov.Operator()
	in := session.LoginInput{TenantCode: "tokoa", Username: "alice", Password: "password-of-alice-a"}
	str := func(s string) *string { return &s }
	num := func(n int) *int { return &n }

	// Bad input is refused and nothing changes.
	for name, c := range map[string]operator.ContractInput{
		"bad date":        {EndsOn: str("31-12-2020")},
		"ends before":     {StartsOn: str("2020-02-01"), EndsOn: str("2020-01-01")},
		"grace too long":  {GraceDays: num(operator.MaxGraceDays + 1)},
		"negative grace":  {GraceDays: num(-1)},
		"negative amount": {Amount: func() *int64 { n := int64(-1); return &n }()},
	} {
		if _, err := ops.SetContract(ctx, "tokoa", c); !errors.Is(err, operator.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := ops.SetContract(ctx, "ghost", operator.ContractInput{}); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("unknown tenant: %v", err)
	}

	// A contract that ended long ago: login says so (right credentials only), then enforce suspends and revokes.
	amount := int64(1_500_000_000)
	if _, err := ops.SetContract(ctx, "tokoa", operator.ContractInput{
		Amount: &amount, StartsOn: str("2020-01-01"), EndsOn: str("2020-12-31"), GraceDays: num(7), Note: str("invoice 1"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.svc.Login(ctx, in); !errors.Is(err, session.ErrTenantSuspended) {
		t.Fatalf("login after the contract ended: %v", err)
	}
	bad := in
	bad.Password = "wrong-password-xx"
	if _, err := a.svc.Login(ctx, bad); !errors.Is(err, session.ErrInvalidCredentials) {
		t.Errorf("wrong password must not reveal the state of the tenant: %v", err)
	}
	if _, err := a.svc.Login(ctx, session.LoginInput{TenantCode: "tokob", Username: "alice", Password: "password-of-alice-b"}); err != nil {
		t.Fatalf("a tenant without a contract end never expires: %v", err)
	}

	done, err := ops.Enforce(ctx)
	if err != nil || len(done) != 1 || done[0] != "tokoa" {
		t.Fatalf("Enforce = %v, %v", done, err)
	}
	if again, err := ops.Enforce(ctx); err != nil || len(again) != 0 {
		t.Errorf("Enforce twice = %v, %v", again, err)
	}
	if n := a.count(t, "SELECT count(*) FROM tenants WHERE code = 'tokoa' AND status = 'suspended' AND suspended_reason = ? AND suspended_at IS NOT NULL", operator.ReasonContract); n != 1 {
		t.Errorf("suspended rows = %d", n)
	}

	// The operator lists it first, as overdue.
	vs, err := ops.List(ctx)
	if err != nil || len(vs) < 2 || vs[0].Code != "tokoa" || !vs[0].Overdue {
		t.Fatalf("List = %+v, %v", vs, err)
	}

	// Payment received: a new end date and resume.
	if _, err := ops.SetContract(ctx, "tokoa", operator.ContractInput{EndsOn: str("2099-12-31")}); err != nil {
		t.Fatal(err)
	}
	if err := ops.Resume(ctx, "tokoa"); err != nil {
		t.Fatal(err)
	}
	if n := a.count(t, "SELECT count(*) FROM tenants WHERE code = 'tokoa' AND status = 'active' AND suspended_at IS NULL AND suspended_reason IS NULL"); n != 1 {
		t.Errorf("resumed rows = %d", n)
	}
	if _, err := a.svc.Login(ctx, in); err != nil {
		t.Errorf("login after resume: %v", err)
	}
	due, err := ops.Due(ctx, 100000)
	if err != nil || len(due) != 1 || due[0].Code != "tokoa" {
		t.Errorf("Due = %+v, %v", due, err)
	}
}
