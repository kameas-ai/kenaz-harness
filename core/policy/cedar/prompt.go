// Package cedar — prompt.go: universal interactive permission helper.
//
// WP02 of mission cedar-credential-policy-01KQ8TDE. When `Engine.Evaluate`
// returns `NotApplicable` for one of the four resource families
// (Credential / BashCommand / FilesystemOp / Tool), the caller invokes
// `Registry.RequestInteractive(ctx, surface)`. The helper:
//
//  1. enqueues a pending request keyed by an opaque request id;
//  2. emits an event on the family's broker topic via the injected
//     PromptDispatcher so the frontend modal can render and prompt the
//     user;
//  3. blocks until one of (a) the user resolves the request through
//     `Permissions.Resolve`, (b) the per-request 5-minute timeout fires,
//     (c) the caller's context cancels, or (d) the queue overflowed at
//     enqueue time and we already returned an auto-deny.
//
// The Registry is process-wide and safe for concurrent use from many
// goroutines. The pending map MUST stay leak-free — every entry created
// is removed on the resolve / timeout / cancel path. A leak-test in
// prompt_test.go asserts the post-test map is empty.
//
// This file deliberately stays transport-agnostic: it knows the four
// topic names but does NOT call runtime.EventsEmit. Dispatch is via the
// PromptDispatcher interface; the rpc layer wires a concrete
// implementation that fans into the StreamBroker (the only authorised
// caller of runtime.EventsEmit).
package cedar

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/kameas-ai/kenaz-harness/core/runposture"
	"github.com/kameas-ai/kenaz-harness/core/toolloop"
)

// Default timing + capacity constants. Spec §4.2 FR-011 + tasks.md WP02.
const (
	// PromptTimeout is the per-pending-request budget (NFR-004). On
	// expiry the registry resolves the request as Deny with reason
	// "timeout".
	PromptTimeout = 5 * time.Minute

	// PromptQueueCap is the maximum simultaneous pending requests per
	// broker topic. Above this, RequestInteractive auto-denies the new
	// request with reason "queue overflow" — the modal queue is bounded
	// the same way (cap 5) so backend + frontend agree.
	PromptQueueCap = 5
)

// Family identifies which of the four resource families triggered the
// prompt. Determines the broker topic.
type Family string

const (
	FamilyBash       Family = "bash"
	FamilyFilesystem Family = "fs"
	FamilyCredential Family = "cred"
	FamilyTool       Family = "tool"
)

// Topic returns the broker topic for the family. The four user-visible
// names (FR-007) are byte-stable contracts with the frontend.
func (f Family) Topic() string {
	switch f {
	case FamilyBash:
		return TopicBashPermissionPending
	case FamilyFilesystem:
		return TopicFSPermissionPending
	case FamilyCredential:
		return TopicCredPermissionPending
	case FamilyTool:
		return TopicToolPermissionPending
	}
	return ""
}

// Topic name constants. Match the spec §4.2 FR-007 set verbatim.
const (
	TopicBashPermissionPending = "bash:permission-pending"
	TopicFSPermissionPending   = "fs:permission-pending"
	TopicCredPermissionPending = "cred:permission-pending"
	TopicToolPermissionPending = "tool:permission-pending"
)

// AllTopics is the canonical list of topics the rpc layer registers.
// Used by the broker registration site so the four names are declared
// in exactly one place.
func AllTopics() []string {
	return []string{
		TopicBashPermissionPending,
		TopicFSPermissionPending,
		TopicCredPermissionPending,
		TopicToolPermissionPending,
	}
}

// PromptDecision is the resolved outcome emitted by the user through
// the `Permissions.Resolve` RPC (or synthesised by the timeout /
// overflow paths). Distinct from cedar.Decision (the engine-level
// audit record) — that's a struct describing what cedar evaluated;
// PromptDecision is a closed-set string the user picks from the modal.
type PromptDecision string

const (
	// DecisionAllowOnce — grant for this single call. The transient-
	// grants cache picks it up so a second gate query for the SAME
	// resource within the same process returns Allow without re-
	// prompting (FR-010).
	DecisionAllowOnce PromptDecision = "allow_once"

	// DecisionAllowAlways — grant + persist a Cedar policy file. The
	// caller (gate site, WP03–WP06) decides which body to write; the
	// prompt registry returns the decision and steps out of the way.
	DecisionAllowAlways PromptDecision = "allow_always"

	// DecisionDeny — refuse this call. No policy is written; the next
	// gate query re-prompts. Synthesised on timeout / overflow / Esc.
	DecisionDeny PromptDecision = "deny"
)

// GrantScope qualifies a DecisionAllowAlways: how wide the persisted
// grant should be. It is advisory to the gate site that owns the
// resource family — today only the filesystem gate (core/tools/fs)
// reads it; every other family treats any scope as the exact resource.
//
// Before this type existed the filesystem modal's "This directory and
// below" radio was never transmitted: every Allow-always persisted an
// exact-path permit regardless of the radio, and the next write in the
// same directory prompted again (fleet e2e 2026-11-07, E2E-1).
type GrantScope string

const (
	// ScopeExact persists a grant for the exact resource. The default
	// when no scope is sent.
	ScopeExact GrantScope = "exact"
	// ScopeDirectory persists a grant for the resource's parent
	// directory and everything below it, for the prompted op only.
	ScopeDirectory GrantScope = "directory"
	// ScopeDirectoryReadWrite is ScopeDirectory plus a read grant for
	// the same directory when the prompted op was a write. Reading back
	// what one may overwrite is the common next step; a read prompt
	// never widens to writes through this scope.
	ScopeDirectoryReadWrite GrantScope = "directory_rw"
)

// validScope reports whether s is one of the closed set (or empty).
func validScope(s GrantScope) bool {
	switch s {
	case "", ScopeExact, ScopeDirectory, ScopeDirectoryReadWrite:
		return true
	}
	return false
}

// Resolution is the resolved-decision payload. Returned by
// RequestInteractive and accepted by Registry.Resolve.
type Resolution struct {
	// Decision is the user's pick.
	Decision PromptDecision `json:"decision"`

	// Scope qualifies DecisionAllowAlways (see GrantScope). Empty for
	// every other decision and when the surface sent none.
	Scope GrantScope `json:"scope,omitempty"`

	// Reason is a redaction-safe diagnostic string. Set by the registry
	// on timeout / overflow / cancel; user-driven resolutions leave it
	// empty. The audit emit site picks it up so the audit row carries
	// "timeout" / "queue overflow" / "ctx canceled" text.
	Reason string `json:"reason,omitempty"`
}

// PromptSurface is the human-friendly payload the modal renders. Tagged
// union: exactly one of Bash / FS / Cred / Tool is non-nil. The
// Family() accessor returns the kind discriminator, so the modal
// frontend can dispatch on the topic alone (each topic carries a single
// surface kind) AND backend tests can assert kind without touching the
// inner struct.
type PromptSurface struct {
	// Bash, FS, Cred, Tool are tagged-union variants. Exactly one MUST
	// be non-nil for a well-formed surface.
	Bash *BashPromptSurface  `json:"bash,omitempty"`
	FS   *FSPromptSurface    `json:"fs,omitempty"`
	Cred *CredPromptSurface  `json:"cred,omitempty"`
	Tool *ToolPromptSurface  `json:"tool,omitempty"`

	// Reason is the model's stated reason for wanting the resource
	// (FR-012). Truncated to first sentence by the frontend; we pass
	// the raw string here.
	Reason string `json:"reason,omitempty"`

	// SessionID anchors the request to a specific chat session so the
	// transient-grants cache can scope grants per-session (FR-010).
	// Empty string is acceptable; transient grants then live in the
	// "global" bucket.
	SessionID string `json:"session_id,omitempty"`
}

