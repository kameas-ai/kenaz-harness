package settings

// Org-controlled telemetry and Offload, end to end through the settings layer
// (owner rule 2026-12-08; kenaz-fleet #663-#665). The reconcile rig drives the
// real OTLP pipeline, so "export follows the org" is asserted on wire bytes.

import (
	"context"
	"strings"
	"testing"

	"github.com/kameas-ai/kenaz-harness/core/fleet"
)

const orgTelemetryMessage = "Your organization manages telemetry for every member."

func (f *reconcileFleet) setOrgControlled(on bool, items []fleet.TelemetryOptInItem) {
	f.mu.Lock()
	f.orgControlled, f.orgMessage, f.optIns = on, orgTelemetryMessage, items
	f.mu.Unlock()
}

func (f *reconcileFleet) putCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.optInPuts
}

func toolInvokedEvents(t *testing.T, f *reconcileFleet) int {
	t.Helper()
	n := 0
	for _, e := range f.events(t) {
		if e.kind == "harness.tool_invoked" {
			n++
		}
	}
	return n
}

// The member never opted in (local tier none). The org opts everyone in: the
// device exports, and the panel gets Fleet's message verbatim.
func TestOrgControl_MemberNeverOptedIn_OrgOnExports(t *testing.T) {
	r := newReconcileRig(t, fleet.ConsentNone)
	ctx := context.Background()
	r.fleet.setOrgControlled(true, fleet.TierOptInUpdates(fleet.ConsentFull))
	if _, err := r.api.FleetRefreshIdentity(ctx); err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if !r.pipeline.Active() {
		t.Fatal("org opted every member in, but export is off (the local tier still decides)")
	}
	r.work(t, "s1")
	r.flush()
	if len(r.fleet.events(t)) == 0 {
		t.Fatal("nothing exported under the org's setting")
	}
	st, _ := r.api.FleetTelemetryStatus(ctx)
	if st.ControlledBy != "org" || st.OrgMessage != orgTelemetryMessage {
		t.Errorf("status = %q / %q, want org + Fleet's message verbatim", st.ControlledBy, st.OrgMessage)
	}
	if st.StoredConsent != "none" || st.EffectiveConsent != "full" {
		t.Errorf("stored %q effective %q, want none / full", st.StoredConsent, st.EffectiveConsent)
	}
}

// The member opted in fully; the org turns telemetry off: export stops.
func TestOrgControl_MemberFull_OrgOffStopsExport(t *testing.T) {
	r := newReconcileRig(t, fleet.ConsentFull)
	ctx := context.Background()
	if !r.pipeline.Active() {
		t.Fatal("setup: not exporting")
	}
	r.fleet.setOrgControlled(true, fleet.TierOptInUpdates(fleet.ConsentNone))
	r.api.RefreshTelemetryPreferences(ctx)
	if r.pipeline.Active() {
		t.Fatal("org turned telemetry off, but the member's local tier keeps export active")
	}
	r.work(t, "s1")
	r.flush()
	if n := r.fleet.count(); n != 0 {
		t.Fatalf("%d OTLP request(s) after the org turned telemetry off", n)
	}
	// The org releases control: the member's own tier applies again.
	r.fleet.setOrgControlled(false, fleet.TierOptInUpdates(fleet.ConsentFull))
	r.api.RefreshTelemetryPreferences(ctx)
	if !r.pipeline.Active() {
		t.Fatal("org control released, but the member's own full tier did not resume export")
	}
	if st, _ := r.api.FleetTelemetryStatus(ctx); st.ControlledBy != "" || st.OrgMessage != "" {
		t.Errorf("status still reports org control: %+v", st)
	}
}

