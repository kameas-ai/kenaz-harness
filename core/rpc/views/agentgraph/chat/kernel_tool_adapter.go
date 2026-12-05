package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	coreag "github.com/kameas-ai/kenaz-harness/core/agentgraph"
	"github.com/kameas-ai/kenaz-harness/core/auditsink"
	"github.com/kameas-ai/kenaz-harness/core/autonomy"
	"github.com/kameas-ai/kenaz-harness/core/context/audit"
	"github.com/kameas-ai/kenaz-harness/core/logging"
	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
	"github.com/kameas-ai/kenaz-harness/core/policy/risk"
	"github.com/kameas-ai/kenaz-harness/core/runposture"
	"github.com/kameas-ai/kenaz-harness/core/toolloop"
	"github.com/kameas-ai/kenaz-harness/core/tools/loadtools"
	"github.com/kameas-ai/kenaz-harness/core/wiring/knobcoverage"
)

// defaultLayer3PromptTimeout bounds how long a layer-3-originated
// confirm prompt (risk-rated-autonomy-01PMRA01 WP07) may sit unanswered
// before it auto-denies. Mirrors core/rpc/views/agentgraph's
// defaultApprovalTimeout (24h, approval-node-01PMZC12 UNIT-4): both are
// "someone must eventually decide, but an autonomous run must never
// park literally forever" backstops, not snappy per-request SLAs — a
// human working an attended session should not have a real confirm
// modal spuriously auto-deny out from under them because they stepped
// away. This is DELIBERATELY separate from confirm.go's rung-6 "no
// deadline" invariant (owner decision 1): only prompts that reached the
// confirm bus via layer 3 (an unmatched Cedar action a rater could not
// resolve to Allow) get this deadline at all.
const defaultLayer3PromptTimeout = 24 * time.Hour

// AutonomyKnobsProvider is the narrow surface the kernel tool adapter
// needs to apply the autonomy posture before each tool call. The
// production wiring binds this to a closure over the session's resolved
// autonomy knobs (autonomy-dial WP04). nil disables posture-aware
// short-circuiting — the adapter falls through to the permission
// resolver on every call (v0.3.0 baseline behaviour).
//
// Session-scoped (autonomy-knobs-live-01PMAG02 WP01): the three-layer
// chain (global → project → session) can only be walked once the
// session id is known, so the provider takes it as a parameter rather
// than closing over a single ambient session. Production wiring loads
// the global/project/session autonomy.Layer values fresh per call —
// see core/rpc/api.go's newLLMStack for the concrete resolver.
//
// Takes a ctx (fix F8): the production resolver does real I/O (global/
// project/session store reads). ChatRunner.StartStream resolves this
// exactly once per run, with the run's real ctx (not
// context.Background()), and threads the resulting autonomy.
// ResolvedKnobs value down as a trivial no-I/O closure everywhere else
// it's needed (this adapter's per-tool-call Call(), the LLM provider
// adapter's per-Generate resolvers) — see chat_runner.go's StartStream.
// Without that, a chatty turn (many Generate calls, many tool calls)
// re-ran the full three-layer resolution — several real store reads —
// on every single one of them.
type AutonomyKnobsProvider func(ctx context.Context, sessionID string) autonomy.ResolvedKnobs

// kernelToolAdapter satisfies agentgraph.ToolRegistry by routing
// dispatch through the chat-package-local ToolPool surface (which the
// chassis wires to its real MCP stdio pool + builtin registry). It is
// the only implementation: it depends on the package-local ToolPool /
// ToolPermissionResolver interfaces rather than on toolloop wire types.
//
// (This comment used to describe it as "the kernel-facing companion to
// ToolRegistryAdapter" and promise "WP07 retires ToolRegistryAdapter in
// favour of this one". WP07 did retire it — ToolRegistryAdapter no
// longer exists anywhere in the tree, and this comment was its last
// remaining reference. Corrected under 01PMGX01 invariant I8,
// 2026-08-13.)
type kernelToolAdapter struct {
	pool      ToolPool
	perms     ToolPermissionResolver
	sessionID string
	catalog   []ToolEntry

	// moves is the turn's move journal
	// (model-moves-transcript-01PMCH01 WP02). Non-nil on the chat path;
	// nil (or inert) leaves Call byte-identical to the pre-mission path.
	moves *turnJournal

	// exposure, when set, stops calls to catalog tools the session was
	// not sent (summary tier and not activated, or off) before any
	// permission check: see exposureTurn.gateCall. nil dispatches every
	// call as before.
	exposure *exposureTurn

	// autonomy is the optional knobs provider for autonomy-dial WP04.
	// When non-nil the adapter reads AutoApproveFamilies before each
	// tool call to determine whether the permission-resolver prompt path
	// can be bypassed for the "tool" family.
	autonomy AutonomyKnobsProvider

	// confirm is the confirm-each pause seam
	// (confirm-each-enforcement-01PMAG05 WP01). When non-nil, a
	// "confirm_each" verdict parks the call on the bus and blocks until
	// the user answers or the run's context is cancelled. When nil there
	// is no prompt channel and the headless policy decides — see
	// resolveConfirmEach.
	confirm *toolloop.ConfirmBus

	// confirmEnabled is Settings.ConfirmEachEnabled()'s Go consumer
	// (WP02 / FR-006). It was plumbed through the settings store and
	// read by nothing outside its own package; the chassis now binds it
	// here. false ⇒ the prompt is never offered and a confirm_each
	// verdict behaves as auto-allow, with an audit record naming the
	// toggle so the widened posture is legible after the fact.
	//
	// nil means "enabled" — a caller that does not wire the toggle gets
	// the safe behaviour (prompt), never the silent one.
	confirmEnabled func() bool

	// sessionGrants is the "allow for this session" cache (WP03).
	// Process-lifetime, never on disk. nil disables session grants
	// entirely: every call re-prompts.
	sessionGrants *toolloop.SessionGrantCache

	// persistGrants is the durable "always allow" store (WP03). nil
	// disables the persist control: the modal's "always allow" answer
	// degrades to a one-shot approve rather than silently claiming to
	// have written a rule.
	persistGrants toolloop.PersistentGrantStore

	// headless is the policy applied when a confirm_each verdict arrives
	// with no prompt channel attached (WP05 / owner decision 4). The
	// zero value is HeadlessDeny.
	headless toolloop.HeadlessConfirmPolicy

	// headlessExplicit records that the OPERATOR declared this
	// deployment headless (HARNESS_CONFIRM_EACH_HEADLESS set to a
	// recognised value). When true the headless policy applies even
	// though a prompt channel exists structurally (adversarial review
	// 2026-08-13): the production bus always has a broker publisher, so
	// HasChannel() is true in every shipped binary and the
	// channel-presence check alone can never route a served-no-UI
	// deployment to its configured policy — it would park forever
	// instead. An explicit declaration is the deployment saying "no
	// human answers prompts here"; honour it.
	headlessExplicit bool

	// auditEmitter records every confirmation decision on every path
	// (WP05 / FR-007). nil silences the trail; production always wires
	// it.
	auditEmitter audit.Emitter

	// now is the injected clock for audit timestamps. nil → time.Now.
	now func() time.Time

	// gate is the Cedar gate risk-rated-autonomy-01PMRA01 WP02 consults
	// BEFORE rungs 1-5 of resolveConfirmEach. nil disables the new rung
	// entirely — resolveConfirmEach behaves byte-identically to the
	// pre-WP02 ladder, which is what every existing caller (every test
	// in this package that does not call withGate) gets. Production
	// wiring passes the same live Cedar engine already used for
	// SecretGate (see chat.Config.RiskGate / core/rpc/api.go).
	gate cedar.Gate

	// rater is risk-rated-autonomy-01PMRA01 WP05's RiskRater. Consulted
	// ONLY when gate is wired AND the resolved threshold > 0 (FR-008: a
	// call whose result cannot change the answer must not spend a model
	// call). nil leaves rung 0's layer-3 branch at the WP02/WP03 stub
	// (always Confirm) — byte-identical to every caller that has not
	// wired a rater.
	rater risk.RiskRater

	// layer3PromptTimeout bounds a layer-3-originated confirm prompt
	// (WP07). Zero (the constructor default before any withRater/test
	// override) falls back to defaultLayer3PromptTimeout at call time —
	// see promptConfirmEach.
	layer3PromptTimeout time.Duration
}

