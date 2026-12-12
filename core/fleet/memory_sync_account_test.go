package fleet

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/keyring"
	"github.com/kameas-ai/kenaz-harness/core/memory"
)

var (
	accountA = Identity{OrgID: "org-a", UserID: "user-a", Email: "a@example.test"}
	accountB = Identity{OrgID: "org-b", UserID: "user-b", Email: "b@example.test"}
)

// pushedIDs lists every id a push request has carried, forgets included.
func pushedIDs(f *fakeMemoryFleet) map[string]bool {
	out := map[string]bool{}
	for _, req := range f.pushLog() {
		for _, it := range req.Items {
			out[it.ID] = true
		}
	}
	return out
}

func accountChunk(t *testing.T, d *memDevice, id string) memory.Chunk {
	t.Helper()
	all, err := d.store.ListAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("chunk %s is not on the device", id)
	return memory.Chunk{}
}

func TestAccountGuard_NotesDoNotCrossAccounts(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("a-synced", memory.ScopeKindLongTerm, "A's synced note")
	d.sync()
	d.add("a-unsynced", memory.ScopeKindLongTerm, "A's note that never left")

	d.signIn(accountB)
	d.enable()
	d.add("b-note", memory.ScopeKindLongTerm, "B's note")
	d.sync()

	pushed := pushedIDs(w.fleet)
	if pushed["a-unsynced"] {
		t.Fatal("A's unsynced note was uploaded under B")
	}
	if !pushed["b-note"] {
		t.Fatal("B's own note must upload")
	}
	if got := accountChunk(t, d, "a-unsynced").Account; got != AccountKey(accountA) {
		t.Fatalf("a-unsynced account = %q", got)
	}
	if got := accountChunk(t, d, "b-note").Account; got != AccountKey(accountB) {
		t.Fatalf("b-note account = %q", got)
	}
}

func TestAccountGuard_NewAccountStartsWithSyncOffAndAnEmptyCursor(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("a-synced", memory.ScopeKindLongTerm, "x")
	d.sync()
	d.sync() // the pull after the push moves the cursor
	cursorA := d.ms.state().Cursor
	if cursorA == "" {
		t.Fatal("setup: A must hold a cursor")
	}

	d.signIn(accountB)
	before := w.fleet.requestCount()
	d.ms.RunOnce(context.Background())
	st := d.ms.state()
	if st.Enabled || st.Cursor != "" || st.Account != AccountKey(accountB) {
		t.Fatalf("B's state = %+v", st)
	}
	if other := w.fleet.onlySettingsReadsSince(before); len(other) != 0 {
		t.Fatalf("B hasn't opted in here, but the lane sent %v", other)
	}

	// A returns to their own opt-in and cursor.
	d.signIn(accountA)
	d.ms.RunOnce(context.Background())
	st = d.ms.state()
	if !st.Enabled || st.Cursor != cursorA || st.Account != AccountKey(accountA) {
		t.Fatalf("A's restored state = %+v, want cursor %q", st, cursorA)
	}
}

func TestAccountGuard_QueuedForgetWaitsForItsOwnAccount(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("a-gone", memory.ScopeKindLongTerm, "x")
	d.sync()
	if err := memory.RemoveForSync(context.Background(), d.store, d.outbox, "a-gone"); err != nil {
		t.Fatal(err)
	}

	d.signIn(accountB)
	d.enable()
	mark := len(w.fleet.pushLog())
	d.add("b-note", memory.ScopeKindLongTerm, "b")
	d.sync()
	for _, req := range w.fleet.pushLog()[mark:] {
		for _, it := range req.Items {
			if it.ID == "a-gone" {
				t.Fatal("A's forget was sent under B")
			}
		}
	}
	if !d.outbox.Has("a-gone") {
		t.Fatal("A's forget must stay queued")
	}

	d.signIn(accountA)
	d.sync()
	if d.outbox.Has("a-gone") {
		t.Fatal("A's forget must be sent when A returns")
	}
}

func TestAccountGuard_PendingForgetAllIsNeverSentUnderAnotherAccount(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("a-note", memory.ScopeKindLongTerm, "x")
	d.sync()
	if err := d.ms.update(func(s *memSyncState) {
		s.Enabled, s.DisablePending, s.ForgetAllPending = false, true, true
	}); err != nil {
		t.Fatal(err)
	}

	d.signIn(accountB)
	before := w.fleet.requestCount()
	d.ms.RunOnce(context.Background())
	if other := w.fleet.onlySettingsReadsSince(before); len(other) != 0 {
		t.Fatalf("A's unfinished forget-all sent %v under B", other)
	}
	if w.fleet.live("a-note") == nil {
		t.Fatal("forget-all ran under the wrong account")
	}

	d.signIn(accountA)
	d.ms.RunOnce(context.Background())
	if st := d.ms.state(); st.ForgetAllPending || st.DisablePending {
		t.Fatalf("A's forget-all must finish when A returns: %+v", st)
	}
	if w.fleet.live("a-note") != nil {
		t.Fatal("A's forget-all must erase A's notes")
	}
}

func TestAccountGuard_NoAccountMeansNoRequests(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("a-note", memory.ScopeKindLongTerm, "x")
	d.sync()
	d.add("a-later", memory.ScopeKindLongTerm, "y")

	d.signIn(Identity{}) // the window between two accounts
	before := w.fleet.requestCount()
	d.ms.RunOnce(context.Background())
	if s := d.lanes.Snapshot(LaneMemorySync); s.Status != LaneOff || s.Reason != "signed_out" {
		t.Fatalf("lane = %+v", s)
	}
	if st := d.ms.Status(context.Background()); st.FleetError != "" || st.Fleet != nil {
		t.Fatalf("status must not read Fleet: %+v", st)
	}
	if _, err := d.ms.Enable(context.Background(), []string{"long_term"}, MemoryConsentVersion); !errors.Is(err, errNoAccount) {
		t.Fatalf("Enable err = %v", err)
	}
	if _, err := d.ms.Disable(context.Background(), true, "forget-all"); !errors.Is(err, errNoAccount) {
		t.Fatalf("Disable err = %v", err)
	}
	if n := w.fleet.requestCount(); n != before {
		t.Fatalf("%d requests with no known account", n-before)
	}
	if d.ms.state().ForgetAllPending {
		t.Fatal("an erase asked for with no known account must not wait to run on A later")
	}
	if _, err := d.ms.Disable(context.Background(), false, ""); err != nil {
		t.Fatalf("a plain opt-out must still be recorded: %v", err)
	}
	if st := d.ms.state(); st.Enabled || !st.DisablePending || st.Account != AccountKey(accountA) {
		t.Fatalf("the opt-out must wait on A's state for A: %+v", st)
	}
}