// A member PUT Fleet answers 200 + ignored_classes: success, no retry, and the
// ORG's vector (re-read) narrows the OTLP lanes, not the member's.
func TestOrgControl_PutIgnored_LanesGetTheOrgVector(t *testing.T) {
	r := newReconcileRig(t, fleet.ConsentFull)
	ctx := context.Background()
	var org []fleet.TelemetryOptInItem
	for _, it := range fleet.TierOptInUpdates(fleet.ConsentFull) {
		if it.Class == "harness.tool_calls" {
			it.OptedIn = false
		}
		org = append(org, it)
	}
	// Org control is NOT yet known on the device: only the PUT reveals it.
	r.fleet.setOrgControlled(true, org)

	pusher := fleet.NewTelemetryOptInPusher(t.TempDir(), r.api.FleetClientForBootstrap)
	pusher.SetOnPushed(r.api.AdoptTelemetryOptIns)
	pusher.SetOnServerState(func(st fleet.TelemetryOptInsState) { r.api.AdoptTelemetryOptInsState(ctx, st) })
	r.api.SetTelemetryOptInPusher(pusher)

	puts := r.fleet.putCount()
	if err := pusher.Push(ctx, fleet.ConsentFull); err != nil {
		t.Fatalf("an org-controlled PUT must read as success: %v", err)
	}
	r.api.retryPendingTelemetryOptInPush(ctx) // the next app start: no retry under org control
	if n := r.fleet.putCount() - puts; n != 1 {
		t.Fatalf("%d PUT(s), want 1 (no retry)", n)
	}
	st, _ := r.api.FleetTelemetryStatus(ctx)
	for _, c := range st.OptedInClasses {
		if c == "harness.tool_calls" {
			t.Fatalf("the member's vector reached the lanes: %v", st.OptedInClasses)
		}
	}
	if st.ControlledBy != "org" {
		t.Errorf("org control from the PUT path not recorded: %+v", st)
	}
	r.work(t, "s1")
	r.flush()
	if n := toolInvokedEvents(t, r.fleet); n != 0 {
		t.Fatalf("%d tool_invoked event(s): the org excludes that class", n)
	}
	if len(r.fleet.events(t)) == 0 {
		t.Fatal("the org's other classes should still export")
	}
}

// Absent fields (an older Fleet): the member's tier decides, exactly as before.
func TestOrgControl_AbsentFields_MemberTierStillDecides(t *testing.T) {
	r := newReconcileRig(t, fleet.ConsentNone)
	ctx := context.Background()
	r.fleet.setOptIns(fleet.TierOptInUpdates(fleet.ConsentFull)) // no controlled_by
	if _, err := r.api.FleetRefreshIdentity(ctx); err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if r.pipeline.Active() {
		t.Fatal("without org control, a member at none must not export")
	}
	if st, _ := r.api.FleetTelemetryStatus(ctx); st.ControlledBy != "" || st.EffectiveConsent != "none" {
		t.Errorf("status = %+v", st)
	}
}

// Sign-out (the real FleetSignOut), a served session ending, and node
// removal all forget the org's setting: the next account must not inherit it.
func TestOrgControl_SignedOutStatesClear(t *testing.T) {
	cases := map[string]func(r *reconcileRig){
		"FleetSignOut":      func(r *reconcileRig) { _ = r.api.FleetSignOut(context.Background()) },
		"FleetSessionEnded": func(r *reconcileRig) { r.api.FleetSessionEnded(context.Background()) },
		"node removed":      func(r *reconcileRig) { r.api.handleNodeRemoved() },
	}
	for name, signOut := range cases {
		t.Run(name, func(t *testing.T) {
			r := newReconcileRig(t, fleet.ConsentNone)
			// The org also shares model calls; the member's own switch is off.
			r.fleet.setOrgControlled(true, append(fleet.TierOptInUpdates(fleet.ConsentFull),
				fleet.TelemetryOptInItem{Class: fleet.ModelCallTelemetryClass, OptedIn: true}))
			if _, err := r.api.FleetRefreshIdentity(context.Background()); err != nil {
				t.Fatalf("enroll: %v", err)
			}
			if !r.consent.OrgControlled() {
				t.Fatal("setup: org control not recorded")
			}
			if !r.pipeline.Status().ModelCallsShared {
				t.Fatal("setup: the org's model-call sharing not handed to the span lane")
			}
			signOut(r)
			if r.consent.OrgControlled() || r.consent.EffectiveLevel() != fleet.ConsentNone {
				t.Fatal("org control survived")
			}
			if r.pipeline.Status().ModelCallsShared {
				t.Fatal("model-call org control survived sign-out: the org's sharing still applies")
			}
			if st, _ := r.api.FleetTelemetryStatus(context.Background()); st.ControlledBy != "" {
				t.Fatalf("status still reports org control: %+v", st)
			}
		})
	}
}