// newKernelToolAdapter wraps the chassis-side pool + resolver.
func newKernelToolAdapter(pool ToolPool, perms ToolPermissionResolver, sessionID string) *kernelToolAdapter {
	return &kernelToolAdapter{
		pool:      pool,
		perms:     perms,
		sessionID: sessionID,
	}
}

// withMoves attaches the turn's move journal so each dispatch lands a
// tool_call / tool_result pair in the transcript
// (model-moves-transcript-01PMCH01 WP02). Returns the same pointer so
// callers can chain at construction time.
func (a *kernelToolAdapter) withMoves(j *turnJournal) *kernelToolAdapter {
	a.moves = j
	return a
}

// withToolExposure attaches the turn's tool-exposure view.
func (a *kernelToolAdapter) withToolExposure(t *exposureTurn) *kernelToolAdapter {
	a.exposure = t
	return a
}

// withAutonomy attaches an AutonomyKnobsProvider to the adapter.
// Returns the same pointer so callers can chain at construction time.
func (a *kernelToolAdapter) withAutonomy(provider AutonomyKnobsProvider) *kernelToolAdapter {
	a.autonomy = provider
	return a
}

// withGate attaches the Cedar gate risk-rated-autonomy-01PMRA01 WP02
// consults before the rest of resolveConfirmEach's ladder. Returns the
// same pointer so callers can chain at construction time. A nil gate
// (the default) leaves resolveConfirmEach unchanged from before WP02.
func (a *kernelToolAdapter) withGate(g cedar.Gate) *kernelToolAdapter {
	a.gate = g
	return a
}

// withRater attaches the risk-rated-autonomy-01PMRA01 WP05 RiskRater
// consulted after a layer-3 Confirm verdict, ahead of the prompt. A nil
// rater (the default) leaves rung 0's layer-3 branch at the WP02/WP03
// stub. Returns the same pointer so callers can chain at construction
// time.
func (a *kernelToolAdapter) withRater(r risk.RiskRater) *kernelToolAdapter {
	a.rater = r
	return a
}

// withLayer3PromptTimeout overrides defaultLayer3PromptTimeout (WP07).
// d <= 0 is ignored. Test-only escape hatch — production wiring does
// not call this, mirroring
// core/rpc/views/agentgraph.WithApprovalTimeout's contract.
func (a *kernelToolAdapter) withLayer3PromptTimeout(d time.Duration) *kernelToolAdapter {
	if d > 0 {
		a.layer3PromptTimeout = d
	}
	return a
}

// withConfirm attaches the confirm-each pause seam
// (confirm-each-enforcement-01PMAG05 WP01). Returns the same pointer so
// callers can chain at construction time.
//
// The chassis owns bus construction because the bus needs a broker
// publisher and the reverse (Resolve) leg needs an RPC binding; WP02
// wires both. An adapter with a nil bus has no prompt channel and falls
// to the headless policy, whose default is deny — never silent allow.
func (a *kernelToolAdapter) withConfirm(bus *toolloop.ConfirmBus) *kernelToolAdapter {
	a.confirm = bus
	return a
}

// withConfirmDeps attaches everything the confirm-each decision path
// needs beyond the bus itself: the Settings toggle (FR-006), the two
// grant layers (WP03), the headless policy (WP05), and the audit
// emitter (FR-007). Every field is optional; the zero value of each is
// the conservative one (prompt, no grants, deny when headless, silent
// audit).
func (a *kernelToolAdapter) withConfirmDeps(d ConfirmDeps) *kernelToolAdapter {
	a.confirmEnabled = d.Enabled
	a.sessionGrants = d.SessionGrants
	a.persistGrants = d.PersistGrants
	a.headless = d.Headless
	a.headlessExplicit = d.HeadlessExplicit
	a.auditEmitter = d.Audit
	a.now = d.Now
	return a
}

// ConfirmDeps bundles the collaborators of the confirm-each decision
// path so the chassis wires them in one place and the adapter's
// constructor does not grow six more parameters.
type ConfirmDeps struct {
	// Enabled is Settings.ConfirmEachEnabled(). nil ⇒ enabled.
	Enabled func() bool

	// SessionGrants backs "allow for this session". nil ⇒ no session
	// grants; every call re-prompts.
	SessionGrants *toolloop.SessionGrantCache

	// PersistGrants backs "always allow". nil ⇒ the control degrades to
	// a one-shot approve.
	PersistGrants toolloop.PersistentGrantStore

	// Headless is the no-prompt-channel policy. Zero value is deny.
	Headless toolloop.HeadlessConfirmPolicy

	// HeadlessExplicit means the operator explicitly configured the
	// headless policy for this deployment (env var set to a recognised
	// value, not merely defaulted). When true, Headless applies to
	// every confirm_each verdict regardless of whether a prompt
	// channel is attached — the declaration is authoritative. False
	// (the default) keeps prompt-first behaviour whenever a channel
	// exists.
	HeadlessExplicit bool

	// Audit receives one record per decision, on every path.
	Audit audit.Emitter

	// Now is the injected clock for audit timestamps. nil ⇒ time.Now.
	Now func() time.Time
}

