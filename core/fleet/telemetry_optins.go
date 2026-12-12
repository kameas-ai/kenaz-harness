// Package fleet — telemetry_optins.go
//
// Client for the per-class telemetry opt-in store
// (GET/PUT /api/v1/me/telemetry-opt-ins), the fleet-authoritative replacement
// for the local-only telemetry_consent.json
// (harness-fleet-sync-activation-01NSYNC01 gap #4).
//
// The fleet store is the source of truth for the seven telemetry classes
// (spec 007 §3.1). The harness fetches the opt-in set at enroll and pushes
// user toggles up. Posture is unchanged: every class defaults OFF (personal
// default) except harness.errors, and the OTLP export pipeline stays gated by
// TelemetryConsent.EffectiveLevel — opting in to a class never overrides the
// consent gate.
//
// Wire shapes mirror kenaz-fleet service/api_types.go exactly.
//
// Fork-removal recipe: delete this file; the harness falls back to the local
// telemetry_consent.json gate only.
package fleet

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// TelemetryOptInItem is a single telemetry class opt-in record. Mirrors
// fleet's TelemetryOptInItem.
type TelemetryOptInItem struct {
	Class   string     `json:"class"`
	OptedIn bool       `json:"opted_in"`
	OptedAt *time.Time `json:"opted_at,omitempty"`
	// Source is one of: user_self, org_policy, install_default.
	Source string `json:"source,omitempty"`
}

// TelemetryOptInSourceOrgPolicy is the Source of a row the org decides. Under
// org control every org-set class carries it; workflow_events carries it only
// when the org also decides ML Offload (kenaz-fleet orgEffectiveOptInItems).
const TelemetryOptInSourceOrgPolicy = "org_policy"

// listTelemetryOptInsResponse mirrors fleet's ListTelemetryOptInsResponse.
// ControlledBy, Message and OrgSettingEditable are optional (kenaz-fleet
// #663-#665): an older Fleet omits them, which decodes as "the member
// controls their own telemetry", today's behaviour.
type listTelemetryOptInsResponse struct {
	OptIns             []TelemetryOptInItem `json:"opt_ins"`
	ControlledBy       string               `json:"controlled_by,omitempty"`
	Message            string               `json:"message,omitempty"`
	OrgSettingEditable bool                 `json:"org_setting_editable,omitempty"`
}

// TelemetryControlledByOrg is the controlled_by value Fleet sends when the
// member's org sets telemetry for every member (owner rule 2026-12-08). A
// personal account (a one-person org whose user is the owner) never gets it:
// Fleet decides that, and the harness never infers it.
const TelemetryControlledByOrg = "org"

// TelemetryOptInsState is the whole GET /me/telemetry-opt-ins answer.
type TelemetryOptInsState struct {
	OptIns []TelemetryOptInItem
	// ControlledBy is "org" when the org sets telemetry; "" otherwise
	// (including every older Fleet).
	ControlledBy string
	// Message is Fleet's text for the member, shown verbatim.
	Message string
	// OrgSettingEditable: the viewer is an admin who could change the org
	// setting. Only for hinting where to change it; never a reason to show
	// member toggles.
	OrgSettingEditable bool
}

// OrgControlled reports whether the org, not the member, sets telemetry.
func (s TelemetryOptInsState) OrgControlled() bool {
	return s.ControlledBy == TelemetryControlledByOrg
}

// TelemetryOptInsPutResult is the optional 200 body of a PUT. IgnoredClasses
// lists the classes Fleet did not apply because the org controls them; the
// PUT is still a success (no retry, no "save failed").
type TelemetryOptInsPutResult struct {
	IgnoredClasses []string `json:"ignored_classes,omitempty"`
	ControlledBy   string   `json:"controlled_by,omitempty"`
	Message        string   `json:"message,omitempty"`
}

// OrgControlled reports whether Fleet answered that the org sets telemetry,
// either by naming it or by ignoring any of the member's classes.
func (r TelemetryOptInsPutResult) OrgControlled() bool {
	return len(r.IgnoredClasses) > 0 || r.ControlledBy == TelemetryControlledByOrg
}

// updateTelemetryOptInsRequest mirrors fleet's UpdateTelemetryOptInsRequest.
// The server ignores OptedAt/Source in the request and forces
// source='user_self', opted_at=NOW().
type updateTelemetryOptInsRequest struct {
	Updates []TelemetryOptInItem `json:"updates"`
	// NoticeVersion is the Agent Telemetry notice shown in the same flow,
	// always the harness's own form "kenaz-harness/<edition>"
	// (contract-harness-sync §17.2). Omitted when no text was shown.
	NoticeVersion string `json:"notice_version,omitempty"`
}

// KnownTelemetryClasses is the canonical ordered list of telemetry classes,
// mirroring kenaz-fleet service/lookups.go knownTelemetryClasses (spec 007
// §3.1). All default OFF except harness.errors.
var KnownTelemetryClasses = []string{
	"harness.usage_counts",
	"harness.tool_calls",
	"harness.errors",
	"harness.diagnostics",
	"sigil.heuristics",
	"sigil.predictions",
	"sigil.suggestions",
	// workflow_events is the member's own hosted-inference opt-in under
	// org policy member_choice (kenaz-fleet docs/contract-harness-ml.md,
	// "workflow_events opt-in class"); written by SetWorkflowEventsOptIn.
	TelemetryClassWorkflowEvents,
}

