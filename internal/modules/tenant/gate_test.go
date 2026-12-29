package tenant

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/core"
)

type fakeReader struct {
	t     *Tenant
	err   error
	calls int
}

func (f *fakeReader) GetByID(context.Context, string) (*Tenant, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	cp := *f.t
	return &cp, nil
}

func TestGate_Usable(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	reason := "contract ended"
	for _, tc := range []struct {
		name string
		t    Tenant
		want bool
	}{
		{"active without contract end", Tenant{Status: StatusActive}, true},
		{"active inside the contract", Tenant{Status: StatusActive, ContractEndsOn: day("2027-12-31"), GraceDays: 7}, true},
		{"active but contract and grace ran out", Tenant{Status: StatusActive, ContractEndsOn: day("2026-12-01"), GraceDays: 7}, false},
		{"suspended by the contract", Tenant{Status: StatusSuspended, SuspendedReason: &reason}, false},
		{"suspended by hand, contract fine", Tenant{Status: StatusSuspended, ContractEndsOn: day("2027-12-31")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := NewGate(&fakeReader{t: &tc.t}, func() time.Time { return now })
			got, err := g.Usable(context.Background(), "t1")
			if err != nil || got != tc.want {
				t.Fatalf("Usable = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestGate_CachesAndForgets(t *testing.T) {
	r := &fakeReader{t: &Tenant{Status: StatusActive}}
	g := NewGate(r, nil)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if ok, err := g.Usable(ctx, "t1"); err != nil || !ok {
			t.Fatalf("Usable = %v, %v", ok, err)
		}
	}
	if r.calls != 1 {
		t.Fatalf("the tenant must be read once while cached, read %d times", r.calls)
	}
	r.t = &Tenant{Status: StatusSuspended}
	g.Forget("t1")
	if ok, err := g.Usable(ctx, "t1"); err != nil || ok {
		t.Fatalf("after Forget the suspension must be seen: %v, %v", ok, err)
	}
}

func TestGate_Errors(t *testing.T) {
	g := NewGate(&fakeReader{err: core.ErrNotFound}, nil)
	ok, err := g.Usable(context.Background(), "gone")
	if ok || !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("Usable = %v, %v; want false and ErrNotFound", ok, err)
	}
}