// Has satisfies agentgraph.ToolRegistry. Lazy-loads the catalog on
// first call; a discovery failure surfaces as "no tools registered"
// so the kernel produces a clean "unknown tool" error.
func (a *kernelToolAdapter) Has(name string) bool {
	if a == nil || a.pool == nil {
		return false
	}
	if a.catalog == nil {
		tools, err := a.pool.Tools(context.Background())
		if err != nil {
			// Surface the discovery failure: otherwise Has() returns false
			// and the kernel reports a misleading "unknown tool" with no
			// trace of the real cause (network / permission / pool error).
			logging.L().Warn("chat.tool_adapter.catalog_load_failed",
				"at", "Has", "err", err.Error())
			return false
		}
		a.catalog = tools
	}
	server, tool, ok := splitName(name)
	if ok {
		for _, t := range a.catalog {
			if t.Server == server && t.Name == tool {
				return true
			}
		}
		return false
	}
	for _, t := range a.catalog {
		if t.Name == name {
			return true
		}
	}
	return false
}

// Call dispatches one tool and records the pair of transcript moves it
// produces (model-moves-transcript-01PMCH01 WP02).
//
// The tool_call entry is written BEFORE dispatch, not after: a tool the
// user stops mid-flight, or one that never returns, must still leave the
// request in the transcript — otherwise the interrupt path's synthetic
// is_error result would be an orphan, and an orphaned tool_result is the
// classic provider 400 the moment WP03 feeds these entries back as
// history.
//
// A call that never reaches dispatch (unknown tool, permission resolve
// error) records nothing: the model asked, the harness refused before
// asking anything on its behalf, and the kernel surfaces that error up
// the run.
func (a *kernelToolAdapter) Call(ctx context.Context, call coreag.ToolCall) (coreag.ToolResult, error) {
	if !a.moves.records() {
		return a.dispatch(ctx, call)
	}
	a.moves.RecordToolCall(ctx, call)
	res, err := a.dispatch(ctx, call)
	if err != nil {
		// The dispatch itself failed rather than the tool returning an
		// error result. Close the pair anyway so the tool_call is not
		// left dangling.
		a.moves.RecordToolResult(ctx, call, coreag.ToolResult{
			Content: err.Error(),
			IsError: true,
		})
		return res, err
	}
	a.moves.RecordToolResult(ctx, call, res)
	return res, nil
}

// dispatch is Call's body: permission resolution followed by the pool
// invocation. Returns IsError=true on deny / pool failure so the kernel
// surfaces the failure to the model without crashing the run.
func (a *kernelToolAdapter) dispatch(ctx context.Context, call coreag.ToolCall) (res coreag.ToolResult, err error) {
	// Harness audit line-protocol (audit finding WC-6): task.tool_call now,
	// task.tool_result on every return path. The record carries the tool
	// NAME and an exit code only — never arguments or output. No-op unless
	// a sink is installed and the turn stamped its task id on ctx.
	auditDone := auditsink.Tool(ctx, call.Name)
	defer func() { auditDone(err != nil || res.IsError) }()
	return a.dispatchCall(ctx, call)
}

func (a *kernelToolAdapter) dispatchCall(ctx context.Context, call coreag.ToolCall) (coreag.ToolResult, error) {
	if a == nil || a.pool == nil {
		logging.L().Error("chat.tool_adapter.nil_pool", "tool", call.Name)
		return coreag.ToolResult{}, errors.New("chat: nil tool pool adapter")
	}
	server, tool, ok := splitName(call.Name)
	if !ok {
		// Bare name fallback: find the first catalog match.
		if a.catalog == nil {
			tools, err := a.pool.Tools(ctx)
			if err != nil {
				logging.L().Warn("chat.tool_adapter.catalog_load_failed",
					"at", "Call", "tool", call.Name, "err", err.Error())
				return coreag.ToolResult{}, fmt.Errorf("chat: tool catalog: %w", err)
			}
			a.catalog = tools
		}
		for _, t := range a.catalog {
			if t.Name == call.Name {
				server = t.Server
				tool = t.Name
				ok = true
				break
			}
		}
		if !ok {
			return coreag.ToolResult{}, fmt.Errorf("chat: unknown tool %q", call.Name)
		}
	}
	if a.exposure != nil {
		// The namespaced name, not call.Name: a bare-name call resolved
		// to (server, tool) above must face the same exposure gate.
		if res, stopped := a.exposure.gateCall(ctx, server+"__"+tool); stopped {
			// Refused before the tool ran: a denied call, not a tool
			// failure (ml-producer-01MLPRD01 WP02 typed outcome).
			res.Outcome = coreag.ToolOutcomeDenied
			return res, nil
		}
		ctx = loadtools.WithTurnView(ctx, a.exposure.willSend)
		ctx = loadtools.WithTurnBudget(ctx, a.exposure.fitLoaded)
	}
	if a.perms != nil {
		v, err := a.perms.Resolve(ctx, a.sessionID, server, tool)
		if err != nil {
			return coreag.ToolResult{}, fmt.Errorf("chat: permission resolve: %w", err)
		}
		switch v.Policy {
		case string(toolloop.PolicyAutoAllow):
			// Nothing to do — fall through to dispatch.

		case string(toolloop.PolicyDeny):
			// The floor. Evaluated before the prompt so a denied call is
			// never surfaced to the user as an approvable row.
			reason := v.Reason
			if reason == "" {
				reason = "denied by permission policy"
			}
			return coreag.ToolResult{
				Content: fmt.Sprintf("tool %q denied: %s", call.Name, reason),
				IsError: true,
				Outcome: coreag.ToolOutcomeDenied,
			}, nil

		case string(toolloop.PolicyConfirmEach):
			// confirm-each-enforcement-01PMAG05 WP01/WP02/WP03/WP05: the
			// third verdict finally does something.
			cctx := ctx
			if v.AskDespitePermit {
				cctx = context.WithValue(ctx, askDespitePermitKey{}, true)
			}
			res, proceed, err := a.resolveConfirmEach(cctx, call, server, tool, v.Reason)
			if err != nil {
				return coreag.ToolResult{}, err
			}
			if !proceed {
				// Declined / denied confirmation (or a layer-3 deadline):
				// the tool never ran.
				res.Outcome = coreag.ToolOutcomeDenied
				return res, nil
			}

		default:
			// An unrecognised or empty policy string is a configuration
			// error, and a configuration error on the permission surface
			// must not read as "allow".
			//
			// The switch previously had no default: any value that was
			// not deny and not confirm_each — a typo in mcp_servers.json,
			// a policy string from a newer build, an empty verdict from a
			// resolver that errored without erroring — fell through to
			// dispatch. That is the same shape of hole the whole mission
			// exists to close, one layer up: a gate whose unhandled case
			// is the permissive one. validatePolicy rejects unknown
			// policies at config load, so reaching here means something
			// bypassed that path; deny and say so.
			logging.L().Error("chat.tool_adapter.unknown_policy",
				"session_id", a.sessionID, "server", server, "tool", tool,
				"policy", v.Policy)
			return coreag.ToolResult{
				Content: fmt.Sprintf("tool %q denied: unrecognised permission policy %q", call.Name, v.Policy),
				IsError: true,
				Outcome: coreag.ToolOutcomeDenied,
			}, nil
		}
	}

	// Past every gate: the call runs, so it counts as a use of the tool
	// (a denied or declined call does not).
	if a.exposure != nil {
		a.exposure.markCalled(ctx, server+"__"+tool)
	}

	argsJSON, err := json.Marshal(call.Args)
	if err != nil {
		return coreag.ToolResult{}, fmt.Errorf("chat: marshal args: %w", err)
	}

	// Stuff the session ID into ctx so built-in tools that need it
	// (kenaz__save_artifact) can pull it out without a parameter.
	// Tools that don't read it pay nothing.
	dispatchCtx := toolloop.WithSessionID(ctx, a.sessionID)
	// The live turn's span (the user message that opened it), for tools
	// that must reason about "before this turn" — kenaz__fork_conversation's
	// default branch point. Read-only after newTurnJournal; an inert
	// journal (empty span) attaches nothing.
	if a.moves != nil {
		dispatchCtx = toolloop.WithTurnSpanID(dispatchCtx, a.moves.spanID)
	}
	out, err := a.pool.Call(dispatchCtx, server, tool, argsJSON)
	if err != nil {
		// WP02 (tool-error-legibility-01PMDL02): append a conservative
		// environment-drift hint when the raw error signature-matches a
		// well-known case. Never rewrites err.Error().
		res := coreag.ToolResult{
			Content: coreag.AppendEnvironmentDriftHint(err.Error()),
			IsError: true,
		}
		if ctx.Err() != nil {
			// The run was stopped while the tool was in flight.
			res.Outcome = coreag.ToolOutcomeCancelled
		}
		return res, nil
	}
	// A tool that ran but reports failure in-band ({"is_error":true,...})
	// is a failed call, not a successful one (E2E-2).
	return coreag.ToolResult{
		Content: string(out),
		IsError: toolloop.ResultFlagsError(out),
	}, nil
}

