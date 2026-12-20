package community

import (
	"sync"
	"time"
)

// Admission bounds what a deployment can spend on untrusted summons.
// See docs/sirens-echo-admission.md for the policy and its reasoning.

// admissionOutcome is the closed set of admission results. It doubles as a
// metric label, so it never carries member-supplied text.
type admissionOutcome string

const (
	admissionAccepted admissionOutcome = "accepted"
	admissionUser     admissionOutcome = "denied_user"
	admissionContext  admissionOutcome = "denied_context"
	admissionGlobal   admissionOutcome = "denied_global"
	// admissionBacklog is refused at admission, before the turn waits at all.
	admissionBacklog admissionOutcome = "denied_backlog"
	// admissionSlotWait was admitted and then gave up waiting for a slot. It
	// shares the metric and nothing else. See docs/sirens-echo-admission.md.
	admissionSlotWait admissionOutcome = "denied_slot_wait"
)

// denied reports whether the outcome rejected the summon.
func (o admissionOutcome) denied() bool { return o != admissionAccepted }

// RateLimit is one token bucket policy. Burst is the depth of the bucket and
// Every is the interval at which one token returns.
type RateLimit struct {
	Burst int
	Every time.Duration
}

// enabled reports whether the policy constrains anything. A zero policy is an
// explicit opt-out rather than a bucket that denies everything.
func (r RateLimit) enabled() bool { return r.Burst > 0 && r.Every > 0 }

// RateLimitPolicy is the full admission policy for one deployment.
type RateLimitPolicy struct {
	// PerUser bounds one Discord account or one authenticated HTTP caller.
	PerUser RateLimit
	// PerContext bounds one guild, one DM, or the HTTP transport, so one busy
	// guild cannot consume the deployment's whole budget.
	PerContext RateLimit
	// Global bounds the process across every context it serves.
	Global RateLimit
	// Message bounds posts and forwards into one channel, apart from turns.
	Message RateLimit
	// MaxPending bounds admitted turns, the pool plus the queue behind it.
	// Beyond it the runtime sheds. See docs/sirens-echo-admission.md.
	MaxPending int
	// NotifyEvery bounds how often one key learns it was limited. A reply per
	// denial would be its own spam vector.
	NotifyEvery time.Duration
}

// bucket is one key's token state. Tokens are tracked as a float so a slow
// refill interval still accrues partial credit between summons.
type bucket struct {
	tokens     float64
	lastRefill time.Time
	lastNotify time.Time
}

// rateLimiter applies a RateLimitPolicy across a capacity-bounded LRU, so
// rotating identities cannot grow process memory.
type rateLimiter struct {
	mu       sync.Mutex
	policy   RateLimitPolicy
	capacity int
	buckets  map[string]*bucket
	order    []string
	pending  int
	now      func() time.Time
}

func newRateLimiter(policy RateLimitPolicy, capacity int) *rateLimiter {
	if capacity <= 0 {
		capacity = defaultRateLimiterCapacity
	}
	return &rateLimiter{
		policy:   policy,
		capacity: capacity,
		buckets:  make(map[string]*bucket, capacity),
		order:    make([]string, 0, capacity),
		now:      time.Now,
	}
}

// RateLimitOverride tightens selected tiers for one context. A nil field keeps
// the deployment default for that tier.
type RateLimitOverride struct {
	PerUser    *RateLimit
	PerContext *RateLimit
}

// admissionRequest identifies the principal and context behind one summon.
type admissionRequest struct {
	// UserKey identifies the requesting account. Empty disables per-user
	// limiting for this summon.
	UserKey string
	// ContextKey identifies the guild, DM, or transport the summon arrived on.
	ContextKey string
	// Queued marks a request that takes an execution slot, so it counts
	// against MaxPending and must be released. Cheap gates leave it false.
	Queued bool
	// Override tightens selected tiers for this summon, from the access
	// policy's per-guild rate_limit.
	Override *RateLimitOverride
}

// admissionDecision is the limiter's verdict plus whether this caller should be
// told about a denial.
type admissionDecision struct {
	Outcome admissionOutcome
	// Notify is true only on the first denial for this key inside the policy's
	// NotifyEvery window.
	Notify bool
	// RetryAfter is how long until the exhausted bucket yields one token.
	RetryAfter time.Duration
}