// A sign-in can land while a cycle is between requests: every request checks.
func TestAccountGuard_RequestFailsClosedWhenAccountChangesMidCycle(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	for _, next := range []Identity{{}, accountB} {
		d.signIn(next)
		before := w.fleet.requestCount()
		if err := d.ms.doJSON(context.Background(), "GET", "/api/v1/memory/settings", nil, nil); !errors.Is(err, errNoAccount) {
			t.Fatalf("doJSON err = %v", err)
		}
		if n := w.fleet.requestCount(); n != before {
			t.Fatal("the request reached Fleet")
		}
	}
}

// The reviewer's reproduction of the hole: identity and state both say A, the
// tokens are B's. A stale enroll or a late refresh can leave this behind, and in
// served mode the host can change the token at any time.
func TestAccountGuard_TokenForAnotherAccountSendsNothing(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("a-note", memory.ScopeKindLongTerm, "x")
	d.sync()
	d.add("a-later", memory.ScopeKindLongTerm, "y")

	saveTestTokens(t, accountB.UserID) // the identity file still names A
	before := w.fleet.requestCount()
	d.ms.RunOnce(context.Background())
	if n := w.fleet.requestCount(); n != before {
		t.Fatalf("%d requests with A's identity beside B's token", n-before)
	}
	if s := d.lanes.Snapshot(LaneMemorySync); s.Status != LaneOff || s.Reason != "signed_out" {
		t.Fatalf("lane = %+v", s)
	}
	if _, err := d.ms.Disable(context.Background(), true, "forget-all"); !errors.Is(err, errNoAccount) {
		t.Fatalf("forget-all err = %v", err)
	}
	if n := w.fleet.requestCount(); n != before {
		t.Fatal("forget-all reached Fleet under the wrong token")
	}
	if pushedIDs(w.fleet)["a-later"] {
		t.Fatal("A's note uploaded under B's token")
	}
}

// Checked where the token is attached: passing the account check a moment
// before doesn't help if the token has changed by the time it's sent.
func TestAccountGuard_ClientRefusesToSendAnotherAccountsToken(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	want := TokenIdentityKey()
	saveTestTokens(t, accountB.UserID)
	before := w.fleet.requestCount()
	_, err := d.ms.cfg.Client.do(requireTokenKey(context.Background(), want), "GET", "/api/v1/memory/settings", nil)
	if !errors.Is(err, errNoAccount) {
		t.Fatalf("do err = %v", err)
	}
	if n := w.fleet.requestCount(); n != before {
		t.Fatal("the request reached Fleet")
	}
}

// An identity from before TokenKey existed isn't trusted to send until the next
// enroll records it, and a real enroll response then unblocks sync.
func TestAccountGuard_IdentityWithoutATokenKeyWaitsForEnroll(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.enable()
	if err := SaveIdentity(d.dir, Identity{OrgID: "org-test", UserID: "user-test"}); err != nil {
		t.Fatal(err)
	}
	before := w.fleet.requestCount()
	d.ms.RunOnce(context.Background())
	if n := w.fleet.requestCount(); n != before {
		t.Fatal("sent on an identity with no token record")
	}
	d.enrolled(Identity{OrgID: "org-test", UserID: "user-test"})
	d.sync()
}

func TestAccountGuard_NoteStampFollowsTheTokenAndIdentity(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	if got := CurrentAccountView(d.dir).Stamp; got != AccountKey(accountA) {
		t.Fatalf("signed in: %q", got)
	}
	saveTestTokens(t, accountB.UserID) // sign-in before its enroll answers
	pendingB := memory.PendingAccount(TokenIdentityKey())
	if got := CurrentAccountView(d.dir).Stamp; got != pendingB {
		t.Fatalf("A's identity beside B's token: %q", got)
	}
	d.signIn(Identity{})
	if got := CurrentAccountView(d.dir).Stamp; got != pendingB {
		t.Fatalf("tokens with no identity: %q", got)
	}
	if err := SaveIdentity(d.dir, Identity{OrgID: "org-b", UserID: "user-b"}); err != nil {
		t.Fatal(err)
	}
	if got := CurrentAccountView(d.dir).Stamp; got != pendingB {
		t.Fatalf("an identity with no token record: %q", got)
	}
	if err := ClearTokens(); err != nil {
		t.Fatal(err)
	}
	if got := CurrentAccountView(d.dir).Stamp; got != "" {
		t.Fatalf("no tokens: %q", got)
	}
}

// The reviewer's reproduction: A owns the older notes and has continued past the
// line. B's note, written before B's enroll answers, must go to B and never to A.
func TestAccountGuard_NoteWrittenBeforeEnrollAnswersGoesToItsTokensAccount(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	if err := d.ms.ContinueOlderNotes(ctx); err != nil {
		t.Fatal(err)
	}
	d.sync()

	saveTestTokens(t, accountB.UserID) // identity still names A
	d.add("b-window", memory.ScopeKindLongTerm, "written before B's enroll answered")

	d.signIn(accountA)
	d.sync()
	d.sync()
	if pushedIDs(w.fleet)["b-window"] {
		t.Fatal("B's note uploaded to A")
	}
	if st := d.ms.Status(ctx); st.OlderNotes != 0 || st.PendingPush != 0 {
		t.Fatalf("A's panel counts B's note: %+v", st)
	}

	d.signIn(accountB)
	d.enable()
	if got := d.ms.Status(ctx).PendingPush; got != 1 {
		t.Fatalf("B's panel: PendingPush = %d", got)
	}
	d.sync()
	if !pushedIDs(w.fleet)["b-window"] {
		t.Fatal("B's own note must upload once B is confirmed")
	}
}