// autonomy-knobs-live-01PMAG02 WP07: declare promptSkipSet as the
// runtime consumer for the two knobs it reads.
func init() {
	knobcoverage.Register[autonomy.ResolvedKnobs]("AutoApproveFamilies", "chat.promptSkipSet")
	knobcoverage.Register[autonomy.ResolvedKnobs]("DestructiveActionPosture", "chat.promptSkipSet")
	// risk-rated-autonomy-01PMRA01 WP03: resolveConfirmEach's rung 0
	// reads RiskThreshold and threads it into cedar.ThreeLayerResolve,
	// which already branches on threshold<=0 to record the FR-008
	// rater-bypass reason distinctly (see risk_layer.go); the value is
	// also persisted on every Layer 1-3 audit record
	// (audit.ToolConfirmDecisionPayload.Threshold) so a stochastic
	// layer-3 decision stays reproducible once WP05 lands. WP05 is what
	// makes the threshold change the OUTCOME (score < threshold ->
	// Allow); until then this is real, observable consumption (the
	// audited reason and the persisted record), not a copy into an
	// otherwise-unread struct.
	knobcoverage.Register[autonomy.ResolvedKnobs]("RiskThreshold", "chat.kernelToolAdapter.resolveConfirmEach rung 0 + cedar.ThreeLayerResolve")
}

// promptSkipSet translates resolved autonomy knobs into the set of tool
// families whose confirm_each verdicts skip the confirmation prompt
// (confirm-each-enforcement-01PMAG05 WP04). This is the mechanism FR-004
// needs; 01PMAG02 WP05 owns which postures feed it.
//
// Two knobs feed the set:
//
//   - autoApproveFamilies contributes its members directly. The four
//     canonical names are shared by value with core/toolloop, so the
//     translation is a copy, not a mapping table.
//   - destructiveActionPosture: "cedar-only" adds the destructive
//     family — the posture's whole meaning is "let Cedar decide, don't
//     ask me". Under "confirm" (every tier below bold) destructive tools
//     confirm even when their sibling families are auto-approved.
//
// Nothing here can widen past an explicit Cedar deny: the deny verdict
// is handled before the skip set is consulted.
func promptSkipSet(knobs autonomy.ResolvedKnobs) toolloop.PromptSkipSet {
	set := toolloop.NewPromptSkipSet(knobs.AutoApproveFamilies.Sorted()...)
	if knobs.DestructiveActionPosture == autonomy.DestructiveCedarOnly {
		set = set.Add(toolloop.FamilyDestructive)
	}
	return set
}

// resolveConfirmEach decides a `confirm_each` verdict
// (confirm-each-enforcement-01PMAG05 WP01–WP05).
//
// Returns (result, proceed, err):
//
//	proceed=true               → dispatch the call.
//	proceed=false, err==nil    → denied; `result` is the tool error the
//	                             model reads (same shape as a policy deny).
//	err!=nil                   → the run's context was cancelled while
//	                             parked; the kernel aborts the turn.
//
// # The order of the ladder
//
// Six branches can decide, and the order is the point. Cheapest and
// most-specific first, prompt last, and every rung emits exactly one
// audit record naming which rung it was (FR-007) — a security control
// that decides silently is the defect this mission repaired, and "decides
// silently on a path nobody thought about" is the same defect.
//
// risk-rated-autonomy-01PMRA01 WP02 adds rung 0, consulted BEFORE rung 1
// when a.gate is wired (nil disables it — byte-identical to pre-WP02):
//
//  0. cedar.ThreeLayerResolve — layer 1 (Cedar forbid) denies outright;
//     layer 2 (Cedar permit) allows outright, skipping every rung below;
//     layer 3 (Cedar had no opinion) is Confirm, which skips straight to
//     rung 6's prompt — bypassing rungs 1-5's various auto-skip
//     mechanisms. This is the property the mission exists for: today,
//     an autonomy posture whose skip-set includes a tool's family (rung
//     1) auto-approves it even when NO Cedar policy ever looked at the
//     specific action. Rung 0 makes an explicit Cedar permit the thing
//     that grants a skip, not the tool's coarse family classification.
//
//  1. Autonomy prompt-skip set — the session's posture auto-approves
//     this tool's FAMILY. Per-family, per-call: `autoApproveFamilies:
//     [read]` auto-approves reads and still confirms writes. A tool the
//     classifier cannot place is FamilyUnknown and never skipped.
//  2. Settings.ConfirmEachEnabled() == false — the user turned the
//     feature off, so the prompt is not offered at all (FR-006).
//  3. Session grant — a prior "allow for this session" answer.
//  4. Persisted grant — a durable "always allow" rule.
//  5. Headless — the deployment's headless policy decides (default
//     deny). Reached two ways: no prompt channel is attached, or the
//     operator explicitly declared the deployment headless
//     (HARNESS_CONFIRM_EACH_HEADLESS set). The second leg exists
//     because every shipped binary attaches a broker publisher, so
//     channel presence alone can never be false in production — an
//     explicit declaration is the only way a served-no-UI deployment
//     can reach its configured policy instead of parking forever.
//  6. Prompt. Park on the bus and block until the user answers.
//
// Explicit Cedar deny is not on this ladder because it never reaches it:
// the deny verdict short-circuits in Call, before any of this, under
// every posture and every knob value (FR-005).
//
// There is no timeout on rung 6: an unanswered confirmation parks the
// run until the user answers, the batch is cancelled, or ctx is
// cancelled (owner decision 1). Do not add a deadline here.
// askDespitePermitKey marks a confirm_each verdict whose Cedar permit must
// not skip the prompt (PermVerdict.AskDespitePermit).
type askDespitePermitKey struct{}

