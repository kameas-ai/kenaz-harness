// Package fleet — config_pull.go
//
// ConfigPoller polls GET /api/v1/configs every 5 minutes while the user is
// signed in, verifies ed25519 signatures, caches bundles to disk, and drives
// the apply pipeline (cedar, mcp, model prefs, weight URLs, ack).
//
// Key behaviours:
//   - 304 Not Modified → no apply (checksum-gated via query param)
//   - 200 → verify signature → apply each section → ACK → persist
//   - Signature failure → hard-reject; previous applied bundle is kept
//   - Backoff on error: 5 / 15 / 60 min ceiling
//   - Disk cache: <DataDir>/fleet/bundle.json (the last fully-applied
//     bundle's response body exactly as received, 0600: the v2 signed-bytes
//     envelope, or a legacy body from an older Fleet) + bundle_id.txt +
//     bundle_checksum.txt. On Start the cached bundle is re-verified (v2:
//     the exact signed bytes; legacy: the re-marshal; both against this
//     build's pinned key set) and re-applied BEFORE the first poll, so a
//     restart enforces the last fleet policy even when the server answers
//     304. A cached bundle that no longer verifies is discarded and the
//     checksum cleared, so the next poll re-fetches.
//   - v2 transport (signed-bundle-bytes-01SBBYT01): every poll sends
//     Accept: BundleAcceptV2; a 406 sets UpdateRequired and keeps the last
//     applied bundle in force.
//   - Per-org state: bundle_org.txt records the org (token resource-owner
//     claim) the state belongs to; an org change resets id, checksum, cache
//     and the applied sections (config_pull_org.go).
//   - Sign-in wake: a poll that finds no session parks; a token arriving
//     (NotifyTokensAvailable — sign-in, served-mode token source) wakes it
//     for an immediate round instead of waiting out the 5-minute tick.
//
// (fleet-config-pull-01NDFSEX10 WP02)
package fleet

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kameas-ai/kenaz-harness/core/logging"
	"golang.org/x/mod/semver"
)

// configPollInterval is the normal interval between config bundle fetches.
const configPollInterval = 5 * time.Minute

// maxConfigBundleBytes caps the config bundle body the poller will read
// (4 MiB). A real bundle is a few KiB; the cap keeps a misbehaving or hostile
// endpoint from making the harness buffer an unbounded body before the
// signature check can reject it. Over the cap → ErrConfigBundleTooLarge.
const maxConfigBundleBytes int64 = 4 << 20

// configBackoffSteps mirrors capability_poller.go: 5, 15, 60 minutes.
var configBackoffSteps = []time.Duration{5 * time.Minute, 15 * time.Minute, 60 * time.Minute}

// ConfigApplier is the callback invoked after a bundle passes signature
// verification. Each section that is non-nil/non-empty is applied in order.
// All per-section errors are returned so the ACK can carry the full list
// (FR-012). A non-empty return value means the bundle was partially applied;
// the caller will NOT advance lastAppliedID so the bundle is retried next poll.
type ConfigApplier interface {
	ApplyBundle(ctx context.Context, b *Bundle) []error
}

// ConfigItemApplier is the optional extension a ConfigApplier implements to
// report per-mandated-item statuses for the ACK (WP02). When the applier
// implements it the poller calls ApplyBundleItems INSTEAD of ApplyBundle.
type ConfigItemApplier interface {
	ApplyBundleItems(ctx context.Context, b *Bundle) ([]error, []MandatedItemStatus)
}

