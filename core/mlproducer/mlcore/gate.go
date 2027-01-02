package mlcore

// gate.go — the consent gate (spec §4, plan "Gate"; ml-producer-01MLPRD01
// WP03). Recording into the outbox and shipping a batch both require:
//
//  1. signed in, fleet-enrolled, a node id;
//  2. the hosted_inference capability;
//  3. /me/ml effective with a current notice ack (MeML.IsEffective);
//  4. the org not paused;
//  5. the org's typed exclusions compiled (WP05; spec §12 A-11): the same
//     /me/ml read hands the newest lists to the recorder (OnExclusions)
//     before the decision is stored, so an open gate never records
//     under older exclusions than the read that opened it. A list this
//     build cannot honour closes the gate. A new exclusions version also
//     purges the unsent outbox first (see "Purge on an exclusions change").
//
// WP05 removed WP03's dev-org-only guard: any org whose gate is open may
// record and ship, because its exclusions are now enforced on device.
//
// The Fleet calls live behind ConsentSource, implemented in core/rpc over
// core/fleet; this package stays fleet-free (check-no-fleet-imports.sh).
//
// Recording answers from a cached decision at most TTL (60 s) old,
// invalidated on every fleet session change, org pause change and
// capability change. Shipping re-reads everything before each batch.
// Any error closes the gate.
//
// Purge. A closure is either DEFINITIVE — Fleet said no (consent not
// effective, not entitled, an org this build may not ship for) — or
// TRANSIENT — we could not tell (a read error, enroll still pending at
// boot, capabilities not fetched yet, an access token awaiting refresh) or
// a hold that is explicitly not a withdrawal (a staff org pause: contract
// "Capability vs consent"). Sign-in, sign-out and node_removed purge
// through core/rpc's session-reset hook instead (records never cross a
// fleet session). Entering a definitive closure from any other state purges
// the unsent outbox once (spec §4: "Nothing recorded while gates are false
// is ever recovered"); a transient closure keeps it, so a flaky network or
// a slow boot enroll does not destroy consented data. The first decision
// after boot counts as "from another state": records left from a previous
// run whose consent has since been withdrawn are purged, never shipped.
//
// Purge on an exclusions change. The recorder applies a new exclusion set
// only to calls it handles after the set arrives; rows already in the
// unsent outbox were filtered under the lists in force when they were
// recorded. Under org-controlled ML a narrowing change bumps only
// exclusions_version (effective stays true, notice_version unchanged), and
// Fleet does not match exclusions at ingest, so the producer is the only
// enforcement point. So: when a successful /me/ml read (one whose lists
// compile) carries an exclusions version different from the last one this
// gate applied — either direction; the number is Fleet's and only
// compared for equality — the gate first hands the new set to the
// recorder (OnExclusions), then purges the unsent outbox once, and only
// then stores the decision. In that order a call handled under the old
// set is either already written (and purged) or re-checked against the
// new one (Recorder.excludedBy). A failed purge does not record the
// version as applied and closes the gate transiently
// (ReasonExclusionsPurgeFailed): nothing ships, and the next read retries
// the purge. The applied version is persisted through
// GateConfig.ExclusionsVersion so rows recorded under v1 before a
// shutdown are purged, not shipped, when the first read after restart
// serves v2. An unknown applied version — no store (nil), a store never
// written or unreadable (Load ok=false) — counts as a change: the first
// read after boot purges once. Rows an older build left may predate the
// current lists, and over-purging is the safe direction.
//
// Two in-flight races are closed outside the gate. The shipper captures
// the store's purge generation (mlstore.Store.PurgeGen) before ReadBatch
// and re-checks it before every send, so rows read before a purge are
// dropped unsent (ship.go; one in-flight request is the accepted residual
// window). The harness recorder commits, and makes each exclusion
// decision, under the same lock its Purge takes, so a write that passed
// the old lists cannot land after the purge (core/mlproducer/recorder.go,
// Recorder.mu). Another producer must give its own recorder the same
// property.

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Gate is the SHIP half of the consent gate (spec §4, §12 A-16). Recording()
// must be cheap and non-blocking — it is consulted on the tool-dispatch
// path; WP03's implementation answers from its ≤60 s cache. false means
// nothing enters the ship outbox (the local activity store, Config.Local,
// is written whatever it says). A nil Gate is closed.
type Gate interface {
	Recording() bool
}

// GateFunc adapts a func to Gate.
type GateFunc func() bool

// Recording implements Gate.
func (f GateFunc) Recording() bool { return f() }