// A keychain that can't answer proves nothing about who is signed in: the note
// isn't called signed out, nobody can upload it, and Settings shows it.
func TestAccountGuard_FailedKeychainReadKeepsTheNoteOnTheDevice(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.sync()

	dropAccessKeyCache()
	keychainGet = func(string, string) (string, error) { return "", errors.New("keychain locked") }
	d.add("locked", memory.ScopeKindLongTerm, "written while the keychain was locked")
	keychainGet = keyring.Get
	dropAccessKeyCache()
	if got := accountChunk(t, d, "locked").Account; got != memory.AccountUnresolved {
		t.Fatalf("account = %q", got)
	}
	d.signIn(accountA)
	d.sync()
	d.sync()
	if pushedIDs(w.fleet)["locked"] {
		t.Fatal("an unresolved note must not upload")
	}
	if got := d.ms.Status(ctx).UnresolvedNotes; got != 1 {
		t.Fatalf("UnresolvedNotes = %d", got)
	}
}

// Every send goes through the check, including the retry after a 401: a host
// that hands over another account's token gets nothing sent with it.
func TestAccountGuard_BrokeredTokenChangeOn401SendsNothing(t *testing.T) {
	saveTestTokens(t, accountA.UserID)
	want := TokenIdentityKey()
	token := testJWT(accountA.UserID)
	var mu sync.Mutex
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		token = testJWT(accountB.UserID) // the host moves on while this is answered
		mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	SetExternalTokenSource(func() string {
		mu.Lock()
		defer mu.Unlock()
		return token
	})
	defer SetExternalTokenSource(nil)
	c := newTestClient(t, srv)
	if _, err := c.do(requireTokenKey(context.Background(), want), "GET", "/api/v1/memory/settings", nil); !errors.Is(err, errNoAccount) {
		t.Fatalf("do err = %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if requests != 1 {
		t.Fatalf("%d requests; the retry must not go out under B's token", requests)
	}
}

func TestAccountGuard_SignedOutNotesStayOnTheDevice(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.sync()
	if err := ClearTokens(); err != nil {
		t.Fatal(err)
	}
	d.signIn(Identity{})
	d.add("offline", memory.ScopeKindLongTerm, "off")
	if got := accountChunk(t, d, "offline").Account; got != memory.AccountSignedOut {
		t.Fatalf("account = %q", got)
	}
	d.signIn(accountA)
	d.sync()
	if pushedIDs(w.fleet)["offline"] {
		t.Fatal("a signed-out note must not upload")
	}
}

func TestAccountGuard_OneAccountResetLeavesAnothersNotes(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("a-synced", memory.ScopeKindLongTerm, "x")
	d.sync()

	d.signIn(accountB)
	d.enable()
	d.sync()
	w.wall.advance(1)
	if err := d.ms.beginReset(context.Background(), "erased", d.clock.Tick()); err != nil {
		t.Fatal(err)
	}
	d.sync()
	accountChunk(t, d, "a-synced") // fails the test if the sweep took it
}

// ── upgrade: a profile the previous release wrote ───────────────────────────

func copyUpgradeProfile(t *testing.T) string {
	t.Helper()
	src := filepath.Join("testdata", "memory", "upgrade", "v0.100.2")
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "fleet"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"memory.gob", "fleet/memory_sync.json", "fleet/memory_outbox.json", "fleet/memory_hlc.json"} {
		raw, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestUpgrade_V0100_FirstAccountOwnsOlderNotesAfterTheOneTimeLine(t *testing.T) {
	w := newMemWorld(t)
	w.fleet.enabled = true
	d := w.deviceAt("node-v0100", copyUpgradeProfile(t), 0)
	if st := d.ms.state(); !st.Enabled || st.Cursor != "42" || st.Account != "" {
		t.Fatalf("v0.100.2 state must load unchanged: %+v", st)
	}
	d.signIn(accountA)
	d.sync()
	if st := d.ms.state(); st.LegacyOwner != AccountKey(accountA) || st.Account != AccountKey(accountA) || !st.Enabled {
		t.Fatalf("state = %+v", st)
	}

	pushed := pushedIDs(w.fleet)
	if pushed["v0100-unsynced"] {
		t.Fatal("older notes must wait for the one-time line")
	}
	if !pushed["v0100-forgotten"] {
		t.Fatal("the owner's older queued forget must still be sent")
	}
	st := d.ms.Status(context.Background())
	if st.OlderNotes != 1 || st.OlderNotesAccount != accountA.Email {
		t.Fatalf("status = %+v, want 1 older note for %s", st, accountA.Email)
	}

	if err := d.ms.ContinueOlderNotes(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.sync()
	if !pushedIDs(w.fleet)["v0100-unsynced"] {
		t.Fatal("older notes must upload once the owner continues")
	}
	if pushedIDs(w.fleet)["v0100-session"] {
		t.Fatal("session notes never upload")
	}
	if got := d.ms.Status(context.Background()).OlderNotes; got != 0 {
		t.Fatalf("OlderNotes after continuing = %d", got)
	}
}

func TestUpgrade_V0100_OlderNotesNeverUploadAfterAnAccountChange(t *testing.T) {
	w := newMemWorld(t)
	w.fleet.enabled = true
	d := w.deviceAt("node-v0100", copyUpgradeProfile(t), 0)
	d.signIn(accountA)
	d.sync()

	d.signIn(accountB)
	d.enable()
	d.sync()
	if err := d.ms.ContinueOlderNotes(context.Background()); err == nil {
		t.Fatal("B must not be able to claim the older notes")
	}
	d.sync()
	if pushedIDs(w.fleet)["v0100-unsynced"] {
		t.Fatal("older notes uploaded after an account change")
	}
	if st := d.ms.Status(context.Background()); st.OlderNotes != 0 || st.PendingPush != 0 {
		t.Fatalf("B's panel counts notes that aren't B's: %+v", st)
	}
	accountChunk(t, d, "v0100-unsynced") // stays on the device

	// The recorded account comes back and can still answer the line.
	d.signIn(accountA)
	if err := d.ms.ContinueOlderNotes(context.Background()); err != nil {
		t.Fatal(err)
	}
	d.sync()
	if !pushedIDs(w.fleet)["v0100-unsynced"] {
		t.Fatal("older notes must upload when the owner returns and continues")
	}
}

// The count in the one-time line must be what really uploads, and leaving sync
// must never wait on the line.
func TestUpgrade_V0100_OneTimeLineCountsOnlyWhatWouldUpload(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	w.fleet.enabled = true
	d := w.deviceAt("node-v0100", copyUpgradeProfile(t), 0)
	d.signIn(accountA)
	d.sync()

	// A recall dirties a note already on Fleet. It isn't an older note to upload.
	// Local scopes can be stale; the count follows what Fleet says push will use.
	if err := d.ms.update(func(s *memSyncState) { s.Scopes = []string{"global"} }); err != nil {
		t.Fatal(err)
	}
	if got := d.ms.Status(ctx).OlderNotes; got != 1 {
		t.Fatalf("OlderNotes = %d, want only the unsynced long-term note", got)
	}
	if _, err := d.ms.Enable(ctx, []string{"global"}, MemoryConsentVersion); err != nil {
		t.Fatal(err)
	}
	if got := d.ms.Status(ctx).OlderNotes; got != 0 {
		t.Fatalf("OlderNotes = %d, but long-term isn't enabled", got)
	}

	if !mayPush(memory.Chunk{ScopeKind: memory.ScopeKindSession, SyncSentAt: time.Now()}, d.ms.scope(), false) {
		t.Fatal("the owner's demotion must not wait for the line")
	}
	if !mayPush(memory.Chunk{ScopeKind: memory.ScopeKindGlobal, SyncedAt: time.Now()}, d.ms.scope(), false) {
		t.Fatal("changes to a note already on Fleet must not wait for the line")
	}
	if mayPush(memory.Chunk{ScopeKind: memory.ScopeKindLongTerm}, d.ms.scope(), false) {
		t.Fatal("an older note must wait for the line")
	}
	other := memory.AccountScope{Account: AccountKey(accountB), LegacyOwner: AccountKey(accountA)}
	if mayPush(memory.Chunk{ScopeKind: memory.ScopeKindSession, SyncSentAt: time.Now()}, other, true) {
		t.Fatal("another account can't demote an older note")
	}
}

// An erase left unfinished by v0.100.2 can't be tied to whoever signs in first.
func TestUpgrade_V0100_InheritedForgetAllIsNotRunForTheFirstAccount(t *testing.T) {
	w := newMemWorld(t)
	w.fleet.enabled = true
	d := w.deviceAt("node-v0100", copyUpgradeProfile(t), 0)
	d.add("kept-on-fleet", memory.ScopeKindGlobal, "already on Fleet")
	if err := d.ms.update(func(s *memSyncState) {
		s.Enabled, s.DisablePending, s.ForgetAllPending = false, true, true
		s.Account, s.LegacyOwner = "", ""
	}); err != nil {
		t.Fatal(err)
	}
	d.signIn(accountB)
	d.ms.RunOnce(context.Background())
	if st := d.ms.state(); st.ForgetAllPending || st.Enabled || st.DisablePending {
		t.Fatalf("state = %+v, want the opt-out finished and the erase dropped", st)
	}
	if w.fleet.forgetAllCount() != 0 {
		t.Fatal("the inherited erase ran under the first account")
	}
	ctx := context.Background()
	for i := 0; i < 2; i++ { // still there on a second read: they stay until dismissed
		if st := d.ms.Status(ctx); !st.InheritedErase || !st.InheritedOptOut {
			t.Fatalf("read %d: both unfinished requests must be reported: %+v", i, st)
		}
	}
	if err := d.ms.DismissNotice(ctx, MemoryNoticeInheritedOptOut); err != nil {
		t.Fatal(err)
	}
	if st := d.ms.Status(ctx); !st.InheritedErase || st.InheritedOptOut {
		t.Fatalf("after dismissing the opt-out: %+v", st)
	}
	if err := d.ms.DismissNotice(ctx, "nonsense"); err == nil {
		t.Fatal("an unknown notice must be refused")
	}
	if _, err := d.ms.Disable(ctx, true, "forget-all"); err != nil {
		t.Fatalf("running it again: %v", err)
	}
	if w.fleet.forgetAllCount() != 1 {
		t.Fatal("running the erase again must reach Fleet")
	}
	if st := d.ms.Status(ctx); st.InheritedErase {
		t.Fatalf("the erase is done, so the notice must go: %+v", st)
	}
}

// Turning sync back on makes the opt-out line untrue, and a dismissal by another
// account changes nothing for the account the notices belong to.
func TestUpgrade_V0100_InheritedNoticesEnd(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	w.fleet.enabled = true
	d := w.deviceAt("node-v0100", copyUpgradeProfile(t), 0)
	if err := d.ms.update(func(s *memSyncState) {
		s.Enabled, s.DisablePending, s.ForgetAllPending = false, true, true
		s.Account, s.LegacyOwner = "", ""
	}); err != nil {
		t.Fatal(err)
	}
	d.signIn(accountA)
	d.ms.RunOnce(ctx)

	d.signIn(accountB)
	if err := d.ms.DismissNotice(ctx, MemoryNoticeInheritedErase); err != nil {
		t.Fatal(err)
	}
	// B's own actions say nothing about A's requests.
	d.enable()
	if _, err := d.ms.Disable(ctx, true, "forget-all"); err != nil {
		t.Fatal(err)
	}
	d.signIn(accountA)
	if st := d.ms.Status(ctx); !st.InheritedErase || !st.InheritedOptOut {
		t.Fatalf("B ended A's notices: %+v", st)
	}
	d.enable()
	if st := d.ms.Status(ctx); st.InheritedOptOut || !st.InheritedErase {
		t.Fatalf("after turning sync back on: %+v", st)
	}
}

// Turned back on from another device: the line ends in that same read, and the
// person's own turn-off later isn't blamed on the earlier request.
func TestUpgrade_V0100_OptOutLineEndsWhenSyncReturnsFromAnotherDevice(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	w.fleet.enabled = true
	d := w.deviceAt("node-v0100", copyUpgradeProfile(t), 0)
	if err := d.ms.update(func(s *memSyncState) {
		s.Enabled, s.DisablePending = false, true
		s.Account, s.LegacyOwner = "", ""
	}); err != nil {
		t.Fatal(err)
	}
	d.signIn(accountA)
	d.ms.RunOnce(ctx)
	if st := d.ms.Status(ctx); !st.InheritedOptOut {
		t.Fatalf("setup: %+v", st)
	}

	w.fleet.mu.Lock()
	w.fleet.enabled = true
	w.fleet.mu.Unlock()
	st := d.ms.Status(ctx)
	if !st.LocalEnabled || st.InheritedOptOut {
		t.Fatalf("the read that picks up the re-enable: %+v", st)
	}
	if _, err := d.ms.Disable(ctx, false, ""); err != nil {
		t.Fatal(err)
	}
	if st := d.ms.Status(ctx); st.InheritedOptOut {
		t.Fatalf("the person's own turn-off was blamed on the earlier request: %+v", st)
	}
}

// The reviewer's reproduction: A is recorded first, B opens Settings first. The
// notices are A's. B must not see them, and A must still get them.
func TestUpgrade_V0100_InheritedNoticesWaitForTheAccountTheyBelongTo(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	w.fleet.enabled = true
	d := w.deviceAt("node-v0100", copyUpgradeProfile(t), 0)
	if err := d.ms.update(func(s *memSyncState) {
		s.Enabled, s.DisablePending, s.ForgetAllPending = false, true, true
		s.Account, s.LegacyOwner = "", ""
	}); err != nil {
		t.Fatal(err)
	}
	d.signIn(accountA)
	d.ms.RunOnce(ctx)

	d.signIn(accountB)
	d.ms.RunOnce(ctx)
	if st := d.ms.Status(ctx); st.InheritedErase || st.InheritedOptOut {
		t.Fatalf("B was shown A's notices: %+v", st)
	}

	d.signIn(accountA)
	st := d.ms.Status(ctx)
	if !st.InheritedErase || !st.InheritedOptOut {
		t.Fatalf("A must still get the notices: %+v", st)
	}
}

// The opt-out line offers to turn sync back on, which a paused org can't do. It
// waits out the pause; the erase, which a paused org can do, doesn't.
func TestUpgrade_V0100_InheritedOptOutWaitsOutAnOrgPause(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	w.fleet.enabled = true
	d := w.deviceAt("node-v0100", copyUpgradeProfile(t), 0)
	if err := d.ms.update(func(s *memSyncState) {
		s.Enabled, s.DisablePending, s.ForgetAllPending = false, true, true
		s.Account, s.LegacyOwner = "", ""
	}); err != nil {
		t.Fatal(err)
	}
	d.signIn(accountA)
	d.ms.RunOnce(ctx)

	entitled := d.caps
	d.caps = &Capabilities{Paused: true, PausedCategory: "security", FetchedAt: time.Now()}
	st := d.ms.Status(ctx)
	if !st.OrgPaused || !st.InheritedErase || st.InheritedOptOut {
		t.Fatalf("while paused: %+v", st)
	}
	d.caps = entitled
	if st := d.ms.Status(ctx); !st.InheritedErase || !st.InheritedOptOut {
		t.Fatalf("after the pause: %+v", st)
	}
}

// A note written before its token was confirmed belongs to that account for good,
// even if the account's token key later changes, and its queued delete still goes.
func TestAccountGuard_PendingNoteStaysOwnedAfterTheTokenKeyChanges(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountB)
	d.enable()
	d.sync()

	saveTestTokens(t, "user-b-new-subject") // this token isn't confirmed yet
	d.add("window", memory.ScopeKindLongTerm, "written before confirmation")
	if got := accountChunk(t, d, "window").Account; got != memory.PendingAccount(TokenIdentityKey()) {
		t.Fatalf("stamp = %q", got)
	}
	d.enrolled(accountB) // confirmed: the same account, under this token
	d.sync()
	if got := accountChunk(t, d, "window").Account; got != AccountKey(accountB) {
		t.Fatalf("after confirmation = %q", got)
	}
	if !pushedIDs(w.fleet)["window"] {
		t.Fatal("the note must upload once confirmed")
	}

	saveTestTokens(t, "user-b-third-subject") // the key changes again
	d.enrolled(accountB)
	if err := memory.RemoveForSync(ctx, d.store, d.outbox, "window"); err != nil {
		t.Fatal(err)
	}
	d.sync()
	if d.outbox.Has("window") {
		t.Fatal("the delete must reach Fleet, not stay queued")
	}
}

// ── Option A: forget-all ────────────────────────────────────────────────────

// The device that runs forget-all erases its own copy, every scope, and nothing
// it erased can upload again when sync returns (legal D157).
func TestForgetAll_ErasesThisDeviceAndNothingUploadsAgain(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("synced", memory.ScopeKindLongTerm, "on Fleet")
	d.sync()
	d.add("session", memory.ScopeKindSession, "session note")
	d.add("unsynced", memory.ScopeKindLongTerm, "never uploaded")
	w.wall.advance(time.Second)
	mark := len(w.fleet.pushLog())

	if _, err := d.ms.Disable(ctx, true, "forget-all"); err != nil {
		t.Fatal(err)
	}
	all, _ := d.store.ListAll(ctx)
	if len(all) != 0 {
		t.Fatalf("left on the device: %+v", all)
	}
	if st := d.ms.state(); st.LocalErasePending != "" || st.AppliedErase == "" {
		t.Fatalf("state = %+v", st)
	}
	d.enable()
	d.sync()
	d.sync()
	for _, req := range w.fleet.pushLog()[mark:] {
		for _, it := range req.Items {
			if it.Op != "forget" {
				t.Fatalf("%s uploaded again", it.ID)
			}
		}
	}
}

// Notes made signed out, and another account's, survive.
func TestForgetAll_KeepsSignedOutAndOtherAccountsNotes(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountB)
	d.enable()
	d.add("b-note", memory.ScopeKindLongTerm, "B's")
	d.sync()
	if err := ClearTokens(); err != nil {
		t.Fatal(err)
	}
	d.signIn(Identity{})
	d.add("offline", memory.ScopeKindLongTerm, "made signed out")
	d.signIn(accountA)
	d.enable()
	d.add("a-note", memory.ScopeKindLongTerm, "A's")
	d.sync()
	w.wall.advance(time.Second)

	if _, err := d.ms.Disable(ctx, true, "forget-all"); err != nil {
		t.Fatal(err)
	}
	accountChunk(t, d, "b-note")
	accountChunk(t, d, "offline")
	all, _ := d.store.ListAll(ctx)
	if len(all) != 2 {
		t.Fatalf("left = %+v", all)
	}
}

// Older notes go whichever account runs the erase (legal, Option A).
func TestUpgrade_V0100_ForgetAllErasesOlderNotesWhicheverAccountRunsIt(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	w.fleet.enabled = true
	d := w.deviceAt("node-v0100", copyUpgradeProfile(t), 0)
	d.signIn(accountA)
	d.sync()
	d.signIn(accountB)
	d.enable()
	d.sync()
	w.wall.advance(time.Second)
	if _, err := d.ms.Disable(ctx, true, "forget-all"); err != nil {
		t.Fatal(err)
	}
	all, _ := d.store.ListAll(ctx)
	if len(all) != 0 {
		t.Fatalf("older notes left: %+v", all)
	}
}

// Fleet's erase succeeded but the process died before this device finished: it
// finishes on the next cycle, and nothing uploads first.
func TestForgetAll_LocalEraseSurvivesACrash(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("kept-by-crash", memory.ScopeKindLongTerm, "x")
	w.wall.advance(time.Second)
	hlc := d.clock.Tick()
	if err := d.ms.update(func(s *memSyncState) { s.LocalErasePending = hlc }); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewMemorySync(MemorySyncConfig{Client: d.ms.cfg.Client, Store: d.store, Clock: d.clock,
		Outbox: d.outbox, DataDir: d.dir, Caps: func() *Capabilities { return d.caps }, Lanes: d.lanes, Now: w.wall.now})
	if err != nil {
		t.Fatal(err)
	}
	reopened.RunOnce(ctx)
	if all, _ := d.store.ListAll(ctx); len(all) != 0 {
		t.Fatalf("left: %+v", all)
	}
	if pushedIDs(w.fleet)["kept-by-crash"] {
		t.Fatal("uploaded before the erase finished")
	}
	if st := reopened.state(); st.LocalErasePending != "" || st.AppliedErase != hlc {
		t.Fatalf("state = %+v", st)
	}
}

// Fleet's D157 signal: a device with an empty cursor learns of the erase from
// erased_before on a pull that isn't a reset, applies it once, and doesn't upload
// what it erased.
func TestEmptyCursorPull_AppliesAnEraseOnce(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.add("older-than-erase", memory.ScopeKindLongTerm, "never synced")
	w.wall.advance(time.Second)
	hlc := d.clock.Tick()
	w.wall.advance(time.Second)
	w.fleet.mu.Lock()
	w.fleet.offerErasedBefore = hlc
	w.fleet.mu.Unlock()

	d.enable()
	d.sync()
	if all, _ := d.store.ListAll(ctx); len(all) != 0 {
		t.Fatalf("left: %+v", all)
	}
	if pushedIDs(w.fleet)["older-than-erase"] {
		t.Fatal("an erased note uploaded")
	}
	if got := d.ms.state().AppliedErase; got != hlc {
		t.Fatalf("AppliedErase = %q", got)
	}

	// Offered again on a later empty-cursor pull: the newer note survives.
	d.add("newer", memory.ScopeKindLongTerm, "after the erase")
	if err := d.ms.update(func(s *memSyncState) { s.Cursor = "" }); err != nil {
		t.Fatal(err)
	}
	d.sync()
	accountChunk(t, d, "newer")
}

// ── Review of Option A: what would let erased notes back ────────────────────

// failingEraseStore fails DeleteCreatedBefore until told otherwise.
type failingEraseStore struct {
	memory.SyncStore
	failures int
}

func (f *failingEraseStore) DeleteCreatedBefore(ctx context.Context, hlc string, epoch time.Time, scope memory.AccountScope) (int, error) {
	if f.failures > 0 {
		f.failures--
		return 0, errors.New("disk full")
	}
	return f.SyncStore.DeleteCreatedBefore(ctx, hlc, epoch, scope)
}

// A failed local erase says so, keeps its markers, and nothing syncs until done.
func TestForgetAll_FailedLocalEraseIsReportedAndNothingUploads(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("synced", memory.ScopeKindLongTerm, "on Fleet")
	d.sync()
	store := &failingEraseStore{SyncStore: d.store, failures: 2}
	ms, err := NewMemorySync(MemorySyncConfig{Client: d.ms.cfg.Client, Store: store, Clock: d.clock, Outbox: d.outbox,
		DataDir: d.dir, Caps: func() *Capabilities { return d.caps }, Lanes: d.lanes, Now: w.wall.now})
	if err != nil {
		t.Fatal(err)
	}
	mark := len(w.fleet.pushLog())
	if _, err := ms.Disable(ctx, true, "forget-all"); err == nil {
		t.Fatal("a failed local erase must be reported")
	}
	if st := ms.Status(ctx); !st.LocalErasePending {
		t.Fatalf("Settings must show the unfinished erase: %+v", st)
	}
	if c := accountChunk(t, d, "synced"); c.SyncedAt.IsZero() {
		t.Fatal("markers cleared before the erase finished")
	}
	w.fleet.mu.Lock()
	w.fleet.enabled = true
	w.fleet.mu.Unlock()
	ms.mu.Lock()
	ms.st.Enabled = true
	ms.mu.Unlock()
	requests := w.fleet.requestCount()
	ms.RunOnce(ctx) // still failing
	if n := w.fleet.requestCount(); n != requests {
		t.Fatalf("%d requests while the erase is unfinished", n-requests)
	}
	if s := d.lanes.Snapshot(LaneMemorySync); s.Reason != "local_erase" {
		t.Fatalf("lane = %+v", s)
	}
	ms.RunOnce(ctx) // recovers
	if all, _ := d.store.ListAll(ctx); len(all) != 0 {
		t.Fatalf("left: %+v", all)
	}
	for _, req := range w.fleet.pushLog()[mark:] {
		for _, it := range req.Items {
			if it.Op != "forget" {
				t.Fatalf("%s uploaded again", it.ID)
			}
		}
	}
}

// This device's clock can be ahead of Fleet's. Its notes are still older than the
// request, so they go, and none uploads again.
func TestForgetAll_ClockAheadOfFleetStillErases(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-fast", 2*time.Minute)
	d.signIn(accountA)
	d.enable()
	d.add("synced", memory.ScopeKindLongTerm, "on Fleet")
	d.add("session", memory.ScopeKindSession, "local")
	d.sync()
	mark := len(w.fleet.pushLog())
	if _, err := d.ms.Disable(ctx, true, "forget-all"); err != nil {
		t.Fatal(err)
	}
	if all, _ := d.store.ListAll(ctx); len(all) != 0 {
		t.Fatalf("left inside the skew: %+v", all)
	}
	d.enable()
	d.sync()
	for _, req := range w.fleet.pushLog()[mark:] {
		for _, it := range req.Items {
			if it.Op != "forget" {
				t.Fatalf("%s uploaded again", it.ID)
			}
		}
	}
}

// The retry of a failed forget-all can come long after the request. Notes made in
// between aren't part of it.
func TestForgetAll_DelayedRetryKeepsNotesMadeAfterTheRequest(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("before", memory.ScopeKindLongTerm, "before the request")
	d.sync()
	w.fleet.mu.Lock()
	w.fleet.failPut = 3
	w.fleet.mu.Unlock()
	if _, err := d.ms.Disable(ctx, true, "forget-all"); err == nil {
		t.Fatal("setup: the first attempt must fail")
	}
	w.wall.advance(72 * time.Hour)
	d.add("after", memory.ScopeKindSession, "made after the request")
	d.ms.RunOnce(ctx)
	if d.ms.state().ForgetAllPending {
		t.Fatalf("setup: the retry must finish: %+v", d.ms.state())
	}
	accountChunk(t, d, "after")
	all, _ := d.store.ListAll(ctx)
	if len(all) != 1 {
		t.Fatalf("left: %+v", all)
	}
}

// A push can start another reset just as an erase races it. The signal on the next
// empty-cursor pull must still apply, and nothing uploads first.
func TestEmptyCursorPull_ErasesEvenDuringAnotherReset(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("old", memory.ScopeKindLongTerm, "older than the erase")
	d.add("old-session", memory.ScopeKindSession, "older too")
	w.wall.advance(time.Second)
	hlc := d.clock.Tick()
	w.wall.advance(time.Second)
	if err := d.ms.beginReset(ctx, "cursor_expired", ""); err != nil {
		t.Fatal(err)
	}
	w.fleet.mu.Lock()
	w.fleet.offerErasedBefore = hlc
	w.fleet.mu.Unlock()
	d.sync()
	if all, _ := d.store.ListAll(ctx); len(all) != 0 {
		t.Fatalf("left: %+v", all)
	}
	if pushedIDs(w.fleet)["old"] {
		t.Fatal("an erased note uploaded")
	}
	if got := d.ms.state().AppliedErase; got != hlc {
		t.Fatalf("AppliedErase = %q", got)
	}
}

// Fleet offering back an erase this device already finished can't take newer notes.
func TestForgetAll_OwnEraseOfferedBackDoesNothingMore(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-slow", -2*time.Minute)
	d.signIn(accountA)
	d.enable()
	d.sync()
	w.wall.advance(time.Second)
	if _, err := d.ms.Disable(ctx, true, "forget-all"); err != nil {
		t.Fatal(err)
	}
	applied := laterErasedBefore(d.ms.state().AppliedErase)
	if err := d.ms.update(func(s *memSyncState) { s.AppliedErase = applied }); err != nil {
		t.Fatal(err)
	}
	d.add("newer", memory.ScopeKindSession, "made after the erase, on a slow clock")
	w.fleet.mu.Lock()
	w.fleet.offerErasedBefore = applied
	w.fleet.offerErasedReset = applied
	w.fleet.mu.Unlock()
	d.enable()
	w.wall.advance(5 * time.Minute) // Fleet's clock passes the note's on this slow device
	d.sync()
	accountChunk(t, d, "newer")
}

// An identity with no token record proves nothing about this token.
func TestAccount_IdentityWithNoTokenRecordIsntTrusted(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	if err := SaveIdentity(d.dir, accountA); err != nil { // no TokenKey
		t.Fatal(err)
	}
	view := CurrentAccountView(d.dir)
	if view.Account != "" || view.Stamp != memory.PendingAccount(TokenIdentityKey()) {
		t.Fatalf("view = %+v", view)
	}
}

// A sync turned back on elsewhere doesn't undo an unfinished erase: a later plain
// "Turn off" must not run it, or erase this device, unasked.
func TestForgetAll_UnfinishedEraseKeepsSyncOffAgainstAReEnable(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("note", memory.ScopeKindLongTerm, "keep unless asked")
	d.sync()
	if err := d.ms.update(func(s *memSyncState) {
		s.Enabled, s.DisablePending, s.ForgetAllPending, s.EraseCutoff = false, false, true, d.clock.Tick()
	}); err != nil {
		t.Fatal(err)
	}
	w.fleet.mu.Lock()
	w.fleet.enabled = true
	w.fleet.mu.Unlock()
	if st := d.ms.Status(ctx); st.LocalEnabled {
		t.Fatal("the re-enable elsewhere switched sync back on over an unfinished erase")
	}
	if st := d.ms.state(); !st.ForgetAllPending {
		t.Fatalf("state = %+v", st)
	}
}

// A request from v0.100.3 promised only Fleet's copy would go. It finishes as
// promised, across the upgrade, with no erase of this device.
func TestUpgrade_ForgetAllFromAnEarlierVersionKeepsThisDevice(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	d.enable()
	d.add("note", memory.ScopeKindSession, "made under the old promise")
	d.add("was-synced", memory.ScopeKindLongTerm, "on Fleet before the erase")
	d.sync()
	if err := d.ms.update(func(s *memSyncState) {
		s.Enabled, s.DisablePending, s.ForgetAllPending, s.EraseCutoff = false, true, true, ""
	}); err != nil {
		t.Fatal(err)
	}
	d.ms.RunOnce(ctx)
	st := d.ms.state()
	if st.ForgetAllPending || st.LocalErasePending != "" {
		t.Fatalf("state = %+v", st)
	}
	if w.fleet.forgetAllCount() != 1 {
		t.Fatal("Fleet's erase must still finish")
	}
	accountChunk(t, d, "note")
	if st.AppliedErase == "" {
		t.Fatal("Fleet offering this erase back must not erase the device later")
	}
	if c := accountChunk(t, d, "was-synced"); !c.SyncedAt.IsZero() {
		t.Fatal("as promised, it must be able to upload again if sync returns")
	}
}

// A device with a fast clock stamps notes later than Fleet's time. They still came
// before the erase, so they go, and none uploads.
func TestEmptyCursorPull_FastClockErasesNotesMadeBeforeTheErase(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-fast", 2*time.Minute)
	d.signIn(accountA)
	d.add("older", memory.ScopeKindLongTerm, "30s before the erase")
	w.wall.advance(30 * time.Second)
	erased := memory.FormatHLC(w.wall.now().UnixMilli(), 0, "fleet")
	w.wall.advance(time.Second)
	w.fleet.mu.Lock()
	w.fleet.offerErasedBefore = erased
	w.fleet.mu.Unlock()
	d.enable()
	d.sync()
	if all, _ := d.store.ListAll(ctx); len(all) != 0 {
		t.Fatalf("left: %+v", all)
	}
	if pushedIDs(w.fleet)["older"] {
		t.Fatal("an erased note uploaded")
	}
}

func TestEnable_AbandonsAnUnfinishedEraseAndItsCutoff(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	if err := d.ms.update(func(s *memSyncState) { s.ForgetAllPending, s.EraseCutoff = true, "1" }); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ms.Enable(ctx, []string{"long_term"}, MemoryConsentVersion); err != nil {
		t.Fatal(err)
	}
	if st := d.ms.state(); st.ForgetAllPending || st.EraseCutoff != "" {
		t.Fatalf("state = %+v", st)
	}
}

// Fleet's time reaches this device's clock, so notes made after an erase sort after it.
func TestPull_ObservesErasedBefore(t *testing.T) {
	w := newMemWorld(t)
	d := w.device("node-slow", 0)
	d.signIn(accountA)
	ahead := memory.FormatHLC(w.wall.now().Add(time.Minute).UnixMilli(), 0, "fleet")
	w.fleet.mu.Lock()
	w.fleet.offerErasedBefore = ahead
	w.fleet.mu.Unlock()
	d.enable()
	d.sync()
	if got := d.clock.Tick(); got <= ahead {
		t.Fatalf("clock %q didn't pass erased_before %q", got, ahead)
	}
}

// laterErasedBefore is an erased_before that sorts after every stamp this test's
// clocks make, the way Fleet's clock can sit ahead of a slow device's.
func laterErasedBefore(string) string {
	return memory.FormatHLC(time.Now().Add(24*time.Hour).UnixMilli(), 0, "fleet")
}

// A wrong Date header can't reach far: an erase can't be undone.
func TestEmptyCursorPull_WrongDateHeaderIsBounded(t *testing.T) {
	ctx := context.Background()
	w := newMemWorld(t)
	d := w.device("node-1", 0)
	d.signIn(accountA)
	erased := memory.FormatHLC(w.wall.now().UnixMilli(), 0, "fleet")
	w.wall.advance(10 * time.Minute)
	d.add("well-after", memory.ScopeKindSession, "10 minutes after the erase")
	w.fleet.mu.Lock()
	w.fleet.offerErasedBefore = erased
	w.fleet.dateOffset = -24 * time.Hour // this device looks a day ahead
	w.fleet.mu.Unlock()
	d.enable()
	d.ms.RunOnce(ctx)
	accountChunk(t, d, "well-after")
}
