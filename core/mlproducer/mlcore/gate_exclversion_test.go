package mlcore

// gate_exclversion_test.go — the purge-on-change rule for the org's
// exclusions version (gate.go, "Purge on an exclusions change"), driven
// through the real ConsentGate with a fake ConsentSource. Internal to
// mlcore so the planted violation can disable the rule without a
// production knob.

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

type versionSource struct {
	mu      sync.Mutex
	version int
	eff     bool
}

func newVersionSource(v int) *versionSource { return &versionSource{version: v, eff: true} }

func (s *versionSource) setVersion(v int) { s.mu.Lock(); s.version = v; s.mu.Unlock() }

func (s *versionSource) Identity(context.Context) (Identity, error) {
	return Identity{SignedIn: true, Enrolled: true, ResourceOrgID: "ORG1", NodeID: "NODE1"}, nil
}

func (s *versionSource) Capabilities(context.Context) (CapabilityState, error) {
	return CapabilityState{HostedInference: true}, nil
}

func (s *versionSource) MLConsent(context.Context) (MLConsent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return MLConsent{Effective: s.eff, Exclusions: Exclusions{Version: s.version}}, nil
}

// purgeRecorder counts purges and records whether the gate's stored
// decision was open at the moment each purge ran.
type purgeRecorder struct {
	mu          sync.Mutex
	n           int
	fail        bool
	openAtPurge []bool
	gate        *ConsentGate
}

func (p *purgeRecorder) purge(context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail {
		return errors.New("disk full")
	}
	p.n++
	if p.gate != nil {
		// Last() is a lock-free snapshot read; the purge runs under g.mu.
		p.openAtPurge = append(p.openAtPurge, p.gate.Last().Open)
	}
	return nil
}

func (p *purgeRecorder) count() int { p.mu.Lock(); defer p.mu.Unlock(); return p.n }
func (p *purgeRecorder) setFail(b bool) {
	p.mu.Lock()
	p.fail = b
	p.mu.Unlock()
}

type memVersionStore struct {
	mu    sync.Mutex
	v     int
	ok    bool
	saves int
}

func (m *memVersionStore) Load() (int, bool) { m.mu.Lock(); defer m.mu.Unlock(); return m.v, m.ok }
func (m *memVersionStore) Save(v int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.v, m.ok = v, true
	m.saves++
	return nil
}

// refresher is the gate under test: the real gate, or a mutant.
type refresher interface {
	Refresh(ctx context.Context) Decision
}

// forgetfulGate is the planted violation: a gate that never remembers the
// exclusions version it applied, so the purge-on-change rule can never
// fire (each read looks like the first one after a store-less boot).
type forgetfulGate struct{ *ConsentGate }

func (g forgetfulGate) Refresh(ctx context.Context) Decision {
	g.mu.Lock()
	g.exclKnown, g.exclLoaded = false, true
	g.mu.Unlock()
	return g.ConsentGate.Refresh(ctx)
}

// bumpViolations drives an open gate through a same-version read and a
// version bump with effective=true, and returns what the purge-on-change
// rule got wrong.
func bumpViolations(wrap func(*ConsentGate) refresher) []string {
	ctx := context.Background()
	src := newVersionSource(1)
	p := &purgeRecorder{}
	g := NewConsentGate(GateConfig{Source: src, Purge: p.purge})
	p.gate = g
	r := wrap(g)
	var bad []string
	if d := r.Refresh(ctx); !d.Open {
		return []string{fmt.Sprintf("first read closed: %+v", d)}
	}
	// No applied version is known yet: the first read counts as a change.
	if p.count() != 1 {
		bad = append(bad, fmt.Sprintf("the first read after boot purged %d times, want 1 (unknown = changed)", p.count()))
	}
	r.Refresh(ctx)
	if p.count() != 1 {
		bad = append(bad, "a same-version read purged")
	}
	// Close the stored decision without a purge (a transient read error
	// would do the same), so "the purge ran before the decision opened"
	// is observable: a purge that runs after the store would see it open.
	g.mu.Lock()
	g.snap.Store(&Decision{Reason: ReasonConsentReadError, gen: g.gen.Load()})
	g.mu.Unlock()
	src.setVersion(2)
	d := r.Refresh(ctx)
	if !d.Open {
		bad = append(bad, fmt.Sprintf("bump closed the gate: %+v", d))
	}
	if n := p.count(); n != 2 {
		bad = append(bad, fmt.Sprintf("bump purged %d times in total, want 2", n))
	} else if p.openAtPurge[1] {
		bad = append(bad, "the purge ran after the open decision was stored")
	}
	r.Refresh(ctx)
	if n := p.count(); n > 2 {
		bad = append(bad, fmt.Sprintf("a repeat read of the new version purged again (%d)", n))
	}
	// Either direction is a change.
	src.setVersion(1)
	r.Refresh(ctx)
	if n := p.count(); n != 3 {
		bad = append(bad, fmt.Sprintf("a version decrease purged %d times in total, want 3", n))
	}
	return bad
}