func askDespitePermit(ctx context.Context) bool {
	v, _ := ctx.Value(askDespitePermitKey{}).(bool)
	return v
}

func (a *kernelToolAdapter) resolveConfirmEach(
	ctx context.Context,
	call coreag.ToolCall,
	server, tool, reason string,
) (coreag.ToolResult, bool, error) {
	family := toolloop.ClassifyToolFamily(server, tool)

	// 0. Risk-rated autonomy layer (risk-rated-autonomy-01PMRA01 WP02).
	//    nil gate -> this rung is a no-op, byte-identical to every
	//    caller that has not wired one (every pre-WP02 test, and any
	//    build that predates production wiring).
	if a.gate != nil {
		// risk-rated-autonomy-01PMRA01 WP03: the threshold dial. nil
		// autonomy provider (not wired) fails toward the strict-tier
		// value (0 -> the rater is bypassed and every unmatched action
		// asks) rather than defaulting to some permissive value.
		threshold := 0
		if a.autonomy != nil {
			threshold = a.autonomy(ctx, a.sessionID).RiskThreshold
		}
		d := cedar.ThreeLayerResolve(ctx, a.gate, cedar.UserUID(), cedar.ActionUseTool, cedar.ToolUID(server, tool), nil, threshold)
		switch d.Outcome {
		case cedar.Deny:
			a.auditConfirm(ctx, audit.ToolConfirmDecisionPayload{
				SessionID: a.sessionID,
				Server:    server,
				Tool:      tool,
				Family:    family,
				Path:      audit.ToolConfirmPathLayer1Forbid,
				Layer:     1,
				Threshold: threshold,
				Approved:  false,
				Reason:    d.Reason,
			})
			return coreag.ToolResult{
				Content: fmt.Sprintf("tool %q denied: %s", call.Name, d.Reason),
				IsError: true,
			}, false, nil

		case cedar.Allow:
			if askDespitePermit(ctx) {
				// Host starter policy (L09): the embedded bundle permits
				// every kenaz tool, so a permit cannot answer a network
				// call here. Fall through to the grant / prompt rungs;
				// a forbid above still denies.
				break
			}
			a.auditConfirm(ctx, audit.ToolConfirmDecisionPayload{
				SessionID: a.sessionID,
				Server:    server,
				Tool:      tool,
				Family:    family,
				Path:      audit.ToolConfirmPathLayer2Permit,
				Layer:     2,
				Threshold: threshold,
				Approved:  true,
				Reason:    d.Reason,
			})
			return coreag.ToolResult{}, true, nil

		case cedar.Confirm:
			// Layer 3: Cedar had no opinion. Either way, an unmatched
			// action must never reach rungs 1-5's auto-skip mechanisms —
			// that is exactly the hole this mission closes: the tool's
			// coarse FAMILY no longer decides for it when Cedar itself
			// had no opinion.
			//
			// risk-rated-autonomy-01PMRA01 WP05: when a rater is wired
			// AND threshold > 0 (FR-008 — threshold<=0 means every
			// layer-3 case already always asks, so a rater call could
			// never change the answer and must be skipped, not spent),
			// consult it and let a family-floored (WP06) below-threshold
			// score resolve straight to Allow. A nil rater, or
			// threshold<=0, keeps the WP02/WP03 stub: always confirm.
			if a.rater != nil && threshold > 0 {
				return a.resolveLayer3Rating(ctx, call, server, tool, family, threshold)
			}
			return a.promptConfirmEach(ctx, call, server, tool, d.Reason, family, 3, threshold, nil)
		}
	}

	// 1. Autonomy prompt-skip set (WP04). This is what makes the two
	//    permission branches genuinely different: skipPrompt finally has
	//    a prompt to skip.
	if a.autonomy != nil && promptSkipSet(a.autonomy(ctx, a.sessionID)).SkipsTool(server, tool) {
		a.auditConfirm(ctx, audit.ToolConfirmDecisionPayload{
			SessionID: a.sessionID,
			Server:    server,
			Tool:      tool,
			Family:    family,
			Path:      audit.ToolConfirmPathSkipSet,
			Approved:  true,
			Reason:    "autonomy posture auto-approves family " + family,
		})
		return coreag.ToolResult{}, true, nil
	}

	// 2. Settings.ConfirmEachEnabled() (FR-006). The toggle's Go
	//    consumer: off means the prompt is never offered and the verdict
	//    behaves as auto-allow. Documented here and audited below so the
	//    widened posture is recoverable from the trail rather than being
	//    indistinguishable from an approval nobody gave.
	if a.confirmEnabled != nil && !a.confirmEnabled() {
		a.auditConfirm(ctx, audit.ToolConfirmDecisionPayload{
			SessionID: a.sessionID,
			Server:    server,
			Tool:      tool,
			Family:    family,
			Path:      audit.ToolConfirmPathToggleOff,
			Approved:  true,
			Reason:    "confirm-each disabled in Settings",
		})
		return coreag.ToolResult{}, true, nil
	}

	// 3. Session grant — "allow for this session" (WP03).
	if a.sessionGrants.Has(a.sessionID, server, tool) {
		a.auditConfirm(ctx, audit.ToolConfirmDecisionPayload{
			SessionID: a.sessionID,
			Server:    server,
			Tool:      tool,
			Family:    family,
			Path:      audit.ToolConfirmPathSessionGrant,
			Approved:  true,
			Reason:    "session grant",
		})
		return coreag.ToolResult{}, true, nil
	}

	// 4. Persisted grant — "always allow" (WP03). Consulted on every
	//    call rather than cached, so revoking from Settings takes effect
	//    immediately.
	if a.persistGrants != nil && a.persistGrants.HasGrant(server, tool) {
		a.auditConfirm(ctx, audit.ToolConfirmDecisionPayload{
			SessionID: a.sessionID,
			Server:    server,
			Tool:      tool,
			Family:    family,
			Path:      audit.ToolConfirmPathPersistedGrant,
			Approved:  true,
			Reason:    "persisted allow rule",
		})
		return coreag.ToolResult{}, true, nil
	}

	// 5. Headless (WP05, owner decision 4). Three ways in: no prompt
	//    channel is attached, the operator explicitly declared the
	//    deployment headless, or this specific run is unattended
	//    (model-scheduled-jobs-01PMSJ01 WP05, spec.md §5.4 H-1). Auto-
	//    allowing was the old silent behaviour; it is now reachable only
	//    as an explicit, audited operator choice, and the default is
	//    deny.
	unattended := runposture.IsUnattended(ctx)
	if unattended || a.headlessExplicit || a.confirm == nil || !a.confirm.HasChannel() {
		policy := a.headless
		if unattended {
			// A per-run unattended posture always denies, regardless of
			// the DEPLOYMENT's configured headless-allow policy.
			// HeadlessAllow answers "does this whole deployment have a
			// human anywhere" (a served, no-UI install); it must not
			// silently permit one SCHEDULED run inside an otherwise-
			// interactive desktop build just because the two conditions
			// happen to route through the same rung. Spec.md §5.4 is
			// explicit: "confirm_each resolves at rung 5 with
			// toolloop.HeadlessDeny" — unconditionally, for this class.
			policy = toolloop.HeadlessDeny
		}
		if policy != toolloop.HeadlessAllow {
			policy = toolloop.HeadlessDeny
		}
		approved := policy == toolloop.HeadlessAllow
		policyReason := "no confirmation channel is attached; headless policy: " + string(policy)
		if unattended {
			policyReason = "unattended run (scheduled dispatch): confirm_each denies by construction"
		} else if a.headlessExplicit {
			policyReason = "deployment declared headless by operator; headless policy: " + string(policy)
		}
		a.auditConfirm(ctx, audit.ToolConfirmDecisionPayload{
			SessionID: a.sessionID,
			Server:    server,
			Tool:      tool,
			Family:    family,
			Path:      audit.ToolConfirmPathHeadlessPolicy,
			Approved:  approved,
			Reason:    policyReason,
		})
		if approved {
			logging.L().Warn("chat.tool_adapter.confirm_headless_allow",
				"session_id", a.sessionID, "server", server, "tool", tool,
				"detail", "confirm_each dispatched without confirmation under an explicit headless allow policy")
			return coreag.ToolResult{}, true, nil
		}
		logging.L().Warn("chat.tool_adapter.confirm_no_channel",
			"session_id", a.sessionID, "server", server, "tool", tool)
		return coreag.ToolResult{
			Content: fmt.Sprintf("tool %q denied: %s", call.Name, policyReason),
			IsError: true,
		}, false, nil
	}

	// 6. Prompt.
	return a.promptConfirmEach(ctx, call, server, tool, reason, family, 0, 0, nil)
}

