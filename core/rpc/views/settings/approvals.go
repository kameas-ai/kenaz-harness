package settings

// Pending-approvals hub (ml-producer-01MLPRD01 WP06; kenaz-fleet
// docs/contract-pending-approvals.md, spec §12 A-13). Settings shows an
// "N items need your approval" issue in the settings banner and a
// step-through modal over the items; the Cloud ML panel renders the hub's
// ml_notice body_text verbatim and approves it through the hub.
//
// The frontend never holds an approve action. FleetApproveItem takes only an
// item id, re-reads the list, looks the item up and hands it to
// fleet.Client.ApprovePendingItem, which refuses any method + path outside
// the harness allowlist before sending anything.

import (
	"context"
	"errors"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/fleet"
)

// PendingApprovalView is one hub item as the UI renders it. The approve
// action itself is deliberately absent.
type PendingApprovalView struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	// BodyText is plain text, rendered verbatim as text (never HTML).
	BodyText string `json:"bodyText"`
	// DocumentURL is an absolute http(s) URL ("" when the item has none);
	// DocumentSHA256 pins the bytes Version means.
	DocumentURL    string `json:"documentUrl"`
	DocumentSHA256 string `json:"documentSha256"`
	Version        string `json:"version"`
	// Blocking says what is paused until this is approved.
	Blocking string `json:"blocking"`
	Required bool   `json:"required"`
	// DeferrableUntil is the RFC 3339 instant a required legal item starts
	// blocking ("" = blocking now). Before it the item is still required
	// but nothing is paused yet.
	DeferrableUntil string `json:"deferrableUntil"`
	// ApproveAllowed is false when Fleet's approve action is outside the
	// harness allowlist: the item is shown but cannot be approved here.
	ApproveAllowed bool `json:"approveAllowed"`
	// LocalDismiss: an informational item whose approve action the harness
	// does not send can be hidden on this device with "Not now"
	// (FleetDismissItemLocally); then nothing reaches Fleet. An
	// ml_opt_in_available offer whose dismissal path Fleet serves and the
	// allowlist holds is ApproveAllowed instead, and its "Not now" is POSTed
	// to Fleet (legal option a); LocalDismiss is the fallback when it is not.
	LocalDismiss bool `json:"localDismiss"`
}

// PendingApprovalsView is the hub as Settings renders it.
type PendingApprovalsView struct {
	// SignedIn: a live Fleet session exists. Nothing is shown otherwise.
	SignedIn bool `json:"signedIn"`
	// Available: this Fleet serves the hub (false on 404, an older Fleet).
	Available bool `json:"available"`
	// Items, in Fleet's order, minus ml_exclusions_change while anything
	// required is pending. Never null on the wire.
	Items []PendingApprovalView `json:"items"`
	// RequiredCount is how many Items are required (blocking).
	RequiredCount int `json:"requiredCount"`
	// Changed is set on the answer to an approval Fleet refused as stale
	// (409 policy_changed / 400 legal_acceptance_outdated) or whose item was
	// gone: Items is the fresh list, show it again.
	Changed bool `json:"changed,omitempty"`
	// FleetError is the last read error ("" on success or when unavailable).
	FleetError string `json:"fleetError,omitempty"`
}

// ErrApprovalsNotWired is returned by FleetApproveItem when Fleet is not
// wired or the user is signed out.
var ErrApprovalsNotWired = errors.New("settings: approvals are not available (fleet not wired or signed out)")

// approvalsView turns a hub read into the view: drops the informational
// ml_exclusions_change while anything required is pending (contract: shown
// "only when no required ML item is pending"; the harness applies the
// stricter "nothing required") and marks allowlisted actions.
func approvalsView(p fleet.PendingApprovals) PendingApprovalsView {
	v := PendingApprovalsView{SignedIn: true, Available: true, Items: []PendingApprovalView{}}
	anyRequired := false
	for _, it := range p.Items {
		if it.Required {
			anyRequired = true
		}
	}
	for _, it := range p.Items {
		if anyRequired && it.Kind == fleet.ApprovalKindMLExclusionsChange {
			continue
		}
		if it.Required {
			v.RequiredCount++
		}
		iv := PendingApprovalView{
			ID: it.ID, Kind: it.Kind, Title: it.Title, Summary: it.Summary,
			BodyText: it.BodyText, DocumentURL: it.DocumentURL, DocumentSHA256: it.DocumentSHA256,
			Version: it.Version, Blocking: it.Blocking, Required: it.Required,
			ApproveAllowed: fleet.ApproveActionAllowedFor(it.Kind, it.Approve.Method, it.Approve.Path),
		}
		iv.LocalDismiss = !iv.Required && !iv.ApproveAllowed
		if !it.DeferrableUntil.IsZero() {
			iv.DeferrableUntil = it.DeferrableUntil.Format(time.RFC3339)
		}
		v.Items = append(v.Items, iv)
	}
	return v
}

