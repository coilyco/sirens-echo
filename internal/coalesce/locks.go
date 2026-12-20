package coalesce

import "sync"

// tenantLanes gives one writer per tenant without a worker ever waiting for
// one. A global lock would undo the workers the arithmetic needs.
type tenantLanes struct {
	mu   sync.Mutex
	room *sync.Cond
	// A key is present while a worker holds that tenant, its value what arrived
	// meanwhile. Deleted once drained, so the map does not grow with members.
	held     map[string][]Batch
	deferred int
	limit    int
}

func newTenantLanes(limit int) *tenantLanes {
	lanes := &tenantLanes{held: make(map[string][]Batch), limit: limit}
	lanes.room = sync.NewCond(&lanes.mu)
	return lanes
}

// admit reports whether this batch needs a worker, queueing it when its tenant
// is held. At the limit it blocks, so backpressure reaches the ask queue.
func (t *tenantLanes) admit(batch Batch) bool {
	key := batch.Tenant.Key()
	t.mu.Lock()
	defer t.mu.Unlock()
	for {
		queued, busy := t.held[key]
		if !busy {
			t.held[key] = nil
			return true
		}
		if t.deferred < t.limit {
			t.held[key] = append(queued, batch)
			t.deferred++
			return false
		}
		t.room.Wait()
	}
}

// next hands the holder its tenant's oldest queued batch, or releases the
// tenant when nothing is queued.
func (t *tenantLanes) next(key string) (Batch, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	// Only the one dispatcher ever waits.
	defer t.room.Signal()
	queued := t.held[key]
	if len(queued) == 0 {
		delete(t.held, key)
		return Batch{}, false
	}
	t.held[key] = queued[1:]
	t.deferred--
	return queued[0], true
}

// tracked reports how many tenants are held, which is what proves the map does
// not grow with the membership.
func (t *tenantLanes) tracked() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.held)
}
