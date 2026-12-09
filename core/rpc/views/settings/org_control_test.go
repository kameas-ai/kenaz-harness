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
	if err := pusher.Reconcile(ctx, fleet.ConsentFull); err != nil {
		t.Fatal(err)
	}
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

// Sign-out forgets the org's setting: the next account must not inherit it.
func TestOrgControl_SignOutClears(t *testing.T) {
	r := newReconcileRig(t, fleet.ConsentNone)
	r.fleet.setOrgControlled(true, fleet.TierOptInUpdates(fleet.ConsentFull))
	if _, err := r.api.FleetRefreshIdentity(context.Background()); err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if !r.consent.OrgControlled() {
		t.Fatal("setup: org control not recorded")
	}
	r.api.clearTelemetryOrgControl()
	if r.consent.OrgControlled() || r.consent.EffectiveLevel() != fleet.ConsentNone {
		t.Fatal("org control survived the sign-out clear")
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
		f.hubStatus, f.hubBody = 200, hubBody(hubNotice())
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
}

// Without org_controlled the notice is unchanged.
func TestFleetMLStatus_NoOrgControl_NoticeUnchanged(t *testing.T) {
	r := newMLRig(t, true)
	r.fleet.set(func(f *mlFakeFleet) {
		f.state = mlBody(true, "on", false, true, false, 4, "", 90, false)
		f.hubStatus, f.hubBody = 200, hubBody(hubNotice())
	})
	v, _ := r.api.FleetMLStatus(context.Background())
	if v.OrgControlled || !v.NoticeAckRequired || v.NoticeText == "" {
		t.Errorf("view = %+v", v)
	}
	h, _ := r.api.FleetPendingApprovals(context.Background())
	if len(h.Items) != 1 {
		t.Errorf("hub = %+v", h)
	}
}