// approvalsClient returns the fleet client when signed in.
func (a *API) approvalsClient(ctx context.Context) (*fleet.Client, bool) {
	if fleet.Disabled() {
		return nil, false
	}
	c := a.fleetClient()
	if c == nil || c.IsNop() {
		return nil, false
	}
	if ok, err := c.SignedIn(ctx); err != nil || !ok {
		return nil, false
	}
	return c, true
}

// readApprovals reads the hub. The raw list is returned too so callers can
// resolve an id to its approve action.
func readApprovals(ctx context.Context, c *fleet.Client) (PendingApprovalsView, fleet.PendingApprovals) {
	p, err := c.GetPendingApprovals(ctx)
	switch {
	case errors.Is(err, fleet.ErrPendingApprovalsUnavailable):
		return PendingApprovalsView{SignedIn: true, Items: []PendingApprovalView{}}, fleet.PendingApprovals{}
	case err != nil:
		return PendingApprovalsView{SignedIn: true, Items: []PendingApprovalView{}, FleetError: err.Error()}, fleet.PendingApprovals{}
	}
	return dropOrgControlledMLItems(ctx, c, approvalsView(p)), p
}

// orgControlledMLKinds are the hub kinds that put the Offload notice or the
// member's Offload choice in front of the member. The informational
// exclusions-change card is not one of them.
var orgControlledMLKinds = map[string]bool{
	fleet.ApprovalKindMLNotice:         true,
	fleet.ApprovalKindMLOptInAvailable: true,
}

// dropOrgControlledMLItems removes the Offload items from the hub view when
// the org sets Offload (owner rule 2026-12-08: members are never shown an
// Offload notice or choice). /me/ml is read only when such an item is listed;
// a failed read keeps the list as Fleet sent it.
func dropOrgControlledMLItems(ctx context.Context, c *fleet.Client, v PendingApprovalsView) PendingApprovalsView {
	hasML := false
	for _, it := range v.Items {
		if orgControlledMLKinds[it.Kind] {
			hasML = true
			break
		}
	}
	if !hasML {
		return v
	}
	m, err := c.GetMeML(ctx)
	if err != nil || !m.OrgControlled {
		return v
	}
	kept := make([]PendingApprovalView, 0, len(v.Items))
	v.RequiredCount = 0
	for _, it := range v.Items {
		if orgControlledMLKinds[it.Kind] {
			continue
		}
		if it.Required {
			v.RequiredCount++
		}
		kept = append(kept, it)
	}
	v.Items = kept
	return v
}

// FleetPendingApprovals implements SettingsAPI: a fresh hub read.
func (a *API) FleetPendingApprovals(ctx context.Context) (PendingApprovalsView, error) {
	c, ok := a.approvalsClient(ctx)
	if !ok {
		return PendingApprovalsView{Items: []PendingApprovalView{}}, nil
	}
	v, _ := readApprovals(ctx, c)
	return a.applyLocalDismissals(v), nil
}

// FleetApproveItem implements SettingsAPI: approves the item with id. The
// approve action is looked up from a FRESH read (never taken from the
// caller) and only among the items the view shows. A stale or vanished item
// is not an error: the fresh list comes back with Changed set. An action
// outside the allowlist is fleet.ErrApproveActionNotAllowed (nothing sent).
func (a *API) FleetApproveItem(ctx context.Context, id string) (PendingApprovalsView, error) {
	c, ok := a.approvalsClient(ctx)
	if !ok {
		return PendingApprovalsView{Items: []PendingApprovalView{}}, ErrApprovalsNotWired
	}
	v, raw := readApprovals(ctx, c)
	if !v.Available {
		if v.FleetError != "" {
			return v, errors.New(v.FleetError)
		}
		return v, fleet.ErrPendingApprovalsUnavailable
	}
	shown := false
	for _, it := range v.Items {
		if it.ID == id {
			shown = true
			break
		}
	}
	item, found := raw.Find(id)
	if !shown || !found {
		v.Changed = true
		return v, nil
	}
	err := c.ApprovePendingItem(ctx, item)
	if errors.Is(err, fleet.ErrApprovalStale) {
		fresh, _ := readApprovals(ctx, c)
		fresh.Changed = true
		return a.applyLocalDismissals(fresh), nil
	}
	if err != nil {
		return a.applyLocalDismissals(v), err
	}
	fresh, _ := readApprovals(ctx, c)
	return a.applyLocalDismissals(fresh), nil
}

// hubMLNotice returns the hub's ml_notice item when the hub is served and
// lists one the harness may approve. ok is false otherwise (older Fleet,
// read error, no such item), and the caller keeps its pre-hub notice path.
func hubMLNotice(ctx context.Context, c *fleet.Client) (PendingApprovalView, bool) {
	v, _ := readApprovals(ctx, c)
	if !v.Available {
		return PendingApprovalView{}, false
	}
	for _, it := range v.Items {
		if it.Kind == fleet.ApprovalKindMLNotice && it.ApproveAllowed {
			return it, true
		}
	}
	return PendingApprovalView{}, false
}