// riskPromptDetail carries risk-rated-autonomy-01PMRA01 WP10's
// structured score/tier/model/prompt-version/cache-hit detail from
// wherever a rating (live or offline-floor) was computed through to
// both the audit record and the confirm-each prompt itself. A nil
// *riskPromptDetail means "not a risk-rated layer-3 prompt" — the
// legacy rung-6 call (layer 0) and the WP02/WP03 always-confirm stub
// (no rater wired / threshold<=0) both pass nil, and every consumer
// (auditConfirm call sites, promptConfirmEach's ConfirmRequest
// construction) must treat nil as "omit these fields" rather than
// synthesizing a zero score — 0 is itself a valid (very low) score and
// must never be confused with "no rating was computed."
type riskPromptDetail struct {
	Score         int
	Tier          string
	Model         string
	PromptVersion string
	CacheHit      bool
	Rationale     string
}

// resolveLayer3Rating is rung 0's WP05 extension: a rater is wired and
// threshold > 0 (the caller already checked FR-008's bypass), so a real
// rating can resolve this layer-3 Confirm to Allow instead of always
// prompting. Every failure mode (rater error, out-of-range score) falls
// back to the prompt — never to Allow — per RiskRater's failure
// contract (spec FR-004: fail closed to the prompt, never fail-open).
func (a *kernelToolAdapter) resolveLayer3Rating(
	ctx context.Context,
	call coreag.ToolCall,
	server, tool, family string,
	threshold int,
) (coreag.ToolResult, bool, error) {
	rating, rerr := a.rater.Rate(ctx, call.Name, risk.NormalizeArgs(call.Args), risk.SessionContext{SessionID: a.sessionID})
	if rerr != nil {
		if errors.Is(rerr, risk.ErrUnreachable) {
			// spec.md FR-004's amendment (lines 271-274): TRUE
			// unreachability — no route to the model at all — degrades
			// to the offline floor rather than a blanket "always ask".
			// A transient/malformed failure (below) still prompts, per
			// FR-004 unchanged.
			return a.resolveLayer3OfflineFloor(ctx, call, server, tool, family, threshold, rerr)
		}
		reason := fmt.Sprintf("layer 3: risk rater failed (%s); asking", rerr.Error())
		// No riskPromptDetail: a transient/malformed rater failure never
		// produced a usable score (rating is the zero value here), so
		// there is nothing structured to show — only the prompt's
		// generic "why" applies.
		return a.promptConfirmEach(ctx, call, server, tool, reason, family, 3, threshold, nil)
	}

	// WP06: the family floor the rater cannot lower a score past. Applied
	// here, in Go, after the model's output has already been parsed and
	// validated — a successful prompt-injection attack against the
	// rater's own prompt still cannot escape it.
	floored := risk.ApplyFamilyFloor(family, rating.Score)
	tier := string(risk.BandFor(floored))

	if floored < threshold {
		a.auditConfirm(ctx, audit.ToolConfirmDecisionPayload{
			SessionID:     a.sessionID,
			Server:        server,
			Tool:          tool,
			Family:        family,
			Path:          audit.ToolConfirmPathLayer3RaterAllow,
			Layer:         3,
			Threshold:     threshold,
			Approved:      true,
			Reason:        fmt.Sprintf("risk rating %d (floored %d) below threshold %d: %s", rating.Score, floored, threshold, rating.Rationale),
			Score:         floored,
			Tier:          tier,
			Model:         rating.Model,
			PromptVersion: rating.PromptVersion,
			CacheHit:      rating.CacheHit,
		})
		return coreag.ToolResult{}, true, nil
	}

	reason := fmt.Sprintf("layer 3: risk rating %d (floored %d) at/above threshold %d: %s", rating.Score, floored, threshold, rating.Rationale)
	detail := &riskPromptDetail{
		Score:         floored,
		Tier:          tier,
		Model:         rating.Model,
		PromptVersion: rating.PromptVersion,
		CacheHit:      rating.CacheHit,
		Rationale:     rating.Rationale,
	}
	return a.promptConfirmEach(ctx, call, server, tool, reason, family, 3, threshold, detail)
}

