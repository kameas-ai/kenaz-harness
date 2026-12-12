package fleet

// Org-controlled telemetry and Offload (owner rule 2026-12-08; kenaz-fleet
// #663-#665): decode of the new optional fields, the PUT 200 +
// ignored_classes path, the on-device consent gate following the org, and
// MeML.IsEffective without an ack under org control. Absent fields must leave
// every behaviour unchanged.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeOrgOptInsFleet serves GET and PUT /api/v1/me/telemetry-opt-ins. While
// controlled it answers a PUT 200 with ignored_classes and keeps orgVector.
type fakeOrgOptInsFleet struct {
	mu         sync.Mutex
	controlled bool
	orgVector  []TelemetryOptInItem
	puts       int
	gets       int
	putBody    string // raw 200 body to send; "" = derive
}

func (f *fakeOrgOptInsFleet) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/v1/me/telemetry-opt-ins" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.Method {
	case http.MethodGet:
		f.gets++
		body := map[string]any{"opt_ins": f.orgVector}
		if f.controlled {
			body["controlled_by"] = "org"
			body["message"] = "Your organization manages telemetry."
			body["org_setting_editable"] = false
		}
		_ = json.NewEncoder(w).Encode(body)
	case http.MethodPut:
		f.puts++
		var req updateTelemetryOptInsRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if f.putBody != "" {
			_, _ = w.Write([]byte(f.putBody))
			return
		}
		if !f.controlled {
			f.orgVector = req.Updates
			w.WriteHeader(http.StatusNoContent)
			return
		}
		ignored := []string{}
		for _, u := range req.Updates {
			ignored = append(ignored, u.Class)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ignored_classes": ignored})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *fakeOrgOptInsFleet) counts() (gets, puts int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gets, f.puts
}

func optedInClasses(items []TelemetryOptInItem) []string {
	var out []string
	for _, it := range items {
		if it.OptedIn {
			out = append(out, it.Class)
		}
	}
	slices.Sort(out)
	return out
}

func TestGetTelemetryOptInsState_DecodesOrgControl(t *testing.T) {
	if !tryInstallFakeTokens(t) {
		t.Skip("OS keychain unavailable")
	}
	f := &fakeOrgOptInsFleet{controlled: true, orgVector: TierOptInUpdates(ConsentAggregate)}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newTestClient(t, srv)

	st, err := c.GetTelemetryOptInsState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.OrgControlled() || st.ControlledBy != "org" || st.Message != "Your organization manages telemetry." || st.OrgSettingEditable {
		t.Fatalf("present: %+v", st)
	}
	if len(st.OptIns) != len(f.orgVector) {
		t.Fatalf("opt-ins: %+v", st.OptIns)
	}

	f.mu.Lock()
	f.controlled = false
	f.mu.Unlock()
	st, err = c.GetTelemetryOptInsState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.OrgControlled() || st.ControlledBy != "" || st.Message != "" {
		t.Fatalf("absent fields must mean member-controlled: %+v", st)
	}
	// The older accessor still returns just the vector.
	items, err := c.GetTelemetryOptIns(context.Background())
	if err != nil || len(items) != len(f.orgVector) {
		t.Fatalf("GetTelemetryOptIns: %v %v", items, err)
	}
}