// BashPromptSurface — bash:permission-pending payload. The modal
// renders the full argv; the backend NEVER persists it (audit lint
// gate enforces this — WP07).
type BashPromptSurface struct {
	Pattern   string   `json:"pattern"`            // FR-014 derived pattern
	Argv      []string `json:"argv"`               // raw for modal display
	WorkingDir string  `json:"working_dir,omitempty"`
	Dangerous bool     `json:"dangerous"`          // §4.3 FR-015 flag
	// AllowAlwaysUnavailable is true when Pattern cannot be persisted as
	// a durable grant (see PersistableFamilyID): the modal disables
	// "Allow always" instead of letting it quietly act as Allow once.
	AllowAlwaysUnavailable bool `json:"allow_always_unavailable,omitempty"`
	// Command is the whole command line that will run, as the model sent
	// it. Argv holds only the first segment (the one the policy is
	// evaluated on), so for `id; curl … | sh` the modal used to show
	// "id" while the shell ran all of it. The modal shows Command. Like
	// Argv it is for display only and is never persisted.
	Command string `json:"command,omitempty"`
	// Chained is true when Command runs more than the first segment: it
	// has further segments (;, |, &&, ||, &, newline) or uses command or
	// process substitution. A durable grant is keyed on the first
	// segment's pattern alone, so "Allow always" is unavailable for a
	// chained command (AllowAlwaysUnavailable is set with it).
	Chained bool `json:"chained,omitempty"`
}

// FSPromptSurface — fs:permission-pending payload.
type FSPromptSurface struct {
	Op            string `json:"op"` // read | write | delete | move | recipe_dir_add
	CanonicalPath string `json:"canonical_path"`
	Dangerous     bool   `json:"dangerous"` // FR-019
	// ParentMissing is true when the target's parent directory does not
	// exist yet, i.e. a write here CREATES the directory. The modal uses
	// it to default the Allow-always scope to "this directory and
	// below": the first write into a new directory is almost never the
	// last one (E2E-1).
	ParentMissing bool `json:"parent_missing,omitempty"`
	// Privileged, when non-empty, is a one-line explanation of why this
	// path is sensitive beyond the dangerous-tier table: it is (or
	// contains) the harness's own state directory — session databases,
	// credential metadata, the Cedar policy directory (E2E-3). The modal
	// renders it as a banner; the gate still prompts.
	Privileged string `json:"privileged,omitempty"`
	// ResolvedPath is where the operation really acts when the prompt was
	// raised (a read follows every link; a write resolves only the parent
	// directory). Clients show it ("Points to: …") when it differs from
	// CanonicalPath, so a prompt for /tmp/x does not hide that /tmp/x is
	// a link to ~/.ssh/id_ed25519. It also keys the allow-once cache, so
	// an Allow once does not follow a link that is later retargeted.
	ResolvedPath string `json:"resolved_path,omitempty"`
	// CheckedPath and CheckedDir are where the gate judged the operation
	// and the directory a "this directory" grant names, both resolved
	// once, when the prompt was raised. Remembered grants and the release
	// of queued prompts use these snapshots, never a fresh resolution:
	// a link retargeted while the prompt is open (or between the answer
	// and the release) cannot move a grant onto a location the person
	// was never shown. In-process only; not sent to clients.
	CheckedPath string `json:"-"`
	CheckedDir  string `json:"-"`
}

// CredPromptSurface — cred:permission-pending payload.
type CredPromptSurface struct {
	ProviderID string `json:"provider_id"`
	Purpose    string `json:"purpose"`
}

// ToolPromptSurface — tool:permission-pending payload.
type ToolPromptSurface struct {
	ToolName     string `json:"tool_name"`
	ServerName   string `json:"server_name,omitempty"`
	ArgsRedacted string `json:"args_redacted,omitempty"`
}

// Family returns the family discriminator for the surface, or empty if
// the surface is malformed (zero or multiple variants set).
func (s PromptSurface) Family() Family {
	count := 0
	var fam Family
	if s.Bash != nil {
		fam = FamilyBash
		count++
	}
	if s.FS != nil {
		fam = FamilyFilesystem
		count++
	}
	if s.Cred != nil {
		fam = FamilyCredential
		count++
	}
	if s.Tool != nil {
		fam = FamilyTool
		count++
	}
	if count != 1 {
		return ""
	}
	return fam
}

// resourceKey returns a stable string key the transient-grants cache
// indexes against. Encodes the family + the resource id so two
// different families never collide.
func (s PromptSurface) resourceKey() string {
	switch s.Family() {
	case FamilyBash:
		return "bash::" + s.Bash.Pattern
	case FamilyFilesystem:
		return "fs::" + s.FS.Op + "::" + s.FS.CanonicalPath + "::" + s.FS.ResolvedPath
	case FamilyCredential:
		return "cred::" + s.Cred.ProviderID + "::" + s.Cred.Purpose
	case FamilyTool:
		return "tool::" + s.Tool.ServerName + "::" + s.Tool.ToolName
	}
	return ""
}

// PendingRequest is the broker-emitted payload. The frontend uses
// RequestID to round-trip back through `Permissions.Resolve`.
type PendingRequest struct {
	RequestID string        `json:"request_id"`
	Family    Family        `json:"family"`
	Surface   PromptSurface `json:"surface"`
	IssuedAt  time.Time     `json:"issued_at"`
	DeadlineAt time.Time    `json:"deadline_at"`
}

// SummaryMaxBytes caps PendingRequest.Summary at 512 UTF-8 bytes,
// truncated on a rune boundary. Matches the live sibling cap on
// cmd/harness-vm's task.error.message_truncated (512 runes) in intent,
// and fixes the runes-vs-bytes ambiguity by choosing bytes — the E2E
// frame budget beyond the host is a byte budget.
const SummaryMaxBytes = 512

// actionKindMaxBytes bounds the structural resource key. Spec 074
// contracts/approval-events.md §3.1: ≤128 ASCII bytes.
const actionKindMaxBytes = 128

// Projection is the flat, surface-agnostic view of a PendingRequest that
// every decision surface renders from. It exists so the served (:7880)
// permission modal, the :7881 approval wire, and anything downstream
// project from ONE function — the shared approval_id plus this shared
// projection are the drift guard between the copies of the approval
// concept that now exist.
type Projection struct {
	// ResourceDisplay is the human-readable identification of what is
	// about to happen: a command line, a file path, a provider, a tool
	// name. It is CONTENT — derived from the operator's work.
	ResourceDisplay string
	// ResourceUID is the stable identifier for the resource (bash
	// pattern, canonical path, provider id, server__tool).
	ResourceUID string
	// Op is the filesystem operation, empty for other families.
	Op string
	// Dangerous mirrors the family's dangerous-tier flag so a surface
	// can style the decision WITHOUT parsing ResourceDisplay.
	Dangerous bool
}