// AIUsageGate is the per-kind (ship-outbox) half of the gate: a Gate that
// also implements it may answer AIUsageAllowed() true, and only then do
// the Rev2Kinds (record.go) enter the ship outbox. A Gate that does not
// implement it never queues them (fail closed). Same contract as Recording: cheap, no I/O.
// *ConsentGate implements it.
type AIUsageGate interface {
	AIUsageAllowed() bool
}

// KindGateFunc adapts two funcs to a Gate that is also an AIUsageGate.
// A nil func answers false.
type KindGateFunc struct {
	Record  func() bool
	AIUsage func() bool
}

// Recording implements Gate.
func (f KindGateFunc) Recording() bool { return f.Record != nil && f.Record() }

// AIUsageAllowed implements AIUsageGate.
func (f KindGateFunc) AIUsageAllowed() bool { return f.AIUsage != nil && f.AIUsage() }

// Identity is who the producer would ship as.
type Identity struct {
	// SignedIn: a live fleet session (tokens present and not dead).
	SignedIn bool
	// Enrolled: this session completed an enroll.
	Enrolled bool
	// ResourceOrgID is the access token's resource-owner org claim —
	// kameas.org.id on the wire (Fleet 401s any other value).
	ResourceOrgID string
	// NodeID is the enrolled node id — kameas.node.id on the wire.
	NodeID string
}

// CapabilityState is the capability-poll half of the gate.
type CapabilityState struct {
	HostedInference bool
	// Paused: a staff org pause (a hold, not a withdrawal).
	Paused bool
}

// ErrCapabilitiesUnknown is what a ConsentSource returns when it has no
// fresh capability snapshot yet (boot before the first poll, or a stale
// cache): a transient closure, never a purge.
var ErrCapabilitiesUnknown = errors.New("mlproducer: capabilities not known yet")

// ConsentSource is the gate's view of Fleet. core/rpc implements it over
// core/fleet. Every method may do I/O; the gate never calls them on the
// tool-dispatch path.
type ConsentSource interface {
	Identity(ctx context.Context) (Identity, error)
	Capabilities(ctx context.Context) (CapabilityState, error)
	// MLConsent reads GET /api/v1/me/ml FRESH and returns
	// MeML.IsEffective() (effective AND a current notice ack) together
	// with the org's typed exclusions from the SAME read. A body whose
	// exclusions are malformed is an error (fail closed).
	MLConsent(ctx context.Context) (MLConsent, error)
}

// MLConsent is one /me/ml read, reduced to what the producer acts on.
type MLConsent struct {
	Effective bool
	// AIUsageAllowed is Fleet's derived ai_usage_allowed folded with
	// Effective (absent on the wire = false): the org has instructed
	// collection of AI-usage metadata and this member may ship it. It
	// gates the Rev2Kinds (record.go) only; every other kind follows
	// Effective alone.
	AIUsageAllowed bool
	Exclusions     Exclusions
}

// Gate closure reasons (Decision.Reason, and the shipping status's stop
// reason).
const (
	ReasonSignedOut        = "signed_out"
	ReasonNotEnrolled      = "not_enrolled"
	ReasonNoNodeID         = "no_node_id"
	ReasonNoOrgClaim       = "no_org_claim"
	ReasonCapsUnknown      = "capabilities_unknown"
	ReasonOrgPaused        = "org_paused"
	ReasonNotEntitled      = "not_entitled"
	ReasonNotEffective     = "ml_not_effective"
	ReasonConsentReadError = "consent_read_failed"
	// ReasonExclusionsInvalid: /me/ml carried an exclusion this build
	// cannot compile. Transient (no purge): nothing records until Fleet
	// serves lists the harness can honour.
	ReasonExclusionsInvalid = "exclusions_invalid"
	// ReasonExclusionsPurgeFailed: /me/ml served a new exclusions version
	// and purging the outbox recorded under the previous one failed.
	// Transient: nothing ships, and the next read retries the purge.
	ReasonExclusionsPurgeFailed = "exclusions_purge_failed"
)

// ExclusionsVersionStore persists the exclusions version the gate last
// applied (purged for), so the purge-on-change rule survives a restart.
// Load's ok is false when nothing was ever saved (or what was saved cannot
// be read): the gate then records the first version it sees without
// purging. Both are called under the gate's lock, at most once per /me/ml
// read; they must not call back into the gate.
type ExclusionsVersionStore interface {
	Load() (v int, ok bool)
	Save(v int) error
}