// When the org hands control back, the member's own tier is sent again: the
// confirmed marker was the org's era, not the member's.
func TestOrgControl_ReleaseResendsTheMembersTier(t *testing.T) {
	r := newReconcileRig(t, fleet.ConsentFull)
	ctx := context.Background()
	pusher := fleet.NewTelemetryOptInPusher(t.TempDir(), r.api.FleetClientForBootstrap)
	pusher.SetOnPushed(r.api.AdoptTelemetryOptIns)
	pusher.SetOnServerState(func(st fleet.TelemetryOptInsState) { r.api.AdoptTelemetryOptInsState(ctx, st) })
	r.api.SetTelemetryOptInPusher(pusher)
	if err := pusher.Push(ctx, fleet.ConsentFull); err != nil { // confirmed before the org took over
		t.Fatal(err)
	}
	if pusher.Pending(fleet.ConsentFull) {
		t.Fatal("setup: not confirmed")
	}

	r.fleet.setOrgControlled(true, fleet.TierOptInUpdates(fleet.ConsentNone))
	r.api.RefreshTelemetryPreferences(ctx)
	puts := r.fleet.putCount()
	r.api.retryPendingTelemetryOptInPush(ctx) // app start while org-controlled: nothing re-sent
	if r.fleet.putCount() != puts {
		t.Fatal("a member tier was pushed while the org is in control")
	}

	// Org releases control; Fleet still holds the org's (none) vector.
	r.fleet.setOrgControlled(false, fleet.TierOptInUpdates(fleet.ConsentNone))
	r.api.RefreshTelemetryPreferences(ctx)
	if r.fleet.putCount() != puts+1 {
		t.Fatalf("member tier not re-sent on release (%d PUTs)", r.fleet.putCount()-puts)
	}
	r.fleet.mu.Lock()
	got := append([]fleet.TelemetryOptInItem(nil), r.fleet.optIns...)
	r.fleet.mu.Unlock()
	for _, it := range got {
		if !it.OptedIn {
			t.Fatalf("Fleet does not hold the member's full tier after release: %+v", got)
		}
	}
	if pusher.Pending(fleet.ConsentFull) {
		t.Fatal("re-send not confirmed")
	}
}

// Release from org control resumes the member's export at once: the member
// is at full, the org had everything off, and Fleet still holds the org's
// (none) vector when it releases. The re-sent member vector, not the org-era
// GET, must be what the cache and lanes end up with.
func TestOrgControl_ReleaseRestoresClassesImmediately(t *testing.T) {
	r := newReconcileRig(t, fleet.ConsentFull)
	ctx := context.Background()
	pusher := fleet.NewTelemetryOptInPusher(t.TempDir(), r.api.FleetClientForBootstrap)
	pusher.SetOnPushed(r.api.AdoptTelemetryOptIns)
	pusher.SetOnServerState(func(st fleet.TelemetryOptInsState) { r.api.AdoptTelemetryOptInsState(ctx, st) })
	r.api.SetTelemetryOptInPusher(pusher)
	if err := pusher.Push(ctx, fleet.ConsentFull); err != nil {
		t.Fatal(err)
	}

	r.fleet.setOrgControlled(true, fleet.TierOptInUpdates(fleet.ConsentNone))
	r.api.RefreshTelemetryPreferences(ctx)
	if r.pipeline.Active() {
		t.Fatal("setup: the org's none did not stop export")
	}

	r.fleet.setOrgControlled(false, fleet.TierOptInUpdates(fleet.ConsentNone))
	r.api.RefreshTelemetryPreferences(ctx)
	if !r.pipeline.Active() {
		t.Fatal("released, but export is off")
	}
	st, _ := r.api.FleetTelemetryStatus(ctx)
	want := map[string]bool{}
	for _, it := range fleet.TierOptInUpdates(fleet.ConsentFull) {
		if it.OptedIn {
			want[it.Class] = true
		}
	}
	got := map[string]bool{}
	for _, c := range st.OptedInClasses {
		got[c] = true
	}
	for c := range want {
		if !got[c] {
			t.Fatalf("class %q not restored on release (cache holds the org-era vector): %v", c, st.OptedInClasses)
		}
	}
	r.work(t, "s1")
	r.flush()
	if n := toolInvokedEvents(t, r.fleet); n == 0 {
		t.Fatal("no tool_invoked events after release: the lanes still hold the org's none")
	}
}