// resolveLayer3OfflineFloor is spec.md FR-004's amendment (lines
// 271-274): Rate returned TRUE unreachability (errors.Is(err,
// risk.ErrUnreachable)) — no live rating is possible — so this degrades
// to the SAME family floor WP06 already computes (floor.go's
// ApplyFamilyFloor), using a baseline score of 0 (the most permissive
// value) in place of a live rating. For FamilyDestructive/FamilyUnknown
// this still yields familyFloorScore (81, above every tier's
// threshold), so a destructive or unclassifiable call still surfaces;
// every other family yields 0, which clears any positive threshold and
// proceeds. This is "degrade to the static policy you already have,"
// not "stop everything" — an autonomous unattended run with a laptop
// that just lost its network connection must not deny every
// un-granted MCP tool for the rest of the run.
//
// Always emits ToolConfirmPathLayer3OfflineFloor the moment
// unreachability is detected, regardless of outcome, so "we are running
// on the offline floor" is visible in the audit trail rather than
// inferred from a reused rater-failed reason string. When the floored
// score does not clear threshold, the call ALSO falls through to
// promptConfirmEach as normal (which records its own, separate decision
// once resolved — see that path's own doc comment for why two records
// for one call is deliberate here).
func (a *kernelToolAdapter) resolveLayer3OfflineFloor(
	ctx context.Context,
	call coreag.ToolCall,
	server, tool, family string,
	threshold int,
	rerr error,
) (coreag.ToolResult, bool, error) {
	// The baseline is 0 — no live signal, so no assumed risk beyond
	// whatever the family itself statically implies. ApplyFamilyFloor is
	// the exact same function WP06 already tests and mutation-proves;
	// reusing it here means the offline floor can never drift from the
	// online floor's own value.
	offlineScore := risk.ApplyFamilyFloor(family, 0)
	tier := string(risk.BandFor(offlineScore))
	approved := offlineScore < threshold

	reason := fmt.Sprintf(
		"risk rater unreachable (%s); running on the offline floor for family %q (score %d) against threshold %d",
		rerr.Error(), family, offlineScore, threshold,
	)
	a.auditConfirm(ctx, audit.ToolConfirmDecisionPayload{
		SessionID: a.sessionID,
		Server:    server,
		Tool:      tool,
		Family:    family,
		Path:      audit.ToolConfirmPathLayer3OfflineFloor,
		Layer:     3,
		Threshold: threshold,
		Approved:  approved,
		Reason:    reason,
		// Score/Tier only — Model/PromptVersion/CacheHit stay zero: no
		// live rater was consulted, per this function's own doc comment.
		Score: offlineScore,
		Tier:  tier,
	})

	if approved {
		return coreag.ToolResult{}, true, nil
	}
	detail := &riskPromptDetail{
		Score:     offlineScore,
		Tier:      tier,
		Rationale: reason,
	}
	return a.promptConfirmEach(ctx, call, server, tool, reason, family, 3, threshold, detail)
}

// promptConfirmEach parks the call on the confirm bus and blocks until
// the user answers. It is rung 6 of resolveConfirmEach's ladder, and —
// since risk-rated-autonomy-01PMRA01 WP02 — also the destination a
// layer-3 Confirm verdict jumps to directly, bypassing rungs 1-5. Both
// callers share this one implementation so "exactly one audit record per
// decision" (FR-007) holds regardless of which rung produced the prompt.
//
// layer is 0 for the legacy rung-6 call (unchanged encoding — see
// audit.ToolConfirmDecisionPayload.Layer's doc comment) or 3 when a
// risk-rated-autonomy layer-3 Confirm verdict routed here. threshold is
// the resolved autonomy.ResolvedKnobs.RiskThreshold at the time of the
// decision (0 for the legacy rung-6 call, where the concept does not
// apply) — recorded on the audit record so FR-007's reproducibility
// requirement holds once WP05 makes the threshold decision-relevant.
//
// One batch per turn: every call dispatched under the same
// WithConfirmBatch context shares an ID so the frontend renders one
// modal with N rows. Ungrouped callers get a batch of one.
//
// There is no timeout on the legacy rung-6 call (layer==0): an
// unanswered confirmation parks the run until the user answers, the
// batch is cancelled, or ctx is cancelled (owner decision 1). Do not
// add a deadline to THAT case — it is unchanged by WP07.
//
// risk-rated-autonomy-01PMRA01 WP07: a layer==3 call (one that reached
// here via a Cedar-unmatched action a rater could not resolve to Allow)
// gets its OWN bounded deadline (layer3PromptTimeout, default
// defaultLayer3PromptTimeout) on top of ctx cancellation. Expiry always
// DENIES — never "allow on timeout" — and the run continues rather than
// parking forever, which is the whole point: an unattended run at the
// autonomous tier must not hang on the first un-granted MCP tool. This
// is a NEW, additive deadline scoped to layer==3 only; it does not
// touch or shorten the rung-6 no-deadline invariant above.
func (a *kernelToolAdapter) promptConfirmEach(
	ctx context.Context,
	call coreag.ToolCall,
	server, tool, reason, family string,
	layer, threshold int,
	riskDetail *riskPromptDetail,
) (coreag.ToolResult, bool, error) {
	// WP07 refinement: a layer-3 prompt reached under an UNATTENDED run
	// posture denies IMMEDIATELY rather than waiting out
	// layer3PromptTimeout. Rung 0 bypasses rungs 1-5 entirely on a
	// layer-3 Confirm (that is the whole point of WP02 — see
	// resolveConfirmEach's doc comment), so rung 5's own
	// `unattended -> always deny, no wait` fast path never gets a chance
	// to fire for this case; without this check, an unattended run would
	// wait out the FULL bound (minutes to hours, tuned for a human who
	// might be away from their desk) before self-correcting, on EVERY
	// layer-3 call in the run — a materially worse outcome than "never
	// park" implies, since nobody is present to answer regardless of how
	// long the wait is. Mirrors rung 5's own unattended semantics
	// exactly (runposture.IsUnattended(ctx) -> deny, unconditionally),
	// just reached from the layer-3 entry point instead.
	if layer == 3 && runposture.IsUnattended(ctx) {
		unattendedReason := "unattended run (scheduled dispatch): a layer-3 risk-rated prompt denies immediately, same as an organic confirm_each verdict (no wait — nobody is present to answer)"
		payload := audit.ToolConfirmDecisionPayload{
			SessionID: a.sessionID,
			Server:    server,
			Tool:      tool,
			Family:    family,
			Path:      audit.ToolConfirmPathLayer3Timeout,
			Layer:     layer,
			Threshold: threshold,
			Approved:  false,
			Reason:    unattendedReason,
		}
		if riskDetail != nil {
			payload.Score = riskDetail.Score
			payload.Tier = riskDetail.Tier
			payload.Model = riskDetail.Model
			payload.PromptVersion = riskDetail.PromptVersion
			payload.CacheHit = riskDetail.CacheHit
		}
		a.auditConfirm(ctx, payload)
		return coreag.ToolResult{
			Content: fmt.Sprintf("tool %q denied: %s", call.Name, unattendedReason),
			IsError: true,
		}, false, nil
	}

	batchID := toolloop.ConfirmBatchFromContext(ctx)
	if batchID == "" {
		batchID = toolloop.NewConfirmID("batch")
	}

	req := toolloop.ConfirmRequest{
		SessionID: a.sessionID,
		CallID:    toolloop.NewConfirmID("confirm"),
		BatchID:   batchID,
		Server:    server,
		Tool:      tool,
		ArgsSummary: toolloop.SummarizeArgs(call.Args),
		// The values being approved, redacted and capped (HARNESSUI-004).
		Args:   toolloop.DisplayArgs(call.Args),
		Reason: reason,
	}
	if riskDetail != nil {
		req.HasRiskRating = true
		req.RiskScore = riskDetail.Score
		req.RiskTier = riskDetail.Tier
		req.RiskThreshold = threshold
		req.RiskRationale = riskDetail.Rationale
	}

	waitCtx := ctx
	if layer == 3 {
		d := a.layer3PromptTimeout
		if d <= 0 {
			d = defaultLayer3PromptTimeout
		}
		var cancel context.CancelFunc
		waitCtx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
	}

	decision, err := a.confirm.Pending(waitCtx, req)
	if err != nil {
		if layer == 3 && ctx.Err() == nil {
			// The layer-3 deadline fired, not the caller's own ctx (that
			// is still alive — otherwise ctx.Err() would be non-nil
			// too, since waitCtx is a child of ctx and inherits its
			// cancellation). Deny, tell the model why, and let the run
			// continue: never "allow on timeout", at any tier (WP07
			// owner directive).
			d := a.layer3PromptTimeout
			if d <= 0 {
				d = defaultLayer3PromptTimeout
			}
			timeoutReason := fmt.Sprintf("no confirmation received within %s; risk-rated layer-3 prompts deny on deadline rather than parking indefinitely", d)
			payload := audit.ToolConfirmDecisionPayload{
				SessionID: a.sessionID,
				CallID:    req.CallID,
				BatchID:   req.BatchID,
				Server:    server,
				Tool:      tool,
				Family:    family,
				Path:      audit.ToolConfirmPathLayer3Timeout,
				Layer:     layer,
				Threshold: threshold,
				Approved:  false,
				Reason:    timeoutReason,
			}
			if riskDetail != nil {
				payload.Score = riskDetail.Score
				payload.Tier = riskDetail.Tier
				payload.Model = riskDetail.Model
				payload.PromptVersion = riskDetail.PromptVersion
				payload.CacheHit = riskDetail.CacheHit
			}
			a.auditConfirm(ctx, payload)
			return coreag.ToolResult{
				Content: fmt.Sprintf("tool %q denied: %s", call.Name, timeoutReason),
				IsError: true,
			}, false, nil
		}
		// Context cancellation (run stopped / session torn down) or a
		// caller bug. Either way the call must not dispatch. No audit
		// record: nothing was decided, which is exactly owner decision
		// 1's "elapsed time resolves to nothing" (still true for the
		// layer==0 rung-6 case, which never installs a deadline above).
		return coreag.ToolResult{}, false, fmt.Errorf("chat: tool confirmation: %w", err)
	}

	persisted := false
	if decision.Approved {
		// "Remember" only ever widens on an approval. "Deny, but
		// remember to allow" is not a thing a user can mean.
		if decision.RememberSession {
			a.sessionGrants.Grant(a.sessionID, server, tool)
		}
		if decision.Persist {
			persisted = a.writePersistentGrant(ctx, server, tool)
		}
	}

	a.auditConfirm(ctx, audit.ToolConfirmDecisionPayload{
		SessionID:       a.sessionID,
		CallID:          req.CallID,
		BatchID:         req.BatchID,
		Server:          server,
		Tool:            tool,
		Family:          family,
		Path:            audit.ToolConfirmPathPrompted,
		Layer:           layer,
		Threshold:       threshold,
		Approved:        decision.Approved,
		RememberSession: decision.Approved && decision.RememberSession,
		Persisted:       persisted,
		Reason:          decision.Reason,
	})

	if !decision.Approved {
		denyReason := decision.Reason
		if denyReason == "" {
			denyReason = "not approved by user"
		}
		return coreag.ToolResult{
			Content: fmt.Sprintf("tool %q denied: %s", call.Name, denyReason),
			IsError: true,
		}, false, nil
	}
	return coreag.ToolResult{}, true, nil
}