func TestPutTelemetryOptIns_200IgnoredClassesIsSuccess(t *testing.T) {
	if !tryInstallFakeTokens(t) {
		t.Skip("OS keychain unavailable")
	}
	f := &fakeOrgOptInsFleet{controlled: true}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newTestClient(t, srv)
	ctx := context.Background()

	res, err := c.PutTelemetryOptInsWithNoticeResult(ctx, TierOptInUpdates(ConsentFull), "")
	if err != nil {
		t.Fatalf("PUT 200 + ignored_classes must be a success: %v", err)
	}
	if !res.OrgControlled() || len(res.IgnoredClasses) != len(CeilingClasses()) {
		t.Fatalf("result: %+v", res)
	}
	if err := c.PutTelemetryOptIns(ctx, TierOptInUpdates(ConsentFull)); err != nil {
		t.Fatalf("PutTelemetryOptIns: %v", err)
	}

	// Absent / unreadable bodies: success, no org control.
	for _, body := range []string{`{}`, `not json`, `{"ignored_classes":[]}`} {
		f.mu.Lock()
		f.putBody = body
		f.mu.Unlock()
		res, err := c.PutTelemetryOptInsWithNoticeResult(ctx, TierOptInUpdates(ConsentFull), "")
		if err != nil || res.OrgControlled() {
			t.Fatalf("body %q: res=%+v err=%v", body, res, err)
		}
	}
	f.mu.Lock()
	f.putBody, f.controlled = "", false
	f.mu.Unlock()
	res, err = c.PutTelemetryOptInsWithNoticeResult(ctx, TierOptInUpdates(ConsentFull), "")
	if err != nil || res.OrgControlled() {
		t.Fatalf("204: res=%+v err=%v", res, err)
	}
}