// Under org control the "set by your organization" list includes the
// workflow_events row only when it is the org's Offload state (Fleet reports
// it with source org_policy when /me/ml is org_controlled too); the member's
// own row (source user_self) is left out.
func TestOrgControl_StatusExcludesMembersWorkflowEvents(t *testing.T) {
	listed := func(st FleetTelemetryStatusView) bool {
		for _, c := range st.OptedInClasses {
			if c == fleet.TelemetryClassWorkflowEvents {
				return true
			}
		}
		return false
	}
	r := newReconcileRig(t, fleet.ConsentNone)
	member := append(fleet.TierOptInUpdates(fleet.ConsentFull),
		fleet.TelemetryOptInItem{Class: fleet.TelemetryClassWorkflowEvents, OptedIn: true, Source: "user_self"})
	r.fleet.setOrgControlled(true, member)
	if _, err := r.api.FleetRefreshIdentity(context.Background()); err != nil {
		t.Fatalf("enroll: %v", err)
	}
	st, _ := r.api.FleetTelemetryStatus(context.Background())
	if len(st.OptedInClasses) == 0 {
		t.Fatal("no classes listed")
	}
	if listed(st) {
		t.Fatalf("member's workflow_events listed as the org's: %v", st.OptedInClasses)
	}

	// The org also decides Offload: the row is the org's, so it is listed.
	org := append(fleet.TierOptInUpdates(fleet.ConsentFull),
		fleet.TelemetryOptInItem{Class: fleet.TelemetryClassWorkflowEvents, OptedIn: true,
			Source: fleet.TelemetryOptInSourceOrgPolicy})
	r.fleet.setOrgControlled(true, org)
	r.api.RefreshTelemetryPreferences(context.Background())
	if st, _ = r.api.FleetTelemetryStatus(context.Background()); !listed(st) {
		t.Fatalf("the org's Offload row (source org_policy) dropped: %v", st.OptedInClasses)
	}

	// Without org control it is still listed (it is the member's own row).
	r.fleet.setOrgControlled(false, member)
	r.api.RefreshTelemetryPreferences(context.Background())
	if st, _ = r.api.FleetTelemetryStatus(context.Background()); !listed(st) {
		t.Fatalf("workflow_events dropped without org control: %v", st.OptedInClasses)
	}
}

// ── Offload ─────────────────────────────────────────────────────────────────

func withOrgControlled(body string) string {
	return strings.Replace(body, "{", `{"org_controlled":true,`, 1)
}