// GetTelemetryOptIns fetches the per-class opt-in set from the fleet store.
// Returns ErrFleetDisabled when the client is a nop. The response always
// carries all known classes (the server backfills install_default rows).
func (c *Client) GetTelemetryOptIns(ctx context.Context) ([]TelemetryOptInItem, error) {
	st, err := c.GetTelemetryOptInsState(ctx)
	if err != nil {
		return nil, err
	}
	return st.OptIns, nil
}

// GetTelemetryOptInsState is GetTelemetryOptIns plus the org-control fields
// (controlled_by, message, org_setting_editable). Absent fields decode as
// zero values: the member controls their own telemetry.
func (c *Client) GetTelemetryOptInsState(ctx context.Context) (TelemetryOptInsState, error) {
	if c == nil || c.isNop {
		return TelemetryOptInsState{}, ErrFleetDisabled
	}
	resp, err := c.Get(ctx, "/api/v1/me/telemetry-opt-ins")
	if err != nil {
		return TelemetryOptInsState{}, fmt.Errorf("fleet: get telemetry opt-ins: %w", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()
	if resp.StatusCode == http.StatusForbidden {
		return TelemetryOptInsState{}, ErrCapabilityNotInTier
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return TelemetryOptInsState{}, fmt.Errorf("fleet: get telemetry opt-ins: status %d: %s", resp.StatusCode, body)
	}
	var out listTelemetryOptInsResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return TelemetryOptInsState{}, fmt.Errorf("fleet: get telemetry opt-ins: decode: %w", err)
	}
	return TelemetryOptInsState{
		OptIns:             out.OptIns,
		ControlledBy:       out.ControlledBy,
		Message:            out.Message,
		OrgSettingEditable: out.OrgSettingEditable,
	}, nil
}

// PutTelemetryOptIns pushes user toggles to the fleet store. Each update needs
// Class + OptedIn; the server forces source='user_self' and opted_at=NOW().
// Returns ErrFleetDisabled when the client is a nop.
func (c *Client) PutTelemetryOptIns(ctx context.Context, updates []TelemetryOptInItem) error {
	return c.PutTelemetryOptInsWithNotice(ctx, updates, "")
}

// PutTelemetryOptInsWithNotice is PutTelemetryOptIns carrying the Agent
// Telemetry notice the member was shown in the same flow. noticeVersion must
// be "" or the harness form from HarnessTelemetryNoticeVersion; any other
// value is refused before anything is sent, so the harness can never bind
// its ack to another surface's text (fleet-dashboard/…, …+pN).
func (c *Client) PutTelemetryOptInsWithNotice(ctx context.Context, updates []TelemetryOptInItem, noticeVersion string) error {
	_, err := c.PutTelemetryOptInsWithNoticeResult(ctx, updates, noticeVersion)
	return err
}

// PutTelemetryOptInsWithNoticeResult is PutTelemetryOptInsWithNotice that
// also returns Fleet's optional 200 body. Under org control Fleet answers 200
// with ignored_classes: a success, not a failure. A 204, an empty body or a
// body this build can't read is a success with an empty result, as before.
func (c *Client) PutTelemetryOptInsWithNoticeResult(ctx context.Context, updates []TelemetryOptInItem, noticeVersion string) (TelemetryOptInsPutResult, error) {
	if c == nil || c.isNop {
		return TelemetryOptInsPutResult{}, ErrFleetDisabled
	}
	if noticeVersion != "" {
		edition, ok := strings.CutPrefix(noticeVersion, telemetryNoticeVersionPrefix)
		if want, err := HarnessTelemetryNoticeVersion(edition); !ok || err != nil || want != noticeVersion {
			return TelemetryOptInsPutResult{}, fmt.Errorf("fleet: put telemetry opt-ins: notice_version %q is not the harness form", noticeVersion)
		}
	}
	body := updateTelemetryOptInsRequest{Updates: updates, NoticeVersion: noticeVersion}
	data, err := json.Marshal(body)
	if err != nil {
		return TelemetryOptInsPutResult{}, fmt.Errorf("fleet: put telemetry opt-ins: marshal: %w", err)
	}
	resp, err := c.Put(ctx, "/api/v1/me/telemetry-opt-ins", bytes.NewReader(data))
	if err != nil {
		return TelemetryOptInsPutResult{}, fmt.Errorf("fleet: put telemetry opt-ins: %w", err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}()
	if resp.StatusCode == http.StatusForbidden {
		return TelemetryOptInsPutResult{}, ErrCapabilityNotInTier
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		b, _ := io.ReadAll(resp.Body)
		return TelemetryOptInsPutResult{}, fmt.Errorf("fleet: put telemetry opt-ins: status %d: %s", resp.StatusCode, b)
	}
	var out TelemetryOptInsPutResult
	if resp.StatusCode == http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if len(bytes.TrimSpace(raw)) > 0 {
			// Best effort: the PUT already succeeded, and an unreadable body
			// is treated as an older Fleet's (no org control reported).
			if json.Unmarshal(raw, &out) != nil {
				out = TelemetryOptInsPutResult{}
			}
		}
	}
	return out, nil
}