// Decision is one evaluation of the gate.
type Decision struct {
	Open bool
	// Reason is why the gate is closed ("" when open).
	Reason string
	// Definitive: Fleet said no (see the package comment); entering a
	// definitive closure purges.
	Definitive bool
	// ResourceOrgID / NodeID are what a batch shipped under this decision
	// carries (set only when Open).
	ResourceOrgID string
	NodeID        string
	// AIUsageAllowed: the Rev2Kinds (agent.turn) may be recorded and
	// shipped under this decision. Only ever true when Open.
	AIUsageAllowed bool
	// At is when the decision was made.
	At  time.Time
	gen uint64
}

// GateConfig wires a ConsentGate.
type GateConfig struct {
	// Source reads Fleet. Required; nil keeps the gate closed.
	Source ConsentSource
	// TTL bounds how old a decision Recording may answer from. 0 = 60 s.
	TTL time.Duration
	// ReadTimeout bounds one evaluation. 0 = 20 s.
	ReadTimeout time.Duration
	// Now is the clock (tests). nil = time.Now.
	Now func() time.Time
	// Purge wipes the outbox (Recorder.Purge). Called on entering a
	// definitive closure.
	Purge func(ctx context.Context) error
	// OnChange is told when the decision's Open or Reason changes. Called
	// outside the gate's locks, on the evaluating goroutine; it must not
	// block on the shipper (core/rpc hands it to a goroutine).
	OnChange func(Decision)
	// OnExclusions receives the newest compiled exclusions after every
	// successful /me/ml read, before the decision is stored
	// (Recorder.SetExclusions). Must not block.
	OnExclusions func(*ExclusionSet)
	// ExclusionsVersion persists the last applied exclusions version (see
	// the package comment's purge-on-change rule). nil = in memory only:
	// the first read after every boot purges once.
	ExclusionsVersion ExclusionsVersionStore
	// HomeDir expands `~` in path globs; "" = the user's home directory.
	HomeDir string
}

// DefaultGateTTL is the recording cache's maximum age (spec §4).
const DefaultGateTTL = 60 * time.Second

