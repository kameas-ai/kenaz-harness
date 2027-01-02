package mlcore

// ship_purge_race_test.go — the shipper's purge-generation check: rows
// read before a purge (a background gate read seeing a new exclusions
// version, a withdrawal, a session reset) are dropped unsent, including
// after a 413 split. Deterministic seams: testBeforePostCheck (between
// ReadBatch and the check) and the fake Poster (between two sends of a
// 413 split). Each case has a planted violation — the same purge done by
// raw SQL, which the purge generation cannot see — proving the assertion
// catches a send of purged rows.

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/mlproducer/mlstore"
)

type openShipGate struct{}

func (openShipGate) Shipping(context.Context) Decision {
	return Decision{Open: true, ResourceOrgID: "ORG1", NodeID: "NODE1", AIUsageAllowed: true}
}
func (openShipGate) NotEffective(context.Context) {}

type racePoster struct {
	mu     sync.Mutex
	calls  int
	onCall func(n int) PostResult
}

func (p *racePoster) PostLogs(context.Context, []byte) (PostResult, error) {
	p.mu.Lock()
	p.calls++
	n, fn := p.calls, p.onCall
	p.mu.Unlock()
	if fn != nil {
		return fn(n), nil
	}
	return PostResult{Status: 200, Body: []byte(`{"accepted":0}`)}, nil
}

func (p *racePoster) count() int { p.mu.Lock(); defer p.mu.Unlock(); return p.calls }

func seedRaceEvents(t *testing.T, st *mlstore.Store, n int) {
	t.Helper()
	drafts := make([]mlstore.EventDraft, n)
	for i := range drafts {
		drafts[i] = mlstore.EventDraft{CreatedAt: 1_760_000_000_000, Body: func(seq int64) ([]byte, error) {
			return EncodeEvent(seq, KindTool, ProducerSource, 1_760_000_000_000, map[string]any{
				"task": "agent-0123456789abcdef", "tool": "kenaz__read_file", "outcome": "ok", "dur_ms": int64(1),
			})
		}}
	}
	if _, err := st.Commit(context.Background(), mlstore.Write{Events: drafts}); err != nil {
		t.Fatal(err)
	}
}

// purgeFn purges the outbox: through the Store (the real path) or by raw
// SQL (the planted violation: the generation never moves).
type purgeFn func(t *testing.T, db *sql.DB, st *mlstore.Store)

func storePurge(t *testing.T, _ *sql.DB, st *mlstore.Store) {
	if err := st.Purge(context.Background()); err != nil {
		t.Error(err)
	}
}

func rawPurge(t *testing.T, db *sql.DB, _ *mlstore.Store) {
	if _, err := db.Exec(`DELETE FROM ml_outbox`); err != nil {
		t.Error(err)
	}
}

// purgeBeforePostViolations: a purge lands after ReadBatch, before the
// send. Nothing may be posted.
func purgeBeforePostViolations(t *testing.T, purge purgeFn) []string {
	db := openTestDB(t)
	st := mlstore.New(db)
	seedRaceEvents(t, st, 3)
	p := &racePoster{}
	s := NewShipper(ShipperConfig{Store: st, Poster: p, Gate: openShipGate{}})
	once := false
	s.testBeforePostCheck = func() {
		if !once {
			once = true
			purge(t, db, st)
		}
	}
	out := s.ShipOnce(context.Background())
	var bad []string
	if n := p.count(); n != 0 {
		bad = append(bad, fmt.Sprintf("%d batch(es) of purged rows posted", n))
	}
	if !out.Progressed {
		bad = append(bad, fmt.Sprintf("outcome = %+v, want Progressed (re-read the purged outbox)", out))
	}
	if n, _ := st.Pending(context.Background()); n != 0 {
		bad = append(bad, fmt.Sprintf("%d rows pending after the purge", n))
	}
	return bad
}

func TestShipper_PurgeBetweenReadAndPostDropsBatch(t *testing.T) {
	t.Parallel()
	if bad := purgeBeforePostViolations(t, storePurge); len(bad) != 0 {
		t.Fatal(bad)
	}
}

func TestShipper_PurgeBetweenReadAndPost_PlantedViolationFails(t *testing.T) {
	t.Parallel()
	if bad := purgeBeforePostViolations(t, rawPurge); len(bad) == 0 {
		t.Fatal("a purge the generation cannot see was not caught: the assertion is vacuous")
	}
}

// purgeDuringSplitViolations: the first send gets 413 and, while it is in
// flight, the outbox is purged. The split's next send must not go.
func purgeDuringSplitViolations(t *testing.T, purge purgeFn) []string {
	db := openTestDB(t)
	st := mlstore.New(db)
	seedRaceEvents(t, st, 4)
	p := &racePoster{}
	p.onCall = func(n int) PostResult {
		if n == 1 {
			purge(t, db, st)
			return PostResult{Status: http.StatusRequestEntityTooLarge}
		}
		return PostResult{Status: 200, Body: []byte(`{"accepted":0}`)}
	}
	s := NewShipper(ShipperConfig{Store: st, Poster: p, Gate: openShipGate{}})
	s.ShipOnce(context.Background())
	if n := p.count(); n != 1 {
		return []string{fmt.Sprintf("posts = %d, want 1 (the 413 split sent purged rows)", n)}
	}
	return nil
}

func TestShipper_PurgeDuring413SplitDropsRest(t *testing.T) {
	t.Parallel()
	if bad := purgeDuringSplitViolations(t, storePurge); len(bad) != 0 {
		t.Fatal(bad)
	}
}

func TestShipper_PurgeDuring413Split_PlantedViolationFails(t *testing.T) {
	t.Parallel()
	if bad := purgeDuringSplitViolations(t, rawPurge); len(bad) == 0 {
		t.Fatal("a purge the generation cannot see was not caught: the assertion is vacuous")
	}
}

// PurgeGen is even at rest and moves by two per purge, failed or not.
func TestStore_PurgeGenSeqlock(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	st := mlstore.New(db)
	if g := st.PurgeGen(); g != 0 {
		t.Fatalf("idle PurgeGen = %d, want 0", g)
	}
	if err := st.Purge(context.Background()); err != nil {
		t.Fatal(err)
	}
	if g := st.PurgeGen(); g != 2 {
		t.Fatalf("PurgeGen after one purge = %d, want 2", g)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := st.Purge(ctx); err == nil {
		t.Fatal("a purge on a cancelled context succeeded")
	}
	if g := st.PurgeGen(); g != 4 {
		t.Fatalf("PurgeGen after a failed purge = %d, want 4 (even)", g)
	}
}