func TestConsentGate_ExclusionsVersionBumpPurgesOnce(t *testing.T) {
	if bad := bumpViolations(func(g *ConsentGate) refresher { return g }); len(bad) != 0 {
		t.Fatalf("purge-on-change: %v", bad)
	}
}

// Planted violation: with the rule disabled the same assertions must fail.
func TestConsentGate_ExclusionsVersionBump_PlantedViolationFails(t *testing.T) {
	bad := bumpViolations(func(g *ConsentGate) refresher { return forgetfulGate{g} })
	if len(bad) == 0 {
		t.Fatal("bumpViolations passed a gate that never purges on an exclusions change: the test is vacuous")
	}
}

// A failed purge keeps the gate closed (transient, no ship) and does not
// record the version; the next read retries and opens.
func TestConsentGate_ExclusionsPurgeFailureRetries(t *testing.T) {
	ctx := context.Background()
	src := newVersionSource(1)
	p := &purgeRecorder{}
	st := &memVersionStore{}
	g := NewConsentGate(GateConfig{Source: src, Purge: p.purge, ExclusionsVersion: st})
	if d := g.Refresh(ctx); !d.Open {
		t.Fatalf("first read: %+v", d)
	}
	if v, ok := st.Load(); !ok || v != 1 {
		t.Fatalf("first read saved (%d, %v), want (1, true)", v, ok)
	}
	src.setVersion(2)
	p.setFail(true)
	d := g.Refresh(ctx)
	if d.Open || d.Reason != ReasonExclusionsPurgeFailed || d.Definitive {
		t.Fatalf("decision after a failed purge = %+v, want closed / %s / transient", d, ReasonExclusionsPurgeFailed)
	}
	if v, _ := st.Load(); v != 1 {
		t.Fatalf("a failed purge saved version %d", v)
	}
	if g.Recording() {
		t.Fatal("Recording() open after a failed exclusions purge")
	}
	p.setFail(false)
	if d := g.Refresh(ctx); !d.Open {
		t.Fatalf("retry decision = %+v, want open", d)
	}
	// One for the first read (unknown version), one for the retried bump.
	if p.count() != 2 {
		t.Fatalf("purges after retry = %d, want 2", p.count())
	}
	if v, _ := st.Load(); v != 2 {
		t.Fatalf("saved version after retry = %d, want 2", v)
	}
}

// The applied version survives a restart through the store.
func TestConsentGate_ExclusionsVersionPersistence(t *testing.T) {
	cases := []struct {
		name      string
		saved     *int
		read      int
		wantPurge int
	}{
		{"saved v1, reads v2", intp(1), 2, 1},
		{"saved v2, reads v2", intp(2), 2, 0},
		{"nothing saved, reads v2", nil, 2, 1}, // unknown counts as changed (upgrade path)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &memVersionStore{}
			if tc.saved != nil {
				st.v, st.ok = *tc.saved, true
			}
			p := &purgeRecorder{}
			g := NewConsentGate(GateConfig{Source: newVersionSource(tc.read), Purge: p.purge, ExclusionsVersion: st})
			if d := g.Refresh(context.Background()); !d.Open {
				t.Fatalf("decision = %+v", d)
			}
			if p.count() != tc.wantPurge {
				t.Fatalf("purges = %d, want %d", p.count(), tc.wantPurge)
			}
			if v, ok := st.Load(); !ok || v != tc.read {
				t.Fatalf("saved = (%d, %v), want (%d, true)", v, ok, tc.read)
			}
		})
	}
}

func intp(v int) *int { return &v }