// Project flattens the request's tagged-union surface. It is the single
// projection function; core/rpc's FlattenPendingRequest (which builds
// FlatPermissionRequest — exported by consent-surfaces-truth-01PMTR01
// WP03 so core/serve's dispatch shares it) and the :7881 approval
// bridge both call it.
func (p PendingRequest) Project() Projection {
	var out Projection
	s := p.Surface
	switch {
	case s.Bash != nil:
		if cmd := strings.TrimSpace(s.Bash.Command); cmd != "" {
			// The whole command line: what the person approves is what runs.
			out.ResourceDisplay = cmd
		} else if len(s.Bash.Argv) > 0 {
			out.ResourceDisplay = strings.Join(s.Bash.Argv, " ")
		} else {
			out.ResourceDisplay = s.Bash.Pattern
		}
		out.ResourceUID = s.Bash.Pattern
		out.Dangerous = s.Bash.Dangerous
	case s.FS != nil:
		op, path := s.FS.Op, s.FS.CanonicalPath
		switch {
		case op != "" && path != "":
			out.ResourceDisplay = op + " " + path
		case path != "":
			out.ResourceDisplay = path
		default:
			out.ResourceDisplay = op
		}
		out.ResourceUID = path
		out.Op = op
		out.Dangerous = s.FS.Dangerous
	case s.Cred != nil:
		provider, purpose := s.Cred.ProviderID, s.Cred.Purpose
		switch {
		case provider != "" && purpose != "":
			out.ResourceDisplay = provider + " · " + purpose
		case provider != "":
			out.ResourceDisplay = provider
		default:
			out.ResourceDisplay = purpose
		}
		out.ResourceUID = provider
	case s.Tool != nil:
		server, tool := s.Tool.ServerName, s.Tool.ToolName
		switch {
		case server != "" && tool != "":
			out.ResourceDisplay = server + "__" + tool
		case tool != "":
			out.ResourceDisplay = tool
		default:
			out.ResourceDisplay = server
		}
		out.ResourceUID = out.ResourceDisplay
	}
	return out
}

// Summary is the ≤512-UTF-8-byte, rune-boundary-truncated one-line
// identification of what is about to happen: the projection's
// ResourceDisplay, with the model's stated Reason appended when present.
//
// SUMMARY IS CONTENT. Callers that put it on a wire inherit spec 074's
// content discipline: it MUST NOT enter a push payload, MUST NOT be
// persisted, and MUST NOT be written to any ledger. It is deliberately
// NOT the place to dump tool arguments, tool output, prompt text, or
// diffs — it identifies the action, it does not carry the payload.
func (p PendingRequest) Summary() string {
	s := p.Project().ResourceDisplay
	if r := strings.TrimSpace(p.Surface.Reason); r != "" {
		if s != "" {
			s += " — " + r
		} else {
			s = r
		}
	}
	return truncateBytesOnRune(s, SummaryMaxBytes)
}

// ActionKind returns the STRUCTURAL resource class for the request:
// `<domain>::<subsystem>::<action>`, ASCII [a-z0-9_:.-], ≤128 bytes.
//
// It is deliberately NOT resourceKey(). resourceKey embeds operator
// content for three of the four families (the canonical path for fs, the
// derived command pattern for bash, the purpose string for cred) because
// it exists to key a transient-grants cache, where content is exactly
// what must distinguish two entries. ActionKind exists for the opposite
// job: it is the value a surface keys a notification category off and
// the value the HOST writes to its ledger, and spec 074
// contracts/approval-events.md §3.1 requires it to embed no path,
// argument, URL, or credential name. Content rides in Summary, which the
// same contract forbids from ever reaching the ledger.
//
// Only the tool family's resourceKey shape survives unchanged — server
// and tool names are catalog identifiers, and `tool::filesystem::
// read_file` is the contract's own worked example.
func (s PromptSurface) ActionKind() string {
	var kind string
	switch s.Family() {
	case FamilyBash:
		// The bash pattern is a derived command shape, not a class —
		// `rm -rf` is content. The class of every bash approval is the
		// same: something wants to run a command.
		kind = "bash::command::exec"
	case FamilyFilesystem:
		kind = "fs::file::" + sanitiseKeySegment(s.FS.Op)
	case FamilyCredential:
		// ProviderID is a configured provider identifier (the same class
		// as a tool server name), not the credential itself. Purpose is
		// free text and is excluded.
		kind = "cred::" + sanitiseKeySegment(s.Cred.ProviderID) + "::grant"
	case FamilyTool:
		server := sanitiseKeySegment(s.Tool.ServerName)
		if server == "unknown" {
			server = "builtin"
		}
		kind = "tool::" + server + "::" + sanitiseKeySegment(s.Tool.ToolName)
	default:
		return ""
	}
	if len(kind) > actionKindMaxBytes {
		kind = kind[:actionKindMaxBytes]
	}
	return kind
}

