package tenant

import (
	"context"
	"fmt"
	"time"

	"github.com/fiankasepmantea/go-gin-tenant-template/internal/platform/ttlcache"
)

// gateTTL is how long a tenant is remembered by the Gate. A suspension is seen by every request after at most this
// long (the same process that suspends calls Forget and is seen at once).
const gateTTL = 5 * time.Second

// Reader reads a tenant by id. *Repository implements it.
type Reader interface {
	GetByID(ctx context.Context, id string) (*Tenant, error)
}

// Gate answers, for every request of a signed-in user, whether the tenant of the user may still be used: it is active
// and its contract (with the grace days) has not run out. Logging in already checks this; the Gate makes a
// suspension count for the access tokens that are already out, so a suspended tenant stops at once and not when
// those tokens expire.
type Gate struct {
	repo  Reader
	now   func() time.Time
	cache *ttlcache.Cache[string, *Tenant]
}

// NewGate creates the Gate. now may be nil (time.Now).
func NewGate(r Reader, now func() time.Time) *Gate {
	if now == nil {
		now = time.Now
	}
	return &Gate{repo: r, now: now, cache: ttlcache.New[string, *Tenant](gateTTL, 4096)}
}

// Usable reports whether the tenant may be used now. An unknown tenant is an error (core.ErrNotFound).
func (g *Gate) Usable(ctx context.Context, tenantID string) (bool, error) {
	t, ok := g.cache.Get(tenantID)
	if !ok {
		var err error
		t, err = g.repo.GetByID(ctx, tenantID)
		if err != nil {
			return false, fmt.Errorf("tenants: read the tenant for the gate: %w", err)
		}
		g.cache.Set(tenantID, t)
	}
	return t.Usable(g.now()), nil
}

// Forget drops a tenant from the cache, so the next request reads it again (after a suspend, resume or contract
// change made by this process).
func (g *Gate) Forget(tenantID string) { g.cache.Delete(tenantID) }