// A PUT Fleet answers with ignored_classes is a success but NOT confirmed,
// and the org's vector — re-read from Fleet — is what the callback adopts, never the
// member's.
func TestTelemetryOptInPusher_OrgControlled_AdoptsOrgVectorNoRetry(t *testing.T) {
	if !tryInstallFakeTokens(t) {
		t.Skip("OS keychain unavailable")
	}
	org := TierOptInUpdates(ConsentAggregate)
	f := &fakeOrgOptInsFleet{controlled: true, orgVector: org}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newTestClient(t, srv)

	p := NewTelemetryOptInPusher(t.TempDir(), func() *Client { return c })
	var mu sync.Mutex
	var pushed [][]TelemetryOptInItem
	var states []TelemetryOptInsState
	p.SetOnPushed(func(items []TelemetryOptInItem) { mu.Lock(); pushed = append(pushed, items); mu.Unlock() })
	p.SetOnServerState(func(st TelemetryOptInsState) { mu.Lock(); states = append(states, st); mu.Unlock() })

	if err := p.Push(context.Background(), ConsentFull); err != nil {
		t.Fatalf("Push under org control must succeed: %v", err)
	}
	// Not confirmed: Fleet does not hold the member's tier. (The settings
	// layer skips Reconcile while the org is in control, so nothing retries;
	// see TestOrgControl_PutIgnored_LanesGetTheOrgVector.)
	if p.ConfirmedLevel() != "" || !p.Pending(ConsentFull) {
		t.Fatalf("an org-controlled PUT was confirmed: %q", p.ConfirmedLevel())
	}
	if _, puts := f.counts(); puts != 1 {
		t.Fatalf("PUTs = %d, want 1", puts)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(pushed) != 0 {
		t.Fatalf("the member's vector reached the lanes: %v", pushed)
	}
	if len(states) != 1 || !states[0].OrgControlled() {
		t.Fatalf("server state not adopted: %+v", states)
	}
	if got, want := optedInClasses(states[0].OptIns), optedInClasses(org); !slices.Equal(got, want) {
		t.Fatalf("adopted %v, want the org's %v", got, want)
	}
}

// Without SetOnServerState the re-read org vector goes to OnPushed.
func TestTelemetryOptInPusher_OrgControlled_FallbackToOnPushed(t *testing.T) {
	if !tryInstallFakeTokens(t) {
		t.Skip("OS keychain unavailable")
	}
	org := TierOptInUpdates(ConsentNone)
	f := &fakeOrgOptInsFleet{controlled: true, orgVector: org}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newTestClient(t, srv)
	p := NewTelemetryOptInPusher(t.TempDir(), func() *Client { return c })
	var got []TelemetryOptInItem
	p.SetOnPushed(func(items []TelemetryOptInItem) { got = items })
	if err := p.Push(context.Background(), ConsentFull); err != nil {
		t.Fatal(err)
	}
	if len(optedInClasses(got)) != 0 {
		t.Fatalf("member vector adopted instead of the org's: %v", optedInClasses(got))
	}
}

func TestOrgConsentLevelFromOptIns(t *testing.T) {
	cases := []struct {
		name  string
		items []TelemetryOptInItem
		want  ConsentLevel
	}{
		{"none", TierOptInUpdates(ConsentNone), ConsentNone},
		{"aggregate", TierOptInUpdates(ConsentAggregate), ConsentAggregate},
		{"full", TierOptInUpdates(ConsentFull), ConsentFull},
		{"errors only", []TelemetryOptInItem{{Class: "harness.errors", OptedIn: true}}, ConsentAggregate},
		{"unknown class never raises", []TelemetryOptInItem{{Class: "not.a.class", OptedIn: true}}, ConsentNone},
		{"nil", nil, ConsentNone},
	}
	for _, tc := range cases {
		if got := OrgConsentLevelFromOptIns(tc.items); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The local tier is overridden while the org controls telemetry, in both
// directions; the snapshot survives a restart; clearing it restores the
// member's own tier; the tier clamp still applies.
func TestTelemetryConsent_OrgControlOverridesLocalTier(t *testing.T) {
	dir := t.TempDir()
	tier := "enterprise"
	reader := TierReaderFunc(func() string { return tier })
	c, err := NewTelemetryConsent(dir, reader)
	if err != nil {
		t.Fatal(err)
	}
	if c.EffectiveLevel() != ConsentNone {
		t.Fatal("default must be none")
	}
	orgFull := NewTelemetryOrgControl(TelemetryOptInsState{ControlledBy: "org", OptIns: TierOptInUpdates(ConsentFull), Message: "m"})
	if err := c.SetOrgControl(orgFull); err != nil {
		t.Fatal(err)
	}
	if got := c.EffectiveLevel(); got != ConsentFull {
		t.Fatalf("member none, org full: effective %q, want full", got)
	}
	if c.Level() != ConsentNone {
		t.Fatal("the member's stored tier must be kept underneath")
	}

	// Restart: the org snapshot is read back.
	c2, err := NewTelemetryConsent(dir, reader)
	if err != nil {
		t.Fatal(err)
	}
	if got := c2.EffectiveLevel(); got != ConsentFull || c2.OrgControl() == nil || c2.OrgControl().Message != "m" {
		t.Fatalf("after restart: effective %q, org %+v", got, c2.OrgControl())
	}

	// Member full, org none: the org wins.
	if err := c2.SetLevel(ConsentFull); err != nil {
		t.Fatal(err)
	}
	if err := c2.SetOrgControl(NewTelemetryOrgControl(TelemetryOptInsState{ControlledBy: "org", OptIns: TierOptInUpdates(ConsentNone)})); err != nil {
		t.Fatal(err)
	}
	if got := c2.EffectiveLevel(); got != ConsentNone {
		t.Fatalf("member full, org none: effective %q, want none", got)
	}

	// Tier clamp still applies under org control.
	_ = c2.SetOrgControl(orgFull)
	tier = "pro"
	if got := c2.EffectiveLevel(); got != ConsentNone {
		t.Fatalf("org full on a pro tier must clamp, got %q", got)
	}
	tier = "enterprise"

	// Cleared (Fleet no longer reports org control): the member's tier again.
	if err := c2.SetOrgControl(NewTelemetryOrgControl(TelemetryOptInsState{OptIns: TierOptInUpdates(ConsentNone)})); err != nil {
		t.Fatal(err)
	}
	if got := c2.EffectiveLevel(); got != ConsentFull || c2.OrgControlled() {
		t.Fatalf("after clearing: effective %q, want the member's full", got)
	}
	c3, _ := NewTelemetryConsent(dir, reader)
	if c3.OrgControlled() {
		t.Fatal("cleared org control came back after a restart")
	}
}

// ── ML ──────────────────────────────────────────────────────────────────────

func TestDecodeMeML_OrgControlled(t *testing.T) {
	// Effective without an ack is valid ONLY under org control.
	noAck := strings.Replace(effectiveBody, `"notice_acked_at":"2026-10-09T12:00:00Z"`, `"notice_acked_at":null`, 1)
	if _, err := DecodeMeML([]byte(noAck)); err == nil {
		t.Fatal("absent org_controlled: effective without an ack must still be refused")
	}
	org := strings.Replace(noAck, "{", `{"org_controlled":true,`, 1)
	m, err := DecodeMeML([]byte(org))
	if err != nil {
		t.Fatalf("org-controlled decode: %v", err)
	}
	if !m.OrgControlled || !m.IsEffective() {
		t.Fatalf("org-controlled, effective, no ack: IsEffective=%v %+v", m.IsEffective(), m)
	}
	m.AIUsageAllowed = true
	if !m.AIUsageEffective() {
		t.Fatal("AIUsageEffective must build on the org-controlled IsEffective")
	}

	// org_controlled with effective=false is not effective.
	off := strings.Replace(contractExample, "{", `{"org_controlled":true,`, 1)
	m, err = DecodeMeML([]byte(off))
	if err != nil || m.IsEffective() {
		t.Fatalf("org-controlled off: %v %+v", err, m)
	}

	// Explicit false and null behave like absent.
	for _, v := range []string{"false", "null"} {
		m, err := DecodeMeML([]byte(strings.Replace(effectiveBody, "{", `{"org_controlled":`+v+`,`, 1)))
		if err != nil || m.OrgControlled || !m.IsEffective() {
			t.Fatalf("org_controlled %s: %v %+v", v, err, m)
		}
	}
	if _, err := DecodeMeML([]byte(strings.Replace(effectiveBody, "{", `{"org_controlled":"yes",`, 1))); err == nil {
		t.Fatal("a non-bool org_controlled must be a decode error")
	}
}

// ClearConfirmed makes the next Reconcile push again.
func TestTelemetryOptInPusher_ClearConfirmed(t *testing.T) {
	if !tryInstallFakeTokens(t) {
		t.Skip("OS keychain unavailable")
	}
	f := &fakeOrgOptInsFleet{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c := newTestClient(t, srv)
	p := NewTelemetryOptInPusher(t.TempDir(), func() *Client { return c })
	if err := p.Push(context.Background(), ConsentAggregate); err != nil {
		t.Fatal(err)
	}
	if p.Pending(ConsentAggregate) {
		t.Fatal("setup: not confirmed")
	}
	if err := p.ClearConfirmed(); err != nil {
		t.Fatal(err)
	}
	if !p.Pending(ConsentAggregate) {
		t.Fatal("ClearConfirmed left the marker")
	}
	if err := p.Reconcile(context.Background(), ConsentAggregate); err != nil {
		t.Fatal(err)
	}
	if _, puts := f.counts(); puts != 2 {
		t.Fatalf("PUTs = %d, want 2", puts)
	}
}

// SetOrgControl serialises and writes atomically: concurrent writers leave a
// readable snapshot that matches the in-memory state, and no temp files.
func TestTelemetryConsent_SetOrgControlConcurrentAtomic(t *testing.T) {
	dir := t.TempDir()
	c, err := NewTelemetryConsent(dir, TierReaderFunc(func() string { return "enterprise" }))
	if err != nil {
		t.Fatal(err)
	}
	full := NewTelemetryOrgControl(TelemetryOptInsState{ControlledBy: "org", OptIns: TierOptInUpdates(ConsentFull)})
	none := NewTelemetryOrgControl(TelemetryOptInsState{ControlledBy: "org", OptIns: TierOptInUpdates(ConsentNone)})
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			oc := full
			if i%2 == 0 {
				oc = none
			}
			if err := c.SetOrgControl(oc); err != nil {
				t.Error(err)
			}
			_ = c.EffectiveLevel()
		}(i)
	}
	wg.Wait()
	c2, err := NewTelemetryConsent(dir, TierReaderFunc(func() string { return "enterprise" }))
	if err != nil {
		t.Fatal(err)
	}
	if c2.OrgControl() == nil || c2.OrgControl().Level != c.OrgControl().Level {
		t.Fatalf("persisted %+v, in memory %+v", c2.OrgControl(), c.OrgControl())
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "fleet"))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}