// ConsentGate is the real Gate. Recording() is cheap and never does I/O.
type ConsentGate struct {
	cfg GateConfig

	snap       atomic.Pointer[Decision]
	gen        atomic.Uint64
	refreshing atomic.Bool
	// rekick: a kick arrived while a background refresh was already in
	// flight. That refresh may have read Fleet BEFORE the change that
	// prompted the kick (an enroll landing mid-read), so the refresher
	// runs once more instead of dropping the request.
	rekick atomic.Bool

	// mu serialises evaluations and the purge transition.
	mu sync.Mutex
	// purged: the current definitive closure has already purged.
	purged bool
	// exclLoaded: exclVersion/exclKnown have been seeded from
	// cfg.ExclusionsVersion. exclKnown: exclVersion is the exclusions
	// version the outbox was last purged for (or first recorded at).
	exclLoaded  bool
	exclKnown   bool
	exclVersion int

	lifeMu sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

var _ Gate = (*ConsentGate)(nil)

// NewConsentGate returns a closed gate; nothing is read until Refresh,
// Shipping, Invalidate, Start or the first Recording call.
func NewConsentGate(cfg GateConfig) *ConsentGate {
	if cfg.TTL <= 0 {
		cfg.TTL = DefaultGateTTL
	}
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = 20 * time.Second
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &ConsentGate{cfg: cfg}
}

// Recording implements Gate: the last decision, if it is open, at most TTL
// old and not invalidated since. Otherwise false — and a background
// re-read is started, so the gate converges without anyone waiting on it.
func (g *ConsentGate) Recording() bool {
	if g == nil {
		return false
	}
	d := g.snap.Load()
	if d == nil || d.gen != g.gen.Load() || g.cfg.Now().Sub(d.At) > g.cfg.TTL {
		g.kick()
		return false
	}
	return d.Open
}

// AIUsageAllowed implements AIUsageGate: Recording's answer (same cache,
// same freshness rule) AND the cached decision's AIUsageAllowed. It never
// does I/O and never starts a re-read (Recording, consulted first, does).
// A flip of ai_usage_allowed alone does not notify OnChange; it takes
// effect at the next read (≤ TTL) and, at ship time, on the shipper's
// fresh read.
func (g *ConsentGate) AIUsageAllowed() bool {
	if g == nil {
		return false
	}
	d := g.snap.Load()
	if d == nil || d.gen != g.gen.Load() || g.cfg.Now().Sub(d.At) > g.cfg.TTL {
		return false
	}
	return d.Open && d.AIUsageAllowed
}

// Last returns the most recent decision (zero = never evaluated: closed).
func (g *ConsentGate) Last() Decision {
	if g == nil {
		return Decision{}
	}
	if d := g.snap.Load(); d != nil {
		return *d
	}
	return Decision{}
}

// Invalidate drops the cached decision (a fleet session change, an org
// pause change, a capability change) and re-reads in the background.
// Recording answers false until the re-read lands.
func (g *ConsentGate) Invalidate() {
	if g == nil {
		return
	}
	g.gen.Add(1)
	g.kick()
}

func (g *ConsentGate) kick() {
	g.rekick.Store(true)
	if !g.refreshing.CompareAndSwap(false, true) {
		// The in-flight refresher sees rekick and goes again.
		return
	}
	go func() {
		for {
			for g.rekick.Swap(false) {
				g.Refresh(context.Background())
			}
			g.refreshing.Store(false)
			// A kick that landed between the last Swap and the Store above
			// found refreshing still true and returned; pick it up here.
			if !g.rekick.Load() || !g.refreshing.CompareAndSwap(false, true) {
				return
			}
		}
	}()
}

// Refresh evaluates the gate now (fresh reads) and returns the decision.
func (g *ConsentGate) Refresh(ctx context.Context) Decision {
	if g == nil {
		return Decision{}
	}
	g.mu.Lock()
	gen := g.gen.Load()
	rctx, cancel := context.WithTimeout(ctx, g.cfg.ReadTimeout)
	d := g.evaluate(rctx)
	cancel()
	d.gen = gen
	prev, changed := g.applyLocked(ctx, d)
	g.mu.Unlock()
	g.notify(prev, d, changed)
	return d
}

// Shipping is the shipper's per-batch check: always a fresh read.
func (g *ConsentGate) Shipping(ctx context.Context) Decision { return g.Refresh(ctx) }

// NotEffective records Fleet's 403 ml_not_effective: a definitive closure
// (purge), without waiting for the next read. The next Refresh re-reads
// /me/ml as the contract asks.
func (g *ConsentGate) NotEffective(ctx context.Context) {
	if g == nil {
		return
	}
	g.mu.Lock()
	d := Decision{Reason: ReasonNotEffective, Definitive: true, gen: g.gen.Load()}
	prev, changed := g.applyLocked(ctx, d)
	g.mu.Unlock()
	g.notify(prev, d, changed)
}

// applyLocked stamps and stores d, purging on entry into a definitive
// closure. Caller holds g.mu.
func (g *ConsentGate) applyLocked(ctx context.Context, d Decision) (Decision, bool) {
	if d.At.IsZero() {
		d.At = g.cfg.Now()
	}
	var prev Decision
	hadPrev := false
	if p := g.snap.Load(); p != nil {
		prev, hadPrev = *p, true
	}
	switch {
	case d.Open:
		g.purged = false
	case d.Definitive && !g.purged:
		g.purged = true
		if g.cfg.Purge != nil {
			if err := g.cfg.Purge(context.WithoutCancel(ctx)); err != nil {
				// Not fatal: the gate stays closed (nothing ships), and the
				// next definitive transition tries again.
				g.purged = false
				log().Warn("mlproducer.gate.purge_failed", "reason", d.Reason, "err", err.Error())
			} else {
				log().Info("mlproducer.gate.purged", "reason", d.Reason)
			}
		}
	}
	dd := d
	g.snap.Store(&dd)
	changed := !hadPrev || prev.Open != d.Open || prev.Reason != d.Reason
	return prev, changed
}

func (g *ConsentGate) notify(prev, d Decision, changed bool) {
	if !changed {
		return
	}
	log().Info("mlproducer.gate.changed", "open", d.Open, "reason", d.Reason, "was_open", prev.Open)
	if g.cfg.OnChange != nil {
		g.cfg.OnChange(d)
	}
}

// evaluate runs the checks in order; the first failure decides.
func (g *ConsentGate) evaluate(ctx context.Context) Decision {
	src := g.cfg.Source
	if src == nil {
		return Decision{Reason: ReasonSignedOut}
	}
	id, err := src.Identity(ctx)
	if err != nil {
		return Decision{Reason: ReasonConsentReadError}
	}
	switch {
	case !id.SignedIn:
		// Not definitive: SignedIn is also false while an access token
		// awaits refresh. Sign-out itself purges through the session-reset
		// hook core/rpc registers, not through this read.
		return Decision{Reason: ReasonSignedOut}
	case !id.Enrolled:
		return Decision{Reason: ReasonNotEnrolled}
	case id.NodeID == "":
		return Decision{Reason: ReasonNoNodeID}
	case id.ResourceOrgID == "":
		return Decision{Reason: ReasonNoOrgClaim}
	}
	caps, err := src.Capabilities(ctx)
	if err != nil {
		return Decision{Reason: ReasonCapsUnknown}
	}
	// A pause is checked before entitlement and /me/ml: Fleet forces
	// effective=false while paused, and a pause is not a withdrawal.
	if caps.Paused {
		return Decision{Reason: ReasonOrgPaused}
	}
	if !caps.HostedInference {
		return Decision{Reason: ReasonNotEntitled, Definitive: true}
	}
	consent, err := src.MLConsent(ctx)
	if err != nil {
		return Decision{Reason: ReasonConsentReadError}
	}
	// The newest exclusions apply immediately, whatever the decision
	// (contract "Typed exclusions": re-read /me/ml and apply the current
	// lists). A broadening change may also bump notice_version server
	// side (effective false below until the member re-acks), but under
	// org-controlled ML a narrowing change bumps only exclusions_version
	// with effective still true — hence the purge-on-change below.
	set, err := CompileExclusions(consent.Exclusions, g.cfg.HomeDir)
	if err != nil {
		log().Warn("mlproducer.gate.exclusions_invalid", "version", consent.Exclusions.Version)
		return Decision{Reason: ReasonExclusionsInvalid}
	}
	if g.cfg.OnExclusions != nil {
		g.cfg.OnExclusions(set)
	}
	// After OnExclusions, before the decision is stored: see the package
	// comment's purge-on-change rule.
	if !g.applyExclusionsVersionLocked(ctx, consent.Exclusions.Version) {
		return Decision{Reason: ReasonExclusionsPurgeFailed}
	}
	if !consent.Effective {
		return Decision{Reason: ReasonNotEffective, Definitive: true}
	}
	return Decision{Open: true, ResourceOrgID: id.ResourceOrgID, NodeID: id.NodeID,
		AIUsageAllowed: consent.Effective && consent.AIUsageAllowed}
}

// applyExclusionsVersionLocked enforces the purge-on-change rule for the
// exclusions version v of a successful /me/ml read. It reports false only
// when a purge was needed and failed (v is then NOT recorded as applied,
// so the next read retries). Caller holds g.mu.
func (g *ConsentGate) applyExclusionsVersionLocked(ctx context.Context, v int) bool {
	if !g.exclLoaded {
		g.exclLoaded = true
		if st := g.cfg.ExclusionsVersion; st != nil {
			g.exclVersion, g.exclKnown = st.Load()
		}
	}
	if g.exclKnown && g.exclVersion == v {
		return true
	}
	{
		// An unknown applied version (no store, a store never written, a
		// corrupt marker, a first Save that failed) counts as a change:
		// rows left from before — an upgrade from a build that never
		// recorded the version — may predate the current lists, and
		// over-purging is the safe direction.
		old := g.exclVersion
		if !g.exclKnown {
			old = -1
		}
		if g.cfg.Purge != nil {
			if err := g.cfg.Purge(context.WithoutCancel(ctx)); err != nil {
				log().Warn("mlproducer.gate.exclusions_purge_failed", "old_version", old, "new_version", v, "err", err.Error())
				return false
			}
		}
		log().Info("mlproducer.gate.exclusions_changed_purged", "old_version", old, "new_version", v)
	}
	g.exclVersion, g.exclKnown = v, true
	if st := g.cfg.ExclusionsVersion; st != nil {
		if err := st.Save(v); err != nil {
			// Kept in memory: this process will not purge again for v. A
			// restart then reads an older saved version, or none, and
			// purges once more — over-purging, never a leak.
			log().Warn("mlproducer.gate.exclusions_version_save_failed", "version", v, "err", err.Error())
		}
	}
	return true
}

// Start runs the background refresher: a re-read every 5/6 of the TTL, so
// an open gate never ages out under an active session. Idempotent. Stop
// ends it.
func (g *ConsentGate) Start(ctx context.Context) {
	if g == nil {
		return
	}
	g.lifeMu.Lock()
	defer g.lifeMu.Unlock()
	if g.cancel != nil {
		return
	}
	lctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	g.cancel, g.done = cancel, done
	every := g.cfg.TTL * 5 / 6
	go func() {
		defer close(done)
		t := time.NewTicker(every)
		defer t.Stop()
		g.Refresh(lctx)
		for {
			select {
			case <-lctx.Done():
				return
			case <-t.C:
				g.Refresh(lctx)
			}
		}
	}()
}

// Stop ends the refresher and waits for it.
func (g *ConsentGate) Stop() {
	if g == nil {
		return
	}
	g.lifeMu.Lock()
	cancel, done := g.cancel, g.done
	g.cancel, g.done = nil, nil
	g.lifeMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}
