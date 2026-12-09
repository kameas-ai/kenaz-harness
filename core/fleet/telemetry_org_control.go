// Package fleet — telemetry_org_control.go
//
// Org-controlled telemetry (owner rule 2026-12-08; kenaz-fleet #663-#665).
// In an org, the org sets telemetry for every member and members have no say.
// Fleet signals it on GET /me/telemetry-opt-ins with controlled_by="org". A
// personal account (a one-person org whose user is the owner) keeps its own
// setting: Fleet simply does not send controlled_by for it, and this file
// never infers it.
//
// While the last snapshot from Fleet says the org controls telemetry, the
// org's per-class vector decides the on-device consent gate
// (TelemetryConsent.EffectiveLevel), not the member's locally stored tier.
// The member's tier is kept untouched underneath, so it applies again the
// moment Fleet stops reporting org control.
//
// # Restart
//
// The org-controlled snapshot is persisted to
// <dataDir>/fleet/telemetry_org_control.json, so the gate follows the org
// from the first instant after a restart rather than briefly falling back to
// the member's own tier. It is cleared only by a successful Fleet read that
// no longer reports org control, or by sign-out — a failed read keeps it.
//
// The per-class narrowing snapshot the OTLP lanes use is deliberately NOT
// restored from this file: it is re-fetched at enroll, and the existing
// fail-closed rule (no fresh Fleet snapshot ⇒ nothing admitted;
// TelemetryPreferencesMaxAge) still applies. So a restart while Fleet is
// unreachable exports nothing, whatever the org set.
package fleet

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

// orgControlFile is the filename within DataDir/fleet/ holding the last
// org-controlled telemetry snapshot. Absent ⇒ the member's own tier applies.
const orgControlFile = "telemetry_org_control.json"

// TelemetryOrgControl is the org-controlled telemetry snapshot.
type TelemetryOrgControl struct {
	// Level is the consent tier the org's vector implies
	// (OrgConsentLevelFromOptIns).
	Level ConsentLevel `json:"level"`
	// OptedInClasses are the classes the org opts in, sorted.
	OptedInClasses []string `json:"opted_in_classes,omitempty"`
	// Message is Fleet's text for the member, shown verbatim.
	Message string `json:"message,omitempty"`
	// OrgSettingEditable: the viewer could edit the org setting (admin).
	OrgSettingEditable bool `json:"org_setting_editable,omitempty"`
}

// OrgConsentLevelFromOptIns maps the org's per-class vector onto the
// three-tier gate, the inverse of TierOptInUpdates:
//
//   - any ceiling class outside the aggregate count classes opted in ⇒ full
//     (the event lane opens; the per-class snapshot still narrows it to
//     exactly what the org opted in);
//   - otherwise any aggregate count class opted in ⇒ aggregate (label-less
//     counters, never log records);
//   - otherwise ⇒ none.
//
// A class this binary's ceiling does not name contributes nothing, so an
// unknown class can never raise the level.
func OrgConsentLevelFromOptIns(items []TelemetryOptInItem) ConsentLevel {
	ceiling := CeilingClasses()
	level := ConsentNone
	for _, it := range items {
		if !it.OptedIn || !slices.Contains(ceiling, it.Class) {
			continue
		}
		if !aggregateCountClasses[it.Class] {
			return ConsentFull
		}
		level = ConsentAggregate
	}
	return level
}

// NewTelemetryOrgControl builds the snapshot for an org-controlled Fleet
// answer. It returns nil when st does not report org control.
func NewTelemetryOrgControl(st TelemetryOptInsState) *TelemetryOrgControl {
	if !st.OrgControlled() {
		return nil
	}
	oc := &TelemetryOrgControl{
		Level:              OrgConsentLevelFromOptIns(st.OptIns),
		Message:            st.Message,
		OrgSettingEditable: st.OrgSettingEditable,
	}
	for _, it := range st.OptIns {
		if it.OptedIn {
			oc.OptedInClasses = append(oc.OptedInClasses, it.Class)
		}
	}
	slices.Sort(oc.OptedInClasses)
	return oc
}

// SetOrgControl records (oc != nil) or clears (oc == nil) org control and
// persists it. While set, EffectiveLevel follows oc.Level and ignores the
// member's stored tier. The in-memory state changes even if the write fails;
// the error is returned so the caller can log it.
//
// The update and the write happen under the consent lock, and the file is
// replaced atomically (temp file + rename), so concurrent calls can't
// interleave and a crash never leaves a half-written snapshot.
func (c *TelemetryConsent) SetOrgControl(oc *TelemetryOrgControl) error {
	if c == nil {
		return nil
	}
	var cp *TelemetryOrgControl
	if oc != nil {
		v := *oc
		if !v.Level.IsValid() {
			v.Level = ConsentNone
		}
		v.OptedInClasses = slices.Clone(oc.OptedInClasses)
		cp = &v
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.orgControl = cp
	return c.persistOrgControlLocked(cp)
}

// OrgControl returns a copy of the org-controlled snapshot, or nil when the
// member's own tier applies.
func (c *TelemetryConsent) OrgControl() *TelemetryOrgControl {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.orgControl == nil {
		return nil
	}
	v := *c.orgControl
	v.OptedInClasses = slices.Clone(c.orgControl.OptedInClasses)
	return &v
}

// OrgControlled reports whether the org currently sets telemetry.
func (c *TelemetryConsent) OrgControlled() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.orgControl != nil
}

func (c *TelemetryConsent) orgControlPath() string {
	if c.path == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(c.path), orgControlFile)
}

// persistOrgControlLocked writes (or removes) the snapshot. Caller holds c.mu.
func (c *TelemetryConsent) persistOrgControlLocked(oc *TelemetryOrgControl) error {
	path := c.orgControlPath()
	if path == "" {
		return nil
	}
	if oc == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(oc, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), orgControlFile+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// loadOrgControl reads the persisted snapshot. A missing or unreadable file
// means no org control: the member's own tier applies, which is also what an
// older harness did.
func (c *TelemetryConsent) loadOrgControl() {
	path := c.orgControlPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var oc TelemetryOrgControl
	if json.Unmarshal(data, &oc) != nil || !oc.Level.IsValid() {
		return
	}
	c.mu.Lock()
	c.orgControl = &oc
	c.mu.Unlock()
}
