package fleet

// bundle_v2_cache_test.go — signed-bundle-bytes-01SBBYT01 WP02, merged onto
// main's restart persistence (config_pull_restore.go): bundle.json holds the
// response body exactly as received (for v2, the envelope), and on Start the
// poller goroutine re-verifies it over the exact signed bytes and re-applies
// it (restoreCachedBundle) before the first poll. Every test drives the real
// Start path, with real files in a real temp dir (CLAUDE.md blind spot #2).

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"
)

// startOffline starts p with no client (the first poll is ErrFleetDisabled),
// waits for that first round — which runs after syncOrg and
// restoreCachedBundle on the poller goroutine — and returns the status, so
// it reflects only what the cache restore did.
func startOffline(t *testing.T, p *ConfigPoller) ConfigPollStatus {
	t.Helper()
	p.client = nil
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.Start(ctx)
	if !waitUntil(t, 2*time.Second, func() bool { return p.Status().Polled }) {
		t.Fatalf("first round never finished (status %+v)", p.Status())
	}
	st := p.Status()
	cancel()
	p.Stop()
	return st
}

// writeCache plants bundle.json plus the persisted id/checksum, as a
// previous fully-applied pull would have left them.
func writeCache(t *testing.T, dataDir string, body []byte, id int64) {
	t.Helper()
	if err := saveBundleBody(dataDir, body); err != nil {
		t.Fatal(err)
	}
	if err := saveBundleState(dataDir, id, "stale-checksum"); err != nil {
		t.Fatal(err)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// assertDiscarded: nothing from the cache was applied, bundle.json is gone,
// the 304 gate is cleared (next poll re-fetches) and the status says why.
func assertDiscarded(t *testing.T, dataDir string, applier *fakeApplier, st ConfigPollStatus) {
	t.Helper()
	if got := applier.snapshot(); len(got) != 0 {
		t.Fatalf("applied %d bundle(s) from an unverified cache: %+v", len(got), got)
	}
	if st.Source != "default-deny" || st.BundleChecksum != "" || st.LastErrorKind != ErrorKindRejected {
		t.Fatalf("status = %+v, want default-deny / no checksum / rejected", st)
	}
	if st.UnknownFieldCount != 0 || len(st.UnenforceableFields) != 0 {
		t.Errorf("decode report restored from a discarded cache: %+v", st)
	}
	if fileExists(bundleBodyPath(dataDir)) {
		t.Error("bundle.json survived a failed re-verification")
	}
}

// Persist the envelope, restart, re-verify, re-apply, restore the report.
func TestConfigCache_V2RoundTrip(t *testing.T) {
	dataDir := t.TempDir()
	envelope := readV2Fixture(t, "b_unknown_fields.json")
	fake := &fakeEnvelopeFleet{envelope: envelope}
	p := newV2Poller(t, fake, &fakeApplier{}, dataDir)
	if err := p.poll(context.Background()); err != nil {
		t.Fatalf("poll: %v", err)
	}
	onDisk, err := os.ReadFile(bundleBodyPath(dataDir))
	if err != nil {
		t.Fatalf("bundle.json not written: %v", err)
	}
	if !bytes.Equal(onDisk, envelope) {
		t.Fatal("bundle.json is not the envelope bytes as received")
	}
	live := p.Status()
	vb, err := VerifyEnvelopeBytes(envelope, v2FixtureKeys())
	if err != nil {
		t.Fatal(err)
	}
	if live.BundleChecksum != vb.Checksum() {
		t.Fatalf("live checksum %q is not hex(SHA-256(P)) %q", live.BundleChecksum, vb.Checksum())
	}

	// Relaunch: no network; the cache alone re-applies the policy.
	applier := &fakeApplier{}
	p2 := newV2Poller(t, fake, applier, dataDir)
	p2.SetBuildVersion("") // same (empty) build as the apply → no F1 re-fetch
	st := startOffline(t, p2)
	got := applier.snapshot()
	if len(got) != 1 || got[0].BundleID != 11 || len(got[0].MCPAllowlist) != 2 {
		t.Fatalf("re-applied = %+v, want bundle 11 with both allowlisted recipes", got)
	}
	if st.LastAppliedID != 11 || st.Source != "cache" || st.LastError != "" {
		t.Fatalf("restored status = %+v, want id 11 / cache / no error", st)
	}
	// Rollback hardening uses the v2 checksum (over P), the same value the
	// live poll stored — so the server's 304 gate matches.
	if st.BundleChecksum != live.BundleChecksum {
		t.Fatalf("restored checksum %q, want the live poll's %q", st.BundleChecksum, live.BundleChecksum)
	}
	if st.UnknownFieldCount != live.UnknownFieldCount || !reflect.DeepEqual(st.UnknownFields, live.UnknownFields) {
		t.Fatalf("decode report after restart = %d %v, want %d %v", st.UnknownFieldCount, st.UnknownFields, live.UnknownFieldCount, live.UnknownFields)
	}
}

// A tampered cache fails re-verification and is discarded: nothing applied.
func TestConfigCache_TamperedEnvelopeDiscarded(t *testing.T) {
	cases := map[string]int64{
		"c_tampered_payload.json":   10,
		"d_key_id_mismatch.json":    12,
		"e_unknown_key.json":        13,
		"g_v1_signature_as_v2.json": 14,
	}
	for name, id := range cases {
		t.Run(name, func(t *testing.T) {
			dataDir := t.TempDir()
			writeCache(t, dataDir, readV2Fixture(t, name), id)
			applier := &fakeApplier{}
			st := startOffline(t, newV2Poller(t, &fakeEnvelopeFleet{}, applier, dataDir))
			assertDiscarded(t, dataDir, applier, st)
		})
	}
}

// A byte flipped on disk after a real pull is caught too.
func TestConfigCache_ByteFlipOnDiskDiscarded(t *testing.T) {
	dataDir := t.TempDir()
	p := newV2Poller(t, &fakeEnvelopeFleet{envelope: readV2Fixture(t, "a_valid.json")}, &fakeApplier{}, dataDir)
	if err := p.poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(bundleBodyPath(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	// Flip a character inside the signature value.
	i := bytes.Index(raw, []byte(`"signature":"`)) + len(`"signature":"`) + 4
	if raw[i] == 'A' {
		raw[i] = 'B'
	} else {
		raw[i] = 'A'
	}
	if err := os.WriteFile(bundleBodyPath(dataDir), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	applier := &fakeApplier{}
	st := startOffline(t, newV2Poller(t, &fakeEnvelopeFleet{}, applier, dataDir))
	assertDiscarded(t, dataDir, applier, st)
}

// A validly signed v2 cache whose bundle_id is not the persisted id (a
// planted older or newer envelope) is discarded, not applied.
func TestConfigCache_V2IDMismatchDiscarded(t *testing.T) {
	for _, persisted := range []int64{9, 12} { // a_valid is bundle 10
		dataDir := t.TempDir()
		writeCache(t, dataDir, readV2Fixture(t, "a_valid.json"), persisted)
		applier := &fakeApplier{}
		st := startOffline(t, newV2Poller(t, &fakeEnvelopeFleet{}, applier, dataDir))
		assertDiscarded(t, dataDir, applier, st)
	}
}

// An old-format (legacy) cache is verified and re-applied through the
// legacy decoder, then replaced by the envelope on the next v2 pull.
func TestConfigCache_LegacyCacheReappliedThenReplaced(t *testing.T) {
	dataDir := t.TempDir()
	legacy := readV2Fixture(t, "f_legacy.json") // bundle 14
	writeCache(t, dataDir, legacy, 14)

	h := readV2Fixture(t, "h_min_client_versions.json") // bundle 15
	fake := &fakeEnvelopeFleet{envelope: h}
	applier := &fakeApplier{}
	st := startOffline(t, newV2Poller(t, fake, applier, dataDir))
	if got := applier.snapshot(); len(got) != 1 || got[0].BundleID != 14 {
		t.Fatalf("legacy cache re-apply = %+v, want bundle 14", got)
	}
	if st.LastAppliedID != 14 || st.Source != "cache" || st.BundleChecksum != hexChecksumOf(legacy) {
		t.Fatalf("legacy cache restore = %+v", st)
	}

	p2 := newV2Poller(t, fake, &fakeApplier{}, dataDir)
	if err := p2.poll(context.Background()); err != nil {
		t.Fatalf("v2 pull after legacy cache: %v", err)
	}
	onDisk, _ := os.ReadFile(bundleBodyPath(dataDir))
	if !bytes.Equal(onDisk, h) {
		t.Fatal("legacy bundle.json was not replaced by the v2 envelope")
	}
}

// A legacy cache that does not verify on the legacy path is discarded.
func TestConfigCache_LegacyCacheFailingVerifyDiscarded(t *testing.T) {
	dataDir := t.TempDir()
	writeCache(t, dataDir, readV2Fixture(t, "b_unknown_fields_legacy.json"), 11)
	applier := &fakeApplier{}
	st := startOffline(t, newV2Poller(t, &fakeEnvelopeFleet{}, applier, dataDir))
	assertDiscarded(t, dataDir, applier, st)
}

// Garbage on disk is a corrupt cache.
func TestConfigCache_GarbageDiscarded(t *testing.T) {
	dataDir := t.TempDir()
	writeCache(t, dataDir, []byte("not json"), 3)
	applier := &fakeApplier{}
	st := startOffline(t, newV2Poller(t, &fakeEnvelopeFleet{}, applier, dataDir))
	assertDiscarded(t, dataDir, applier, st)
}

// A partial apply writes no cache (only a fully applied bundle is cached).
func TestConfigCache_PartialApplyWritesNoCache(t *testing.T) {
	dataDir := t.TempDir()
	applier := &fakeApplier{errFn: func(*Bundle) error { return errors.New("section failed") }}
	p := newV2Poller(t, &fakeEnvelopeFleet{envelope: readV2Fixture(t, "a_valid.json")}, applier, dataDir)
	_ = p.poll(context.Background())
	if fileExists(bundleBodyPath(dataDir)) {
		t.Fatal("bundle.json written for a partially applied bundle")
	}
}