// writePersistentGrant handles the "always allow" control. Returns
// whether a durable rule was actually written.
//
// A failed write is audited as Written=false rather than swallowed: the
// call still dispatched (the user did approve it), but the user was told
// they would not be asked again, and if that promise did not land the
// trail has to say so. Silently degrading to a one-shot approve is how
// a user discovers the grant did not stick three prompts later.
func (a *kernelToolAdapter) writePersistentGrant(ctx context.Context, server, tool string) bool {
	if a.persistGrants == nil {
		logging.L().Warn("chat.tool_adapter.confirm_persist_unavailable",
			"session_id", a.sessionID, "server", server, "tool", tool,
			"detail", "always-allow requested but no persistent grant store is wired; approving once")
		a.auditGrant(ctx, audit.ToolConfirmGrantWrittenPayload{
			SessionID: a.sessionID,
			Server:    server,
			Tool:      tool,
			Written:   false,
			Error:     "no persistent grant store wired",
		})
		return false
	}
	if err := a.persistGrants.WriteGrant(server, tool); err != nil {
		logging.L().Error("chat.tool_adapter.confirm_persist_failed",
			"session_id", a.sessionID, "server", server, "tool", tool,
			"err", err.Error())
		a.auditGrant(ctx, audit.ToolConfirmGrantWrittenPayload{
			SessionID: a.sessionID,
			Server:    server,
			Tool:      tool,
			Written:   false,
			Error:     err.Error(),
		})
		return false
	}
	grantID := ""
	if idr, ok := a.persistGrants.(interface {
		GrantID(server, tool string) string
	}); ok {
		grantID = idr.GrantID(server, tool)
	}
	a.auditGrant(ctx, audit.ToolConfirmGrantWrittenPayload{
		SessionID: a.sessionID,
		Server:    server,
		Tool:      tool,
		GrantID:   grantID,
		Written:   true,
	})
	return true
}

// auditConfirm emits one KindToolConfirmDecision record. Never blocks
// the decision: a missing emitter is silence, a marshal failure is a
// WARN via MustEmit.
func (a *kernelToolAdapter) auditConfirm(ctx context.Context, p audit.ToolConfirmDecisionPayload) {
	if a.auditEmitter == nil {
		return
	}
	audit.MustEmit(ctx, a.auditEmitter, audit.KindToolConfirmDecision, p, a.clock())
}

// auditGrant emits one KindToolConfirmGrantWritten record.
func (a *kernelToolAdapter) auditGrant(ctx context.Context, p audit.ToolConfirmGrantWrittenPayload) {
	if a.auditEmitter == nil {
		return
	}
	audit.MustEmit(ctx, a.auditEmitter, audit.KindToolConfirmGrantWritten, p, a.clock())
}

func (a *kernelToolAdapter) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

// splitName parses a "<server>__<tool>" name. Returns ok=false when
// the input has no separator or either side is empty after split.
const toolNameSeparator = "__"

func splitName(name string) (server, tool string, ok bool) {
	for i := 0; i+len(toolNameSeparator) <= len(name); i++ {
		if name[i:i+len(toolNameSeparator)] == toolNameSeparator {
			s := name[:i]
			t := name[i+len(toolNameSeparator):]
			if s == "" || t == "" {
				return "", "", false
			}
			return s, t, true
		}
	}
	return "", "", false
}
