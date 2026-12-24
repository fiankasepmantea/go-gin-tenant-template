package tenant

import "time"

// DateLayout is how a calendar day is written (contract dates in the CLI and the operator API).
const DateLayout = "2006-01-02"

// LastDay is the last calendar day a tenant works: the end of the contract plus the grace days. ok is false when the
// contract has no end (the tenant never expires by itself).
func (t *Tenant) LastDay() (time.Time, bool) {
	if t.ContractEndsOn == nil {
		return time.Time{}, false
	}
	e := t.ContractEndsOn.UTC()
	return time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, t.GraceDays), true
}

// Expired reports whether the contract ran out and so did the grace days: the whole of the last day still counts.
func (t *Tenant) Expired(now time.Time) bool {
	last, ok := t.LastDay()
	return ok && !now.UTC().Before(last.AddDate(0, 0, 1))
}

// Usable reports whether people of the tenant may sign in: it is active and its contract has not run out. A tenant
// that is suspended by hand stays suspended, whatever the contract says.
func (t *Tenant) Usable(now time.Time) bool { return t.Status == StatusActive && !t.Expired(now) }

// DaysLeft is the number of whole days until the end of the contract (negative after it), or ok false when the
// contract has no end.
func (t *Tenant) DaysLeft(now time.Time) (int, bool) {
	if t.ContractEndsOn == nil {
		return 0, false
	}
	e := t.ContractEndsOn.UTC()
	end := time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, time.UTC)
	n := now.UTC()
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	return int(end.Sub(today).Hours() / 24), true
}
