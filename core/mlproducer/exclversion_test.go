package mlproducer

// exclversion_test.go — the file-backed exclusions-version store, and the
// end-to-end purge-on-change rule over real sqlite: a row recorded under
// v1 exclusions never ships once Fleet serves v2 lists that exclude it,
// including across a restart.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	coreag "github.com/kameas-ai/kenaz-harness/core/agentgraph"
)

func TestFileExclusionsVersion_RoundTripAndTolerance(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "ml", ExclusionsVersionFileName)
	st := NewFileExclusionsVersion(path)

	if _, ok := st.Load(); ok {
		t.Fatal("a missing file loaded as saved")
	}
	for _, v := range []int{7, 0, -3, 12} {
		if err := st.Save(v); err != nil {
			t.Fatalf("Save(%d): %v", v, err)
		}
		if got, ok := NewFileExclusionsVersion(path).Load(); !ok || got != v {
			t.Fatalf("Load after Save(%d) = (%d, %v)", v, got, ok)
		}
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v, want 0600", fi.Mode().Perm())
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("temp file left behind: %v", err)
	}

	for _, body := range []string{"", "{", "not json", `{}`, `{"version":"2"}`, `{"version":null}`} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if v, ok := st.Load(); ok {
			t.Errorf("corrupt body %q loaded as saved (%d)", body, v)
		}
	}
	// A corrupt file is replaced by the next save.
	if err := st.Save(4); err != nil {
		t.Fatal(err)
	}
	if v, ok := st.Load(); !ok || v != 4 {
		t.Fatalf("Load after overwrite = (%d, %v)", v, ok)
	}

	var empty *FileExclusionsVersion
	if _, ok := empty.Load(); ok {
		t.Error("nil store loaded as saved")
	}
	if err := NewFileExclusionsVersion("").Save(1); err == nil {
		t.Error("a path-less store saved")
	}
}

// exclRig is newShipRig with the gate wired the way core/rpc wires it:
// OnExclusions → Recorder.SetExclusions and a file-backed version store.
func newExclRig(t *testing.T, versionPath string) *shipRig {
	t.Helper()
	r := newShipRig(t)
	r.gate = NewConsentGate(GateConfig{
		Source:            r.src,
		Purge:             func(ctx context.Context) error { return r.rec.Purge(ctx) },
		OnExclusions:      func(s *ExclusionSet) { r.rec.SetExclusions(s) },
		ExclusionsVersion: NewFileExclusionsVersion(versionPath),
	})
	r.rec.Close()
	r.rec = NewRecorder(Config{
		Store: r.store, Hasher: NewHasher(r.dir), Gate: r.gate,
		Workspace: func() string { return workspace }, Now: r.clock.Now, SweepInterval: -1,
	})
	r.ship.Stop()
	r.ship = NewShipper(ShipperConfig{
		Store: r.store, Poster: r.poster, Gate: r.gate, EnrollGen: r.gen.Load,
		ReEnroll: func(context.Context) error { return nil },
	})
	t.Cleanup(r.ship.Stop)
	return r
}

// recordUnderV1 opens the gate on v1 (no exclusions) and records a write
// to hr/salaries.csv: an agent.file event is in the outbox.
func recordUnderV1(t *testing.T, r *shipRig) {
	t.Helper()
	ctx := context.Background()
	r.src.set(func(f *fakeConsent) { f.excl = Exclusions{Version: 1} })
	if d := r.gate.Refresh(ctx); !d.Open {
		t.Fatalf("gate on v1 = %+v", d)
	}
	r.call(ctx, "s1", "kenaz__write_file", `{"path":"hr/salaries.csv","content":"x"}`, coreag.ToolOutcomeOK, `{"bytes_written":1}`)
	if len(events(r.outbox(), KindFile)) == 0 {
		t.Fatal("control: no agent.file event recorded under v1")
	}
}

func assertNothingShips(t *testing.T, r *shipRig) {
	t.Helper()
	r.src.set(func(f *fakeConsent) { f.excl = Exclusions{Paths: []string{"hr/**"}, Version: 2} })
	r.shipNow()
	reqs, _ := r.poster.snapshot()
	if n := shippedKinds(t, reqs)[KindFile]; n != 0 {
		t.Fatalf("%d agent.file rows recorded under v1 shipped after Fleet served v2 excluding them", n)
	}
	if n := r.pending(); n != 0 {
		t.Fatalf("outbox still holds %d rows recorded under v1", n)
	}
}

func TestExclusionsVersionBump_RowRecordedUnderOldListsNeverShips(t *testing.T) {
	t.Parallel()
	r := newExclRig(t, filepath.Join(t.TempDir(), ExclusionsVersionFileName))
	recordUnderV1(t, r)
	assertNothingShips(t, r)
}