// sanitiseKeySegment lowercases seg and replaces every byte outside
// [a-z0-9_.-] with '_', so a composed ActionKind always matches the
// contract's ASCII grammar. An empty or fully-stripped segment becomes
// "unknown" rather than collapsing two adjacent separators.
func sanitiseKeySegment(seg string) string {
	seg = strings.ToLower(strings.TrimSpace(seg))
	if seg == "" {
		return "unknown"
	}
	var b strings.Builder
	b.Grow(len(seg))
	for i := 0; i < len(seg); i++ {
		c := seg[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_', c == '.', c == '-':
			b.WriteByte(c)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// truncateBytesOnRune returns s bounded to max UTF-8 bytes, cutting only
// on a rune boundary so the result is always valid UTF-8. No ellipsis is
// appended: the cap is a hard frame budget and three extra bytes would
// breach it.
func truncateBytesOnRune(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

// PromptDispatcher dispatches a PendingRequest to the broker. The rpc
// layer wires a concrete implementation that emits on the family's
// topic; tests inject a recording fake.
type PromptDispatcher interface {
	Dispatch(ctx context.Context, topic string, payload PendingRequest)
}

// PromptDispatcherFunc adapts a function literal to PromptDispatcher.
type PromptDispatcherFunc func(ctx context.Context, topic string, payload PendingRequest)

// Dispatch implements PromptDispatcher.
func (f PromptDispatcherFunc) Dispatch(ctx context.Context, topic string, payload PendingRequest) {
	if f == nil {
		return
	}
	f(ctx, topic, payload)
}

// ResolutionSource names WHICH surface produced a resolution. It is a
// CLASS, never a device or account identity — spec 074
// contracts/approval-events.md §3.3 forbids device identity from
// crossing into the VM, so the registry deliberately has no field that
// could carry one.
//
// Inbound (accepted by ResolveFrom): SourceHost, SourceGuest,
// SourceRemote. Outbound-only (synthesised by the registry itself):
// SourceTimeout, SourceCancelled, SourceOverflow.
type ResolutionSource string

const (
	// SourceGuest is a decision taken at the harness's own served
	// (:7880) permission modal. It is the default for Resolve, which is
	// what the served RPC handler calls.
	SourceGuest ResolutionSource = "guest"
	// SourceHost is a decision taken at the kenaz desktop ApprovalPanel
	// and forwarded over :7881.
	SourceHost ResolutionSource = "host"
	// SourceRemote is a decision taken on a paired device and brokered
	// by the host over :7881.
	SourceRemote ResolutionSource = "remote"
	// SourceTimeout is the registry's own fail-closed deny on expiry.
	SourceTimeout ResolutionSource = "timeout"
	// SourceCancelled is a ctx cancellation — the caller (task) went
	// away, which denies the pending approval.
	SourceCancelled ResolutionSource = "cancelled"
	// SourceOverflow is the queue-cap auto-deny. It is the one source
	// that resolves an approval which was NEVER dispatched, so a
	// surface can render "denied — too many pending approvals" rather
	// than an unexplained tool failure.
	SourceOverflow ResolutionSource = "overflow"
	// SourceCovered is the registry's own allow for a request that was
	// still queued when the person granted an Allow-always whose scope
	// covers it (fleet e2e 2026-11-07, E2E-1: three parallel writes into
	// one new directory produced three prompts even after the first was
	// answered "this directory and below"). It is the ONE outbound
	// source that carries an allow, and only ever DecisionAllowOnce: the
	// covering grant is what persists; the covered request rides it.
	// Which requests a grant covers is decided by the family's
	// GrantCoverage (SetGrantCoverage), never by the registry.
	SourceCovered ResolutionSource = "covered"
)

// GrantCoverage answers, for an Allow-always decision on granted with
// scope, which OTHER pending requests of the same family the resulting
// grant covers. It returns nil when the grant covers nothing beyond
// itself (exact scope, a grant the gate will refuse to persist, ...).
// The returned predicate is called under no registry lock.
type GrantCoverage func(granted PendingRequest, scope GrantScope) func(PendingRequest) bool

// ResolvedEvent is delivered to every registered ResolutionObserver
// exactly once per approval id, in every interleaving. See
// AddResolutionObserver for the exactly-once argument.
type ResolvedEvent struct {
	// Request is the pending request as dispatched. For SourceOverflow
	// it is the request that was never dispatched (the id was already
	// minted when the cap check rejected it).
	Request PendingRequest
	// Decision is the winning decision. Always DecisionDeny for the
	// timeout / cancelled / overflow sources — absence of consent is
	// denial. The one registry-synthesised allow is SourceCovered, which
	// is always DecisionAllowOnce and only follows an explicit
	// Allow-always on a request whose grant covers this one.
	Decision PromptDecision
	// Source is the class of surface that produced the decision.
	Source ResolutionSource
	// ResolvedAt is the registry clock reading at resolution.
	ResolvedAt time.Time
	// Latency is ResolvedAt - Request.IssuedAt, floored at zero. It is
	// exactly zero for SourceOverflow.
	Latency time.Duration
}

// ResolutionObserver is notified once per approval id when the approval
// leaves the pending set, whatever resolved it. Implementations MUST NOT
// block: they run on the resolving goroutine (a user's Resolve call, the
// timeout timer, or the cancelling task).
type ResolutionObserver interface {
	Resolved(ev ResolvedEvent)
}

// ResolutionObserverFunc adapts a function literal to ResolutionObserver.
type ResolutionObserverFunc func(ev ResolvedEvent)

// Resolved implements ResolutionObserver.
func (f ResolutionObserverFunc) Resolved(ev ResolvedEvent) {
	if f == nil {
		return
	}
	f(ev)
}

// pendingEntry holds the state the registry tracks per in-flight prompt.
type pendingEntry struct {
	request   PendingRequest
	resolveCh chan Resolution
	timer     *time.Timer

	// resolved is closed exactly once when the entry leaves the map —
	// guards against double-resolve on the timer-vs-Resolve race.
	resolved sync.Once
}

// Registry owns the pending-request map, the transient-grants cache,
// and the broker dispatcher. The rpc layer constructs a process-
// singleton at API.New() time and threads it into both the cedar
// callers (gate sites — WP03–WP06) and the permissions view.
type Registry struct {
	dispatcher PromptDispatcher

	// hooksMu guards the additive fan-out registrations below. It is a
	// SEPARATE mutex from mu: fan-out snapshots are taken on paths that
	// already released mu (dispatch and resolution both run outside the
	// pending-map critical section), and keeping the two locks disjoint
	// means an observer can never deadlock against the pending map.
	hooksMu          sync.RWMutex
	nextHookID       uint64
	extraDispatchers []dispatcherEntry
	observers        []observerEntry

	// permHooks fires v2 lifecycle hooks (permission_request /
	// permission_denied). nil disables lifecycle hooks.
	permHooks PermissionHookRunner

	// posture controls how interactive prompts are handled based on the
	// session's resolved autonomy tier (WP05). PostureDefault is the
	// baseline; PostureAutoAllow short-circuits every RequestInteractive
	// to Allow without UI dispatch; PostureAlwaysPrompt skips the
	// transient-grants cache so every call surfaces to the user.
	posture PromptPosture

	// mu guards pending + transient. RWMutex chosen because the gate
	// fast path (transient lookup) is read-heavy.
	mu        sync.RWMutex
	pending   map[string]*pendingEntry
	transient map[string]Resolution // per-resource grants; cleared on Reload

	// perTopicCount tracks queue depth per family for the cap-of-5
	// overflow check. Map updated under mu.
	perTopicCount map[Family]int

	// timeNow + idGen are seams for deterministic tests.
	timeNow func() time.Time
	idGen   func() string

	// timeout is configurable for tests; defaults to PromptTimeout.
	timeout time.Duration

	// coverage holds the per-family GrantCoverage (SetGrantCoverage).
	// Guarded by hooksMu.
	coverage map[Family]GrantCoverage
}

// SetGrantCoverage installs the GrantCoverage for family f (nil
// removes it). The filesystem gate (core/tools/fs.Gate) installs one so
// a directory grant releases every queued request it covers in the
// same Resolve call that granted it — synchronously, so by the time the
// Resolve RPC returns the covered rows are already gone from
// ListPending and the modal's reconcile drops them.
func (r *Registry) SetGrantCoverage(f Family, c GrantCoverage) {
	if r == nil {
		return
	}
	r.hooksMu.Lock()
	defer r.hooksMu.Unlock()
	if r.coverage == nil {
		r.coverage = map[Family]GrantCoverage{}
	}
	if c == nil {
		delete(r.coverage, f)
		return
	}
	r.coverage[f] = c
}

// releaseCovered resolves, as SourceCovered allow-once, every pending
// request of granted's family that the family's GrantCoverage says the
// just-granted Allow-always covers. Returns how many it released.
func (r *Registry) releaseCovered(granted PendingRequest, scope GrantScope) int {
	r.hooksMu.RLock()
	cov := r.coverage[granted.Family]
	r.hooksMu.RUnlock()
	if cov == nil {
		return 0
	}
	match := cov(granted, scope)
	if match == nil {
		return 0
	}
	r.mu.RLock()
	candidates := make([]*pendingEntry, 0, len(r.pending))
	for _, e := range r.pending {
		if e.request.Family == granted.Family {
			candidates = append(candidates, e)
		}
	}
	r.mu.RUnlock()

	released := 0
	for _, e := range candidates {
		if !match(e.request) {
			continue
		}
		r.mu.Lock()
		if _, still := r.pending[e.request.RequestID]; !still {
			r.mu.Unlock()
			continue
		}
		delete(r.pending, e.request.RequestID)
		if cnt := r.perTopicCount[e.request.Family]; cnt > 0 {
			r.perTopicCount[e.request.Family] = cnt - 1
		}
		r.mu.Unlock()
		r.fire(e, Resolution{
			Decision: DecisionAllowOnce,
			Reason:   "covered by allow-always grant " + granted.RequestID,
		}, SourceCovered)
		released++
	}
	return released
}

// PromptPosture controls how the registry handles interactive prompts
// based on the session's resolved autonomy tier.
//
// PostureDefault is the unchanged v0.3.0 behaviour: prompts surface to
// the UI on NotApplicable, transient-grants cache short-circuits repeat
// requests.
//
// PostureAutoAllow bypasses the prompt entirely: RequestInteractive
// returns Allow immediately without dispatching any broker event. This
// is the autonomy-dial "autonomous" / "bold" fast-path (WP05).
//
// PostureAlwaysPrompt skips the transient-grants cache and always
// surfaces the prompt to the UI, even when a prior Allow-once grant
// covers the resource. This is the "strict" / "cautious" posture that
// forces explicit user confirmation on every call (WP05).
type PromptPosture string

const (
	// PostureDefault is the unmodified prompt behaviour (v0.3.0 baseline).
	PostureDefault PromptPosture = "default"
	// PostureAutoAllow auto-resolves every prompt as Allow without
	// surfacing the UI modal. Cedar deny remains the floor — callers MUST
	// gate through the engine before calling RequestInteractive.
	PostureAutoAllow PromptPosture = "auto-allow"
	// PostureAlwaysPrompt skips the transient-grants cache so every call
	// is surfaced to the user, even when a cached Allow-once grant exists.
	PostureAlwaysPrompt PromptPosture = "always-prompt"
)

// PromptPostureForTierName maps an autonomy tier's canonical name
// (autonomy.Tier.String() — "strict" | "cautious" | "default" | "bold"
// | "autonomous") to the interactive-permission posture
// (trust-surfaces-that-fire-01PMZ202 WP23 / AN-04).
//
// Takes a string rather than core/autonomy.Tier so this package's
// "no dependency on any other core/* package" contract holds — see
// PostureModePlanMode above, which redeclares autonomy's constant for
// the identical reason. Callers in core/rpc/views/agentgraph/chat pass
// autonomy.ResolvedKnobs.EffectiveTier.String().
//
// Strict/Cautious ask on every call — even one a prior Allow-once grant
// already covers — matching those tiers' AskAlways/AskHard knob values.
// Bold/Autonomous skip the interactive prompt entirely, matching their
// AskProceed/AskNever knob values and their DestructiveCedarOnly
// posture (Cedar deny is still the floor; RequestInteractive is only
// ever reached on NotApplicable, where no Cedar policy matched).
// "default" and any unrecognised name keep the v0.3.0 baseline:
// PostureDefault. The caller (chat_runner.go) only calls this — and
// only stamps ctx with the result — when a real AutonomyKnobsProvider
// is wired; see that call site for why an unwired provider must not
// reach this function at all: autonomy.Tier's zero value stringifies
// to "strict", not "default".
func PromptPostureForTierName(tierName string) PromptPosture {
	switch tierName {
	case "strict", "cautious":
		return PostureAlwaysPrompt
	case "bold", "autonomous":
		return PostureAutoAllow
	default:
		return PostureDefault
	}
}

// promptPostureCtxKey is the context.Value key WithPromptPosture /
// promptPostureFromContext share. Unexported + zero-sized so nothing
// outside this package can forge or collide with it.
type promptPostureCtxKey struct{}

// WithPromptPosture stamps a per-call-chain interactive-permission
// posture onto ctx (trust-surfaces-that-fire-01PMZ202 WP23 follow-up,
// post-review finding: Registry.posture is process-wide, so mutating it
// per StartStream let one session's resolved tier leak into every
// OTHER concurrently-running session's RequestInteractive calls — a
// Strict-tier session's confirmations could be silently auto-allowed by
// a looser-tier sibling tab or a synchronously-spawned subagent).
//
// ctx propagation is the fix: unlike Registry.posture, a ctx value is
// immutable and scoped to exactly the goroutine chain that derived it —
// chat_runner.go's StartStream stamps streamCtx once per turn from that
// session's own resolved tier, and the interactive gate sites nested
// under it (kernelToolAdapter → bash.go / fs's CedarPrompter) already
// thread ctx through unchanged, the same path runposture.Unattended
// uses for exactly this reason (see streamCtx's own doc comment in
// StartStream).
//
// Same rule holds for a subagent spawned synchronously on the parent's
// own tool-dispatch goroutine (subagent_run_spawner.go): it calls its
// OWN StartStream, which resolves and stamps its OWN posture onto its
// OWN derived ctx before any of ITS tool calls reach RequestInteractive
// — the parent's stamp is never read because the child's stamp shadows
// it on the child's ctx chain, and the parent's ctx chain (paused while
// the subagent runs) never sees the child's value either.
func WithPromptPosture(ctx context.Context, p PromptPosture) context.Context {
	return context.WithValue(ctx, promptPostureCtxKey{}, p)
}

// promptPostureFromContext reads the ctx-scoped posture WithPromptPosture
// stamped, if any. ok is false when nothing stamped it — no autonomy
// provider wired, or a call path (bash/fs/cred gate sites that don't
// carry a chat turn's ctx) that predates this mechanism — in which case
// RequestInteractive falls back to the registry-wide r.Posture().
func promptPostureFromContext(ctx context.Context) (PromptPosture, bool) {
	p, ok := ctx.Value(promptPostureCtxKey{}).(PromptPosture)
	return p, ok
}

// RegistryOption configures a Registry at construction time.
type RegistryOption func(*Registry)

// WithDispatcher injects the broker dispatcher. Without it the
// registry still functions but emits nothing — useful for unit tests
// that drive the round-trip without a broker.
func WithDispatcher(d PromptDispatcher) RegistryOption {
	return func(r *Registry) { r.dispatcher = d }
}

// dispatcherEntry / observerEntry are the registration records behind
// AddDispatcher / AddResolutionObserver. The id makes removal O(n)
// without relying on interface comparability (a func literal adapted
// through PromptDispatcherFunc is not comparable).
type dispatcherEntry struct {
	id uint64
	d  PromptDispatcher
}

type observerEntry struct {
	id uint64
	o  ResolutionObserver
}

// AddDispatcher registers an ADDITIONAL fan-out target for pending
// requests, alongside the one installed by WithDispatcher. It returns a
// remove func that is safe to call more than once.
//
// This is how the :7881 approval bridge attaches to the gate WITHOUT
// becoming a second gate (spec 074 ADR-approval-broker §Decision-4):
// one registry, one timer, one serializer, N listeners.
func (r *Registry) AddDispatcher(d PromptDispatcher) (remove func()) {
	if r == nil || d == nil {
		return func() {}
	}
	r.hooksMu.Lock()
	r.nextHookID++
	id := r.nextHookID
	r.extraDispatchers = append(r.extraDispatchers, dispatcherEntry{id: id, d: d})
	r.hooksMu.Unlock()
	return func() {
		r.hooksMu.Lock()
		defer r.hooksMu.Unlock()
		for i, e := range r.extraDispatchers {
			if e.id == id {
				r.extraDispatchers = append(r.extraDispatchers[:i], r.extraDispatchers[i+1:]...)
				return
			}
		}
	}
}

// AddResolutionObserver registers an observer notified exactly once per
// approval id when that approval leaves the pending set. It returns a
// remove func that is safe to call more than once.
//
// EXACTLY-ONCE ARGUMENT. Every resolution path (Resolve / ResolveFrom,
// timeoutFire, cancel) deletes the pending entry under r.mu and bails
// when the entry is already gone, so at most one goroutine per approval
// id ever reaches pendingEntry.resolved. Observers are notified from
// INSIDE that sync.Once, so a decision racing the timeout, a second
// decision racing the first, and a cancel racing either all collapse to
// one notification carrying the winner. Queue overflow is the single
// path with no pending entry; it is a straight-line synchronous deny
// that notifies once and never enters the map.
func (r *Registry) AddResolutionObserver(o ResolutionObserver) (remove func()) {
	if r == nil || o == nil {
		return func() {}
	}
	r.hooksMu.Lock()
	r.nextHookID++
	id := r.nextHookID
	r.observers = append(r.observers, observerEntry{id: id, o: o})
	r.hooksMu.Unlock()
	return func() {
		r.hooksMu.Lock()
		defer r.hooksMu.Unlock()
		for i, e := range r.observers {
			if e.id == id {
				r.observers = append(r.observers[:i], r.observers[i+1:]...)
				return
			}
		}
	}
}

// notifyResolved fans a ResolvedEvent out to every registered observer.
// Callers MUST hold neither r.mu nor pendingEntry state.
func (r *Registry) notifyResolved(ev ResolvedEvent) {
	r.hooksMu.RLock()
	obs := make([]ResolutionObserver, 0, len(r.observers))
	for _, e := range r.observers {
		obs = append(obs, e.o)
	}
	r.hooksMu.RUnlock()
	for _, o := range obs {
		o.Resolved(ev)
	}
}

// resolvedEvent builds a ResolvedEvent for req at the registry clock.
func (r *Registry) resolvedEvent(req PendingRequest, decision PromptDecision, source ResolutionSource) ResolvedEvent {
	now := r.timeNow()
	lat := now.Sub(req.IssuedAt)
	if lat < 0 {
		lat = 0
	}
	return ResolvedEvent{
		Request:    req,
		Decision:   decision,
		Source:     source,
		ResolvedAt: now,
		Latency:    lat,
	}
}

// WithPosture sets the prompt posture for the registry. Defaults to
// PostureDefault when not supplied. Tests and production wiring can
// override to PostureAutoAllow (autonomous tier) or PostureAlwaysPrompt
// (strict tier). See PromptPosture for semantics.
func WithPosture(p PromptPosture) RegistryOption {
	return func(r *Registry) { r.posture = p }
}

// WithTimeout overrides PromptTimeout. Test-only seam; production
// callers leave the default.
func WithTimeout(d time.Duration) RegistryOption {
	return func(r *Registry) { r.timeout = d }
}

// WithTimeNow injects a clock. Test-only.
func WithTimeNow(f func() time.Time) RegistryOption {
	return func(r *Registry) { r.timeNow = f }
}

// WithIDGen injects an id generator. Test-only.
func WithIDGen(f func() string) RegistryOption {
	return func(r *Registry) { r.idGen = f }
}

// NewRegistry constructs a Registry. A nil dispatcher is allowed (no
// broker emission); tests use this to assert resolution semantics
// without wiring an emitter.
func NewRegistry(opts ...RegistryOption) *Registry {
	r := &Registry{
		pending:       map[string]*pendingEntry{},
		transient:     map[string]Resolution{},
		perTopicCount: map[Family]int{},
		timeNow:       time.Now,
		idGen:         defaultIDGen,
		timeout:       PromptTimeout,
	}
	for _, o := range opts {
		o(r)
	}
	return r
}

// defaultIDGen produces a 96-bit random hex id. Cryptographic random
// is fine here — collision risk is negligible across the cap-of-5
// queue; readability of the id is irrelevant since the frontend treats
// it as opaque.
func defaultIDGen() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		// Failing here means /dev/urandom is broken — give the caller
		// SOMETHING that is at least unique within the process so the
		// pending map doesn't double-key. time.Now nanoseconds + a
		// fixed prefix is enough for the leak-test to pass.
		return fmt.Sprintf("rid-fallback-%d", time.Now().UnixNano())
	}
	return "rid-" + hex.EncodeToString(buf[:])
}

// ErrInvalidSurface is returned by RequestInteractive when the surface
// has zero or multiple variants set (i.e. .Family() is empty).
var ErrInvalidSurface = errors.New("cedar/prompt: surface MUST set exactly one of Bash/FS/Cred/Tool")

// RequestInteractive enqueues a pending request, emits a broker event,
// and blocks until one of resolve / timeout / ctx-cancel / overflow
// fires. Returns the Resolution.
//
// The function honours four exit paths:
//
//   - User resolves through `Permissions.Resolve`: returns the user's
//     decision verbatim. Allow-once seeds the transient-grants cache.
//   - 5-minute timeout: returns `{Decision: Deny, Reason: "timeout"}`.
//     Spec FR-011 + NFR-004. (TODO: emit `KindPermissionTimeout` audit
//     event once that kind is registered in WP07.)
//   - ctx cancellation: returns `{Decision: Deny, Reason: "ctx canceled"}`.
//     The pending entry is cleaned up so the registry never leaks.
//   - Queue overflow at enqueue time: returns
//     `{Decision: Deny, Reason: "queue overflow"}` immediately, with
//     no broker emission and no pending entry.
//
// Concurrent callers across different sessions are safe — each
// pending entry has its own resolveCh, and the per-topic counter is
// updated under mu.
func (r *Registry) RequestInteractive(
	ctx context.Context,
	surface PromptSurface,
) (Resolution, error) {
	if r == nil {
		return Resolution{Decision: DecisionDeny, Reason: "registry nil"}, errors.New("cedar/prompt: registry nil")
	}
	fam := surface.Family()
	if fam == "" {
		return Resolution{Decision: DecisionDeny, Reason: "invalid surface"}, ErrInvalidSurface
	}
	// Backstop for gate sites that build the surface without a session
	// id (audit finding HR-1): the dispatch ctx carries the session the
	// tool call runs in, and the served WS pump only forwards a
	// permission-pending frame to the socket whose session id matches.
	// An unanchored prompt there is never seen, so the call hangs until
	// PromptTimeout. An explicit SessionID on the surface always wins.
	if surface.SessionID == "" {
		surface.SessionID = toolloop.SessionIDFromContext(ctx)
	}

	// model-scheduled-jobs-01PMSJ01 WP05 — the unattended-run posture
	// (spec.md §2 H-3). An unattended run has nobody on the other end of
	// an interactive prompt; without this check, a bash or credential
	// prompt would enqueue, wait the full 5-minute PromptTimeout, and
	// only then deny (core/policy/cedar/prompt.go's own PromptTimeout
	// constant) — a scheduled run silently stalling for five minutes and
	// leaving nothing actionable behind. Deny immediately instead, and
	// win over every other posture: an unattended run must not read as
	// "autonomous tier, therefore auto-allow" just because the two
	// conditions happen to coincide — B-3's fail-safe direction is that
	// a resolution failure or an absent human is never a permit.
	if runposture.IsUnattended(ctx) {
		return Resolution{Decision: DecisionDeny, Reason: "unattended run — no interactive prompt channel"}, nil
	}

	// WP05 — autonomy posture fast paths.
	//
	// posture is resolved PER CALL, not read off the shared r.posture
	// field directly (trust-surfaces-that-fire-01PMZ202 WP23 follow-up,
	// post-review). r.posture / SetPosture are process-wide — Registry
	// is an explicit process singleton shared by every gate site AND
	// every concurrently-running chat session/subagent. A caller that
	// stamped ctx via WithPromptPosture (chat_runner.go's StartStream,
	// once per turn from the session's resolved autonomy tier) gets
	// THAT session's posture, scoped to the goroutine chain the ctx
	// propagates through — including a subagent spawned synchronously
	// on the parent's own tool-dispatch goroutine, which resolves and
	// stamps its OWN ctx before its OWN RequestInteractive calls. A
	// caller with no ctx stamp (bash/fs/cred gate sites that don't carry
	// a chat turn's ctx, or a session that never wired an autonomy
	// provider) falls back to the registry-wide r.posture via the
	// mutex-guarded Posture() accessor — the pre-WP23-follow-up
	// behaviour, and what WithPosture's construction-time option and
	// SetPosture's direct callers (both still exported, still tested)
	// continue to configure.
	//
	// This is also what fixes the raw-field data race the previous
	// shape had at this exact pair of reads: SetPosture writes under
	// r.mu.Lock() (documented on that method); these two reads used to
	// read r.posture directly with no lock at all. Posture() (below,
	// via r.Posture()) takes r.mu.RLock().
	posture := r.Posture()
	if p, ok := promptPostureFromContext(ctx); ok {
		posture = p
	}
	//
	// PostureAutoAllow: the resolved tier (autonomous/bold) permits the
	// call without user interaction. Return Allow immediately, before any
	// transient-cache or dispatcher work. Cedar deny has already been
	// checked by the call site gate; this path is only reached on
	// NotApplicable where no Cedar policy matched.
	if posture == PostureAutoAllow {
		return Resolution{Decision: DecisionAllowOnce, Reason: "auto-allow (autonomy posture)"}, nil
	}

	// Transient-grants fast path: a previous Allow-once for the same
	// resource short-circuits with Allow. FR-010.
	// PostureAlwaysPrompt skips this cache so every call surfaces to the
	// UI regardless of prior grants (strict/cautious tier).
	key := surface.resourceKey()
	if posture != PostureAlwaysPrompt {
		r.mu.RLock()
		if existing, ok := r.transient[key]; ok && existing.Decision == DecisionAllowOnce {
			r.mu.RUnlock()
			return existing, nil
		}
		r.mu.RUnlock()
	}

	// v2 lifecycle hook: permission_request (WP06).
	// Fire before raising the modal. A hook allow short-circuits the prompt;
	// a hook deny short-circuits with a deny result. Cedar deny is the floor
	// and is enforced at the call site (callers only reach here on
	// NotApplicable), so hooks cannot widen what Cedar explicitly denies.
	if r.permHooks != nil {
		resource := surface.resourceKey()
		actionKind := string(fam)
		hookAllow, hookDeny, hookReason := r.permHooks.FirePermissionRequest(
			ctx, surface.SessionID, actionKind, resource, "")
		if hookDeny {
			return Resolution{Decision: DecisionDeny, Reason: "hook_deny: " + hookReason}, nil
		}
		if hookAllow {
			// Seed the transient-grants cache so a subsequent query sees Allow.
			r.mu.Lock()
			r.transient[key] = Resolution{Decision: DecisionAllowOnce, Reason: "hook_allow: " + hookReason}
			r.mu.Unlock()
			return Resolution{Decision: DecisionAllowOnce, Reason: "hook_allow: " + hookReason}, nil
		}
	}

	// Try to enqueue. Overflow auto-denies without touching the
	// dispatcher.
	now := r.timeNow()
	deadline := now.Add(r.timeout)
	id := r.idGen()
	entry := &pendingEntry{
		request: PendingRequest{
			RequestID:  id,
			Family:     fam,
			Surface:    surface,
			IssuedAt:   now,
			DeadlineAt: deadline,
		},
		resolveCh: make(chan Resolution, 1),
	}

	r.mu.Lock()
	if r.perTopicCount[fam] >= PromptQueueCap {
		r.mu.Unlock()
		// The cap denies WITHOUT dispatching, so no surface ever saw a
		// request. Observers are still notified so the denial is
		// legible ("too many pending approvals") instead of presenting
		// as an unexplained tool failure — spec 074
		// contracts/approval-events.md §3.3. Latency is zero by
		// construction: the request never waited on anyone.
		ev := r.resolvedEvent(entry.request, DecisionDeny, SourceOverflow)
		ev.Latency = 0
		r.notifyResolved(ev)
		if r.permHooks != nil {
			r.permHooks.FirePermissionDenied(ctx, surface.SessionID, string(fam), surface.resourceKey(), "queue overflow")
		}
		return Resolution{Decision: DecisionDeny, Reason: "queue overflow"}, nil
	}
	r.pending[id] = entry
	r.perTopicCount[fam]++
	// Schedule the timeout under the mutex so a concurrent Resolve sees
	// either both (entry + timer) or none.
	entry.timer = time.AfterFunc(r.timeout, func() {
		r.timeoutFire(id)
	})
	r.mu.Unlock()

	// Dispatch outside the lock — a slow emitter mustn't stall other
	// gate sites. nil dispatcher is intentional: tests skip emission.
	if r.dispatcher != nil {
		r.dispatcher.Dispatch(ctx, fam.Topic(), entry.request)
	}
	// Additive fan-out targets (the :7881 approval bridge). Same payload,
	// same topic, no second gate.
	r.hooksMu.RLock()
	extra := make([]PromptDispatcher, 0, len(r.extraDispatchers))
	for _, e := range r.extraDispatchers {
		extra = append(extra, e.d)
	}
	r.hooksMu.RUnlock()
	for _, d := range extra {
		d.Dispatch(ctx, fam.Topic(), entry.request)
	}

	// Block on resolution / timeout / cancel.
	select {
	case res := <-entry.resolveCh:
		return res, nil
	case <-ctx.Done():
		// Caller bailed (e.g. session closed). Clean up the entry so
		// the registry doesn't leak; if the user later clicks Resolve,
		// the RPC returns ErrUnknownRequest and the modal's stale
		// state is reconciled by the frontend.
		//
		// cancel reports whether cancellation actually WON at the
		// registry. That distinction is load-bearing, because both
		// cases are reachable here: Go's select picks at random among
		// ready cases, so a resolution delivered in the same instant
		// the context was cancelled can land us in this branch with
		// the decision already decided and already announced.
		if r.cancel(id, "ctx canceled") {
			return Resolution{Decision: DecisionDeny, Reason: "ctx canceled"}, ctx.Err()
		}
		// Cancellation lost: some other path removed the entry and is
		// therefore committed to firing resolveCh. Wait for it.
		// Synthesising a deny here instead would let the caller act on
		// a decision NO surface was ever told about — the registry, the
		// served modal and the host would all record the winner while
		// the gate site quietly denied. The send is guaranteed and
		// immediate: fire() runs under the same sync.Once that removed
		// the entry, and resolution observers are contractually
		// non-blocking.
		return <-entry.resolveCh, nil
	}
}

// Resolve injects a user-driven resolution. Called by the rpc
// `Permissions.Resolve` handler. Returns ErrUnknownRequest when the
// id has already been resolved or never existed.
//
// AllowOnce decisions seed the transient-grants cache so a second
// gate query for the same resource within the same process returns
// Allow without re-prompting. AllowAlways is NOT cached here — the
// caller persists a Cedar policy file, and the engine reload picks it
// up; we do not double-track.
func (r *Registry) Resolve(requestID string, decision PromptDecision) error {
	return r.ResolveFrom(requestID, decision, SourceGuest)
}

// ResolveFrom is Resolve with an explicit decision SOURCE class, so a
// resolution observer can report which surface won the race. Resolve
// delegates here with SourceGuest — the harness's own served (:7880)
// modal, which is the only caller that existed before spec 074.
//
// source MUST be one of SourceHost / SourceGuest / SourceRemote: the
// timeout / cancelled / overflow classes are registry-synthesised and
// are rejected here so no external caller can forge one.
//
// Returns ErrUnknownRequest when the id has already been resolved or
// never existed. The :7881 adapter absorbs that error rather than
// propagating it — a duplicate decision on an at-least-once event
// stream is expected traffic, not a fault.
func (r *Registry) ResolveFrom(requestID string, decision PromptDecision, source ResolutionSource) error {
	return r.ResolveScoped(requestID, decision, source, "")
}

// ResolveScoped is ResolveFrom with a GrantScope qualifying an
// allow_always decision. The scope is validated against the closed set
// and dropped (never widened) for any decision other than
// DecisionAllowAlways; it travels on the Resolution to the gate site,
// which decides what a scope means for its family.
func (r *Registry) ResolveScoped(requestID string, decision PromptDecision, source ResolutionSource, scope GrantScope) error {
	if r == nil {
		return errors.New("cedar/prompt: registry nil")
	}
	if decision != DecisionAllowOnce && decision != DecisionAllowAlways && decision != DecisionDeny {
		return fmt.Errorf("cedar/prompt: invalid decision %q", decision)
	}
	if !validScope(scope) {
		return fmt.Errorf("cedar/prompt: invalid grant scope %q", scope)
	}
	if decision != DecisionAllowAlways {
		scope = ""
	}
	switch source {
	case SourceHost, SourceGuest, SourceRemote:
	default:
		return fmt.Errorf("cedar/prompt: invalid resolution source %q", source)
	}

	r.mu.Lock()
	entry, ok := r.pending[requestID]
	if !ok {
		r.mu.Unlock()
		return ErrUnknownRequest
	}
	delete(r.pending, requestID)
	if cnt := r.perTopicCount[entry.request.Family]; cnt > 0 {
		r.perTopicCount[entry.request.Family] = cnt - 1
	}
	if decision == DecisionAllowOnce {
		key := entry.request.Surface.resourceKey()
		if key != "" {
			r.transient[key] = Resolution{Decision: DecisionAllowOnce}
		}
	}
	r.mu.Unlock()

	resolution := Resolution{Decision: decision, Scope: scope}
	r.fire(entry, resolution, source)
	if decision == DecisionAllowAlways {
		r.releaseCovered(entry.request, scope)
	}
	return nil
}

// ErrUnknownRequest is returned by Resolve when the request id is
// unknown — either it never existed or it already resolved (timeout,
// cancellation, prior Resolve). The rpc layer surfaces this so the
// frontend can reconcile a stale modal.
var ErrUnknownRequest = errors.New("cedar/prompt: unknown request id")

// Extend restarts a pending request's timeout from now and returns the
// new deadline. It is the "I need more time" action of WCAG 2.2 SC 2.2.1
// Timing Adjustable: the prompt still fails closed (deny) when its
// deadline passes, but a user who is present can push the deadline back
// with one action, as many times as they need. Returns ErrUnknownRequest
// when the request has already resolved, including a timeout that fired
// while this call waited for the lock.
func (r *Registry) Extend(requestID string) (time.Time, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.pending[requestID]
	if !ok {
		return time.Time{}, ErrUnknownRequest
	}
	if entry.timer != nil && !entry.timer.Stop() {
		// The timer already fired; timeoutFire is about to remove the
		// entry. Too late to extend.
		return time.Time{}, ErrUnknownRequest
	}
	deadline := r.timeNow().Add(r.timeout)
	entry.request.DeadlineAt = deadline
	entry.timer = time.AfterFunc(r.timeout, func() {
		r.timeoutFire(requestID)
	})
	return deadline, nil
}

// timeoutFire is the scheduled callback that resolves a stale request
// as Deny + "timeout". Idempotent against a concurrent Resolve.
func (r *Registry) timeoutFire(requestID string) {
	r.mu.Lock()
	entry, ok := r.pending[requestID]
	if !ok {
		r.mu.Unlock()
		return
	}
	delete(r.pending, requestID)
	if cnt := r.perTopicCount[entry.request.Family]; cnt > 0 {
		r.perTopicCount[entry.request.Family] = cnt - 1
	}
	r.mu.Unlock()

	// TODO(WP07): once `KindPermissionTimeout` is registered, emit an
	// audit event here so the timeout is auditable.
	r.fire(entry, Resolution{Decision: DecisionDeny, Reason: "timeout"}, SourceTimeout)
}

// cancel removes a pending entry without firing the resolve channel.
// Used on ctx cancellation — the caller has already returned, so a
// channel send would deadlock. The timer is stopped so a late-firing
// timeoutFire is a no-op.
//
// It reports whether cancellation WON: true when this call removed the
// entry, false when some other resolution path got there first and is
// therefore committed to delivering a real decision. The caller needs
// that answer to avoid synthesising a deny over a decision that already
// won and was already announced to every surface.
func (r *Registry) cancel(requestID, reason string) (won bool) {
	r.mu.Lock()
	entry, ok := r.pending[requestID]
	if !ok {
		r.mu.Unlock()
		return false
	}
	delete(r.pending, requestID)
	if cnt := r.perTopicCount[entry.request.Family]; cnt > 0 {
		r.perTopicCount[entry.request.Family] = cnt - 1
	}
	r.mu.Unlock()

	entry.resolved.Do(func() {
		if entry.timer != nil {
			entry.timer.Stop()
		}
		// The caller has already returned its own deny, so nothing is
		// sent on resolveCh — but the approval DID leave the pending
		// set, and every surface that rendered it needs to learn that
		// it is void. Notified from inside the same sync.Once that
		// guards fire(), so a cancel racing a decision or a timeout
		// still yields exactly one notification.
		r.notifyResolved(r.resolvedEvent(entry.request, DecisionDeny, SourceCancelled))
	})
	_ = reason
	return true
}

// fire delivers the resolution to the pending entry's channel exactly
// once and stops the timer. Subsequent fire / cancel calls on the same
// entry are no-ops.
//
// v2 lifecycle hook: permission_denied (trust-surfaces-that-fire-
// 01PMZ202 WP10 / UNIT-9). fire() is the one choke point both
// ResolveFrom (a user's explicit Deny) and timeoutFire (the 5-minute
// timeout) funnel through, so wiring it here — rather than at each
// caller — covers both without duplicating the guard. FireAsync is
// fire-and-forget and does not block resolveCh delivery.
// cancel() (ctx cancellation) deliberately does NOT fire this hook: the
// caller bailed, Cedar never rendered a decision, so there is nothing
// to report as "denied".
func (r *Registry) fire(entry *pendingEntry, res Resolution, source ResolutionSource) {
	entry.resolved.Do(func() {
		if entry.timer != nil {
			entry.timer.Stop()
		}
		if res.Decision == DecisionDeny && r.permHooks != nil {
			r.permHooks.FirePermissionDenied(context.Background(),
				entry.request.Surface.SessionID,
				string(entry.request.Family),
				entry.request.Surface.resourceKey(),
				res.Reason,
			)
		}
		r.notifyResolved(r.resolvedEvent(entry.request, res.Decision, source))
		select {
		case entry.resolveCh <- res:
		default:
			// Channel is buffered with cap 1; a non-blocking send
			// failing means the resolveCh has already been written to
			// (impossible under the resolved.Once guard) OR the
			// receiver has gone away.
		}
	})
}

// PendingCount returns the number of in-flight pending requests
// across all families. Test helper for the leak-detection assertion.
func (r *Registry) PendingCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.pending)
}