// Admit consumes one token from every enabled bucket the request touches.
// Every bucket is checked before any is charged.
func (l *rateLimiter) Admit(request admissionRequest) admissionDecision {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	type candidate struct {
		key     string
		limit   RateLimit
		outcome admissionOutcome
	}
	perUser, perContext := l.policy.PerUser, l.policy.PerContext
	if request.Override != nil {
		if request.Override.PerUser != nil {
			perUser = *request.Override.PerUser
		}
		if request.Override.PerContext != nil {
			perContext = *request.Override.PerContext
		}
	}
	candidates := make([]candidate, 0, 3)
	if request.UserKey != "" {
		candidates = append(candidates, candidate{"user:" + request.UserKey, perUser, admissionUser})
	}
	if request.ContextKey != "" {
		candidates = append(candidates, candidate{"context:" + request.ContextKey, perContext, admissionContext})
	}
	candidates = append(candidates, candidate{globalBucketKey, l.policy.Global, admissionGlobal})

	charge := make([]*bucket, 0, len(candidates))
	for _, current := range candidates {
		if !current.limit.enabled() {
			continue
		}
		state := l.bucketFor(current.key, current.limit, now)
		if state.tokens < 1 {
			return l.denyLocked(state, current.limit, current.outcome, now)
		}
		charge = append(charge, state)
	}

	if request.Queued && l.policy.MaxPending > 0 && l.pending >= l.policy.MaxPending {
		// Keyed on the context so one guild's flood does not mute another
		// guild's cooldown notice.
		shed := RateLimit{Burst: 1, Every: time.Second}
		state := l.bucketFor("queue:"+request.ContextKey, shed, now)
		// Nothing else draws on this bucket, so an uncharged one always reads
		// full and the wait computes to zero. Charging it reports the real window.
		if state.tokens > 0 {
			state.tokens--
		}
		return l.denyLocked(state, shed, admissionBacklog, now)
	}

	for _, state := range charge {
		state.tokens--
	}
	if request.Queued {
		l.pending++
	}
	return admissionDecision{Outcome: admissionAccepted}
}

// Release returns one pending slot. Every accepted Admit owns exactly one.
func (l *rateLimiter) Release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pending > 0 {
		l.pending--
	}
}

// denyLocked builds a denial and decides whether this key is due a notice.
// The caller must hold l.mu.
func (l *rateLimiter) denyLocked(
	state *bucket,
	limit RateLimit,
	outcome admissionOutcome,
	now time.Time,
) admissionDecision {
	decision := admissionDecision{Outcome: outcome}
	if limit.enabled() {
		decision.RetryAfter = time.Duration((1 - state.tokens) * float64(limit.Every))
	}
	if l.policy.NotifyEvery <= 0 ||
		state.lastNotify.IsZero() ||
		now.Sub(state.lastNotify) >= l.policy.NotifyEvery {
		state.lastNotify = now
		decision.Notify = true
	}
	return decision
}

// globalBucketKey is one fixed key rather than a member of the rotating
// population the capacity bound exists to contain, so it never ages out.
const globalBucketKey = "global"

// track moves a key to the most-recently-used end, which is what makes the
// bound an LRU rather than a queue.
func (l *rateLimiter) track(key string) {
	if key == globalBucketKey {
		return
	}
	for index, existing := range l.order {
		if existing == key {
			l.order = append(l.order[:index], l.order[index+1:]...)
			break
		}
	}
	l.order = append(l.order, key)
}

// evictOldest drops the least recently used key. The global bucket is never
// tracked, so it cannot be chosen.
func (l *rateLimiter) evictOldest() {
	for len(l.order) > l.capacity {
		oldest := l.order[0]
		l.order = l.order[1:]
		delete(l.buckets, oldest)
	}
}

// bucketFor returns one key's refilled bucket, evicting the least recently
// used key at capacity. The caller must hold l.mu.
func (l *rateLimiter) bucketFor(key string, limit RateLimit, now time.Time) *bucket {
	state, exists := l.buckets[key]
	if !exists {
		state = &bucket{tokens: float64(limit.Burst), lastRefill: now}
		l.buckets[key] = state
		l.track(key)
		l.evictOldest()
		return state
	}
	// Recency, not insertion. An evicted bucket returns at full burst, so the
	// busiest key must not age out. See docs/sirens-echo-admission.md.
	l.track(key)
	if limit.enabled() && now.After(state.lastRefill) {
		refilled := now.Sub(state.lastRefill).Seconds() / limit.Every.Seconds()
		state.tokens += refilled
		if state.tokens > float64(limit.Burst) {
			state.tokens = float64(limit.Burst)
		}
		state.lastRefill = now
	}
	return state
}