func TestExclusionsVersionBump_AcrossRestartNeverShips(t *testing.T) {
	t.Parallel()
	versionPath := filepath.Join(t.TempDir(), ExclusionsVersionFileName)
	r := newExclRig(t, versionPath)
	recordUnderV1(t, r)
	if v, ok := NewFileExclusionsVersion(versionPath).Load(); !ok || v != 1 {
		t.Fatalf("applied version not persisted: (%d, %v)", v, ok)
	}
	restartRig(t, r, versionPath)
	assertNothingShips(t, r)
}

// Upgrade path: an install from a build that never wrote the version file
// has rows recorded under older lists and no applied version. The first
// read on this build must purge them (unknown counts as changed).
func TestExclusionsVersion_UpgradeWithNoVersionFileNeverShips(t *testing.T) {
	t.Parallel()
	versionPath := filepath.Join(t.TempDir(), ExclusionsVersionFileName)
	r := newExclRig(t, versionPath)
	recordUnderV1(t, r)
	if err := os.Remove(versionPath); err != nil {
		t.Fatal(err)
	}
	restartRig(t, r, versionPath)
	assertNothingShips(t, r)
}

// restartRig replaces r's gate and shipper with fresh ones over the same
// outbox and version file: a process restart.
func restartRig(t *testing.T, r *shipRig, versionPath string) {
	t.Helper()
	r.flush()
	r.gate = NewConsentGate(GateConfig{
		Source:            r.src,
		Purge:             func(ctx context.Context) error { return r.rec.Purge(ctx) },
		OnExclusions:      func(s *ExclusionSet) { r.rec.SetExclusions(s) },
		ExclusionsVersion: NewFileExclusionsVersion(versionPath),
	})
	r.ship.Stop()
	r.ship = NewShipper(ShipperConfig{
		Store: r.store, Poster: r.poster, Gate: r.gate, EnrollGen: r.gen.Load,
		ReEnroll: func(context.Context) error { return nil },
	})
	t.Cleanup(r.ship.Stop)
}

// exclusionsSwapViolations: a write whose exclusion decision used v1 is
// held just before its commit (testBeforeShipCommit) while a second call
// observed under v1 waits in the queue. The gate's sequence then runs —
// install v2 (which excludes both) and purge — through purge. Nothing
// under hr/ may remain in the outbox afterwards.
func exclusionsSwapViolations(t *testing.T, purge func(h *harness, ready func())) []string {
	h := newHarness(t)
	ctx := context.Background()
	h.rec.SetExclusions(mustCompile(t, Exclusions{Version: 1}))
	entered, release := make(chan struct{}), make(chan struct{})
	first := true
	h.rec.testBeforeShipCommit = func() { // worker goroutine, under r.mu
		if first {
			first = false
			close(entered)
			<-release
		}
	}
	h.call(ctx, "s1", "kenaz__write_file", `{"path":"hr/a.csv","content":"x"}`, coreag.ToolOutcomeOK, `{"bytes_written":1}`)
	<-entered
	h.call(ctx, "s1", "kenaz__write_file", `{"path":"hr/b.csv","content":"x"}`, coreag.ToolOutcomeOK, `{"bytes_written":1}`)

	ready, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		h.rec.SetExclusions(mustCompile(t, Exclusions{Paths: []string{"hr/**"}, Version: 2}))
		purge(h, func() { close(ready) })
	}()
	// purge signals ready at the point past which the held write may go:
	// the real one just before Recorder.Purge (which then waits on r.mu,
	// held by the worker); the planted one after its purge has finished.
	<-ready
	close(release)
	<-done
	if n := len(events(h.outbox(), KindFile)); n != 0 {
		return []string{fmt.Sprintf("%d agent.file rows under hr/ survived the exclusions change", n)}
	}
	return nil
}

func TestRecorder_WriteInFlightAcrossExclusionsPurge_NeverSurvives(t *testing.T) {
	t.Parallel()
	if bad := exclusionsSwapViolations(t, func(h *harness, ready func()) {
		ready()
		if err := h.rec.Purge(context.Background()); err != nil {
			t.Error(err)
		}
	}); len(bad) != 0 {
		t.Fatal(bad)
	}
}

// Planted violation: a purge that is not serialised with the recorder's
// commit (the store's Purge called directly, bypassing Recorder.mu) lets
// the held write land after it — the assertion must catch that.
func TestRecorder_WriteInFlightAcrossExclusionsPurge_PlantedViolationFails(t *testing.T) {
	t.Parallel()
	if bad := exclusionsSwapViolations(t, func(h *harness, ready func()) {
		if err := h.store.Purge(context.Background()); err != nil {
			t.Error(err)
		}
		ready()
	}); len(bad) == 0 {
		t.Fatal("an unserialised purge let a held write survive undetected: the assertion is vacuous")
	}
}