// ConfigPollStatus is the wire shape returned to the frontend via the
// ConfigPullStatus RPC. It is a snapshot of the poller's last state.
type ConfigPollStatus struct {
	// LastAppliedID is the bundle_id of the last successfully applied bundle, or
	// 0 if no bundle has been applied since the harness started.
	LastAppliedID int64 `json:"lastAppliedId"`
	// LastAppliedAt is the RFC3339 timestamp of the last apply, or empty string.
	LastAppliedAt string `json:"lastAppliedAt"`
	// LastError is the most recent error string, or empty when the last fetch/apply
	// succeeded.
	LastError string `json:"lastError"`
	// Source is "fleet", "cache", or "default-deny". "cache" means a bundle
	// restored from disk at startup that the server has not yet confirmed
	// (no 200 or 304 since launch); the first successful revalidation
	// flips it to "fleet".
	Source string `json:"source"`
	// BundleChecksum is the last-seen bundle checksum (SHA-256, hex), used for
	// 304 Not-Modified gating on the next poll.
	BundleChecksum string `json:"bundleChecksum"`
	// SigningKeyUnknown is true when the most recent bundle was rejected with
	// ErrSigningKeyUnknown: its signed key_id names no key pinned in this
	// build (the install's pins predate fleet's current signing key). Settings
	// FleetHealth projects it as ConfigSource "unknown-key", parallel to
	// "no-key" for ErrSigningKeyNotConfigured. Cleared by the next poll that
	// judges a served bundle differently (a verified bundle, a 304, or a
	// different hard rejection); transient fetch errors preserve it.
	SigningKeyUnknown bool `json:"signingKeyUnknown"`
	// LastErrorKind classifies LastError so a UI can say WHY no bundle is in
	// force without parsing error text: ErrorKindFetch (no bundle body was
	// received: transport error, a non-200/304 status, a body read error),
	// ErrorKindRejected (a served or cached bundle was refused: signature,
	// key, size or parse), ErrorKindApply (a verified bundle applied only
	// partly), ErrorKindOrgPaused, or "" when LastError is empty.
	LastErrorKind string `json:"lastErrorKind"`
	// AwaitingSignIn is true when the last poll found no fleet session on
	// this device (nothing was fetched; the poller waits for a token).
	AwaitingSignIn bool `json:"awaitingSignIn"`
	// Polled is true once at least one poll round has finished since Start.
	Polled bool `json:"polled"`
	// UpdateRequired is true when Fleet's last answer was 406
	// bundle_format_unsupported (Fleet ruling 4): this build asked for a
	// bundle form Fleet no longer serves. The last applied bundle stays in
	// force. Cleared by the next verified bundle, 304, or other rejection.
	UpdateRequired bool `json:"updateRequired"`
	// UnknownFieldCount / UnknownFields describe the last verified v2 bundle:
	// the NAMES (never values) of settings in it this build does not
	// recognise ("N newer settings from your organization need a Kenaz
	// update", spec §4.5). Ignoring them never relaxes a restriction this
	// build knows; restriction-bearing additions are covered by
	// UnenforceableFields instead (spec §6 R1).
	UnknownFieldCount int      `json:"unknownFieldCount"`
	UnknownFields     []string `json:"unknownFields"`
	// UnenforceableFields lists the min_client_versions entries of the last
	// verified v2 bundle whose minimum is above this build's version: "this
	// device can't enforce <name> until it updates" (Fleet ruling 6). All
	// fields this build knows still apply.
	UnenforceableFields []UnenforceableField `json:"unenforceableFields"`
}

// UnenforceableField is one min_client_versions entry this build is too old
// to enforce.
type UnenforceableField struct {
	// Name is the section or field Fleet named ("model_prefs.allow_user_credentials").
	Name string `json:"name"`
	// MinVersion is the minimum harness version that can enforce it.
	MinVersion string `json:"minVersion"`
}

