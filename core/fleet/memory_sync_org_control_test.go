package fleet

// Org-controlled memory sync (owner rule 2026-12-08; kenaz-fleet #663-#665):
// Fleet's settings carry org_controlled; the org's Enabled then wins on the
// device too, a member's plain turn-off is refused, and a member's pending
// erase still finishes.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/memory"
)

// setOrgControlled turns org control on in the fake Fleet and moves the wall
// past the settings cache (memSettingsTTL), as a device would see it in time.
func setOrgControlled(w *memWorld, enabled bool) {
	w.fleet.mu.Lock()
	w.fleet.orgControlled, w.fleet.enabled = true, enabled
	w.fleet.mu.Unlock()
	w.wall.advance(memSettingsTTL + 1)
}

func putLog(w *memWorld) []bool {
	w.fleet.mu.Lock()
	defer w.fleet.mu.Unlock()
	return slices.Clone(w.fleet.putLog)
}

func TestMemorySyncSettings_DecodeOrgControlled(t *testing.T) {
	var got MemorySyncSettings
	if err := json.Unmarshal([]byte(`{"enabled":true,"scopes":["global"],"consent_version":"v","opted_in_at":"",
		"usage":{},"org_controlled":true,"enabled_reason":"org_policy"}`), &got); err != nil {
		t.Fatal(err)
	}
	if !got.OrgControlled || got.EnabledReason != "org_policy" {
		t.Fatalf("present: %+v", got)
	}
	got = MemorySyncSettings{}
	if err := json.Unmarshal([]byte(`{"enabled":true,"scopes":["global"],"consent_version":"v","opted_in_at":"","usage":{}}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.OrgControlled || got.EnabledReason != "" {
		t.Fatalf("absent must mean member-controlled: %+v", got)
	}
}

// A member's plain turn-off is refused under org control, with a typed error,
// and nothing changes on the device or on Fleet.
func TestMemorySync_OrgControlled_DisableRefused(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("devA", 0)
	d.enable()
	setOrgControlled(w, true)
	if st := d.ms.Status(ctx); !st.OrgControlled || !st.LocalEnabled {
		t.Fatalf("status under org control: %+v", st)
	}
	before := putLog(w)
	_, err := d.ms.Disable(ctx, false, "")
	if !errors.Is(err, ErrMemorySyncOrgControlled) {
		t.Fatalf("Disable under org control: err = %v, want ErrMemorySyncOrgControlled", err)
	}
	if st := d.ms.state(); !st.Enabled || st.DisablePending {
		t.Fatalf("a refused turn-off changed local state: %+v", st.memSyncAccountState)
	}
	if got := putLog(w); len(got) != len(before) {
		t.Fatalf("a refused turn-off sent a PUT: %v", got)
	}
	d.sync()
}

// The org's setting wins over an unconfirmed local opt-out: the device turns
// sync on, sends no PUT enabled=false, and pushes.
func TestMemorySync_OrgControlled_PendingOptOutDropped(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("devA", 0)
	d.enable()
	if err := d.ms.update(func(s *memSyncState) { s.Enabled, s.DisablePending = false, true }); err != nil {
		t.Fatal(err)
	}
	setOrgControlled(w, true)
	before := len(putLog(w))
	d.add("m1", memory.ScopeKindLongTerm, "made while the opt-out was pending")
	d.sync()
	if st := d.ms.state(); !st.Enabled || st.DisablePending {
		t.Fatalf("org control must win: %+v", st.memSyncAccountState)
	}
	if got := putLog(w); slices.Contains(got[before:], false) {
		t.Fatalf("a PUT enabled=false was sent under org control: %v", got[before:])
	}
	if !upsertedIDs(w.fleet)["m1"] {
		t.Fatal("the device did not sync after following the org")
	}
	if st := d.ms.Status(ctx); !st.OrgControlled || !st.LocalEnabled {
		t.Fatalf("status: %+v", st)
	}
}

// A device whose member never turned sync on follows the org.
func TestMemorySync_OrgControlled_NeverOptedInDeviceFollowsOrg(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("devA", 0)
	setOrgControlled(w, true)
	d.add("m1", memory.ScopeKindGlobal, "x")
	d.sync()
	if !d.ms.state().Enabled {
		t.Fatal("device did not follow the org's setting")
	}
	if !upsertedIDs(w.fleet)["m1"] {
		t.Fatal("nothing pushed after following the org")
	}
}

// Org control with the org's sync OFF leaves the device off.
func TestMemorySync_OrgControlled_OrgOffStaysOff(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("devA", 0)
	setOrgControlled(w, false)
	d.ms.RunOnce(context.Background())
	if d.ms.state().Enabled {
		t.Fatal("device turned on while the org has sync off")
	}
	if s := d.lanes.Snapshot(LaneMemorySync); s.Status != LaneOff {
		t.Fatalf("lane = %+v", s)
	}
}

// A pending delete-from-Fleet is never dropped by org control: it finishes
// first, then sync follows the org.
func TestMemorySync_OrgControlled_PendingEraseFinishesFirst(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("devA", 0)
	d.enable()
	d.add("old", memory.ScopeKindLongTerm, "synced")
	d.sync()
	cutoff := d.clock.Tick()
	if err := d.ms.update(func(s *memSyncState) {
		s.Enabled, s.DisablePending, s.ForgetAllPending, s.EraseCutoff = false, true, true, cutoff
	}); err != nil {
		t.Fatal(err)
	}
	if st := d.ms.Status(ctx); !st.ForgetAllPending {
		t.Fatalf("pending erase not reported: %+v", st)
	}
	setOrgControlled(w, true)
	d.ms.RunOnce(ctx)
	if n := w.fleet.forgetAllCount(); n != 1 {
		t.Fatalf("forget-all sent %d times, want 1", n)
	}
	st := d.ms.state()
	if st.ForgetAllPending || st.LocalErasePending != "" {
		t.Fatalf("erase did not finish: %+v", st.memSyncAccountState)
	}
	if !st.Enabled {
		t.Fatal("sync did not follow the org after the erase")
	}
	if _, ok := d.chunks()["old"]; ok {
		t.Fatal("the erase did not reach this device")
	}
}

// Delete-from-Fleet stays available under org control (a data right); no
// opt-out PUT is sent, and sync follows the org again afterwards.
func TestMemorySync_OrgControlled_DisableWithEraseRuns(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("devA", 0)
	d.enable()
	d.add("old", memory.ScopeKindLongTerm, "synced")
	d.sync()
	setOrgControlled(w, true)
	_ = d.ms.Status(ctx)
	before := len(putLog(w))
	if _, err := d.ms.Disable(ctx, true, "forget-all"); err != nil {
		t.Fatalf("erase under org control: %v", err)
	}
	if n := w.fleet.forgetAllCount(); n != 1 {
		t.Fatalf("forget-all sent %d times, want 1", n)
	}
	if got := putLog(w); slices.Contains(got[before:], false) {
		t.Fatalf("an opt-out PUT was sent under org control: %v", got[before:])
	}
	d.ms.RunOnce(ctx)
	if !d.ms.state().Enabled {
		t.Fatal("sync did not follow the org after the erase")
	}
}

// Owner ruling 2026-12-08 (org control): under org control uploads never
// wait for the memory-access notice (D168(2)); it is information only.
func TestMemorySync_OrgControlled_NoticeNeverHolds(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	w.fleet.setNotice(testMemoryNotice())
	setOrgControlled(w, true)
	d := w.device("devA", 0)
	d.add("n", memory.ScopeKindLongTerm, "x")
	d.sync()
	if !upsertedIDs(w.fleet)["n"] {
		t.Fatal("an unread memory-access notice held uploads under org control")
	}
	if st := d.ms.Status(ctx); st.NoticeHold || st.NoticeHoldReason != "" {
		t.Fatalf("status reports a hold under org control: hold %v reason %q", st.NoticeHold, st.NoticeHoldReason)
	}
}

// A device already held (member-controlled, notice unread) is released the
// moment the org takes control: Status reports no hold and the note uploads.
func TestMemorySync_OrgControlTakesOver_HoldReleased(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	w.fleet.setNotice(testMemoryNotice())
	d := w.device("devA", 0)
	d.enable()
	d.add("n", memory.ScopeKindLongTerm, "x")
	d.sync()
	if st := d.ms.Status(ctx); !st.NoticeHold {
		t.Fatal("setup: not held without org control")
	}
	setOrgControlled(w, true)
	if st := d.ms.Status(ctx); st.NoticeHold || st.NoticeHoldReason != "" {
		t.Fatalf("status still reports the hold under org control: hold %v reason %q", st.NoticeHold, st.NoticeHoldReason)
	}
	d.sync()
	if !upsertedIDs(w.fleet)["n"] {
		t.Fatal("the held note did not upload once the org took control")
	}
}

// Without org control the hold still applies, unchanged.
func TestMemorySync_NoOrgControl_NoticeStillHolds(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	w.fleet.setNotice(testMemoryNotice())
	d := w.device("devA", 0)
	d.enable()
	d.add("n", memory.ScopeKindLongTerm, "x")
	d.sync()
	if upsertedIDs(w.fleet)["n"] {
		t.Fatal("an unread memory-access notice did not hold uploads without org control")
	}
	if st := d.ms.Status(ctx); !st.NoticeHold || st.NoticeHoldReason != NoticeHoldUnread {
		t.Fatalf("status = hold %v reason %q", st.NoticeHold, st.NoticeHoldReason)
	}
}

// The pending-erase guard in Status: opening the panel before the lane runs
// must not turn sync back on ahead of the erase. Forget-all runs, and the
// note made before the erase request never uploads.
func TestMemorySync_OrgControlled_StatusBeforeRunOnceKeepsEraseFirst(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("devA", 0)
	d.enable()
	d.add("old", memory.ScopeKindLongTerm, "synced")
	d.sync()
	d.add("new", memory.ScopeKindLongTerm, "made before the erase request, not yet uploaded")
	cutoff := d.clock.Tick()
	if err := d.ms.update(func(s *memSyncState) {
		s.Enabled, s.DisablePending, s.ForgetAllPending, s.EraseCutoff = false, true, true, cutoff
	}); err != nil {
		t.Fatal(err)
	}
	setOrgControlled(w, true)

	st := d.ms.Status(ctx) // the panel opens first
	if st.LocalEnabled || !st.ForgetAllPending {
		t.Fatalf("Status turned sync on ahead of the pending erase: %+v", st)
	}
	d.ms.RunOnce(ctx)
	if n := w.fleet.forgetAllCount(); n != 1 {
		t.Fatalf("forget-all sent %d times, want 1", n)
	}
	if upsertedIDs(w.fleet)["new"] {
		t.Fatal("a note covered by the erase uploaded")
	}
	if _, ok := d.chunks()["new"]; ok {
		t.Fatal("the erase did not reach this device")
	}
	if !d.ms.state().Enabled {
		t.Fatal("sync did not follow the org after the erase")
	}
}

// Disable reads org control fresh from Fleet before refusing; the persisted
// answer decides only when that read fails.
func TestMemorySync_DisableReadsOrgControlFresh(t *testing.T) {
	ctx := context.Background()

	t.Run("Fleet now org-controlled, persisted says no", func(t *testing.T) {
		w := newMemWorld(t)
		d := w.device("devA", 0)
		d.enable()
		w.fleet.mu.Lock()
		w.fleet.orgControlled = true // no wall advance: the cache still says member-controlled
		w.fleet.mu.Unlock()
		if _, err := d.ms.Disable(ctx, false, ""); !errors.Is(err, ErrMemorySyncOrgControlled) {
			t.Fatalf("err = %v, want ErrMemorySyncOrgControlled", err)
		}
		if !d.ms.state().Enabled {
			t.Fatal("refused turn-off changed state")
		}
	})

	t.Run("Fleet released control, persisted says yes", func(t *testing.T) {
		w := newMemWorld(t)
		d := w.device("devA", 0)
		d.enable()
		if err := d.ms.update(func(s *memSyncState) { s.OrgControlled = true }); err != nil {
			t.Fatal(err)
		}
		if _, err := d.ms.Disable(ctx, false, ""); err != nil {
			t.Fatalf("Fleet says member-controlled, but Disable refused: %v", err)
		}
		if d.ms.state().Enabled {
			t.Fatal("not turned off")
		}
	})

	t.Run("read fails: persisted answer decides", func(t *testing.T) {
		w := newMemWorld(t)
		d := w.device("devA", 0)
		d.enable()
		if err := d.ms.update(func(s *memSyncState) { s.OrgControlled = true }); err != nil {
			t.Fatal(err)
		}
		w.fleet.mu.Lock()
		w.fleet.status403 = 1 // the settings read fails
		w.fleet.mu.Unlock()
		if _, err := d.ms.Disable(ctx, false, ""); !errors.Is(err, ErrMemorySyncOrgControlled) {
			t.Fatalf("err = %v, want ErrMemorySyncOrgControlled from the persisted answer", err)
		}
	})
}

// A member's opt-out is persisted before any request when the persisted
// answer is member-controlled: with the org-control read held in flight, the
// state on disk is already off, so quitting the app in that window cannot
// lose the opt-out.
func TestMemorySync_DisablePersistsOffBeforeAnyRequest(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("devA", 0)
	d.enable()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	w.fleet.mu.Lock()
	w.fleet.onSettingsGet = func() {
		once.Do(func() { close(entered) })
		<-release
	}
	w.fleet.mu.Unlock()
	reqsBefore := func() int { w.fleet.mu.Lock(); defer w.fleet.mu.Unlock(); return w.fleet.requests }()
	done := make(chan error, 1)
	go func() {
		_, err := d.ms.Disable(context.Background(), false, "")
		done <- err
	}()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("Disable returned (%v) without reading org control", err)
	case <-time.After(10 * time.Second):
		close(release)
		t.Fatal("Disable never reached Fleet")
	}
	raw, err := os.ReadFile(MemorySyncStatePath(d.dir))
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	var onDisk memSyncState
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		close(release)
		t.Fatal(err)
	}
	if onDisk.Enabled || !onDisk.DisablePending {
		close(release)
		t.Fatalf("opt-out not persisted before the first request: %+v", onDisk.memSyncAccountState)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("Disable: %v", err)
	}
	w.fleet.mu.Lock()
	reqs := w.fleet.reqLog[reqsBefore:]
	w.fleet.onSettingsGet = nil
	w.fleet.mu.Unlock()
	if len(reqs) == 0 || reqs[0] != "GET /api/v1/memory/settings" {
		t.Fatalf("first request = %v, want the org-control read", reqs)
	}
	if st := d.ms.state(); st.Enabled || st.DisablePending {
		t.Fatalf("after Disable: %+v", st.memSyncAccountState)
	}
	if got := putLog(w); !slices.Contains(got, false) {
		t.Fatalf("no PUT enabled=false: %v", got)
	}
}

// The persisted answer is org-controlled and Fleet never answers: Disable
// gives up on the fresh read after disableOrgReadTimeout and the persisted
// answer decides, instead of waiting out the client's retries.
func TestMemorySync_DisableOrgReadBounded(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("devA", 0)
	d.enable()
	if err := d.ms.update(func(s *memSyncState) { s.OrgControlled = true }); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	release := make(chan struct{})
	w.fleet.mu.Lock()
	w.fleet.onSettingsGet = func() { <-release }
	w.fleet.mu.Unlock()
	start := time.Now()
	_, err := d.ms.Disable(ctx, false, "")
	elapsed := time.Since(start)
	close(release)
	if !errors.Is(err, ErrMemorySyncOrgControlled) {
		t.Fatalf("err = %v, want ErrMemorySyncOrgControlled from the persisted answer", err)
	}
	if elapsed > disableOrgReadTimeout+3*time.Second {
		t.Fatalf("Disable took %v; the org-control read is not bounded", elapsed)
	}
	if !d.ms.state().Enabled {
		t.Fatal("refused turn-off changed state")
	}
}

// Without org_controlled (an older Fleet) nothing changes: an unconfirmed
// opt-out keeps winning and is retried.
func TestMemorySync_NoOrgControl_PendingOptOutStillWins(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("devA", 0)
	d.enable()
	if err := d.ms.update(func(s *memSyncState) { s.Enabled, s.DisablePending = false, true }); err != nil {
		t.Fatal(err)
	}
	before := len(putLog(w))
	d.ms.RunOnce(context.Background())
	if st := d.ms.state(); st.Enabled || st.DisablePending {
		t.Fatalf("absent org control changed opt-out handling: %+v", st.memSyncAccountState)
	}
	if got := putLog(w); !slices.Contains(got[before:], false) {
		t.Fatalf("the opt-out PUT was not retried: %v", got[before:])
	}
	if _, err := d.ms.Disable(context.Background(), false, ""); err != nil {
		t.Fatalf("Disable without org control: %v", err)
	}
}