// PendingForFamily returns the in-flight count for one family. Test
// helper.
func (r *Registry) PendingForFamily(f Family) int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.perTopicCount[f]
}

// TransientGrantCount returns the number of cached Allow-once grants.
// Test helper.
func (r *Registry) TransientGrantCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.transient)
}

// ListPending returns a snapshot of all in-flight pending requests.
// Used by the permissions view's `ListPending` call (not `ListGrants` —
// that method covers persisted Allow-always grants, a different
// concept) so the frontend's four permission modals can reconcile their
// queue against the server's parked set after a reload
// (consent-surfaces-truth-01PMTR01 WP03).
func (r *Registry) ListPending() []PendingRequest {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]PendingRequest, 0, len(r.pending))
	for _, e := range r.pending {
		out = append(out, e.request)
	}
	return out
}

// ListTransientGrants returns a snapshot of the per-resource Allow-
// once cache. Used by `Permissions.ListGrants` so the Settings panel
// can show "this session" grants alongside persisted .cedar files.
func (r *Registry) ListTransientGrants() []TransientGrant {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]TransientGrant, 0, len(r.transient))
	for k := range r.transient {
		out = append(out, TransientGrant{ResourceKey: k})
	}
	return out
}

// TransientGrant is a single entry in the per-process Allow-once
// cache. ResourceKey is the family-prefixed string from
// PromptSurface.resourceKey().
type TransientGrant struct {
	ResourceKey string `json:"resource_key"`
}

// ClearTransientGrants drops every cached Allow-once grant. Called by
// the engine reload path so a freshly-reloaded policy bundle is the
// single source of truth — a stale transient grant for a resource
// that's now denied by a new .cedar file mustn't keep flowing through.
func (r *Registry) ClearTransientGrants() {
	r.mu.Lock()
	r.transient = map[string]Resolution{}
	r.mu.Unlock()
}

// Posture returns the registry's current prompt posture. A zero-value
// posture (not set via WithPosture) is normalised to PostureDefault.
func (r *Registry) Posture() PromptPosture {
	r.mu.RLock()
	p := r.posture
	r.mu.RUnlock()
	if p == "" {
		return PostureDefault
	}
	return p
}

// SetPosture updates the prompt posture on a live registry. Safe for
// concurrent use; takes effect on the next RequestInteractive call.
// Production wiring calls this when the session's resolved autonomy
// tier changes (e.g. session override applied mid-turn).
func (r *Registry) SetPosture(p PromptPosture) {
	r.mu.Lock()
	r.posture = p
	r.mu.Unlock()
}