// unenforceableFields compares a bundle's min_client_versions against this
// build's version. A build that can't be placed on the release line is
// treated as current and reports nothing: a non-semver version ("dev", "",
// a local build) or a dev-channel build (release.yml stamps push-to-main
// builds v0.0.0-dev.<sha>, built from main, which is newer than any tag). A
// malformed minimum IS reported — the build cannot show it meets a minimum
// it cannot read.
func unenforceableFields(mins map[string]string, buildVersion string) []UnenforceableField {
	bv := ensureSemverV(buildVersion)
	if len(mins) == 0 || !semver.IsValid(bv) || strings.HasPrefix(semver.Prerelease(bv), "-dev") {
		return nil
	}
	var out []UnenforceableField
	for name, minV := range mins {
		mv := ensureSemverV(minV)
		if !semver.IsValid(mv) || semver.Compare(bv, mv) < 0 {
			out = append(out, UnenforceableField{Name: name, MinVersion: minV})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func ensureSemverV(v string) string {
	if v != "" && v[0] != 'v' {
		return "v" + v
	}
	return v
}

// LastErrorKind values (ConfigPollStatus.LastErrorKind).
const (
	ErrorKindFetch     = "fetch"
	ErrorKindRejected  = "rejected"
	ErrorKindApply     = "apply"
	ErrorKindOrgPaused = "org-paused"
)

// ConfigPoller polls the fleet config endpoint, verifies bundles, and drives
// the apply pipeline. Lifecycle mirrors CapabilityPoller.
type ConfigPoller struct {
	client   *Client
	dataDir  string
	interval time.Duration
	backoff  *configBackoffState
	applier  ConfigApplier

	mu            sync.RWMutex
	lastAppliedID int64
	lastAppliedAt time.Time
	lastError     string
	errKind       string // classifies lastError (ErrorKind*); "" when lastError is ""
	polled        bool   // a poll round finished since Start
	checksum      string // SHA-256 hex of last-seen bundle JSON (for 304)
	source        string
	keyUnknown    bool // last rejection was ErrSigningKeyUnknown
	// updateRequired: the last answer was 406 bundle_format_unsupported.
	updateRequired bool
	// unknownFields / unenforceable: the decode report of the last
	// verified v2 bundle (WP03); nil for a legacy bundle.
	unknownFields []string
	unenforceable []UnenforceableField
	// orgPaused: the last fetch was refused 403 org_paused (kenaz-fleet
	// #206) — transient; the last applied bundle stays in force, and
	// ResumeAfterOrgUnpause clears the "org_paused" lastError it set. The
	// session snapshot's paused flag is what surfaces it.
	orgPaused bool
	// wake asks the loop for an immediate round with a reset backoff
	// (buffered 1; the OnOrgUnpaused fan-out never blocks).
	wake chan struct{}
	// awaitingSignIn: the last poll found no session (ErrNotSignedIn); a
	// NotifyTokensAvailable then wakes the loop.
	awaitingSignIn bool

	// buildVersion is this binary's version (SetBuildVersion). With
	// reapplyID it implements review F1's re-apply rule: when the build
	// changed since the last applied bundle, or that bundle had REFUSED
	// mandated items (a kind this build could not install), the stored
	// checksum is cleared and the SAME bundle id may be applied once more,
	// so an upgraded build installs a previously refused pack without
	// waiting for a new bundle. reapplyID is that bundle id (0 = none).
	buildVersion string
	reapplyID    int64

	// legacyInForce: the bundle in force (lastAppliedID) was received as a
	// legacy v1 body, or its form is unknown (state from an older build).
	// When Fleet switches to v2 it serves that SAME bundle id as an
	// envelope, because the legacy checksum the client sends never matches
	// hex(SHA-256(P)). That one transition re-delivery is accepted instead of
	// being rejected as a replay: the bundle was already accepted here, and
	// the envelope is re-verified before it is applied.
	legacyInForce bool

	// afterPoll runs after every poll round, whatever its outcome (the
	// catalog revocation sweep piggybacks this cadence — no timer of its
	// own; skill-library-01SKLIB01 WP03). Never affects the poll's backoff.
	afterPoll func(context.Context)

	// orgID is the org the bundle state (lastAppliedID, checksum, cached
	// bundle, applied sections) belongs to; "" until known. orgOf returns
	// the current org (nil = currentTokenOrg). See config_pull_org.go.
	orgID string
	orgOf func() string

	cancel context.CancelFunc
	done   chan struct{}
}

type configBackoffState struct {
	step int
}

func (b *configBackoffState) next() time.Duration {
	if b.step >= len(configBackoffSteps) {
		b.step = len(configBackoffSteps)
	}
	d := configBackoffSteps[b.step]
	if b.step < len(configBackoffSteps)-1 {
		b.step++
	}
	// Add ±10% jitter so multiple instances don't thunderherd after an outage.
	return addJitter(d, 0.10)
}

func (b *configBackoffState) reset() { b.step = 0 }

// addJitter returns d ± (jitterFrac * d) where the offset is uniformly random.
// jitterFrac should be in [0, 1). This is a package-level helper shared by
// all fleet pollers.
func addJitter(d time.Duration, jitterFrac float64) time.Duration {
	// rand.Float64 returns [0.0, 1.0) — shift to [-0.5, 0.5) then scale.
	offset := time.Duration(float64(d) * jitterFrac * (rand.Float64()*2 - 1)) //nolint:gosec
	return d + offset
}

// NewConfigPoller constructs a ConfigPoller. Call Start(ctx) to launch the
// background goroutine.
func NewConfigPoller(client *Client, dataDir string, applier ConfigApplier) *ConfigPoller {
	p := &ConfigPoller{
		client:   client,
		dataDir:  dataDir,
		interval: configPollInterval,
		backoff:  &configBackoffState{},
		wake:     make(chan struct{}, 1),
		applier:  applier,
		source:   "default-deny",
	}
	return p
}

// SetBuildVersion records this binary's version for the re-apply rule (see
// ConfigPoller.buildVersion). Call before Start.
func (p *ConfigPoller) SetBuildVersion(v string) {
	p.mu.Lock()
	p.buildVersion = v
	p.mu.Unlock()
}

// SetAfterPoll registers fn to run after every poll round (success, 304 or
// failure), on the poller goroutine. Call before Start. A panic in fn is
// recovered and logged; it never stops polling.
func (p *ConfigPoller) SetAfterPoll(fn func(context.Context)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.afterPoll = fn
}

// round is one poll plus the after-poll hook.
func (p *ConfigPoller) round(ctx context.Context) error {
	err := p.poll(ctx)
	p.mu.Lock()
	p.polled = true
	fn := p.afterPoll
	p.mu.Unlock()
	if fn != nil && ctx.Err() == nil {
		func() {
			defer func() {
				if r := recover(); r != nil {
					logging.L().Error("fleet.config_poller.after_poll_panic", "panic", fmt.Sprintf("%v", r))
				}
			}()
			fn(ctx)
		}()
	}
	return err
}

// Start launches the background polling goroutine. Loads the cached bundle
// state (lastAppliedID + checksum) before the first fetch.
func (p *ConfigPoller) Start(ctx context.Context) {
	// Allocated here rather than in the constructor for the same reason as
	// CapabilityPoller.Start: it is what lets Stop distinguish
	// never-started from running instead of blocking forever.
	p.done = make(chan struct{})

	// Restore state from disk cache. Only the id/checksum are read here;
	// the cached bundle itself is re-verified and re-applied on the poller
	// goroutine (restoreCachedBundle), after syncOrg.
	if id, cs, err := loadBundleState(p.dataDir); err == nil {
		p.mu.Lock()
		p.orgID = loadBundleOrg(p.dataDir)
		p.lastAppliedID = id
		p.checksum = cs
		// Unknown form until restoreCachedBundle verifies a v2 cache.
		p.legacyInForce = id > 0
		if id > 0 {
			p.source = "cache"
			meta := loadBundleApplyMeta(p.dataDir)
			if meta.BuildVersion != p.buildVersion || meta.HadRefusals {
				// F1: re-fetch (no 304) and allow bundle id to apply once more.
				p.checksum = ""
				p.reapplyID = id
			}
		}
		p.mu.Unlock()
	}

	innerCtx, cancel := context.WithCancel(ctx)
	p.mu.Lock()
	p.cancel = cancel
	p.mu.Unlock()

	registerTokenWaker(p)

	go func() {
		defer close(p.done)
		defer cancel()
		defer unregisterTokenWaker(p)
		// Recover panics from the polling loop (FR-003). The goroutine logs
		// the panic and exits cleanly rather than crashing the process.
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				logging.L().Error("fleet.config_poller.panic",
					"panic", fmt.Sprintf("%v", r),
					"stack", string(stack),
				)
			}
		}()

		// A cached bundle from another org is not re-enforced: syncOrg
		// resets the state first (lastAppliedID 0 → restore is a no-op).
		p.syncOrg(innerCtx)
		// Re-enforce the last applied bundle before the first fetch.
		p.restoreCachedBundle(innerCtx)

		// Immediate first poll.
		if err := p.round(innerCtx); err != nil {
			if innerCtx.Err() != nil {
				return
			}
			wait := p.backoff.next()
			select {
			case <-time.After(wait):
			case <-p.wake:
				p.backoff.reset()
			case <-innerCtx.Done():
				return
			}
		} else {
			p.backoff.reset()
		}

		ticker := time.NewTicker(p.interval)
		defer ticker.Stop()
		for {
			select {
			case <-innerCtx.Done():
				return
			case <-p.wake:
				// The org pause lifted: the backoff it built up is moot.
				p.backoff.reset()
				if err := p.round(innerCtx); err != nil {
					if innerCtx.Err() != nil {
						return
					}
					ticker.Reset(p.backoff.next())
				} else {
					ticker.Reset(p.interval)
				}
			case <-ticker.C:
				if err := p.round(innerCtx); err != nil {
					if innerCtx.Err() != nil {
						return
					}
					wait := p.backoff.next()
					ticker.Reset(wait)
				} else {
					p.backoff.reset()
					ticker.Reset(p.interval)
				}
			}
		}
	}()
}

// Stop cancels the background goroutine and waits for it to exit.
func (p *ConfigPoller) Stop() {
	p.mu.RLock()
	cancel := p.cancel
	p.mu.RUnlock()
	if cancel != nil {
		cancel()
	}
	// Same latent deadlock CapabilityPoller.Stop carried: done was allocated
	// in the constructor, so a never-started poller blocked here forever.
	// Unreachable today only because SetFleetClient's testing.Testing() guard
	// wraps the whole ConfigPoller block and leaves the field nil, so Stop is
	// never called on an unstarted one. Fixed rather than left to the next
	// person who guards it the other way.
	if p.done != nil {
		<-p.done
	}
}

// Status returns a snapshot of the poller's current state.
func (p *ConfigPoller) Status() ConfigPollStatus {
	p.mu.RLock()
	defer p.mu.RUnlock()
	s := ConfigPollStatus{
		LastAppliedID:     p.lastAppliedID,
		LastError:         p.lastError,
		Source:            p.source,
		BundleChecksum:    p.checksum,
		SigningKeyUnknown: p.keyUnknown,
		UpdateRequired:    p.updateRequired,
		UnknownFieldCount: len(p.unknownFields),
		LastErrorKind:     p.errKind,
		AwaitingSignIn:    p.awaitingSignIn,
		Polled:            p.polled,
	}
	if len(p.unknownFields) > 0 {
		s.UnknownFields = append([]string(nil), p.unknownFields...)
	}
	if len(p.unenforceable) > 0 {
		s.UnenforceableFields = append([]UnenforceableField(nil), p.unenforceable...)
	}
	if !p.lastAppliedAt.IsZero() {
		s.LastAppliedAt = p.lastAppliedAt.UTC().Format(time.RFC3339)
	}
	return s
}

// poll performs one round: fetch → verify → apply → ack.
// Returns nil on success or 304 (no-op). Non-nil error triggers backoff.
func (p *ConfigPoller) poll(ctx context.Context) error {
	if p.client == nil || p.client.isNop {
		return ErrFleetDisabled
	}

	// Bundle state is per org: reset it when the signed-in org changed
	// since the state was recorded (config_pull_org.go).
	p.syncOrg(ctx)

	// Build the URL with machine + checksum query params.
	nodeID, _ := NodeID(p.dataDir)
	p.mu.RLock()
	cs := p.checksum
	p.mu.RUnlock()

	urlPath := fmt.Sprintf("/api/v1/configs?machine=%s&checksum=%s", url.QueryEscape(nodeID), url.QueryEscape(cs))
	gen := tokenGeneration()

	// We need to inspect the status code before letting the fleet http.Client
	// discard non-2xx bodies, so we call GetAccept directly. The Accept header
	// asks for the v2 signed-bytes envelope (Fleet ruling 2); an older Fleet
	// ignores it and answers with the legacy bundle, which has no "format".
	resp, err := p.client.GetAccept(ctx, urlPath, BundleAcceptV2)
	if err == nil || !errors.Is(err, ErrNotSignedIn) {
		p.mu.Lock()
		p.awaitingSignIn = false
		p.mu.Unlock()
	}
	if err != nil {
		if errors.Is(err, ErrNotSignedIn) {
			// Not signed in — skip silently; don't backoff. Park for a
			// NotifyTokensAvailable wake; if a token arrived while this
			// request was failing, wake ourselves (no lost notification).
			p.mu.Lock()
			p.awaitingSignIn = true
			p.mu.Unlock()
			if tokenGeneration() != gen {
				p.wakeNow()
			}
			return nil
		}
		if IsOrgPaused(err) {
			// A staff pause hold: transient (normal backoff); the last
			// applied bundle stays in force; keyUnknown is untouched (no
			// bundle body was judged).
			p.mu.Lock()
			p.lastError = ReasonOrgPaused
			p.errKind = ErrorKindOrgPaused
			p.orgPaused = true
			p.mu.Unlock()
			return err
		}
		p.setError(fmt.Sprintf("fetch config: %v", err))
		return err
	}
	// Drain-then-close keeps the connection reusable — except after an
	// over-cap body, where draining would mean reading an unbounded hostile
	// stream to the end; there we close without draining.
	drain := true
	defer func() {
		if drain {
			_, _ = io.Copy(io.Discard, resp.Body)
		}
		_ = resp.Body.Close()
	}()

	if resp.StatusCode == http.StatusNotModified {
		// 304 → our current bundle is still current. The server just
		// confirmed it, so a bundle restored from disk at Start ("cache")
		// is now the live fleet config. With nothing applied there is no
		// bundle to confirm, so default-deny stays default-deny.
		p.clearError()
		p.mu.Lock()
		if p.lastAppliedID > 0 {
			p.source = "fleet"
		}
		current := p.lastAppliedID
		p.mu.Unlock()
		if checkinRequested(resp.Header) {
			// An admin pressed "Request check-in" on Fleet's Hosts page.
			// A 304 carries nothing to apply, so re-ACK the bundle we are
			// already running: that is what moves the node's last_report.
			// With nothing applied there is no bundle to ACK; the GET
			// itself was the check-in.
			p.ackCurrentBundle(current)
		}
		return nil
	}

	if resp.StatusCode == http.StatusNotAcceptable {
		// 406 bundle_format_unsupported (Fleet ruling 4): Fleet stopped
		// serving the form this build asked for. Nothing to verify; the last
		// applied bundle stays in force; the status says "update required".
		e := fmt.Errorf("%w: fleet answered 406", ErrBundleFormatUnsupported)
		p.mu.Lock()
		p.lastError = "This version of Kenaz can no longer receive your organization's settings. Update Kenaz to keep them current."
		// No bundle body was received: a fetch-class failure (ErrorKind docs),
		// with UpdateRequired saying why.
		p.errKind = ErrorKindFetch
		p.orgPaused = false
		p.keyUnknown = false
		p.updateRequired = true
		p.mu.Unlock()
		return e
	}

	if resp.StatusCode != http.StatusOK {
		e := fmt.Errorf("fleet: config status %d", resp.StatusCode)
		p.setError(e.Error())
		return e
	}

	// Bounded read: one byte past the cap distinguishes "exactly at the
	// limit" from "over it" without buffering an unbounded body.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxConfigBundleBytes+1))
	if err != nil {
		e := fmt.Errorf("fleet: read config body: %w", err)
		p.setError(e.Error())
		return e
	}
	if int64(len(body)) > maxConfigBundleBytes {
		drain = false
		e := fmt.Errorf("%w: body exceeds %d bytes — rejected unparsed, nothing applied", ErrConfigBundleTooLarge, maxConfigBundleBytes)
		p.setRejection(e.Error())
		return e
	}

	format, err := envelopeFormat(body)
	if err != nil {
		e := fmt.Errorf("fleet: parse config bundle: %w", err)
		p.setRejection(e.Error())
		return e
	}

	// Signature verification using the accept-set (supports key rotation).
	keys := FleetSigningKeys()
	p.mu.RLock()
	lastID := p.lastAppliedID
	if p.reapplyID > 0 && p.reapplyID == lastID {
		// F1 re-apply: the already-applied bundle may verify once more
		// (a replay of a bundle this device already accepted is harmless).
		lastID = p.reapplyID - 1
	}
	appliedID, legacyInForce := p.lastAppliedID, p.legacyInForce
	p.mu.RUnlock()

	// Two verification paths during the transition (spec §6 R2):
	//   v2     — verify the exact signed bytes P, THEN decode leniently;
	//   legacy — decode, then verify over our re-marshal (no "format": an
	//            older Fleet). Deleted at cutover (spec §4.6, WP04).
	var (
		b           *Bundle
		vb          *VerifiedBundle
		newChecksum string
		verr        error
	)
	switch format {
	case BundleEnvelopeFormatV2:
		vb, verr = VerifyEnvelopeBytes(body, keys)
		if verr == nil {
			guard := lastID
			if legacyInForce && appliedID > 0 && vb.Bundle.BundleID == appliedID && guard >= appliedID {
				// The v1→v2 transition re-delivers the bundle in force as an
				// envelope (see legacyInForce): accept that id once.
				guard = appliedID - 1
			}
			verr = checkBundleIDMonotonic(vb.Bundle.BundleID, guard)
		}
		if verr == nil {
			b = vb.Bundle
			newChecksum = vb.Checksum() // hex(SHA-256(P)), Fleet ruling 3
		}
	case "":
		var lb Bundle
		if err := json.Unmarshal(body, &lb); err != nil {
			e := fmt.Errorf("fleet: parse config bundle: %w", err)
			p.setRejection(e.Error())
			return e
		}
		verr = VerifyWithKeySet(&lb, keys, lastID)
		b = &lb
		newChecksum = hexChecksumOf(body)
	default:
		e := fmt.Errorf("fleet: config bundle envelope format %q is not supported by this build", format)
		p.setRejection(e.Error())
		return e
	}
	if verr != nil {
		// Hard-reject: do NOT apply; do NOT advance bundle_id; DO set error.
		// Error text and the unknown-key flag are set under ONE lock so a
		// concurrent Status() never sees one without the other.
		p.mu.Lock()
		p.lastError = fmt.Sprintf("bundle verification failed (hard-reject): %v", verr)
		p.errKind = ErrorKindRejected
		p.keyUnknown = errors.Is(verr, ErrSigningKeyUnknown)
		p.updateRequired = false
		p.mu.Unlock()
		return verr // also triggers backoff
	}

	// Apply the bundle through the registered applier.
	// FR-012: applier returns ALL per-section errors so the ACK can carry them.
	var (
		applyErrs []error
		itemStats []MandatedItemStatus
	)
	if ia, ok := p.applier.(ConfigItemApplier); ok {
		applyErrs, itemStats = ia.ApplyBundleItems(ctx, b)
	} else {
		applyErrs = p.applier.ApplyBundle(ctx, b)
	}

	// FR-012: only advance lastAppliedID when the apply is fully clean.
	// On partial failure the ID stays at the previous value so the bundle is
	// re-attempted on the next poll. The checksum is also NOT advanced so
	// the next GET returns the same bundle (no 304 short-circuit).
	p.mu.Lock()
	p.keyUnknown = false // the bundle verified under a pinned key
	p.updateRequired = false
	p.setDecodeReportLocked(vb) // nil (legacy) clears it
	hadRefusals := false
	for _, st := range itemStats {
		if st.Status == MandatedStatusRefused {
			hadRefusals = true
		}
	}
	// tool_exposure entries this build refused (WP07) re-apply the same way.
	if len(ToolExposureRefusals(b)) > 0 {
		hadRefusals = true
	}
	buildVersion := p.buildVersion
	bundleOrg := p.orgID
	if len(applyErrs) == 0 {
		p.lastAppliedID = b.BundleID
		p.lastAppliedAt = time.Now()
		p.checksum = newChecksum
		p.lastError = ""
		p.errKind = ""
		p.orgPaused = false
		p.reapplyID = 0
		p.legacyInForce = format == ""
	} else {
		// Surface the error set but leave ID + checksum untouched.
		msgs := make([]string, 0, len(applyErrs))
		for _, e := range applyErrs {
			if e != nil {
				msgs = append(msgs, e.Error())
			}
		}
		p.lastError = fmt.Sprintf("partial apply failure: %d error(s): %v", len(msgs), msgs)
		p.errKind = ErrorKindApply
	}
	p.source = "fleet"
	p.mu.Unlock()

	// Persist state to disk only on full success. bundle.json first, so a
	// crash between the writes leaves an id/checksum that never names a
	// bundle newer than the cached one.
	if len(applyErrs) == 0 {
		// The cache is the response body exactly as received: the v2
		// envelope (re-verified and re-applied on Start), or the legacy body
		// from an older Fleet (read through the legacy decoder, then
		// replaced by the next successful v2 pull — spec §6 R3).
		if saveErr := saveBundleBody(p.dataDir, body); saveErr != nil {
			log.Printf("fleet: save bundle body: %v", saveErr)
		}
		if saveErr := saveBundleState(p.dataDir, b.BundleID, newChecksum); saveErr != nil {
			log.Printf("fleet: save bundle state: %v", saveErr)
		}
		if saveErr := saveBundleApplyMeta(p.dataDir, bundleApplyMeta{BuildVersion: buildVersion, HadRefusals: hadRefusals}); saveErr != nil {
			log.Printf("fleet: save bundle apply meta: %v", saveErr)
		}
		if saveErr := saveBundleOrg(p.dataDir, bundleOrg); saveErr != nil {
			log.Printf("fleet: save bundle org: %v", saveErr)
		}
	}

	// ACK back to fleet (best-effort; errors are logged, not propagated).
	// Use a short-lived background context so ACK always completes even if
	// the caller's context is cancelled around the same time (e.g. Stop()).
	ackCtx, ackCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer ackCancel()
	machineID, _ := NodeID(p.dataDir) // the same id the pull's ?machine= sends
	if ackErr := PostConfigACK(ackCtx, p.client, b.BundleID, applyErrs, ConfigACKReport{MachineID: machineID, Items: itemStats}); ackErr != nil {
		log.Printf("fleet: config ack: %v", ackErr)
	}

	if len(applyErrs) > 0 {
		return applyErrs[0] // triggers backoff; all errors already in lastError
	}
	return nil
}

// setDecodeReportLocked records what this build could not interpret in the
// verified bundle vb (nil → a legacy bundle, nothing known): unknown field
// names, and min_client_versions entries above this build. Names are logged
// at debug — never values. Caller holds p.mu.
func (p *ConfigPoller) setDecodeReportLocked(vb *VerifiedBundle) {
	p.unknownFields, p.unenforceable = nil, nil
	if vb == nil {
		return
	}
	p.unknownFields = vb.UnknownFields
	p.unenforceable = unenforceableFields(vb.MinClientVersions, p.buildVersion)
	if len(p.unknownFields) > 0 {
		logging.L().Debug("fleet.config_poller.unknown_fields",
			"bundle_id", vb.Bundle.BundleID,
			"count", len(p.unknownFields),
			"names", strings.Join(p.unknownFields, ","))
	}
	for _, u := range p.unenforceable {
		logging.L().Info("fleet.config_poller.cannot_enforce",
			"bundle_id", vb.Bundle.BundleID, "name", u.Name, "min_version", u.MinVersion)
	}
}

// CheckinRequestedHeader is set by Fleet on a GET /api/v1/configs response
// (200 or 304) when an org admin asked this node to check in
// (POST /orgs/{org}/nodes/{node}/checkin; plan WS-A A8). The value is "1".
// On a 200 the normal apply → ACK path already answers it; on a 304 the
// poller re-ACKs the bundle it is running (ackCurrentBundle).
const CheckinRequestedHeader = "X-Fleet-Checkin-Requested"

// checkinRequested reports whether h carries the check-in request flag.
func checkinRequested(h http.Header) bool {
	v := strings.TrimSpace(h.Get(CheckinRequestedHeader))
	return v == "1" || strings.EqualFold(v, "true")
}

// ackCurrentBundle re-ACKs bundleID as applied with no errors — the bundle
// is the one this device already applied cleanly (lastAppliedID only
// advances on a clean apply). bundleID 0 (nothing applied) is a no-op.
// Best-effort, like every ACK.
func (p *ConfigPoller) ackCurrentBundle(bundleID int64) {
	if bundleID <= 0 || p.client == nil || p.client.isNop {
		return
	}
	ackCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	machineID, _ := NodeID(p.dataDir)
	if err := PostConfigACK(ackCtx, p.client, bundleID, nil, ConfigACKReport{MachineID: machineID}); err != nil {
		log.Printf("fleet: check-in ack: %v", err)
		return
	}
	logging.L().Info("fleet.config_poller.checkin_acked", "bundle_id", bundleID)
}

// setError records a TRANSIENT failure (fetch, non-200 status, body read).
// It deliberately leaves keyUnknown alone: a network blip says nothing about
// which key the served bundle is signed with, so an "unknown-key" state must
// not flap off and back on across retries. keyUnknown changes only when a
// bundle body is actually judged — setRejection, the verification path, a
// verified bundle, or a 304 (clearError).
func (p *ConfigPoller) setError(msg string) {
	p.mu.Lock()
	p.lastError = msg
	p.errKind = ErrorKindFetch
	p.orgPaused = false
	p.mu.Unlock()
}

// ResumeAfterOrgUnpause is the OnOrgUnpaused hook: clears the org_paused
// status and asks the loop for an immediate round with a reset backoff.
func (p *ConfigPoller) ResumeAfterOrgUnpause() {
	if p == nil {
		return
	}
	p.mu.Lock()
	was := p.orgPaused
	p.orgPaused = false
	if was && p.lastError == ReasonOrgPaused {
		p.lastError = ""
		p.errKind = ""
	}
	p.mu.Unlock()
	p.wakeNow()
}

// wakeNow asks the loop for an immediate round (non-blocking; coalesces).
func (p *ConfigPoller) wakeNow() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// setRejection records a hard rejection of a served bundle body for a reason
// OTHER than an unknown signing key (oversized, unparseable): the served
// bundle is no longer the unknown-key one, so the flag clears.
func (p *ConfigPoller) setRejection(msg string) {
	p.mu.Lock()
	p.lastError = msg
	p.errKind = ErrorKindRejected
	p.orgPaused = false
	p.keyUnknown = false
	p.updateRequired = false
	p.mu.Unlock()
}

func (p *ConfigPoller) clearError() {
	p.mu.Lock()
	p.lastError = ""
	p.errKind = ""
	p.orgPaused = false
	p.keyUnknown = false
	p.updateRequired = false
	p.mu.Unlock()
}

// ── Disk state helpers ────────────────────────────────────────────────────────

// bundleIDPath returns the path to the persisted last-applied bundle_id.
func bundleIDPath(dataDir string) string {
	return filepath.Join(dataDir, "fleet", "bundle_id.txt")
}

// bundleChecksumPath returns the path to the last-seen bundle checksum.
func bundleChecksumPath(dataDir string) string {
	return filepath.Join(dataDir, "fleet", "bundle_checksum.txt")
}

// loadBundleState reads (lastAppliedID, checksum) from disk. Returns (0, "", nil)
// when files don't exist.
func loadBundleState(dataDir string) (int64, string, error) {
	if dataDir == "" {
		return 0, "", nil
	}
	var id int64
	idData, err := os.ReadFile(bundleIDPath(dataDir))
	if err == nil {
		_, _ = fmt.Sscanf(string(idData), "%d", &id)
	}
	var cs string
	csData, err := os.ReadFile(bundleChecksumPath(dataDir))
	if err == nil {
		cs = string(csData)
		// Trim possible newline.
		for len(cs) > 0 && (cs[len(cs)-1] == '\n' || cs[len(cs)-1] == '\r') {
			cs = cs[:len(cs)-1]
		}
	}
	return id, cs, nil
}

// bundleApplyMeta records, for the last fully applied bundle, the build
// that applied it and whether it carried refused mandated items (F1).
type bundleApplyMeta struct {
	BuildVersion string `json:"build_version"`
	HadRefusals  bool   `json:"had_refusals"`
}

func bundleApplyMetaPath(dataDir string) string {
	return filepath.Join(dataDir, "fleet", "bundle_apply_meta.json")
}

// loadBundleApplyMeta returns the zero meta when absent/unreadable — which
// reads as "applied by a different (older) build", triggering one re-apply.
func loadBundleApplyMeta(dataDir string) bundleApplyMeta {
	var m bundleApplyMeta
	if dataDir == "" {
		return m
	}
	if raw, err := os.ReadFile(bundleApplyMetaPath(dataDir)); err == nil {
		_ = json.Unmarshal(raw, &m)
	}
	return m
}

func saveBundleApplyMeta(dataDir string, m bundleApplyMeta) error {
	if dataDir == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "fleet"), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return atomicWriteFile(bundleApplyMetaPath(dataDir), string(raw)+"\n")
}

// saveBundleState atomically persists (lastAppliedID, checksum) to disk.
func saveBundleState(dataDir string, id int64, checksum string) error {
	if dataDir == "" {
		return nil
	}
	dir := filepath.Join(dataDir, "fleet")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("fleet: mkdir bundle state: %w", err)
	}
	if err := atomicWriteFile(bundleIDPath(dataDir), fmt.Sprintf("%d\n", id)); err != nil {
		return err
	}
	return atomicWriteFile(bundleChecksumPath(dataDir), checksum+"\n")
}

// atomicWriteFile writes content to path via tmp+rename.
func atomicWriteFile(path, content string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return fmt.Errorf("fleet: write %s tmp: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("fleet: rename %s: %w", path, err)
	}
	return nil
}

// hexChecksumOf computes the hex-encoded SHA-256 of b.
func hexChecksumOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
