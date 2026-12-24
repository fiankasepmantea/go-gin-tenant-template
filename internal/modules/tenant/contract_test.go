package tenant

import (
	"testing"
	"time"
)

func day(s string) *time.Time {
	t, err := time.Parse(DateLayout, s)
	if err != nil {
		panic(err)
	}
	return &t
}

func TestTenant_Expired(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tc := range []struct {
		name   string
		t      Tenant
		now    string
		expire bool
		usable bool
		left   int
	}{
		{"no end date", Tenant{Status: StatusActive}, "2030-01-01T00:00:00Z", false, true, 0},
		{"before the end", Tenant{Status: StatusActive, ContractEndsOn: day("2026-12-31"), GraceDays: 7}, "2026-12-30T10:00:00Z", false, true, 1},
		{"on the end day", Tenant{Status: StatusActive, ContractEndsOn: day("2026-12-31"), GraceDays: 7}, "2026-12-31T23:59:59Z", false, true, 0},
		{"in the grace days", Tenant{Status: StatusActive, ContractEndsOn: day("2026-12-31"), GraceDays: 7}, "2027-01-07T23:59:59Z", false, true, -7},
		{"the first second after the grace days", Tenant{Status: StatusActive, ContractEndsOn: day("2026-12-31"), GraceDays: 7}, "2027-01-08T00:00:00Z", true, false, -8},
		{"no grace days", Tenant{Status: StatusActive, ContractEndsOn: day("2026-12-31")}, "2027-01-01T00:00:00Z", true, false, -1},
		{"suspended by hand with a valid contract", Tenant{Status: StatusSuspended, ContractEndsOn: day("2027-01-01")}, "2026-12-30T00:00:00Z", false, false, 2},
	} {
		now := at(tc.now)
		if got := tc.t.Expired(now); got != tc.expire {
			t.Errorf("%s: Expired = %v, want %v", tc.name, got, tc.expire)
		}
		if got := tc.t.Usable(now); got != tc.usable {
			t.Errorf("%s: Usable = %v, want %v", tc.name, got, tc.usable)
		}
		if left, ok := tc.t.DaysLeft(now); ok && left != tc.left {
			t.Errorf("%s: DaysLeft = %d, want %d", tc.name, left, tc.left)
		}
	}
}