// Under org control the member is never shown an Offload notice or choice,
// and sending is Fleet's effective with no ack.
func TestFleetMLStatus_OrgControlled_NoNoticeEffectiveWithoutAck(t *testing.T) {
	r := newMLRig(t, true)
	r.fleet.set(func(f *mlFakeFleet) {
		f.state = withOrgControlled(mlBody(true, "member_choice", false, true, true, 4, "", 90, false))
		f.hubStatus, f.hubBody = 200, hubBody(hubLegal(), hubNotice())
	})
	v, err := r.api.FleetMLStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !v.OrgControlled || !v.Effective {
		t.Fatalf("org-controlled view: orgControlled %v effective %v", v.OrgControlled, v.Effective)
	}
	if v.NoticeAckRequired || v.NoticeText != "" || v.Notice != nil || v.NoticeFromHub || v.NoticeNeedsDashboard {
		t.Errorf("a notice reached the view under org control: %+v", v)
	}
	// Ack is never posted for a notice that was never shown.
	if _, err := r.api.FleetMLAckNotice(context.Background(), 4, MLNoticeActionRead); err != nil {
		t.Fatal(err)
	}
	if _, _, acks := r.fleet.hubSnapshot(); len(acks) != 0 {
		t.Errorf("an ack was posted under org control: %v", acks)
	}
	// The hub drops the Offload notice too.
	h, err := r.api.FleetPendingApprovals(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range h.Items {
		if it.Kind == fleet.ApprovalKindMLNotice {
			t.Errorf("hub still lists the Offload notice under org control: %+v", it)
		}
	}
	// The required count is recomputed over what is shown: the legal item only.
	if len(h.Items) != 1 || h.RequiredCount != 1 {
		t.Errorf("hub = %d items, RequiredCount %d; want 1 and 1", len(h.Items), h.RequiredCount)
	}
}

// Without org_controlled the notice is unchanged.
func TestFleetMLStatus_NoOrgControl_NoticeUnchanged(t *testing.T) {
	r := newMLRig(t, true)
	r.fleet.set(func(f *mlFakeFleet) {
		f.state = mlBody(true, "on", false, true, false, 4, "", 90, false)
		f.hubStatus, f.hubBody = 200, hubBody(hubLegal(), hubNotice())
	})
	v, _ := r.api.FleetMLStatus(context.Background())
	if v.OrgControlled || !v.NoticeAckRequired || v.NoticeText == "" {
		t.Errorf("view = %+v", v)
	}
	h, _ := r.api.FleetPendingApprovals(context.Background())
	if len(h.Items) != 2 || h.RequiredCount != 2 {
		t.Errorf("hub = %d items, RequiredCount %d; want 2 and 2", len(h.Items), h.RequiredCount)
	}
}

// Model-call sharing under org control (owner rule 2026-12-08; Fleet:
// model_call_telemetry is in the org's vector, source org_policy): the org's
// opted_in decides on the device — from a persisted snapshot at boot, and
// when Fleet's state changes — and the member's switch decides nothing.
func TestOrgControl_ModelCallSharingFollowsOrg(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	consent, err := fleet.NewTelemetryConsent(t.TempDir(), fleet.TierReaderFunc(func() string { return "enterprise" }))
	if err != nil {
		t.Fatal(err)
	}
	orgOn := append(fleet.TierOptInUpdates(fleet.ConsentFull),
		fleet.TelemetryOptInItem{Class: fleet.ModelCallTelemetryClass, OptedIn: true})
	// Persisted org snapshot (model calls on) before the pipeline is wired: boot.
	if err := consent.SetOrgControl(fleet.NewTelemetryOrgControl(fleet.TelemetryOptInsState{
		ControlledBy: "org", OptIns: orgOn, Message: orgTelemetryMessage,
	})); err != nil {
		t.Fatal(err)
	}
	a := NewAPI(store)
	p := fleet.NewFleetOTLPPipeline(nil)
	a.SetFleetOTLPPipeline(p, nil, nil, consent)
	if !p.Status().ModelCallsShared {
		t.Fatal("org opts model calls in, member switch off: not shared at boot")
	}
	mc, err := a.GetModelCallTelemetry(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !mc.OrgControlled || !mc.OrgShares || mc.OrgMessage != orgTelemetryMessage || mc.ShareWithFleet {
		t.Fatalf("view = %+v", mc)
	}

	// Member turns the switch on; the org turns model calls off: not shared.
	mc.ShareWithFleet = true
	if err := a.SetModelCallTelemetry(ctx, mc); err != nil {
		t.Fatal(err)
	}
	orgOff := append(fleet.TierOptInUpdates(fleet.ConsentFull),
		fleet.TelemetryOptInItem{Class: fleet.ModelCallTelemetryClass, OptedIn: false})
	a.AdoptTelemetryOptInsState(ctx, fleet.TelemetryOptInsState{ControlledBy: "org", OptIns: orgOff})
	if p.Status().ModelCallsShared {
		t.Fatal("org has model calls off, but the member's switch still shares them")
	}

	// Org releases control: the member's own (on) switch applies again.
	a.AdoptTelemetryOptInsState(ctx, fleet.TelemetryOptInsState{OptIns: orgOff})
	if !p.Status().ModelCallsShared {
		t.Fatal("after release the member's switch is not back in charge")
	}
	if mc, _ := a.GetModelCallTelemetry(ctx); mc.OrgControlled || mc.OrgShares || mc.OrgMessage != "" {
		t.Fatalf("view after release = %+v", mc)
	}
}
