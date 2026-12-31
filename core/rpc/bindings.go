package rpc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/kameas-ai/kenaz-harness/core/autonomy"
	"github.com/kameas-ai/kenaz-harness/core/toolloop"

	"github.com/kameas-ai/kenaz-harness/core/contextbootstrap"
	eventlog "github.com/kameas-ai/kenaz-harness/core/event/log"
	corefleet "github.com/kameas-ai/kenaz-harness/core/fleet"
	"github.com/kameas-ai/kenaz-harness/core/install"
	llmcap "github.com/kameas-ai/kenaz-harness/core/llm/capabilities"
	"github.com/kameas-ai/kenaz-harness/core/llm/gemini" // model-lit-allow: import path into core/llm/** itself, not a literal
	"github.com/kameas-ai/kenaz-harness/core/logging"
	coremcp "github.com/kameas-ai/kenaz-harness/core/mcp"
	"github.com/kameas-ai/kenaz-harness/core/mcp/recipes"
	"github.com/kameas-ai/kenaz-harness/core/mcp/stdio"
	"github.com/kameas-ai/kenaz-harness/core/modelcalls"
	"github.com/kameas-ai/kenaz-harness/core/policy/risk"
	"github.com/kameas-ai/kenaz-harness/core/rpc/middleware"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/a2a"
	acpview "github.com/kameas-ai/kenaz-harness/core/rpc/views/acp"
	graphview "github.com/kameas-ai/kenaz-harness/core/rpc/views/agentgraph"
	agentsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/agents"
	artifactsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/artifacts"
	attachmentsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/attachments"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/audit"
	blockedrequestsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/blockedrequests"
	branchesview "github.com/kameas-ai/kenaz-harness/core/rpc/views/branches"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/bundle"
	capabilitiesview "github.com/kameas-ai/kenaz-harness/core/rpc/views/capabilities"
	catalogview "github.com/kameas-ai/kenaz-harness/core/rpc/views/catalog"
	cedarpolicyview "github.com/kameas-ai/kenaz-harness/core/rpc/views/cedarpolicy"
	compactionview "github.com/kameas-ai/kenaz-harness/core/rpc/views/compaction"
	complianceview "github.com/kameas-ai/kenaz-harness/core/rpc/views/compliance"
	confirmview "github.com/kameas-ai/kenaz-harness/core/rpc/views/confirm"
	contextsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/contexts"
	contextsyncview "github.com/kameas-ai/kenaz-harness/core/rpc/views/contextsync"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/contextview"
	corpusview "github.com/kameas-ai/kenaz-harness/core/rpc/views/corpus"
	documentsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/documents"
	elicitview "github.com/kameas-ai/kenaz-harness/core/rpc/views/elicit"
	fleetview "github.com/kameas-ai/kenaz-harness/core/rpc/views/fleet"
	hooksview "github.com/kameas-ai/kenaz-harness/core/rpc/views/hooks"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/llm"
	logsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/logs"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/mcp"
	memoryview "github.com/kameas-ai/kenaz-harness/core/rpc/views/memory"
	nodesview "github.com/kameas-ai/kenaz-harness/core/rpc/views/nodes"
	onboardingview "github.com/kameas-ai/kenaz-harness/core/rpc/views/onboarding"
	permissionsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/permissions"
	planmodeview "github.com/kameas-ai/kenaz-harness/core/rpc/views/planmode"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/policy"
	projectsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/projects"
	scheduledchatview "github.com/kameas-ai/kenaz-harness/core/rpc/views/scheduledchat"
	searchview "github.com/kameas-ai/kenaz-harness/core/rpc/views/search"
	secretsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/secrets"
	sentryview "github.com/kameas-ai/kenaz-harness/core/rpc/views/sentry"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/sessions"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/settings"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/shell"
	sidecarview "github.com/kameas-ai/kenaz-harness/core/rpc/views/sidecar"
	sitesview "github.com/kameas-ai/kenaz-harness/core/rpc/views/sites"
	slashview "github.com/kameas-ai/kenaz-harness/core/rpc/views/slashcmd"
	storageview "github.com/kameas-ai/kenaz-harness/core/rpc/views/storage"
	syncview "github.com/kameas-ai/kenaz-harness/core/rpc/views/sync"
	tasksview "github.com/kameas-ai/kenaz-harness/core/rpc/views/tasks"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/tools"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/trust"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/trustanchor"
	updateview "github.com/kameas-ai/kenaz-harness/core/rpc/views/update"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/workflow"
	workflowsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/workflows"
	"github.com/kameas-ai/kenaz-harness/core/sentry"
	coreslashcmd "github.com/kameas-ai/kenaz-harness/core/slashcmd"
	"github.com/kameas-ai/kenaz-harness/core/toolexposure"
	"github.com/kameas-ai/kenaz-harness/core/tools/loadtools"
)

// Bindings is the Wails-reflected JS-callable surface. Every method has a
// flat name `<View>_<Operation>` so Wails can reflect it; the typed TS
// client (frontend/src/lib/harnessClient.ts) re-shapes them into nested
// view-scoped client objects.
//
// View and operation names MUST NOT contain underscores per plan §8 R-6;
// `_` is reserved as the view/operation separator. scripts/ci/check-binding-names.sh
// enforces this at PR gate.
//
// IMPORTANT — Wails-bound methods cannot accept context.Context as a
// parameter (Wails cannot serialize it from JS). The app context captured
// via OnStartup is held internally on Bindings; bound methods derive a
// per-call ctx from it (or fall back to context.Background() before
// OnStartup fires).
type Bindings struct {
	api     HarnessAPI
	storeFn func() settings.SettingsStore // injected; nil until WP13 wires
	appCtx  context.Context               // captured via SetContext from OnStartup
}

// NewBindings constructs the Wails-reflected surface.
func NewBindings(api HarnessAPI) *Bindings {
	return &Bindings{api: api}
}

// SetSettingsStore wires the persistence backend used by LoadRoute /
// SaveRoute / LoadTheme / SaveTheme. Safe to call once at construction;
// later calls overwrite. Nil clears the store and reinstates the
// memory-default behaviour for tests.
func (b *Bindings) SetSettingsStore(store settings.SettingsStore) {
	if store == nil {
		b.storeFn = nil
		return
	}
	b.storeFn = func() settings.SettingsStore { return store }
}

// SetContext is invoked from main.go's OnStartup callback to hand the app
// context down to the bound surface. Bound methods use this for their
// per-call context. Safe to call before any bound method runs.
func (b *Bindings) SetContext(ctx context.Context) { b.appCtx = ctx }

// ctx returns the captured app context, or context.Background() if
// SetContext has not run yet (calls before OnStartup).
func (b *Bindings) ctx() context.Context {
	if b.appCtx != nil {
		return b.appCtx
	}
	return context.Background()
}

// ── top-level cross-cutting ────────────────────────────────────────────

func (b *Bindings) ShellStatus() (ShellStatus, error) {
	defer sentry.WrapBinding("ShellStatus")()
	return b.api.ShellStatus(b.ctx())
}

func (b *Bindings) AppInfo() (AppInfo, error) {
	defer sentry.WrapBinding("AppInfo")()
	return b.api.AppInfo(b.ctx())
}

// CompactionOverhead returns the running compaction-driven LLM cost
// tally the SessionsView header row renders (chat-turn-integrity-
// 01PMZ606 WP12, owner ruling X-7 / CK-08). Zero value, not an error,
// when compaction was disabled at boot.
func (b *Bindings) CompactionOverhead() (CompactionOverheadInfo, error) {
	defer sentry.WrapBinding("CompactionOverhead")()
	return b.api.CompactionOverhead(b.ctx())
}

// ── settings (privacy CI invariant #5; WP13 fleshes out persistence) ───

func (b *Bindings) LoadRoute() (string, error) {
	defer sentry.WrapBinding("LoadRoute")()
	if b.storeFn == nil {
		return "/sessions", nil
	}
	return b.storeFn().LoadRoute()
}

func (b *Bindings) SaveRoute(route string) error {
	defer sentry.WrapBinding("SaveRoute")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveRoute(route)
}

func (b *Bindings) LogRouteChange(from, to string) error {
	defer sentry.WrapBinding("LogRouteChange")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().LogRouteChange(from, to)
}

func (b *Bindings) LoadTheme() (string, error) {
	defer sentry.WrapBinding("LoadTheme")()
	if b.storeFn == nil {
		return "system", nil
	}
	return b.storeFn().LoadTheme()
}

func (b *Bindings) SaveTheme(theme string) error {
	defer sentry.WrapBinding("SaveTheme")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveTheme(theme)
}

// ── sessions ───────────────────────────────────────────────────────────

func (b *Bindings) Sessions_List() ([]sessions.Session, error) {
	defer sentry.WrapBinding("Sessions_List")()
	return b.api.Sessions().List(b.ctx())
}
func (b *Bindings) Sessions_Get(id string) (sessions.Session, error) {
	defer sentry.WrapBinding("Sessions_Get")()
	return b.api.Sessions().Get(b.ctx(), id)
}
func (b *Bindings) Sessions_Create(name string) (sessions.Session, error) {
	defer sentry.WrapBinding("Sessions_Create")()
	return b.api.Sessions().Create(b.ctx(), name)
}
func (b *Bindings) Sessions_Rename(id, name string) error {
	defer sentry.WrapBinding("Sessions_Rename")()
	return b.api.Sessions().Rename(b.ctx(), id, name)
}
func (b *Bindings) Sessions_Delete(id string) error {
	defer sentry.WrapBinding("Sessions_Delete")()
	return b.api.Sessions().Delete(b.ctx(), id)
}
func (b *Bindings) Sessions_DeleteWithOptions(id string, opts sessions.DeleteOptions) error {
	defer sentry.WrapBinding("Sessions_DeleteWithOptions")()
	return b.api.Sessions().DeleteWithOptions(b.ctx(), id, opts)
}
func (b *Bindings) Sessions_Reorder(ids []string) error {
	defer sentry.WrapBinding("Sessions_Reorder")()
	return b.api.Sessions().Reorder(b.ctx(), ids)
}
func (b *Bindings) Sessions_StartStream(id string) (string, error) {
	defer sentry.WrapBinding("Sessions_StartStream")()
	subID, err := b.api.Sessions().StartStream(b.ctx(), id)
	// FR-008 (agent-loop-robustness-parity WP08): map typed LLM errors to the
	// structured RPCError envelope so the frontend can render targeted toasts
	// instead of raw Go error strings.
	if rpcErr := MapLLMError(err); rpcErr != nil {
		return subID, rpcErr
	}
	return subID, err
}
func (b *Bindings) Sessions_StopStream(subID string) error {
	defer sentry.WrapBinding("Sessions_StopStream")()
	return b.api.Sessions().StopStream(b.ctx(), subID)
}
func (b *Bindings) Sessions_ListMessages(id string) ([]sessions.Message, error) {
	defer sentry.WrapBinding("Sessions_ListMessages")()
	return b.api.Sessions().ListMessages(b.ctx(), id)
}
func (b *Bindings) Sessions_ListMessagesActive(id string) (sessions.ListMessagesResult, error) {
	defer sentry.WrapBinding("Sessions_ListMessagesActive")()
	return b.api.Sessions().ListMessagesActive(b.ctx(), id)
}
func (b *Bindings) Sessions_ListMessagesAll(id string) (sessions.ListMessagesResult, error) {
	defer sentry.WrapBinding("Sessions_ListMessagesAll")()
	return b.api.Sessions().ListMessagesAll(b.ctx(), id)
}
func (b *Bindings) Sessions_AppendMessage(id, role, content string) (sessions.Message, error) {
	defer sentry.WrapBinding("Sessions_AppendMessage")()
	return b.api.Sessions().AppendMessage(b.ctx(), id, role, content)
}
func (b *Bindings) Sessions_SendMessageWithBlocks(id string, contentBlocks []sessions.ContentBlock) (sessions.Message, error) {
	defer sentry.WrapBinding("Sessions_SendMessageWithBlocks")()
	// Gating (fleet emergency lockdown) lives in API.SendMessageBlocks so the
	// served-mode HTTP transport applies the same check. See chat_gates.go.
	return SendMessageBlocks(b.ctx(), b.api, id, contentBlocks)
}
func (b *Bindings) Sessions_SaveDraft(id, draft string) error {
	defer sentry.WrapBinding("Sessions_SaveDraft")()
	return b.api.Sessions().SaveDraft(b.ctx(), id, draft)
}
func (b *Bindings) Sessions_LoadDraft(id string) (string, error) {
	defer sentry.WrapBinding("Sessions_LoadDraft")()
	return b.api.Sessions().LoadDraft(b.ctx(), id)
}

// Sessions_SaveScrollPosition and Sessions_LoadScrollPosition
// (controls-and-readouts-that-tell-the-truth-01PMZ808 UNIT-8 WP13,
// FR-021) mirror the SaveDraft/LoadDraft pair above.
func (b *Bindings) Sessions_SaveScrollPosition(id string, pos int64) error {
	defer sentry.WrapBinding("Sessions_SaveScrollPosition")()
	return b.api.Sessions().SaveScrollPosition(b.ctx(), id, pos)
}
func (b *Bindings) Sessions_LoadScrollPosition(id string) (int64, error) {
	defer sentry.WrapBinding("Sessions_LoadScrollPosition")()
	return b.api.Sessions().LoadScrollPosition(b.ctx(), id)
}
func (b *Bindings) Sessions_SetSystemPrompt(id, content, kind string) error {
	defer sentry.WrapBinding("Sessions_SetSystemPrompt")()
	return b.api.Sessions().SetSystemPrompt(b.ctx(), id, content, kind)
}
func (b *Bindings) Sessions_MoveToProject(id, projectID string) error {
	defer sentry.WrapBinding("Sessions_MoveToProject")()
	return b.api.Sessions().MoveToProject(b.ctx(), id, projectID)
}

// Sessions_GetKnobsDefault returns the session-level RequestKnobs
// override, or nil when none has been set (model-settings-reach-the-
// model-01PMZ101 UNIT-6 / WP10). SessionTunePanel reads this on open.
//
// NOT YET reflected in frontend/wailsjs/go/rpc/Bindings.{js,d.ts}: this
// mission's worktree could not run `wails generate module` (it opens a
// REAL database — CLAUDE.md tooling footguns — and this session's
// dispatch instructions forbid running it under any circumstance). The
// method is hand-declared on harnessClient.ts's WailsBindingsLike
// interface instead, following the CompactionOverhead precedent
// (chat-turn-integrity-01PMZ606 WP12) — see that interface's doc
// comment. A real `wails generate module` run (with the documented
// HOME/KENAZ_HARNESS_ENV override) is required before this binding is
// reachable at runtime; until then check-codegen.sh's wailsjs-hash gate
// will correctly report drift.
func (b *Bindings) Sessions_GetKnobsDefault(id string) (*sessions.SessionKnobs, error) {
	defer sentry.WrapBinding("Sessions_GetKnobsDefault")()
	return b.api.Sessions().GetKnobsDefault(b.ctx(), id)
}

// Sessions_SetKnobsDefault persists the session-level RequestKnobs
// override; nil clears it. See Sessions_GetKnobsDefault's doc comment
// for the wailsjs-regeneration caveat.
func (b *Bindings) Sessions_SetKnobsDefault(id string, knobs *sessions.SessionKnobs) error {
	defer sentry.WrapBinding("Sessions_SetKnobsDefault")()
	return b.api.Sessions().SetKnobsDefault(b.ctx(), id, knobs)
}

// Sessions_GetToolExposure returns the session's tool-exposure override
// layer and activated tool set.
func (b *Bindings) Sessions_GetToolExposure(id string) (sessions.SessionToolExposure, error) {
	defer sentry.WrapBinding("Sessions_GetToolExposure")()
	return b.api.Sessions().GetToolExposure(b.ctx(), id)
}

// Sessions_SetToolExposure persists the session's tool-exposure override
// layer; an empty layer clears it. Unknown tiers are refused.
func (b *Bindings) Sessions_SetToolExposure(id string, exposure toolexposure.Exposure) error {
	defer sentry.WrapBinding("Sessions_SetToolExposure")()
	return b.api.Sessions().SetToolExposure(b.ctx(), id, exposure)
}

// Sessions_LoadTools activates tools for the session — server names,
// exact tool names or "server__prefix*" globs — the same activation the
// model's kenaz__load_tools call performs, so their schemas are sent on
// the session's next model calls. Every name not loaded is reported
// with why (off and the setting that did it, a stopped server and its
// state, or unknown). sticky activations survive TTL expiry.
func (b *Bindings) Sessions_LoadTools(id string, servers []string, tools []string, sticky bool) (loadtools.Result, error) {
	defer sentry.WrapBinding("Sessions_LoadTools")()
	return b.api.Sessions().LoadTools(b.ctx(), id, servers, tools, sticky)
}

// Sessions_SuggestTitle triggers a manual auto-title generation for the
// session identified by id. Returns the generated title string on success
// (session-auto-titling-01KQ8TDS WP04).
func (b *Bindings) Sessions_SuggestTitle(id string) (string, error) {
	defer sentry.WrapBinding("Sessions_SuggestTitle")()
	return b.api.Sessions().SuggestTitle(b.ctx(), id)
}

// Sessions_GetUsage returns the cumulative token + cost aggregate for
// the session (token-cost-telemetry-01KQ8TD7 WP03). Returns a zeroed
// aggregate with costSource="unknown" for sessions with no usage data.
func (b *Bindings) Sessions_GetUsage(id string) (sessions.SessionUsage, error) {
	defer sentry.WrapBinding("Sessions_GetUsage")()
	return b.api.Sessions().GetUsage(b.ctx(), id)
}

// Sessions_ModelCalls returns the session's most recent stored model
// provider calls, newest first, for the read-only "Model calls" view
// under the session cost readout (llm-call-telemetry-01LLMTEL01 WP02).
// limit <= 0 means 50; it is capped at 500. Allowlisted, bounded fields
// only — ids, models, counts, latencies, cost, finish reasons, error
// class; never content.
func (b *Bindings) Sessions_ModelCalls(id string, limit int) ([]modelcalls.CallView, error) {
	defer sentry.WrapBinding("Sessions_ModelCalls")()
	return b.api.ModelCallsForSession(b.ctx(), id, limit)
}

// Sessions_TurnRuns returns the session's recorded chat turn ->
// agent-graph run mappings (agentgraph-settings-linkage-01DOGF0D WP03),
// so the transcript can link each turn to /agentgraph/run/:runId/graph
// and RunView. Desktop-only: every route it feeds is a Graph_* surface
// with no serve dispatch (D-701), so the caller gates on !isServedMode().
func (b *Bindings) Sessions_TurnRuns(sessionID string) ([]sessions.TurnRun, error) {
	defer sentry.WrapBinding("Sessions_TurnRuns")()
	return b.api.Sessions().TurnRuns(b.ctx(), sessionID)
}

// Sessions_ClearTitle resets the session's name to "" and auto_titled=0,
// re-enabling future auto-title attempts
// (session-auto-titling-01KQ8TDS WP04).
func (b *Bindings) Sessions_ClearTitle(id string) error {
	defer sentry.WrapBinding("Sessions_ClearTitle")()
	return b.api.Sessions().ClearTitle(b.ctx(), id)
}

// Sessions_StartCapture begins recording an eval capture for sessionID.
// The capture file is written to <DataDir>/eval-captures/<sessionID>.jsonl.
// Idempotent: repeated calls for an active session are no-ops.
// (eval-harness-replay)
func (b *Bindings) Sessions_StartCapture(sessionID string) error {
	defer sentry.WrapBinding("Sessions_StartCapture")()
	return b.api.Sessions_StartCapture(b.ctx(), sessionID)
}

// Sessions_StopCapture finalizes and closes the eval capture for sessionID.
// No-op when no active capture exists. (eval-harness-replay)
func (b *Bindings) Sessions_StopCapture(sessionID string) error {
	defer sentry.WrapBinding("Sessions_StopCapture")()
	return b.api.Sessions_StopCapture(b.ctx(), sessionID)
}

// Sessions_ResumeMessage opens a continuation stream against the partial
// assistant row identified by sessionID + messageID. The row must have
// streaming_failed_at set and streaming_recoverable=true. Returns a
// ResumeMessageResult whose SubscriptionID can be drained via the same
// LLM stream-chunk / closed topics used for normal turns.
// (long-turn-resilience-01KR3PRS WP03 / p0-wiring-fixes-3TVMG0MX WP06)
func (b *Bindings) Sessions_ResumeMessage(sessionID, messageID string) (sessions.ResumeMessageResult, error) {
	return b.api.Sessions().ResumeMessage(b.ctx(), sessionID, messageID)
}

// ── llm ────────────────────────────────────────────────────────────────

func (b *Bindings) LLM_ListProviders() ([]llm.Provider, error) {
	defer sentry.WrapBinding("LLM_ListProviders")()
	return b.api.LLMConnector().ListProviders(b.ctx())
}

// LLM_ListCredentialKeys lists every key the configured provider profiles
// use, one row per distinct key, labelled by scope (local | user_sync | org
// | team) — provider-credentials-client-01PCCLI01 WP04, §7a H2. Read-only
// display metadata: never key bytes, never a keychain locator.
func (b *Bindings) LLM_ListCredentialKeys() ([]llm.CredentialKey, error) {
	defer sentry.WrapBinding("LLM_ListCredentialKeys")()
	provs, err := b.api.LLMConnector().ListProviders(b.ctx())
	if err != nil {
		return nil, err
	}
	return llm.CredentialKeys(provs), nil
}
func (b *Bindings) LLM_StartStream(profileID, sessionID, modelOverride string) (string, error) {
	defer sentry.WrapBinding("LLM_StartStream")()
	// Gating (fleet emergency lockdown) lives in API.StartLLMStream so the
	// served-mode HTTP transport in core/serve applies exactly the same
	// checks. See core/rpc/chat_gates.go.
	return StartLLMStream(b.ctx(), b.api, profileID, sessionID, modelOverride)
}
func (b *Bindings) LLM_StopStream(subID string) error {
	defer sentry.WrapBinding("LLM_StopStream")()
	return StopLLMStream(b.ctx(), b.api, subID)
}
func (b *Bindings) LLM_AddProvider(input llm.AddProviderInput) error {
	defer sentry.WrapBinding("LLM_AddProvider")()
	return b.api.LLMConnector().AddProvider(b.ctx(), input)
}
func (b *Bindings) LLM_RemoveProvider(id string) error {
	defer sentry.WrapBinding("LLM_RemoveProvider")()
	return b.api.LLMConnector().RemoveProvider(b.ctx(), id)
}
func (b *Bindings) LLM_UpdateProvider(input llm.AddProviderInput) error {
	defer sentry.WrapBinding("LLM_UpdateProvider")()
	return b.api.LLMConnector().UpdateProvider(b.ctx(), input)
}

// Diag_LogClientEvent appends a structured record from the frontend
// into the harness log file at ~/.kenaz/harness.log. Used by the
// frontend's eventLog.ts to give support engineers a single trail
// when debugging send/stream issues.
func (b *Bindings) Diag_LogClientEvent(level, message string, attrs map[string]any) {
	defer sentry.WrapBinding("Diag_LogClientEvent")()
	logging.LogClientEvent(level, message, attrs)
}

// Diag_LogPath returns the resolved log path so the settings UI can
// surface "logging to ~/.kenaz/harness.log" or the fallback reason.
func (b *Bindings) Diag_LogPath() string {
	defer sentry.WrapBinding("Diag_LogPath")()
	return logging.PathOrError()
}
func (b *Bindings) LLM_TestProvider(id string) (llm.TestResult, error) {
	defer sentry.WrapBinding("LLM_TestProvider")()
	return b.api.LLMConnector().TestProvider(b.ctx(), id)
}
func (b *Bindings) LLM_ListModels(kind, plaintextApiKey string) ([]llm.ModelInfo, error) {
	defer sentry.WrapBinding("LLM_ListModels")()
	return b.api.LLMConnector().ListModels(b.ctx(), kind, plaintextApiKey)
}

// LLM_ResolveConfirm is GONE. It was the binding for a confirm-each
// modal that had been retired: nothing published the
// `llm:tool-confirm-request` topic it documented, and the method behind
// it returned "confirm-each is retired" on every call. The real
// confirmation round trip is Confirm_Resolve and its siblings, below
// (confirm-each-enforcement-01PMAG05 WP02). Two similarly-named
// bindings, one of which cannot work, is exactly the ambiguity that let
// this feature look wired for a release cycle.

// LLM_UpdateProviderCredential writes a new plaintext API key for
// profileID to the OS keychain and zeroes the in-memory buffer before
// returning (credential-store-01KQ8TDD WP05 / FR-007). The frontend
// ONLY calls this when the user has typed a new key value — the
// "leave blank to keep current" flow is preserved.
func (b *Bindings) LLM_UpdateProviderCredential(profileID, plaintext string) error {
	defer sentry.WrapBinding("LLM_UpdateProviderCredential")()
	return b.api.LLMConnector().UpdateProviderCredential(b.ctx(), profileID, plaintext)
}

// LLM_GetAttachmentLimits returns the resolved per-provider attachment
// capability limits for the given provider kind + model. The frontend uses
// these to replace hard-coded byte caps in the attachment tray
// (multimodal-io-01KQ8TDF WP04 / FR-007).
func (b *Bindings) LLM_GetAttachmentLimits(provider, model string) (llm.AttachmentLimitsView, error) {
	defer sentry.WrapBinding("LLM_GetAttachmentLimits")()
	return b.api.LLMConnector().GetAttachmentLimits(b.ctx(), provider, model)
}

// LLM_TestAndRotateKey validates plaintextApiKey against the provider's
// /models endpoint and, on success, writes it to the keychain and emits
// a KindProviderKeyRotated audit event. source should be "inline-toast"
// or "manual". The plaintext is consumed and zeroed before returning.
// (provider-keychain-rotation-01KQ8TD9 WP04)
func (b *Bindings) LLM_TestAndRotateKey(profileID, plaintextApiKey, source string) (llm.RotationResult, error) {
	defer sentry.WrapBinding("LLM_TestAndRotateKey")()
	return b.api.LLMConnector().TestAndRotateKey(b.ctx(), profileID, plaintextApiKey, source)
}

// LLM_ResumeAfterKeyRotation drives a fresh kernel run for the paused
// chat turn identified by resumeToken (the profileID returned by
// TestAndRotateKey). Safe to call when no paused turn exists.
// (provider-keychain-rotation-01KQ8TD9 WP04)
func (b *Bindings) LLM_ResumeAfterKeyRotation(resumeToken string) error {
	defer sentry.WrapBinding("LLM_ResumeAfterKeyRotation")()
	return b.api.LLMConnector().ResumeAfterKeyRotation(b.ctx(), resumeToken)
}

// LLM_TestProviderKey validates a plaintext API key against the given provider
// kind and resource host without writing to the keychain. Used by the
// AddProvider form to show connection status before the user clicks Submit.
// The plaintext key is consumed and zeroed before returning.
// (azure-openai-adapter-01KQ8VMZ WP03)
func (b *Bindings) LLM_TestProviderKey(kind, host, plaintextKey string) (llm.ProviderKeyTestResult, error) {
	defer sentry.WrapBinding("LLM_TestProviderKey")()
	return b.api.LLMConnector().TestProviderKey(b.ctx(), kind, host, plaintextKey)
}

// LLM_ListCustomTemplates returns the built-in custom endpoint template
// summaries from the adapter's embedded registry. Returns an empty slice
// when the adapter is not registered (HARNESS_CUSTOM_OPENAI=0).
// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
func (b *Bindings) LLM_ListCustomTemplates() ([]llm.CustomTemplateSummary, error) {
	defer sentry.WrapBinding("LLM_ListCustomTemplates")()
	return b.api.LLMConnector().ListCustomTemplates(b.ctx())
}

// LLM_RecognizeTemplate looks up the best-matching template for rawURL
// via glob matching. Returns {matched:false} when no template matches.
// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
func (b *Bindings) LLM_RecognizeTemplate(rawURL string) (llm.RecognizeTemplateResult, error) {
	defer sentry.WrapBinding("LLM_RecognizeTemplate")()
	return b.api.LLMConnector().RecognizeTemplate(b.ctx(), rawURL)
}

// LLM_ProbeCustomEndpoint runs the three-step capability probe against a
// custom OpenAI-compatible endpoint. The plaintext API key is consumed and
// zeroed server-side before returning.
// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
func (b *Bindings) LLM_ProbeCustomEndpoint(in llm.ProbeCustomEndpointInput) (llm.ProbeCustomEndpointResult, error) {
	defer sentry.WrapBinding("LLM_ProbeCustomEndpoint")()
	return b.api.LLMConnector().ProbeCustomEndpoint(b.ctx(), in)
}

// ── Fallback chain CRUD (model-fallback-routing-01NDFSEX04 WP04) ─────────────

// LLM_ListFallbackChains returns all known fallback chain summaries.
func (b *Bindings) LLM_ListFallbackChains() ([]llm.FallbackChainSummary, error) {
	defer sentry.WrapBinding("LLM_ListFallbackChains")()
	return b.api.LLMConnector().ListFallbackChains(b.ctx())
}

// LLM_LoadChain returns the full chain definition for the given id.
func (b *Bindings) LLM_LoadChain(id string) (llm.FallbackChainView, error) {
	defer sentry.WrapBinding("LLM_LoadChain")()
	return b.api.LLMConnector().LoadChain(b.ctx(), id)
}

// LLM_SaveChain persists a chain (create or overwrite).
func (b *Bindings) LLM_SaveChain(chain llm.FallbackChainView) error {
	defer sentry.WrapBinding("LLM_SaveChain")()
	return b.api.LLMConnector().SaveChain(b.ctx(), chain)
}

// LLM_DeleteChain removes the chain with the given id from FSStore.
func (b *Bindings) LLM_DeleteChain(id string) error {
	defer sentry.WrapBinding("LLM_DeleteChain")()
	return b.api.LLMConnector().DeleteChain(b.ctx(), id)
}

// ── mcp ────────────────────────────────────────────────────────────────

func (b *Bindings) MCP_ListServers() ([]mcp.Server, error) {
	defer sentry.WrapBinding("MCP_ListServers")()
	return b.api.MCP().ListServers(b.ctx())
}
func (b *Bindings) MCP_StartStream(id string) (string, error) {
	defer sentry.WrapBinding("MCP_StartStream")()
	return b.api.MCP().StartStream(b.ctx(), id)
}
func (b *Bindings) MCP_StopStream(subID string) error {
	defer sentry.WrapBinding("MCP_StopStream")()
	return b.api.MCP().StopStream(b.ctx(), subID)
}

// MCP_TestRecipe runs a one-shot connection test against the recipe
// identified by recipeID (WP07 of mission mcp-server-install-01KQ8TDP).
// env and config override the recipe's stored values; both are nil-safe.
// The result is always non-nil; transport-level failures are reflected in
// TestResult.OK=false / TestResult.Error rather than the Go error return.
// The Go error return is set only for pre-flight failures (recipe not
// found, catalog not wired).
func (b *Bindings) MCP_TestRecipe(recipeID string, env map[string]string, config map[string]any) (coremcp.TestResult, error) {
	defer sentry.WrapBinding("MCP_TestRecipe")()
	return b.api.MCP().TestRecipe(b.ctx(), recipeID, env, config)
}

// MCP_ImportClaudeDesktopConfig is the user-facing RPC behind the
// "Paste config" tab of the Add-MCP-Server modal (mission
// mcp-server-install-01KQ8TDP, WP08). It accepts the verbatim
// clipboard JSON, runs the translator, and — when dryRun=false —
// writes per-entry artefacts under
// <DataDir>/mcp/recipes/_imports/<id>.{yaml,json}. dryRun=true is
// pure-read: the modal renders the report's per-entry rows before
// the user commits.
func (b *Bindings) MCP_ImportClaudeDesktopConfig(req mcp.ImportRequest) (mcp.ImportResponse, error) {
	defer sentry.WrapBinding("MCP_ImportClaudeDesktopConfig")()
	importer := b.api.MCPImport()
	if importer == nil {
		return mcp.ImportResponse{}, mcp.ErrImportNotConfigured
	}
	return importer.ImportClaudeDesktopConfig(b.ctx(), req)
}

// MCP_SaveCustomRecipe persists a user-authored recipe from the Custom
// tab of the Add-MCP-Server modal (mission mcp-connector-lifecycle-
// 01PMMC01, WP06). Validates the recipe (recipes.Recipe.Validate — the
// same rule every shipped recipe satisfies) and writes it through
// recipes.UserStore.Save. The saved recipe is visible to
// Tools_ListRecipes in the same process, without a restart, the instant
// this call returns (WP03's mcpUserRecipeSource reloads on every
// merged-catalog build).
func (b *Bindings) MCP_SaveCustomRecipe(req mcp.SaveCustomRecipeRequest) (recipes.Recipe, error) {
	defer sentry.WrapBinding("MCP_SaveCustomRecipe")()
	return b.api.MCP().SaveCustomRecipe(b.ctx(), req)
}

// MCP_SetToolPolicy upserts a permission rule for (server, tool) into
// the static permission source (<DataDir>/mcp_servers.json) — the
// writer trust-surfaces-that-fire-01PMZ202 WP24 (finding CHAT-05) adds
// so a "confirm each use" policy is producible from a shipped surface
// instead of only by hand-editing a JSON file. policy is one of
// "auto_allow" | "confirm_each" | "deny"; tool may be "*" for a
// whole-server rule. The static resolver is read once at chassis boot,
// so this takes effect starting with the next restart, not the running
// session.
func (b *Bindings) MCP_SetToolPolicy(server, tool, policy, reason string) error {
	defer sentry.WrapBinding("MCP_SetToolPolicy")()
	return b.api.MCP().SetToolPolicy(b.ctx(), server, tool, policy, reason)
}

// MCP_ListToolPolicies returns every rule currently persisted in the
// static permission source, for the Tools view to render current
// policy state.
func (b *Bindings) MCP_ListToolPolicies() ([]toolloop.StaticRule, error) {
	defer sentry.WrapBinding("MCP_ListToolPolicies")()
	return b.api.MCP().ListToolPolicies(b.ctx())
}

// MCP_HealthSnapshot returns the current health status for every installed
// MCP recipe as a map of recipe-id → HealthEntry.
// (mcp-server-health-ui-01KQ8TD6 WP01)
func (b *Bindings) MCP_HealthSnapshot() (map[string]mcp.HealthEntry, error) {
	defer sentry.WrapBinding("MCP_HealthSnapshot")()
	return b.api.MCP().HealthSnapshot(b.ctx())
}

// MCP_SubscribeHealthChanges registers a broker subscription for
// mcp:health-changed events. Returns a subscription id for use with
// MCP_StopStream.
// (mcp-server-health-ui-01KQ8TD6 WP02)
func (b *Bindings) MCP_SubscribeHealthChanges() (string, error) {
	defer sentry.WrapBinding("MCP_SubscribeHealthChanges")()
	return b.api.MCP().SubscribeHealthChanges(b.ctx())
}

// ── a2a ────────────────────────────────────────────────────────────────

func (b *Bindings) A2A_ListCards() ([]a2a.Card, error) {
	defer sentry.WrapBinding("A2A_ListCards")()
	return b.api.A2A().ListCards(b.ctx())
}
func (b *Bindings) A2A_StartStream() (string, error) {
	defer sentry.WrapBinding("A2A_StartStream")()
	return b.api.A2A().StartStream(b.ctx())
}
func (b *Bindings) A2A_StopStream(subID string) error {
	defer sentry.WrapBinding("A2A_StopStream")()
	return b.api.A2A().StopStream(b.ctx(), subID)
}

// ── workflow ───────────────────────────────────────────────────────────

func (b *Bindings) Workflow_ListJobs() ([]workflow.Job, error) {
	defer sentry.WrapBinding("Workflow_ListJobs")()
	return b.api.Workflow().ListJobs(b.ctx())
}
func (b *Bindings) Workflow_StartStream() (string, error) {
	defer sentry.WrapBinding("Workflow_StartStream")()
	return b.api.Workflow().StartStream(b.ctx())
}
func (b *Bindings) Workflow_StopStream(subID string) error {
	defer sentry.WrapBinding("Workflow_StopStream")()
	return b.api.Workflow().StopStream(b.ctx(), subID)
}

// ── trust ──────────────────────────────────────────────────────────────

func (b *Bindings) Trust_ListSecretReferences() ([]trust.SecretReference, error) {
	defer sentry.WrapBinding("Trust_ListSecretReferences")()
	return b.api.Trust().ListSecretReferences(b.ctx())
}
func (b *Bindings) Trust_GetSecretReference(id string) (trust.SecretReference, error) {
	defer sentry.WrapBinding("Trust_GetSecretReference")()
	return b.api.Trust().GetSecretReference(b.ctx(), id)
}

// ── context ────────────────────────────────────────────────────────────

func (b *Bindings) Context_List() ([]contextview.ContextEntry, error) {
	defer sentry.WrapBinding("Context_List")()
	return b.api.Context().List(b.ctx())
}
func (b *Bindings) Context_StartStream() (string, error) {
	defer sentry.WrapBinding("Context_StartStream")()
	return b.api.Context().StartStream(b.ctx())
}
func (b *Bindings) Context_StopStream(subID string) error {
	defer sentry.WrapBinding("Context_StopStream")()
	return b.api.Context().StopStream(b.ctx(), subID)
}

// ── contexts (library content pool — WP01) ────────────────────────────

func (b *Bindings) Contexts_List() (contextsview.Node, error) {
	defer sentry.WrapBinding("Contexts_List")()
	return b.api.Contexts().List(b.ctx())
}
func (b *Bindings) Contexts_ListAll() (contextsview.Node, error) {
	defer sentry.WrapBinding("Contexts_ListAll")()
	return b.api.Contexts().ListAll(b.ctx())
}
func (b *Bindings) Contexts_Get(path string) (string, error) {
	defer sentry.WrapBinding("Contexts_Get")()
	return b.api.Contexts().Get(b.ctx(), path)
}
func (b *Bindings) Contexts_Save(path, content string) error {
	defer sentry.WrapBinding("Contexts_Save")()
	return b.api.Contexts().Save(b.ctx(), path, content)
}
func (b *Bindings) Contexts_CreateFolder(path string) error {
	defer sentry.WrapBinding("Contexts_CreateFolder")()
	return b.api.Contexts().CreateFolder(b.ctx(), path)
}
func (b *Bindings) Contexts_Rename(oldPath, newPath string) error {
	defer sentry.WrapBinding("Contexts_Rename")()
	return b.api.Contexts().Rename(b.ctx(), oldPath, newPath)
}
func (b *Bindings) Contexts_Delete(path string) error {
	defer sentry.WrapBinding("Contexts_Delete")()
	return b.api.Contexts().Delete(b.ctx(), path)
}
func (b *Bindings) Contexts_RecentlyApplied(limit int) ([]string, error) {
	defer sentry.WrapBinding("Contexts_RecentlyApplied")()
	return b.api.Contexts().RecentlyApplied(b.ctx(), limit)
}
func (b *Bindings) Contexts_RootPath() (string, error) {
	defer sentry.WrapBinding("Contexts_RootPath")()
	return b.api.Contexts().RootPath(b.ctx())
}

// Contexts_ContextPublish publishes a local context entry to the fleet
// context graph. Requires the ContextGraphSyncer to be wired (via
// API.WithSyncer) and CapSharedTeamGraph capability.
// (fleet-context-graph-sync-01NDFSEX17 WP06)
func (b *Bindings) Contexts_ContextPublish(req contextsview.ContextPublishRequest) (contextsview.ContextPublishResult, error) {
	defer sentry.WrapBinding("Contexts_ContextPublish")()
	return b.api.Contexts().Context_Publish(b.ctx(), req)
}

// Contexts_ContextShareStates returns where this device last shared each of
// the given local context node ids (kenaz-fleet spec 018 H-1).
func (b *Bindings) Contexts_ContextShareStates(nodeIDs []string) ([]contextsview.ContextShareStateView, error) {
	defer sentry.WrapBinding("Contexts_ContextShareStates")()
	return b.api.Contexts().Context_ShareStates(b.ctx(), nodeIDs)
}

// Contexts_ContextPromote elevates a team_shared context entry to org_shared
// on the fleet server. Requires CapSharedTeamGraph.
// (fleet-context-graph-sync-01NDFSEX17 WP06)
func (b *Bindings) Contexts_ContextPromote(nodeID string) (contextsview.ContextPromoteResult, error) {
	defer sentry.WrapBinding("Contexts_ContextPromote")()
	return b.api.Contexts().Context_Promote(b.ctx(), nodeID)
}

// Contexts_ContextSyncStatus returns a snapshot of the fleet context-graph
// syncer state: cursor, last pull time, error strings, pull count, and team
// cap flag. Always returns a non-error result.
// (fleet-context-graph-sync-01NDFSEX17 WP06)
func (b *Bindings) Contexts_ContextSyncStatus() (contextsview.ContextSyncStatusView, error) {
	defer sentry.WrapBinding("Contexts_ContextSyncStatus")()
	return b.api.Contexts().Context_SyncStatus(b.ctx())
}

// Contexts_ContextSearch runs a server-side search over the caller's visible
// context graph (title+body match in v0). teamID is optional; limit <= 0 lets
// the server pick a default. Returns an empty result when fleet is disabled /
// unentitled. (harness-fleet-sync-activation-01NSYNC01 gap #5)
func (b *Bindings) Contexts_ContextSearch(query, teamID string, limit int) ([]contextsview.ContextSearchHitView, error) {
	defer sentry.WrapBinding("Contexts_ContextSearch")()
	return b.api.Contexts().Context_Search(b.ctx(), query, teamID, limit)
}

// Contexts_ContextExport streams the caller's visible context graph as NDJSON
// ("jsonl", default) or a gzipped tarball ("tarball"). teamID optionally
// narrows to a single team. The payload is base64-encoded in the view.
// (harness-fleet-sync-activation-01NSYNC01 gap #5)
func (b *Bindings) Contexts_ContextExport(teamID, format string) (contextsview.ContextExportView, error) {
	defer sentry.WrapBinding("Contexts_ContextExport")()
	return b.api.Contexts().Context_Export(b.ctx(), teamID, format)
}

// Contexts_AttachModule creates a context-module attachment for the given
// directory. scopeKind is one of "global", "project", "session"; scopeID is
// the project or session id (empty for global); dirPath is the library-
// relative path of a module directory (containing context.md / agents.md).
//
// The returned ModuleAttachment contains the resolved content (root file +
// always:-listed files) and is persisted as a context_attachments row so
// it participates in the existing global→project→session injection order.
// On-demand files in the module are available via kenaz__read_context_file.
//
// (unified-context-artifacts-01NCTXU01)
func (b *Bindings) Contexts_AttachModule(scopeKind, scopeID, dirPath string) (contextsview.ModuleAttachment, error) {
	defer sentry.WrapBinding("Contexts_AttachModule")()
	return b.api.Contexts().AttachModule(b.ctx(), scopeKind, scopeID, dirPath)
}

// ── bundle ─────────────────────────────────────────────────────────────

func (b *Bindings) Bundle_List() ([]bundle.Bundle, error) {
	defer sentry.WrapBinding("Bundle_List")()
	return b.api.Bundle().List(b.ctx())
}
func (b *Bindings) Bundle_Get(id string) (bundle.Bundle, error) {
	defer sentry.WrapBinding("Bundle_Get")()
	return b.api.Bundle().Get(b.ctx(), id)
}
func (b *Bindings) Bundle_Install(req bundle.InstallRequest) (bundle.Bundle, error) {
	defer sentry.WrapBinding("Bundle_Install")()
	return b.api.Bundle().Install(b.ctx(), req)
}
func (b *Bindings) Bundle_Remove(id string) error {
	defer sentry.WrapBinding("Bundle_Remove")()
	return b.api.Bundle().Remove(b.ctx(), id)
}

// ── trust anchors (bundle-download-and-verify-01PMZ909 UNIT-3) ──────────

func (b *Bindings) Trust_ListAnchors() ([]trustanchor.Anchor, error) {
	defer sentry.WrapBinding("Trust_ListAnchors")()
	return b.api.TrustAnchors().ListAnchors(b.ctx())
}
func (b *Bindings) Trust_InstallAnchor(req trustanchor.InstallAnchorRequest) (trustanchor.Anchor, error) {
	defer sentry.WrapBinding("Trust_InstallAnchor")()
	return b.api.TrustAnchors().InstallAnchor(b.ctx(), req)
}

// ── policy ─────────────────────────────────────────────────────────────

func (b *Bindings) Policy_Explain(input map[string]any) (policy.Denial, error) {
	defer sentry.WrapBinding("Policy_Explain")()
	return b.api.Policy().Explain(b.ctx(), input)
}
func (b *Bindings) Policy_StartStream() (string, error) {
	defer sentry.WrapBinding("Policy_StartStream")()
	return b.api.Policy().StartStream(b.ctx())
}
func (b *Bindings) Policy_StopStream(subID string) error {
	defer sentry.WrapBinding("Policy_StopStream")()
	return b.api.Policy().StopStream(b.ctx(), subID)
}

// ── cedar policy panel (cedar-credential-policy-01KQ8TDE, WP02) ────────

// CedarPolicy_ListPolicies returns the per-file parse status for every
// .cedar source the engine has loaded. The frontend's Policy panel
// renders this list on mount and after a successful reload.
func (b *Bindings) CedarPolicy_ListPolicies() ([]cedarpolicyview.PolicyFile, error) {
	defer sentry.WrapBinding("CedarPolicy_ListPolicies")()
	return b.api.CedarPolicy().ListPolicies(b.ctx())
}

// CedarPolicy_ReloadPolicies re-walks <DataDir>/policy/ and rebuilds
// the active policy bundle. Per-file parse failures are reported via
// the next CedarPolicy_ListPolicies call; errors do not abort reload.
func (b *Bindings) CedarPolicy_ReloadPolicies() error {
	defer sentry.WrapBinding("CedarPolicy_ReloadPolicies")()
	return b.api.CedarPolicy().ReloadPolicies(b.ctx())
}

// CedarPolicy_RecentDecisions returns up to limit most-recent gate
// decisions, newest first. Used by the audit panel.
func (b *Bindings) CedarPolicy_RecentDecisions(limit int) ([]cedarpolicyview.Decision, error) {
	defer sentry.WrapBinding("CedarPolicy_RecentDecisions")()
	return b.api.CedarPolicy().RecentDecisions(b.ctx(), limit)
}

// ── permissions (cedar-credential-policy-01KQ8TDE, WP02) ───────────────

// Permissions_Resolve routes a modal decision (allow_once / allow_always
// / deny) back into the cedar prompt registry. requestID came in on one
// of the four `<family>:permission-pending` broker topics.
func (b *Bindings) Permissions_Resolve(requestID string, decision string) error {
	defer sentry.WrapBinding("Permissions_Resolve")()
	return b.api.Permissions().Resolve(b.ctx(), requestID, permissionsview.Decision(decision))
}

// Permissions_Extend restarts a pending prompt's timeout and returns the
// new deadline (RFC 3339). Backs the permission modal's "I need more
// time" control (WCAG 2.2 SC 2.2.1 Timing Adjustable).
func (b *Bindings) Permissions_Extend(requestID string) (string, error) {
	defer sentry.WrapBinding("Permissions_Extend")()
	return b.api.Permissions().Extend(b.ctx(), requestID)
}

// Permissions_ListGrants enumerates accumulated grants — both persisted
// `<family>_allow_*.cedar` files in <DataDir>/policy/ and the per-process
// transient (Allow-once) cache. When family is non-empty ("bash" / "fs"
// / "cred" / "tool") only grants of that family are returned; empty
// string returns all four families.
func (b *Bindings) Permissions_ListGrants(family string) ([]permissionsview.Grant, error) {
	defer sentry.WrapBinding("Permissions_ListGrants")()
	return b.api.Permissions().ListGrants(b.ctx(), family)
}

// Permissions_RevokeGrant removes a grant. Persisted grants delete the
// underlying .cedar file and trigger an engine reload; transient grants
// drop the in-memory cache entry.
func (b *Bindings) Permissions_RevokeGrant(grantID string) error {
	defer sentry.WrapBinding("Permissions_RevokeGrant")()
	return b.api.Permissions().RevokeGrant(b.ctx(), grantID)
}

// Permissions_ListPending returns in-flight pending prompts, flattened
// through FlattenPendingRequest — the SAME projection the live
// `<family>:permission-pending` topic uses (FR-005: one projection
// function). The four permission modals call this on mount to
// reconcile their queue against the server's parked set after an app
// start / hot reload / WS reconnect (consent-surfaces-truth-01PMTR01
// WP03 / dead-code-audit finding A11 — this binding had zero callers
// until this WP, so a prompt lost across a reload never returned: the
// turn hung until the registry's 5-minute timeout fail-closed denied it).
func (b *Bindings) Permissions_ListPending() ([]FlatPermissionRequest, error) {
	defer sentry.WrapBinding("Permissions_ListPending")()
	pending, err := b.api.Permissions().ListPending(b.ctx())
	if err != nil {
		return nil, err
	}
	out := make([]FlatPermissionRequest, 0, len(pending))
	for _, p := range pending {
		out = append(out, FlattenPendingRequest(p))
	}
	return out, nil
}

// ── audit ──────────────────────────────────────────────────────────────

func (b *Bindings) Audit_ListEntries(filter audit.Filter) ([]audit.Entry, error) {
	defer sentry.WrapBinding("Audit_ListEntries")()
	return b.api.Audit().ListEntries(b.ctx(), filter)
}
func (b *Bindings) Audit_VerifyEntry(id string) (bool, error) {
	defer sentry.WrapBinding("Audit_VerifyEntry")()
	return b.api.Audit().VerifyEntry(b.ctx(), id)
}
func (b *Bindings) Audit_VerifyChain(fromID, toID string) (audit.VerifyChainResult, error) {
	defer sentry.WrapBinding("Audit_VerifyChain")()
	return b.api.Audit().VerifyChain(b.ctx(), fromID, toID)
}
func (b *Bindings) Audit_Filter(query eventlog.FilterQuery) ([]audit.Entry, error) {
	defer sentry.WrapBinding("Audit_Filter")()
	return b.api.Audit().Filter(b.ctx(), query)
}
func (b *Bindings) Audit_ListSavedQueries() ([]eventlog.SavedQuery, error) {
	defer sentry.WrapBinding("Audit_ListSavedQueries")()
	return b.api.Audit().ListSavedQueries(b.ctx())
}
func (b *Bindings) Audit_SaveQuery(q eventlog.SavedQuery) error {
	defer sentry.WrapBinding("Audit_SaveQuery")()
	return b.api.Audit().SaveQuery(b.ctx(), q)
}
func (b *Bindings) Audit_DeleteQuery(id string) error {
	defer sentry.WrapBinding("Audit_DeleteQuery")()
	return b.api.Audit().DeleteQuery(b.ctx(), id)
}
func (b *Bindings) Audit_Export(opts eventlog.ExportOptions) (string, error) {
	defer sentry.WrapBinding("Audit_Export")()
	return b.api.Audit().Export(b.ctx(), opts)
}
func (b *Bindings) Audit_BulkPurge(eventIDs []string) error {
	defer sentry.WrapBinding("Audit_BulkPurge")()
	return b.api.Audit().BulkPurge(b.ctx(), eventIDs)
}
func (b *Bindings) Audit_StartStream(filter audit.Filter) (string, error) {
	defer sentry.WrapBinding("Audit_StartStream")()
	return b.api.Audit().StartStream(b.ctx(), filter)
}
func (b *Bindings) Audit_StopStream(subID string) error {
	defer sentry.WrapBinding("Audit_StopStream")()
	return b.api.Audit().StopStream(b.ctx(), subID)
}

// ── logs (mission 01NLOGS01 WP04) ─────────────────────────────────────

// Logs_Tail returns up to filter.Limit rows from the in-memory runtime
// log ring buffer, newest first. Rows are redacted (no API keys or
// bearer tokens). The frontend's Logs tab uses this for follow-tail.
func (b *Bindings) Logs_Tail(filter logsview.Filter) ([]logsview.Row, error) {
	defer sentry.WrapBinding("Logs_Tail")()
	return b.api.Logs().Tail(b.ctx(), filter)
}

// ── settings ───────────────────────────────────────────────────────────

func (b *Bindings) Settings_Get() (settings.Settings, error) {
	defer sentry.WrapBinding("Settings_Get")()
	return b.api.Settings().Get(b.ctx())
}
func (b *Bindings) Settings_Set(s settings.Settings) error {
	defer sentry.WrapBinding("Settings_Set")()
	if err := b.api.Settings().Set(b.ctx(), s); err != nil {
		return err
	}
	// controls-and-readouts-that-tell-the-truth-01PMZ808 WP07 (AC-017): a
	// live settings save must be able to change the running poller's
	// interval/channel or stop it entirely without an app restart.
	b.api.ReconfigureUpdatePoll(b.ctx())
	return nil
}

// Settings_GetMemory exposes the long-term-memory opt-in independently
// of the full settings round-trip. The frontend toggle reads / writes
// this so the privacy default (off) stays the cheap path.
func (b *Bindings) Settings_GetMemory() (bool, error) {
	defer sentry.WrapBinding("Settings_GetMemory")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadMemory()
}

func (b *Bindings) Settings_SetMemory(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetMemory")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveMemory(enabled)
}

// Settings_GetWebSearch exposes the local-first web-search built-in
// opt-in flag (default false). Surfaced as a toggle row in the Tools
// panel; toolloop reads this on every Run boundary so toggling takes
// effect on the next chat.
func (b *Bindings) Settings_GetWebSearch() (bool, error) {
	defer sentry.WrapBinding("Settings_GetWebSearch")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadWebSearch()
}

// Settings_SetWebSearch persists the web-search built-in opt-in flag.
func (b *Bindings) Settings_SetWebSearch(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetWebSearch")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveWebSearch(enabled)
}

// Settings_GetWebFetchEnabled exposes the kenaz__web_fetch built-in
// opt-in flag (default false). Surfaced as a toggle row in the Tools
// panel; toolloop reads this on every Run boundary so toggling takes
// effect on the next chat.
func (b *Bindings) Settings_GetWebFetchEnabled() (bool, error) {
	defer sentry.WrapBinding("Settings_GetWebFetchEnabled")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadWebFetchEnabled()
}

// Settings_SetWebFetchEnabled persists the kenaz__web_fetch built-in opt-in flag.
func (b *Bindings) Settings_SetWebFetchEnabled(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetWebFetchEnabled")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveWebFetchEnabled(enabled)
}

// Settings_GetBash exposes the local-first bash built-in opt-in flag
// (default false). The bash tool is also gated by the per-command
// allowlist regardless of this toggle.
func (b *Bindings) Settings_GetBash() (bool, error) {
	defer sentry.WrapBinding("Settings_GetBash")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadBash()
}

// Settings_SetBash persists the bash built-in opt-in flag.
func (b *Bindings) Settings_SetBash(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetBash")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveBash(enabled)
}

// Settings_GetSaveArtifactEnabled exposes the kenaz__save_artifact
// built-in opt-in flag. Default true (on) — saving deliverables is a
// low-risk primitive that should work on a fresh install. Surfaced as a
// toggle row in the Tools panel; toolloop reads this on every Run
// boundary so toggling takes effect on the next chat.
func (b *Bindings) Settings_GetSaveArtifactEnabled() (bool, error) {
	defer sentry.WrapBinding("Settings_GetSaveArtifactEnabled")()
	if b.storeFn == nil {
		return true, nil
	}
	return b.storeFn().LoadSaveArtifactEnabled()
}

// Settings_SetSaveArtifactEnabled persists the save_artifact built-in
// opt-in flag.
func (b *Bindings) Settings_SetSaveArtifactEnabled(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetSaveArtifactEnabled")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveSaveArtifactEnabled(enabled)
}

// Settings_GetFSRequestAccessEnabled exposes the
// kenaz__request_filesystem_access built-in opt-in flag (default true).
// The toolloop EnabledFilter reads this on every Run boundary so toggling
// takes effect on the next chat.
func (b *Bindings) Settings_GetFSRequestAccessEnabled() (bool, error) {
	defer sentry.WrapBinding("Settings_GetFSRequestAccessEnabled")()
	if b.storeFn == nil {
		return true, nil
	}
	return b.storeFn().LoadFSRequestAccessEnabled()
}

// Settings_SetFSRequestAccessEnabled persists the
// request_filesystem_access built-in opt-in flag.
func (b *Bindings) Settings_SetFSRequestAccessEnabled(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetFSRequestAccessEnabled")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveFSRequestAccessEnabled(enabled)
}

// ── Builtin filesystem tool dials (builtin-filesystem-tools-01KR3N4P) ────
//
// Settings_GetFSReadEnabled exposes the read-family builtin filesystem
// tool opt-in (default false — tools off until the user enables them from
// the Tools panel). The toolloop's EnabledFilter consults this on every
// Run boundary so a toggle takes effect on the next chat turn.
func (b *Bindings) Settings_GetFSReadEnabled() (bool, error) {
	defer sentry.WrapBinding("Settings_GetFSReadEnabled")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadFSReadEnabled()
}

// Settings_SetFSReadEnabled persists the read-family filesystem tool opt-in.
func (b *Bindings) Settings_SetFSReadEnabled(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetFSReadEnabled")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveFSReadEnabled(enabled)
}

// Settings_GetFSWriteEnabled exposes the write-family builtin filesystem
// tool opt-in (default false — write tools off until the user enables them).
func (b *Bindings) Settings_GetFSWriteEnabled() (bool, error) {
	defer sentry.WrapBinding("Settings_GetFSWriteEnabled")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadFSWriteEnabled()
}

// Settings_SetFSWriteEnabled persists the write-family filesystem tool opt-in.
func (b *Bindings) Settings_SetFSWriteEnabled(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetFSWriteEnabled")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveFSWriteEnabled(enabled)
}

// ── Todo tool dial (builtin-tools-search-and-elicitation-01KZNP3D WP07) ──

// Settings_GetTodoEnabled exposes the kenaz__todo_write builtin opt-in
// (default false — tool off until the user enables it from the Tools panel).
// The toolloop's EnabledFilter consults this on every Run boundary so a
// toggle takes effect on the next chat turn.
func (b *Bindings) Settings_GetTodoEnabled() (bool, error) {
	defer sentry.WrapBinding("Settings_GetTodoEnabled")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadTodoEnabled()
}

// Settings_SetTodoEnabled persists the kenaz__todo_write opt-in flag.
func (b *Bindings) Settings_SetTodoEnabled(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetTodoEnabled")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveTodoEnabled(enabled)
}

// Settings_GetMaxAgentTurns exposes the chat-graph LoopNode iteration
// cap (default DefaultMaxAgentTurns = 25). The chassis (chat runner)
// reads the effective value on every chat run start so the dial takes
// effect on the next user turn. The wire returns the persisted raw
// value: zero on the wire means "use the spec default" — frontend
// callers can render the placeholder accordingly.
func (b *Bindings) Settings_GetMaxAgentTurns() (int, error) {
	defer sentry.WrapBinding("Settings_GetMaxAgentTurns")()
	if b.storeFn == nil {
		return 0, nil
	}
	return b.storeFn().LoadMaxAgentTurns()
}

// Settings_SetMaxAgentTurns persists the chat-graph LoopNode
// iteration cap. Zero clears the override (resets to the spec
// default); negatives are normalised to zero by the store.
func (b *Bindings) Settings_SetMaxAgentTurns(turns int) error {
	defer sentry.WrapBinding("Settings_SetMaxAgentTurns")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveMaxAgentTurns(turns)
}

// Settings_GetMonthlyCostNotifyUSD returns the per-month spend
// notification threshold dial (token-cost-telemetry-01KQ8TD7 WP06).
// Zero (the default) means the scheduler is disabled — the frontend
// renders the placeholder accordingly.
func (b *Bindings) Settings_GetMonthlyCostNotifyUSD() (float64, error) {
	defer sentry.WrapBinding("Settings_GetMonthlyCostNotifyUSD")()
	if b.storeFn == nil {
		return 0, nil
	}
	return b.storeFn().LoadMonthlyCostNotifyUSD()
}

// Settings_SetMonthlyCostNotifyUSD persists the per-month spend
// notification threshold dial. Zero disables the scheduler;
// negatives are normalised to zero; values above the documented cap
// (settings.MaxMonthlyCostNotifyUSD = $10,000) are rejected with the
// typed ErrInvalidMonthlyCostNotifyUSD so the UI can render specific
// copy.
func (b *Bindings) Settings_SetMonthlyCostNotifyUSD(usd float64) error {
	defer sentry.WrapBinding("Settings_SetMonthlyCostNotifyUSD")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveMonthlyCostNotifyUSD(usd)
}

// ── WP08 permission dials ──────────────────────────────────────────

// Settings_GetPermissionMode returns the global permission posture.
// Default "normal" when unset.
func (b *Bindings) Settings_GetPermissionMode() (string, error) {
	defer sentry.WrapBinding("Settings_GetPermissionMode")()
	if b.storeFn == nil {
		return "normal", nil
	}
	return b.storeFn().LoadPermissionMode()
}

// Settings_SetPermissionMode persists the global permission posture.
// Valid values: "strict", "normal", "permissive". Switching to
// "permissive" is gated by a confirm dialog on the frontend side.
func (b *Bindings) Settings_SetPermissionMode(mode string) error {
	defer sentry.WrapBinding("Settings_SetPermissionMode")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SavePermissionMode(mode)
}

// Settings_GetPermissionCacheDangerousOps returns the dangerous-ops
// override flag (default false).
func (b *Bindings) Settings_GetPermissionCacheDangerousOps() (bool, error) {
	defer sentry.WrapBinding("Settings_GetPermissionCacheDangerousOps")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadPermissionCacheDangerousOps()
}

// Settings_SetPermissionCacheDangerousOps persists the dangerous-ops
// override flag. Enabling requires a confirm dialog on the frontend.
func (b *Bindings) Settings_SetPermissionCacheDangerousOps(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetPermissionCacheDangerousOps")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SavePermissionCacheDangerousOps(enabled)
}

// Settings_GetBashAllowlistMigrated returns the WP10 migration
// marker. The UI reads this to suppress the one-time migration toast
// after WP10's first-boot migration has run.
func (b *Bindings) Settings_GetBashAllowlistMigrated() (bool, error) {
	defer sentry.WrapBinding("Settings_GetBashAllowlistMigrated")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadBashAllowlistMigrated()
}

// Settings_SetBashAllowlistMigrated marks the WP10 migration as done.
func (b *Bindings) Settings_SetBashAllowlistMigrated(migrated bool) error {
	defer sentry.WrapBinding("Settings_SetBashAllowlistMigrated")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveBashAllowlistMigrated(migrated)
}

// Settings_GetPermissionsMigrationToastShown returns the one-time toast
// shown marker.
func (b *Bindings) Settings_GetPermissionsMigrationToastShown() (bool, error) {
	defer sentry.WrapBinding("Settings_GetPermissionsMigrationToastShown")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadPermissionsMigrationToastShown()
}

// Settings_SetPermissionsMigrationToastShown marks the migration toast
// as having been shown so it never appears again.
func (b *Bindings) Settings_SetPermissionsMigrationToastShown(shown bool) error {
	defer sentry.WrapBinding("Settings_SetPermissionsMigrationToastShown")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SavePermissionsMigrationToastShown(shown)
}

// Settings_GetPolicyDefault reports the host policy default (launch spec
// L09): "starter", "legacy" (an install that predates the starter policy
// and has not accepted it) or "workbench" (served mode, VM-bounded), and
// whether the first-run notice was answered.
func (b *Bindings) Settings_GetPolicyDefault() (PolicyDefaultView, error) {
	defer sentry.WrapBinding("Settings_GetPolicyDefault")()
	return b.policyDefault().View()
}

// Settings_SetPolicyDefault switches the host policy default to "starter"
// or "legacy". It applies to the next request. Refused in served mode.
func (b *Bindings) Settings_SetPolicyDefault(mode string) error {
	defer sentry.WrapBinding("Settings_SetPolicyDefault")()
	return b.policyDefault().Set(mode)
}

// Settings_DismissPolicyDefaultNotice records that the first-run policy
// notice was dismissed without changing the default.
func (b *Bindings) Settings_DismissPolicyDefaultNotice() error {
	defer sentry.WrapBinding("Settings_DismissPolicyDefaultNotice")()
	return b.policyDefault().MarkNoticeSeen()
}

// Settings_GetCedarStrictCredentialMode exposes the WP05
// credential-gate strictness dial (default false / lenient). When
// false, NotApplicable Cedar outcomes allow credential access. When
// true (strict), NotApplicable for non-mcp_spawn purposes is treated
// as deny — the credstore becomes fail-closed for unmatched patterns.
// The UI dial for this setting is a Settings-panel follow-up; the
// binding is wired now so the frontend can surface it without a
// re-deploy.
func (b *Bindings) Settings_GetCedarStrictCredentialMode() (bool, error) {
	defer sentry.WrapBinding("Settings_GetCedarStrictCredentialMode")()
	if b.storeFn == nil {
		return false, nil
	}
	return b.storeFn().LoadCedarStrictCredentialMode()
}

// Settings_SetCedarStrictCredentialMode persists the credential-gate
// strictness flag. The credstore.Store reads this via its StrictMode
// callback on every Use call; changes take effect on the next
// credential use without restarting the harness.
func (b *Bindings) Settings_SetCedarStrictCredentialMode(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetCedarStrictCredentialMode")()
	if b.storeFn == nil {
		return nil
	}
	return b.storeFn().SaveCedarStrictCredentialMode(enabled)
}

// Settings_GetShortcuts returns the full user-override keyboard shortcut
// map. Missing settings file returns an empty map (no error).
// (keyboard-shortcuts-settings-01KQ8TDR plan §2.7)
func (b *Bindings) Settings_GetShortcuts() (map[string]string, error) {
	defer sentry.WrapBinding("Settings_GetShortcuts")()
	if b.storeFn == nil {
		return map[string]string{}, nil
	}
	store := b.storeFn()
	if ss, ok := store.(interface {
		LoadShortcuts() (map[string]string, error)
	}); ok {
		return ss.LoadShortcuts()
	}
	// Fallback: full Settings round-trip.
	s, err := store.LoadAll()
	if err != nil {
		return nil, err
	}
	if s.KeyboardShortcuts == nil {
		return map[string]string{}, nil
	}
	return s.KeyboardShortcuts, nil
}

// Settings_SetShortcut persists a single shortcut override. An empty
// binding value clears the override for that id (resets to registry
// default).
//
// Rival door (consent-surfaces-truth-01PMTR01 WP04 / dead-code-audit
// B6): the live save path is KeyboardShortcuts.vue's full-settings
// round trip (client.settings.get/.set); this binding had zero
// frontend callers — the same "a binding with no client reader" shape
// WP03's check-listpending-coverage.sh gates for *_ListPending
// bindings specifically, applied here to a different binding family.
// The frontend-side callers (PermissionsClient.getShortcuts/
// setShortcut/setShortcuts, their Wails adapters, and their fakes)
// were deleted in this WP; this Go binding is held rather than deleted
// because an out-of-repo caller (fleet control plane, Remote Control,
// or any external WS client dispatching by string) cannot be ruled out
// from inside this repo (spec §7). This docstring no longer claims an
// audit emit — it never happened; see KindShortcutOverridden's
// deletion in the same commit.
func (b *Bindings) Settings_SetShortcut(id, binding string) error {
	defer sentry.WrapBinding("Settings_SetShortcut")()
	if b.storeFn == nil {
		return nil
	}
	store := b.storeFn()
	if ss, ok := store.(interface {
		LoadShortcuts() (map[string]string, error)
		SaveShortcuts(map[string]string) error
	}); ok {
		m, err := ss.LoadShortcuts()
		if err != nil {
			return err
		}
		m[id] = binding
		return ss.SaveShortcuts(m)
	}
	// Fallback: full round-trip.
	return settings.Update(store, func(s *settings.Settings) error {
		if s.KeyboardShortcuts == nil {
			s.KeyboardShortcuts = make(map[string]string)
		}
		s.KeyboardShortcuts[id] = binding
		return nil
	})
}

// Settings_SetShortcuts atomically replaces the full keyboard shortcut
// overrides map.
//
// Unreached rival door — see Settings_SetShortcut's doc comment above
// for the full account. No audit event is emitted; the claim that one
// was has been removed along with KindShortcutOverridden
// (consent-surfaces-truth-01PMTR01 WP04).
func (b *Bindings) Settings_SetShortcuts(m map[string]string) error {
	defer sentry.WrapBinding("Settings_SetShortcuts")()
	if b.storeFn == nil {
		return nil
	}
	store := b.storeFn()
	if ss, ok := store.(interface {
		SaveShortcuts(map[string]string) error
	}); ok {
		return ss.SaveShortcuts(m)
	}
	// Fallback: full round-trip.
	return settings.Update(store, func(s *settings.Settings) error {
		s.KeyboardShortcuts = m
		return nil
	})
}

// Settings_GetMCPAutoRestart returns whether MCP servers should auto-restart
// after two consecutive ping failures. Default true.
// (mcp-server-health-ui-01KQ8TD6 WP06)
func (b *Bindings) Settings_GetMCPAutoRestart() (bool, error) {
	defer sentry.WrapBinding("Settings_GetMCPAutoRestart")()
	return b.api.Settings().GetMCPAutoRestart(b.ctx())
}

// Settings_GetModelCallTelemetry returns the model-call telemetry
// settings: "Fetch OpenRouter generation stats" (default on), retention
// days (0 = 30) and "Share model-call telemetry with Fleet" (default
// off). llm-call-telemetry-01LLMTEL01 WP02.
func (b *Bindings) Settings_GetModelCallTelemetry() (settings.ModelCallTelemetrySettings, error) {
	defer sentry.WrapBinding("Settings_GetModelCallTelemetry")()
	return b.api.Settings().GetModelCallTelemetry(b.ctx())
}

// Settings_SetModelCallTelemetry persists the model-call telemetry
// settings and applies the Fleet-sharing opt-in to the live span lane
// at once (turning it on exports only calls that start afterwards).
func (b *Bindings) Settings_SetModelCallTelemetry(mc settings.ModelCallTelemetrySettings) error {
	defer sentry.WrapBinding("Settings_SetModelCallTelemetry")()
	return b.api.Settings().SetModelCallTelemetry(b.ctx(), mc)
}

// Settings_GetFleetDeviceName returns Settings › Account › Device name:
// whether this device's name is shared with the organization (default
// on), the computer-name / custom-name choice, and the read-only
// computer, default and effective names (Fleet ER-43).
func (b *Bindings) Settings_GetFleetDeviceName() (settings.FleetDeviceNameSettings, error) {
	defer sentry.WrapBinding("Settings_GetFleetDeviceName")()
	return b.api.Settings().GetFleetDeviceName(b.ctx())
}

// Settings_SetFleetDeviceName persists the device-name setting and, when
// enrolled, re-enrolls in the background so Fleet sees the change.
func (b *Bindings) Settings_SetFleetDeviceName(dn settings.FleetDeviceNameSettings) error {
	defer sentry.WrapBinding("Settings_SetFleetDeviceName")()
	return b.api.Settings().SetFleetDeviceName(b.ctx(), dn)
}

// Settings_GetMLLocalActivity returns the local ML activity store's
// status (ml-producer-01MLPRD01 WP11): row counts, size on disk,
// retention, and whether new activity is also being shared with Fleet.
func (b *Bindings) Settings_GetMLLocalActivity() (MLLocalActivityView, error) {
	defer sentry.WrapBinding("Settings_GetMLLocalActivity")()
	return b.api.MLLocalActivity(b.ctx())
}

// Settings_SetMLLocalActivityRetention sets how many days local agent
// activity is kept (0 = the 90-day default; 1..3650).
func (b *Bindings) Settings_SetMLLocalActivityRetention(days int) (MLLocalActivityView, error) {
	defer sentry.WrapBinding("Settings_SetMLLocalActivityRetention")()
	return b.api.SetMLLocalActivityRetention(b.ctx(), days)
}

// Settings_DeleteMLLocalActivity is "Delete local activity data": it
// wipes the local activity store, the unsent Fleet outbox and the task
// state on this device.
func (b *Bindings) Settings_DeleteMLLocalActivity() (MLLocalActivityView, error) {
	defer sentry.WrapBinding("Settings_DeleteMLLocalActivity")()
	return b.api.DeleteMLLocalActivity(b.ctx())
}

// Settings_SetMCPAutoRestart persists the MCP auto-restart dial.
func (b *Bindings) Settings_SetMCPAutoRestart(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetMCPAutoRestart")()
	return b.api.Settings().SetMCPAutoRestart(b.ctx(), enabled)
}

// Settings_GetToolExposure returns the user's per-server / per-tool
// exposure tiers, schema budget and activation TTL as stored (0 =
// default), plus the read-only effective budget and TTL.
func (b *Bindings) Settings_GetToolExposure() (toolexposure.Settings, error) {
	defer sentry.WrapBinding("Settings_GetToolExposure")()
	return b.api.Settings().GetToolExposure(b.ctx())
}

// Settings_SetToolExposure validates and persists the user's exposure
// tiers, schema budget and activation TTL (0 = default); the effective
// fields are ignored.
func (b *Bindings) Settings_SetToolExposure(ts toolexposure.Settings) error {
	defer sentry.WrapBinding("Settings_SetToolExposure")()
	return b.api.Settings().SetToolExposure(b.ctx(), ts)
}

// Settings_GetAutoTitleEnabled returns whether session auto-titling is on.
// Default true on a fresh install.
// (p0-wiring-fixes-3TVMG0MX WP05)
func (b *Bindings) Settings_GetAutoTitleEnabled() (bool, error) {
	return b.api.Settings().GetAutoTitleEnabled(b.ctx())
}

// Settings_SetAutoTitleEnabled persists the auto-title feature toggle.
func (b *Bindings) Settings_SetAutoTitleEnabled(enabled bool) error {
	return b.api.Settings().SetAutoTitleEnabled(b.ctx(), enabled)
}

// Settings_GetChatCustomInstructions returns the user's chat
// custom-instructions text appended as the final system-prompt layer.
// Empty means no user layer. (system-prompt-layers WP04)
func (b *Bindings) Settings_GetChatCustomInstructions() (string, error) {
	return b.api.Settings().GetChatCustomInstructions(b.ctx())
}

// Settings_SetChatCustomInstructions persists the chat custom-instructions
// text. An empty string clears the user layer.
func (b *Bindings) Settings_SetChatCustomInstructions(text string) error {
	return b.api.Settings().SetChatCustomInstructions(b.ctx(), text)
}

// Settings_GetRiskRaterBenchmark returns the vendored risk-rater model
// comparison (risk-rated-autonomy-01PMRA01, owner ruling 2026-09-15) the
// Settings picker UI renders alongside each candidate rating model.
func (b *Bindings) Settings_GetRiskRaterBenchmark() (risk.RiskRaterBenchmark, error) {
	defer sentry.WrapBinding("Settings_GetRiskRaterBenchmark")()
	return b.api.Settings().GetRiskRaterBenchmark(b.ctx())
}

// EmbedderConfigResult is the wire shape returned by
// Settings_GetEmbedderConfig so the frontend can bind both fields in
// a single RPC call.
type EmbedderConfigResult struct {
	ProfileID     string `json:"profileId"`
	ModelOverride string `json:"modelOverride"`
}

// Settings_GetEmbedderConfig returns the persisted embedder provider
// selection and optional model override.
// (v0.5.2 universal-embedder fix)
func (b *Bindings) Settings_GetEmbedderConfig() (EmbedderConfigResult, error) {
	defer sentry.WrapBinding("Settings_GetEmbedderConfig")()
	id, model, err := b.api.Settings().GetEmbedderConfig(b.ctx())
	return EmbedderConfigResult{ProfileID: id, ModelOverride: model}, err
}

// Settings_SetEmbedderConfig persists the embedder provider selection
// and optional model override.  Empty strings reset to auto-pick /
// per-Kind-default behaviour.
func (b *Bindings) Settings_SetEmbedderConfig(profileID, modelOverride string) error {
	defer sentry.WrapBinding("Settings_SetEmbedderConfig")()
	return b.api.Settings().SetEmbedderConfig(b.ctx(), profileID, modelOverride)
}

// ArtifactPreviewConfig is the wire shape returned by
// Settings_GetArtifactPreview so the frontend can bind all fields in a
// single RPC call (artifact-preview-binary-rendering-01KQ8TD5 WP07).
type ArtifactPreviewConfig struct {
	Enabled   bool  `json:"enabled"`
	MaxBytes  int64 `json:"maxBytes"`
	TimeoutMs int64 `json:"timeoutMs"`
}

// Settings_GetArtifactPreview returns the runtime artifact-preview feature
// config: enabled flag, byte cap, and timeout.
// (artifact-preview-binary-rendering-01KQ8TD5 WP07)
func (b *Bindings) Settings_GetArtifactPreview() (ArtifactPreviewConfig, error) {
	defer sentry.WrapBinding("Settings_GetArtifactPreview")()
	enabled, maxBytes, timeoutMs, err := b.api.Settings().GetArtifactPreview(b.ctx())
	return ArtifactPreviewConfig{
		Enabled:   enabled,
		MaxBytes:  maxBytes,
		TimeoutMs: timeoutMs,
	}, err
}

// Settings_GetShowPerMessageTokenMeter returns whether the per-message
// token meter chip is enabled (default false — chip hidden by default to
// keep the chat uncluttered). (per-message-token-meter-01KR3PQR)
func (b *Bindings) Settings_GetShowPerMessageTokenMeter() (bool, error) {
	defer sentry.WrapBinding("Settings_GetShowPerMessageTokenMeter")()
	if b.storeFn == nil {
		return false, nil
	}
	s, err := b.storeFn().LoadAll()
	if err != nil {
		return false, err
	}
	return s.ShowPerMessageTokenMeter, nil
}

// Settings_SetShowPerMessageTokenMeter persists the per-message token
// meter chip toggle. Changes take effect immediately on the next render
// without restarting the harness.
func (b *Bindings) Settings_SetShowPerMessageTokenMeter(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetShowPerMessageTokenMeter")()
	if b.storeFn == nil {
		return nil
	}
	return settings.Update(b.storeFn(), func(s *settings.Settings) error {
		s.ShowPerMessageTokenMeter = enabled
		return nil
	})
}

// ── WP08 — multimodal input feature flag ──────────────────────────────

// Settings_GetMultimodalInput returns whether the multimodal input feature
// (image + PDF attachments) is enabled. Default true on a fresh install.
// When false, ChatInput.vue hides the paperclip button and drop overlay.
// Note: the HARNESS_MULTIMODAL_IN env flag can independently disable this.
// (multimodal-io-01KQ8TDF WP08 / FR-022 / FR-023)
func (b *Bindings) Settings_GetMultimodalInput() (bool, error) {
	defer sentry.WrapBinding("Settings_GetMultimodalInput")()
	if b.storeFn == nil {
		return true, nil
	}
	s, err := b.storeFn().LoadAll()
	if err != nil {
		return true, err
	}
	return s.MultimodalInputEnabled(), nil
}

// Settings_SetMultimodalInput persists the multimodal input feature flag.
// When false, ChatInput.vue hides the paperclip button, the drop overlay,
// and the paste handler becomes a no-op for image/PDF clipboard items.
// (multimodal-io-01KQ8TDF WP08 / FR-023 / FR-024)
func (b *Bindings) Settings_SetMultimodalInput(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetMultimodalInput")()
	if b.storeFn == nil {
		return nil
	}
	return settings.Update(b.storeFn(), func(s *settings.Settings) error {
		// Inverted storage: Disabled = !enabled.
		s.MultimodalInputDisabled = !enabled
		return nil
	})
}

// ── Multimodal output capture dials (multimodal-io-extended-01KQ8TD2 WP06) ──

// Settings_GetAutoCaptureGeneratedImages returns whether model-generated images
// are automatically captured into the artifact store. Default true on a fresh
// install (zero-value AutoCaptureGeneratedImagesDisabled → enabled).
// (multimodal-io-extended-01KQ8TD2 WP06)
func (b *Bindings) Settings_GetAutoCaptureGeneratedImages() (bool, error) {
	defer sentry.WrapBinding("Settings_GetAutoCaptureGeneratedImages")()
	if b.storeFn == nil {
		return true, nil
	}
	s, err := b.storeFn().LoadAll()
	if err != nil {
		return true, err
	}
	return s.AutoCaptureGeneratedImages(), nil
}

// Settings_SetAutoCaptureGeneratedImages persists the auto-capture flag.
// When false, model-generated images are streamed to the UI but not written
// to the artifact store.
// (multimodal-io-extended-01KQ8TD2 WP06)
func (b *Bindings) Settings_SetAutoCaptureGeneratedImages(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetAutoCaptureGeneratedImages")()
	if b.storeFn == nil {
		return nil
	}
	return settings.Update(b.storeFn(), func(s *settings.Settings) error {
		// Inverted storage: Disabled = !enabled.
		s.AutoCaptureGeneratedImagesDisabled = !enabled
		return nil
	})
}

// Settings_GetMaxGeneratedImageBytes returns the per-image byte cap for the
// auto-capture pipeline. Returns the effective value (default 20 MiB when the
// persisted value is zero or negative).
// (multimodal-io-extended-01KQ8TD2 WP06)
func (b *Bindings) Settings_GetMaxGeneratedImageBytes() (int64, error) {
	defer sentry.WrapBinding("Settings_GetMaxGeneratedImageBytes")()
	if b.storeFn == nil {
		return settings.DefaultMaxGeneratedImageBytes, nil
	}
	s, err := b.storeFn().LoadAll()
	if err != nil {
		return settings.DefaultMaxGeneratedImageBytes, err
	}
	return s.EffectiveMaxGeneratedImageBytes(), nil
}

// Settings_SetMaxGeneratedImageBytes persists the per-image byte cap. Zero
// resets to the spec default (DefaultMaxGeneratedImageBytes = 20 MiB).
// Negative values are clamped to zero before save.
// (multimodal-io-extended-01KQ8TD2 WP06)
func (b *Bindings) Settings_SetMaxGeneratedImageBytes(bytes int64) error {
	defer sentry.WrapBinding("Settings_SetMaxGeneratedImageBytes")()
	if b.storeFn == nil {
		return nil
	}
	return settings.Update(b.storeFn(), func(s *settings.Settings) error {
		if bytes < 0 {
			bytes = 0
		}
		s.MaxGeneratedImageBytes = bytes
		return nil
	})
}

// ── key-rotation settings (provider-keychain-rotation-01KQ8TD9 WP07) ──

// Settings_GetAutoResumeOnKeyRotation returns whether the harness should
// automatically redrive the paused chat turn after the user rotates an API
// key. Default true on a fresh install (zero-value Disabled → enabled).
// Hidden in the Settings UI when AppInfo.keychainRotationEnabled = false.
// (provider-keychain-rotation-01KQ8TD9 WP07)
func (b *Bindings) Settings_GetAutoResumeOnKeyRotation() (bool, error) {
	defer sentry.WrapBinding("Settings_GetAutoResumeOnKeyRotation")()
	if b.storeFn == nil {
		return true, nil
	}
	s, err := b.storeFn().LoadAll()
	if err != nil {
		return true, err
	}
	return s.EffectiveAutoResumeOnKeyRotation(), nil
}

// Settings_SetAutoResumeOnKeyRotation persists the auto-resume-on-key-rotation
// dial. When false, TestAndRotateKey returns an empty AutoResumeToken and
// the user must manually resend the failed turn.
// (provider-keychain-rotation-01KQ8TD9 WP07)
func (b *Bindings) Settings_SetAutoResumeOnKeyRotation(enabled bool) error {
	defer sentry.WrapBinding("Settings_SetAutoResumeOnKeyRotation")()
	if b.storeFn == nil {
		return nil
	}
	return settings.Update(b.storeFn(), func(s *settings.Settings) error {
		s.AutoResumeOnKeyRotationDisabled = !enabled
		return nil
	})
}

// ── audit settings (audit-log-enhancement-01KX5R8F WP07) ────────────────────

func (b *Bindings) Settings_GetAuditSettings() (settings.AuditSettings, error) {
	defer sentry.WrapBinding("Settings_GetAuditSettings")()
	return b.api.Settings().GetAuditSettings(b.ctx())
}
func (b *Bindings) Settings_SetAuditSettings(s settings.AuditSettings) error {
	defer sentry.WrapBinding("Settings_SetAuditSettings")()
	return b.api.Settings().SetAuditSettings(b.ctx(), s)
}

// ── fleet auth (fleet-auth-foundation-01NDFSEX08 WP05) ──────────────────────

// Settings_FleetSignIn kicks off the PKCE loopback auth flow. Opens the
// system browser, waits for callback, exchanges code, enrolls with fleet.
func (b *Bindings) Settings_FleetSignIn() (settings.FleetIdentity, error) {
	defer sentry.WrapBinding("Settings_FleetSignIn")()
	return b.api.Settings().FleetSignIn(b.ctx())
}

// Settings_FleetSignInCancel cancels the in-flight sign-in flow
// (fleet-session-truth-01DOGF0A FR-5). No-op when none is running.
func (b *Bindings) Settings_FleetSignInCancel() error {
	defer sentry.WrapBinding("Settings_FleetSignInCancel")()
	return b.api.Settings().FleetSignInCancel(b.ctx())
}

// Settings_FleetDeviceKeysReauth runs the fresh sign-in Fleet requires to
// replace this device's keys (ER-40) and retries the key update once.
// Cancel with Settings_FleetSignInCancel.
func (b *Bindings) Settings_FleetDeviceKeysReauth() error {
	defer sentry.WrapBinding("Settings_FleetDeviceKeysReauth")()
	return b.api.Settings().FleetDeviceKeysReauth(b.ctx())
}

// Settings_FleetSignOut clears tokens and identity cache.
func (b *Bindings) Settings_FleetSignOut() error {
	defer sentry.WrapBinding("Settings_FleetSignOut")()
	return b.api.Settings().FleetSignOut(b.ctx())
}

// Settings_FleetSession returns the single fleet-session snapshot every
// surface reads (fleet-session-truth-01DOGF0A FR-1). The same shape is
// pushed on fleet:session-changed.
func (b *Bindings) Settings_FleetSession() (settings.FleetSessionView, error) {
	defer sentry.WrapBinding("Settings_FleetSession")()
	return b.api.Settings().FleetSession(b.ctx())
}

// Settings_FleetRefreshIdentity re-enrolls with fleet and updates the cache.
func (b *Bindings) Settings_FleetRefreshIdentity() (settings.FleetIdentity, error) {
	defer sentry.WrapBinding("Settings_FleetRefreshIdentity")()
	return b.api.Settings().FleetRefreshIdentity(b.ctx())
}

// Settings_FleetProfile returns the active env profile info for UI rendering.
// Does not expose ClientID, APIAudience, or any secret fields.
func (b *Bindings) Settings_FleetProfile() (settings.FleetProfileInfo, error) {
	defer sentry.WrapBinding("Settings_FleetProfile")()
	return b.api.Settings().FleetProfile(b.ctx())
}

// ── fleet capabilities (fleet-capability-surface-01NDFSEX09 WP11) ───────────

// Settings_FleetCapabilities returns the in-memory capability snapshot.
// Returns an empty CapabilitiesView when signed out or fleet is disabled.
func (b *Bindings) Settings_FleetCapabilities() (settings.CapabilitiesView, error) {
	defer sentry.WrapBinding("Settings_FleetCapabilities")()
	return b.api.Settings().FleetCapabilities(b.ctx())
}

// Settings_FleetRefreshCapabilities forces an immediate capability fetch from
// the fleet server. Returns the updated snapshot on success.
func (b *Bindings) Settings_FleetRefreshCapabilities() (settings.CapabilitiesView, error) {
	defer sentry.WrapBinding("Settings_FleetRefreshCapabilities")()
	return b.api.Settings().FleetRefreshCapabilities(b.ctx())
}

// Settings_FleetConfigPullStatus returns the current config-pull poller state:
// last applied bundle_id, last applied timestamp, last error, source, and
// the checksum of the last-seen bundle (for 304 Not Modified gating).
// (fleet-config-pull-01NDFSEX10 WP02)
func (b *Bindings) Settings_FleetConfigPullStatus() (settings.FleetConfigPullStatusView, error) {
	defer sentry.WrapBinding("Settings_FleetConfigPullStatus")()
	return b.api.Settings().FleetConfigPullStatus(b.ctx())
}

// Settings_FleetLockdownStatus returns the current emergency lockdown state.
// Called by the frontend LockdownBanner on mount and after receiving a
// fleet:lockdown:changed event. (fleet-emergency-lockdown-01NDFSEX12 WP02)
func (b *Bindings) Settings_FleetLockdownStatus() (settings.LockdownStatusView, error) {
	defer sentry.WrapBinding("Settings_FleetLockdownStatus")()
	return b.api.Settings().FleetLockdownStatus(b.ctx())
}

// Settings_FleetHealth returns the global fleet health summary: signing-key
// presence, config source, last error, and session state. Used by the header
// fleet-health chip (WP10 / FR-002 / FR-010).
func (b *Bindings) Settings_FleetHealth() (settings.FleetHealthView, error) {
	return b.api.Settings().FleetHealth(b.ctx())
}

// Settings_FleetTelemetryOptIns returns the per-class telemetry opt-in set
// from the fleet store (the source of truth, replacing local-only JSON).
// (harness-fleet-sync-activation-01NSYNC01 gap #4)
func (b *Bindings) Settings_FleetTelemetryOptIns() ([]settings.TelemetryOptInView, error) {
	defer sentry.WrapBinding("Settings_FleetTelemetryOptIns")()
	return b.api.Settings().FleetTelemetryOptIns(b.ctx())
}

// Settings_FleetTeams returns the caller's Fleet teams as a tree, root
// first, parent before children, keyed by team id (kenaz-fleet spec 018 H-1).
func (b *Bindings) Settings_FleetTeams() ([]settings.FleetTeamView, error) {
	defer sentry.WrapBinding("Settings_FleetTeams")()
	return b.api.Settings().FleetTeams(b.ctx())
}

// Settings_FleetSetTelemetryOptIn flips a single telemetry class opt-in in the
// fleet store (source becomes 'user_self') and refreshes the local cache.
// (harness-fleet-sync-activation-01NSYNC01 gap #4)
func (b *Bindings) Settings_FleetSetTelemetryOptIn(class string, optedIn bool) error {
	defer sentry.WrapBinding("Settings_FleetSetTelemetryOptIn")()
	return b.api.Settings().FleetSetTelemetryOptIn(b.ctx(), class, optedIn)
}

// ── memory ─────────────────────────────────────────────────────────────

func (b *Bindings) Memory_ListChunks(filter memoryview.ListFilter) ([]memoryview.Chunk, error) {
	defer sentry.WrapBinding("Memory_ListChunks")()
	return b.api.Memory().ListChunks(b.ctx(), filter)
}

func (b *Bindings) Memory_RememberMessage(sessionID, messageID, scope string) (string, error) {
	defer sentry.WrapBinding("Memory_RememberMessage")()
	return b.api.Memory().RememberMessage(b.ctx(), sessionID, messageID, scope)
}

func (b *Bindings) Memory_PromoteScope(chunkID, newScopeKind, newScopeID string) (string, error) {
	defer sentry.WrapBinding("Memory_PromoteScope")()
	return b.api.Memory().PromoteScope(b.ctx(), chunkID, newScopeKind, newScopeID)
}

func (b *Bindings) Memory_Forget(id string) error {
	defer sentry.WrapBinding("Memory_Forget")()
	return b.api.Memory().Forget(b.ctx(), id)
}

func (b *Bindings) Memory_Pin(id string, pinned bool) error {
	defer sentry.WrapBinding("Memory_Pin")()
	return b.api.Memory().Pin(b.ctx(), id, pinned)
}

func (b *Bindings) Memory_JournalTail(scope string, sinceSeq int64, limit int) ([]memoryview.JournalEntry, error) {
	defer sentry.WrapBinding("Memory_JournalTail")()
	return b.api.Memory().JournalTail(b.ctx(), scope, sinceSeq, limit)
}

func (b *Bindings) Memory_PrunePreview(scope string) (memoryview.PrunePreview, error) {
	defer sentry.WrapBinding("Memory_PrunePreview")()
	return b.api.Memory().PrunePreview(b.ctx(), scope)
}

func (b *Bindings) Memory_RunPruneNow(scope string) (memoryview.PruneStats, error) {
	defer sentry.WrapBinding("Memory_RunPruneNow")()
	return b.api.Memory().RunPruneNow(b.ctx(), scope)
}

// Memory_HealthSnapshot returns an at-a-glance health snapshot for the
// §2.4 memory health dashboard (memory-inspection-ui-01KX5R8E §2.4).
func (b *Bindings) Memory_HealthSnapshot() (memoryview.HealthSnapshot, error) {
	defer sentry.WrapBinding("Memory_HealthSnapshot")()
	return b.api.Memory().HealthSnapshot(b.ctx())
}

// Memory_TestEmbedder probes the wired embedder against "hello world"
// and returns the resulting vector dimensions. Used by the §2.4
// "Test embedder" button.
func (b *Bindings) Memory_TestEmbedder() (int, error) {
	defer sentry.WrapBinding("Memory_TestEmbedder")()
	return b.api.Memory().TestEmbedder(b.ctx())
}

// Memory_CaptureRate returns a snapshot of the live memory capture
// velocity and embedder health for the §2.7 LegendBar pill.
func (b *Bindings) Memory_CaptureRate() (memoryview.CaptureRateSnapshot, error) {
	defer sentry.WrapBinding("Memory_CaptureRate")()
	return b.api.Memory().CaptureRate(b.ctx())
}

// Memory_EmbedderEligibility inspects the configured provider profiles and
// returns eligibility metadata without constructing an Embedder. The
// frontend's Settings → Memory banner calls this on mount to determine
// whether to surface the "no memory provider" affordance.
func (b *Bindings) Memory_EmbedderEligibility() (memoryview.EmbedderEligibility, error) {
	defer sentry.WrapBinding("Memory_EmbedderEligibility")()
	return b.api.Memory().EmbedderEligibility(b.ctx())
}

// Memory_MarkImportant sets the user-pin counter for a chunk, making it
// a candidate for long-term scope promotion (memory-narrative-layer WP07).
func (b *Bindings) Memory_MarkImportant(chunkID string, pinned bool) error {
	defer sentry.WrapBinding("Memory_MarkImportant")()
	return b.api.Memory().MarkImportant(b.ctx(), chunkID, pinned)
}

// Memory_NarrativeFailedCount returns the number of narrative synthesis
// jobs that have exhausted all retry attempts (memory-narrative-layer WP07).
func (b *Bindings) Memory_NarrativeFailedCount() (int, error) {
	defer sentry.WrapBinding("Memory_NarrativeFailedCount")()
	return b.api.Memory().NarrativeFailedCount(b.ctx())
}

// Memory_NarrativeFailedList returns the narrative synthesis jobs that
// have exhausted all retry attempts (memory-narrative-layer WP07).
func (b *Bindings) Memory_NarrativeFailedList() ([]memoryview.NarrativeJobStatus, error) {
	defer sentry.WrapBinding("Memory_NarrativeFailedList")()
	return b.api.Memory().NarrativeFailedList(b.ctx())
}

// Memory_RetryFailedNarrative resets a failed narrative job so the
// Promoter worker will retry it (memory-narrative-layer WP07).
func (b *Bindings) Memory_RetryFailedNarrative(jobID string) error {
	defer sentry.WrapBinding("Memory_RetryFailedNarrative")()
	return b.api.Memory().RetryFailedNarrative(b.ctx(), jobID)
}

// Memory_NarrativeMetricsForChunk returns the retrieval/citation/pin
// counters and computed promotion score for a single chunk
// (memory-narrative-layer WP07).
func (b *Bindings) Memory_NarrativeMetricsForChunk(chunkID string) (memoryview.NarrativeMetrics, error) {
	defer sentry.WrapBinding("Memory_NarrativeMetricsForChunk")()
	return b.api.Memory().NarrativeMetricsForChunk(b.ctx(), chunkID)
}

// ── Memory capstone (memory-inspection-ui-01KX5R8E) ───────────────────

// Memory_LastRetrieval returns the most recent retrieval report for the
// given session (§2.1 active-session retrieval inspector, FR-001).
func (b *Bindings) Memory_LastRetrieval(sessionID string) (memoryview.RetrievalReport, error) {
	defer sentry.WrapBinding("Memory_LastRetrieval")()
	return b.api.Memory().LastRetrieval(b.ctx(), sessionID)
}

// Memory_EmbeddingProbe embeds the given query and returns up to limit
// scored chunks ranked by cosine similarity (§2.2 embedding inspector,
// FR-003). limit is capped at 50 server-side.
func (b *Bindings) Memory_EmbeddingProbe(query string, limit int) ([]memoryview.ScoredChunk, error) {
	defer sentry.WrapBinding("Memory_EmbeddingProbe")()
	return b.api.Memory().EmbeddingProbe(b.ctx(), query, limit)
}

// Memory_ResummarizeChunk re-runs narrative synthesis on the chunk with
// the given ID (§2.3, FR-004). Rate-limited to one call per chunk per 60s.
func (b *Bindings) Memory_ResummarizeChunk(chunkID string) (memoryview.Chunk, error) {
	defer sentry.WrapBinding("Memory_ResummarizeChunk")()
	return b.api.Memory().ResummarizeChunk(b.ctx(), chunkID)
}

// Memory_GetChunkProvenance returns the full audit chain for a chunk
// (§2.6 provenance drawer, FR-007).
func (b *Bindings) Memory_GetChunkProvenance(chunkID string) (memoryview.ChunkProvenance, error) {
	defer sentry.WrapBinding("Memory_GetChunkProvenance")()
	return b.api.Memory().GetChunkProvenance(b.ctx(), chunkID)
}

// ── projects ───────────────────────────────────────────────────────────

func (b *Bindings) Projects_List() ([]projectsview.Project, error) {
	defer sentry.WrapBinding("Projects_List")()
	return b.api.Projects().List(b.ctx())
}
func (b *Bindings) Projects_Get(id string) (projectsview.Project, error) {
	defer sentry.WrapBinding("Projects_Get")()
	return b.api.Projects().Get(b.ctx(), id)
}
func (b *Bindings) Projects_Create(name, description string) (projectsview.Project, error) {
	defer sentry.WrapBinding("Projects_Create")()
	return b.api.Projects().Create(b.ctx(), name, description)
}
func (b *Bindings) Projects_Rename(id, name string) error {
	defer sentry.WrapBinding("Projects_Rename")()
	return b.api.Projects().Rename(b.ctx(), id, name)
}
func (b *Bindings) Projects_UpdateDescription(id, description string) error {
	defer sentry.WrapBinding("Projects_UpdateDescription")()
	return b.api.Projects().UpdateDescription(b.ctx(), id, description)
}
func (b *Bindings) Projects_Delete(id string, deleteSessions bool) error {
	defer sentry.WrapBinding("Projects_Delete")()
	return b.api.Projects().Delete(b.ctx(), id, deleteSessions)
}
func (b *Bindings) Projects_AddSession(projectID, sessionID string) error {
	defer sentry.WrapBinding("Projects_AddSession")()
	return b.api.Projects().AddSession(b.ctx(), projectID, sessionID)
}
func (b *Bindings) Projects_RemoveSession(sessionID string) error {
	defer sentry.WrapBinding("Projects_RemoveSession")()
	return b.api.Projects().RemoveSession(b.ctx(), sessionID)
}
func (b *Bindings) Projects_ListSessions(projectID string) ([]projectsview.Session, error) {
	defer sentry.WrapBinding("Projects_ListSessions")()
	return b.api.Projects().ListSessions(b.ctx(), projectID)
}

// ── documents + local knowledge sites (contracts/documents-rpc.md) ────
//
// Mirrored one-for-one by the served dispatch in core/serve/server.go.

func (b *Bindings) Documents_List(sessionID string) ([]documentsview.DocumentSummary, error) {
	defer sentry.WrapBinding("Documents_List")()
	return b.api.Documents().List(b.ctx(), sessionID)
}
func (b *Bindings) Documents_Get(sessionID, id string) (documentsview.Document, error) {
	defer sentry.WrapBinding("Documents_Get")()
	return b.api.Documents().Get(b.ctx(), sessionID, id)
}
func (b *Bindings) Documents_Create(sessionID, title, body string) (documentsview.Document, error) {
	defer sentry.WrapBinding("Documents_Create")()
	return b.api.Documents().Create(b.ctx(), sessionID, title, body)
}
func (b *Bindings) Documents_Update(sessionID, id string, baseVersion int, body string) (documentsview.Document, error) {
	defer sentry.WrapBinding("Documents_Update")()
	return b.api.Documents().Update(b.ctx(), sessionID, id, baseVersion, body)
}
func (b *Bindings) Documents_Preview(body string) (documentsview.PreviewResult, error) {
	defer sentry.WrapBinding("Documents_Preview")()
	return b.api.Documents().Preview(b.ctx(), body)
}
func (b *Bindings) Documents_BuildSite(sessionID, slug, title string, documentIDs []string) (documentsview.SiteBuildResult, error) {
	defer sentry.WrapBinding("Documents_BuildSite")()
	return b.api.Documents().BuildSite(b.ctx(), sessionID, slug, title, documentIDs)
}
func (b *Bindings) Documents_ExportsDir() (documentsview.ExportsDirResult, error) {
	defer sentry.WrapBinding("Documents_ExportsDir")()
	return b.api.Documents().ExportsDir(b.ctx())
}

// ── artifacts (artifacts-storage WP02) ────────────────────────────────

func (b *Bindings) Artifacts_List(filter artifactsview.ArtifactFilter) ([]artifactsview.Artifact, error) {
	defer sentry.WrapBinding("Artifacts_List")()
	return b.api.Artifacts().List(b.ctx(), filter)
}
func (b *Bindings) Artifacts_Get(id string) (artifactsview.ArtifactWithBytes, error) {
	defer sentry.WrapBinding("Artifacts_Get")()
	return b.api.Artifacts().Get(b.ctx(), id)
}
func (b *Bindings) Artifacts_Promote(id, newScopeKind, newScopeID string) (artifactsview.Artifact, error) {
	defer sentry.WrapBinding("Artifacts_Promote")()
	return b.api.Artifacts().Promote(b.ctx(), id, newScopeKind, newScopeID)
}
func (b *Bindings) Artifacts_Delete(id string) error {
	defer sentry.WrapBinding("Artifacts_Delete")()
	return b.api.Artifacts().Delete(b.ctx(), id)
}

// Sessions_SaveAsArtifact is the user-facing manual-pin entry point
// (FR-006). The RPC routes through the artifacts view so the
// frontend's "Save as artifact" right-click action calls
// Sessions_SaveAsArtifact and receives the persisted artifact row.
func (b *Bindings) Sessions_SaveAsArtifact(sessionID, messageID, title string, sourceRangeStart, sourceRangeEnd int) (artifactsview.Artifact, error) {
	defer sentry.WrapBinding("Sessions_SaveAsArtifact")()
	return b.api.Artifacts().SaveFromMessage(b.ctx(), sessionID, messageID, title, sourceRangeStart, sourceRangeEnd)
}

// ── attachments (context_attachments — WP03) ──────────────────────────

func (b *Bindings) Attachments_List(scopeKind, scopeID string) ([]attachmentsview.Attachment, error) {
	defer sentry.WrapBinding("Attachments_List")()
	return b.api.Attachments().List(b.ctx(), scopeKind, scopeID)
}
func (b *Bindings) Attachments_ListResolved(sessionID string) ([]attachmentsview.Attachment, error) {
	defer sentry.WrapBinding("Attachments_ListResolved")()
	return b.api.Attachments().ListResolved(b.ctx(), sessionID)
}
func (b *Bindings) Attachments_Add(in attachmentsview.AddInput) (attachmentsview.Attachment, error) {
	defer sentry.WrapBinding("Attachments_Add")()
	return b.api.Attachments().Add(b.ctx(), in)
}
func (b *Bindings) Attachments_AddMedia(in attachmentsview.AddMediaInput) (attachmentsview.Attachment, error) {
	defer sentry.WrapBinding("Attachments_AddMedia")()
	return b.api.Attachments().AddMedia(b.ctx(), in)
}
func (b *Bindings) Attachments_Remove(id string) error {
	defer sentry.WrapBinding("Attachments_Remove")()
	return b.api.Attachments().Remove(b.ctx(), id)
}
func (b *Bindings) Attachments_Reorder(scopeKind, scopeID string, idsInOrder []string) error {
	defer sentry.WrapBinding("Attachments_Reorder")()
	return b.api.Attachments().Reorder(b.ctx(), scopeKind, scopeID, idsInOrder)
}
func (b *Bindings) Attachments_Refresh(id string) (attachmentsview.Attachment, error) {
	defer sentry.WrapBinding("Attachments_Refresh")()
	return b.api.Attachments().Refresh(b.ctx(), id)
}

// ── hooks ──────────────────────────────────────────────────────────────

func (b *Bindings) Hooks_List() ([]hooksview.Hook, error) {
	defer sentry.WrapBinding("Hooks_List")()
	return b.api.Hooks().List(b.ctx())
}
func (b *Bindings) Hooks_Get(id string) (hooksview.Hook, error) {
	defer sentry.WrapBinding("Hooks_Get")()
	return b.api.Hooks().Get(b.ctx(), id)
}
func (b *Bindings) Hooks_Add(in hooksview.HookInput) (hooksview.Hook, error) {
	defer sentry.WrapBinding("Hooks_Add")()
	return b.api.Hooks().Add(b.ctx(), in)
}
func (b *Bindings) Hooks_Update(in hooksview.HookInput) error {
	defer sentry.WrapBinding("Hooks_Update")()
	return b.api.Hooks().Update(b.ctx(), in)
}
func (b *Bindings) Hooks_Remove(id string) error {
	defer sentry.WrapBinding("Hooks_Remove")()
	return b.api.Hooks().Remove(b.ctx(), id)
}
func (b *Bindings) Hooks_AvailableBuiltins() ([]hooksview.BuiltinDescriptor, error) {
	defer sentry.WrapBinding("Hooks_AvailableBuiltins")()
	return b.api.Hooks().AvailableBuiltins(b.ctx())
}
func (b *Bindings) Hooks_InstallStarterMemory() error {
	defer sentry.WrapBinding("Hooks_InstallStarterMemory")()
	return b.api.Hooks().InstallStarterMemoryHooks(b.ctx())
}
func (b *Bindings) Hooks_RemoveStarterMemory() error {
	defer sentry.WrapBinding("Hooks_RemoveStarterMemory")()
	return b.api.Hooks().RemoveStarterMemoryHooks(b.ctx())
}
func (b *Bindings) Hooks_DryRun(hookID string, syntheticPayload string) (hooksview.DryRunResult, error) {
	defer sentry.WrapBinding("Hooks_DryRun")()
	return b.api.Hooks().DryRun(b.ctx(), hookID, syntheticPayload)
}

// ── tools (MCP recipes) ────────────────────────────────────────────────

// Tools_SchemaCosts reports every tool server's schema cost (token
// estimate of its tool definitions) and resolved exposure tier, per tool
// and per server. With sessionID set it resolves that session, its
// override and activated set included; otherwise it resolves projectID
// with no session, or the user's default when projectID is empty.
func (b *Bindings) Tools_SchemaCosts(sessionID, projectID string) ([]loadtools.ServerCost, error) {
	defer sentry.WrapBinding("Tools_SchemaCosts")()
	return b.api.ToolSchemaCosts(b.ctx(), sessionID, projectID)
}

func (b *Bindings) Tools_ListRecipes() ([]tools.RecipeListing, error) {
	defer sentry.WrapBinding("Tools_ListRecipes")()
	return b.api.Tools().ListRecipes(b.ctx())
}

// Tools_InstallRecipe is the MCP key-prompt flow's install: the framework
// install (install-framework-01DOGF0B WP04) with the env + config the
// modal collected, returning the supervisor's status snapshot.
func (b *Bindings) Tools_InstallRecipe(id string, env map[string]string, config map[string]any) (stdio.RecipeStatus, error) {
	defer sentry.WrapBinding("Tools_InstallRecipe")()
	return installRecipe(b.ctx(), b.api.Capabilities().Framework(), b.api.Tools(), id, env, config)
}

// Tools_SignInRecipe runs the MCP OAuth sign-in for a remote recipe (opens the
// system browser), persists the token, and respawns the recipe authenticated.
// The sign-in installs the recipe itself; the framework then observes the
// supervisor and announces capability:installed if it is there.
func (b *Bindings) Tools_SignInRecipe(id string) (stdio.RecipeStatus, error) {
	defer sentry.WrapBinding("Tools_SignInRecipe")()
	return observeRecipeFlow(b.ctx(), b.api.Capabilities().Framework(), id, func() (stdio.RecipeStatus, error) {
		return b.api.Tools().SignInRecipe(b.ctx(), id)
	})
}

// Tools_UninstallRecipe removes a recipe through the framework (consumer
// confirmation, capability:uninstalled; org-provisioned recipes refused).
func (b *Bindings) Tools_UninstallRecipe(id string) error {
	defer sentry.WrapBinding("Tools_UninstallRecipe")()
	fw := b.api.Capabilities().Framework()
	if fw == nil {
		return capabilitiesview.ErrUnavailable
	}
	return fw.Uninstall(b.ctx(), install.KindMCPRecipe, id)
}

func (b *Bindings) Tools_ForgetRecipeKey(id, envName string) error {
	defer sentry.WrapBinding("Tools_ForgetRecipeKey")()
	return b.api.Tools().ForgetRecipeKey(b.ctx(), id, envName)
}

func (b *Bindings) Tools_RecipeStatus(id string) (stdio.RecipeStatus, error) {
	defer sentry.WrapBinding("Tools_RecipeStatus")()
	return b.api.Tools().RecipeStatus(b.ctx(), id)
}

func (b *Bindings) Tools_RecipeConfig(id string) (map[string]any, error) {
	defer sentry.WrapBinding("Tools_RecipeConfig")()
	return b.api.Tools().RecipeConfig(b.ctx(), id)
}

// Tools_RequestAdditionalAllowedDir is the Wails binding for the runtime
// "expand filesystem access" flow. The model's kenaz__request_filesystem_access
// built-in calls this via its delegate; it can also be called directly from
// the frontend if a future UI surface needs it.
//
// Returns { granted, expanded, message } so the caller knows whether to
// retry its original filesystem operation using the canonicalised path.
func (b *Bindings) Tools_RequestAdditionalAllowedDir(recipeID, path, reason string) (tools.FSAccessResult, error) {
	defer sentry.WrapBinding("Tools_RequestAdditionalAllowedDir")()
	granted, expanded, err := b.api.Tools().RequestAdditionalAllowedDir(b.ctx(), recipeID, path, reason)
	msg := ""
	if err != nil {
		msg = err.Error()
	} else if !granted {
		msg = "access denied or timed out"
	} else {
		msg = "access granted"
	}
	return tools.FSAccessResult{Granted: granted, Expanded: expanded, Message: msg}, nil
}

// Tools_CheckRecipePrereqs inspects the recipe's command and returns any
// runtimes (uv/uvx, npx/node) that are not present in $PATH. An empty
// slice means all prerequisites are satisfied. The install modal calls this
// when it opens so it can show a "install X first" banner before the user
// attempts an install that will fail at spawn time.
func (b *Bindings) Tools_CheckRecipePrereqs(id string) ([]tools.MissingPrereq, error) {
	defer sentry.WrapBinding("Tools_CheckRecipePrereqs")()
	return b.api.Tools().CheckRecipePrereqs(b.ctx(), id)
}

// Tools_PlaceRecipeFile copies the user-selected credentials file (srcPath)
// into the target location declared by the recipe's file prereq
// (e.g. ~/.gmail-mcp/gcp-oauth.keys.json). The harness creates the target
// directory (mode 0700) if absent and writes the file with mode 0600 so
// credentials are owner-readable only.
//
// Security: recipeID must be a known recipe with a registered file prereq —
// this is NOT a generic copy primitive. The destination path is always the
// recipe's declared TargetPath; callers cannot supply an arbitrary dst.
func (b *Bindings) Tools_PlaceRecipeFile(recipeID, srcPath string) error {
	defer sentry.WrapBinding("Tools_PlaceRecipeFile")()
	return b.api.Tools().PlaceRecipeFile(b.ctx(), recipeID, srcPath)
}

// Tools_BeginDeviceAuth starts the RFC 8628 device-authorization flow for a
// recipe whose primary_auth == "device_code" (e.g. the GitHub recipe). It
// posts to the provider device-authorization endpoint and returns
// display-safe fields (user_code + verification_uri) to show in the UI.
// The opaque device_code is held in memory server-side and is never returned
// through any Wails binding. Call Tools_PollDeviceAuth after showing
// user_code to the user.
func (b *Bindings) Tools_BeginDeviceAuth(id string) (tools.DeviceAuthBeginResult, error) {
	defer sentry.WrapBinding("Tools_BeginDeviceAuth")()
	return b.api.Tools().BeginDeviceAuth(b.ctx(), id)
}

// Tools_PollDeviceAuth polls the provider token endpoint for the device auth
// session started by Tools_BeginDeviceAuth. It blocks until the user approves,
// the code expires, the user denies, or the app context is cancelled. On
// success the token is persisted to the OS keychain and the recipe is
// respawned authenticated. The token is NEVER returned through this binding.
// Returns the live RecipeStatus so the frontend can update the Tools panel.
func (b *Bindings) Tools_PollDeviceAuth(id string) (stdio.RecipeStatus, error) {
	defer sentry.WrapBinding("Tools_PollDeviceAuth")()
	return observeRecipeFlow(b.ctx(), b.api.Capabilities().Framework(), id, func() (stdio.RecipeStatus, error) {
		return b.api.Tools().PollDeviceAuth(b.ctx(), id)
	})
}

// ── capabilities: the one install framework (install-framework-01DOGF0B) ──

// Capability_List returns every install provider's items — installed state
// read from each runtime consumer — plus the sources that could not be
// listed, each with a reason (rendered as a row, never a hidden tab).
func (b *Bindings) Capability_List(filter install.Filter) (install.Listing, error) {
	defer sentry.WrapBinding("Capability_List")()
	return b.api.Capabilities().List(b.ctx(), filter)
}

// Capability_Install installs an item whose requirements are all satisfied
// and returns its refreshed row. Items needing keys, OAuth or a directory
// go through their per-kind flow binding (e.g. Tools_InstallRecipe), which
// routes through the same framework.
func (b *Bindings) Capability_Install(kind, id, version string) (install.Item, error) {
	defer sentry.WrapBinding("Capability_Install")()
	return b.api.Capabilities().Install(b.ctx(), kind, id, version)
}

// Capability_Uninstall removes an item through its provider; the consumer
// must confirm it is gone.
func (b *Bindings) Capability_Uninstall(kind, id string) error {
	defer sentry.WrapBinding("Capability_Uninstall")()
	return b.api.Capabilities().Uninstall(b.ctx(), kind, id)
}

// Capability_Update installs the newest version of an installed item.
func (b *Bindings) Capability_Update(kind, id string) (install.Item, error) {
	defer sentry.WrapBinding("Capability_Update")()
	return b.api.Capabilities().Update(b.ctx(), kind, id)
}

// ── shell escape (chat input `!cmd` feature) ──────────────────────────

// BashExecResult mirrors the JSON the kenaz__bash tool returns.
// stdout/stderr are plain strings (UTF-8); the bash tool already caps
// at 64 KiB per stream and signals truncation via the `Truncated` flag.
type BashExecResult struct {
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	ExitCode  int    `json:"exitCode"`
	Truncated bool   `json:"truncated"`
}

// Bash_Exec runs a single command line through the kenaz__bash
// built-in tool and returns its result. Used by the chat input's
// `!cmd` shell-escape — typing `!ls -la ~/Desktop` dispatches here
// (not to the LLM) and the parent renders the result inline as a
// synthetic system message. The Cedar gate applies normally.
//
// sessionID is threaded through ctx so the bash tool's per-session
// run-id cache picks up the right slot. Empty sessionID is OK (the
// tool's run-id cache is best-effort).
func (b *Bindings) Bash_Exec(sessionID, command string) (BashExecResult, error) {
	defer sentry.WrapBinding("Bash_Exec")()
	type builtinsHolder interface {
		Builtins() *toolloop.BuiltinRegistry
	}
	holder, ok := b.api.(builtinsHolder)
	if !ok || holder.Builtins() == nil {
		return BashExecResult{}, errors.New("rpc: bash tool registry not wired")
	}
	tool, ok := holder.Builtins().Lookup("kenaz__bash")
	if !ok {
		return BashExecResult{}, errors.New("rpc: kenaz__bash tool not registered (toggle on in Capabilities)")
	}
	args, err := json.Marshal(struct {
		Command string `json:"command"`
	}{Command: command})
	if err != nil {
		return BashExecResult{}, err
	}
	ctx := toolloop.WithSessionID(b.ctx(), sessionID)
	raw, err := tool.Call(ctx, args)
	if err != nil {
		return BashExecResult{}, err
	}
	var out BashExecResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return BashExecResult{}, err
	}
	return out, nil
}

// ── shell ──────────────────────────────────────────────────────────────

func (b *Bindings) Shell_OpenInOSBrowser(path string) error {
	defer sentry.WrapBinding("Shell_OpenInOSBrowser")()
	return b.api.Shell().OpenInOSBrowser(b.ctx(), path)
}

// ShellReadFileResult mirrors the (bytes, mediaType) return from
// ShellAPI.ReadFile. The bytes are base64-encoded at the binding so
// the Wails JSON wire shape stays string-only and the frontend can
// hand the data straight to Attachments_AddMedia.
type ShellReadFileResult struct {
	DataBase64 string `json:"dataBase64"`
	MediaType  string `json:"mediaType"`
}

func (b *Bindings) Shell_PathComplete(partial string) ([]string, error) {
	defer sentry.WrapBinding("Shell_PathComplete")()
	return b.api.Shell().PathComplete(b.ctx(), partial)
}

func (b *Bindings) Shell_ReadFile(path string) (ShellReadFileResult, error) {
	defer sentry.WrapBinding("Shell_ReadFile")()
	data, mt, err := b.api.Shell().ReadFile(b.ctx(), path)
	if err != nil {
		return ShellReadFileResult{}, err
	}
	return ShellReadFileResult{
		DataBase64: base64.StdEncoding.EncodeToString(data),
		MediaType:  mt,
	}, nil
}

// shellAPIType keeps the shell import alive — Wails-bound methods
// only return primitive errors here, so we anchor the import to the
// view-API interface so a future binding addition with a typed
// argument doesn't have to re-wire the input.
type shellAPIType = shell.ShellAPI

// ── slash commands ────────────────────────────────────────────────────

func (b *Bindings) Slash_Execute(sessionID, raw string) (slashview.ExecuteResult, error) {
	defer sentry.WrapBinding("Slash_Execute")()
	return b.api.Slash().Execute(b.ctx(), sessionID, raw)
}

func (b *Bindings) Slash_List() ([]slashview.CommandInfo, error) {
	defer sentry.WrapBinding("Slash_List")()
	return b.api.Slash().List(b.ctx())
}

// ── user command RPCs ─────────────────────────────────────────────────

func (b *Bindings) Slashcmd_List(projectID string) ([]slashview.UserCommandSummaryWire, error) {
	defer sentry.WrapBinding("Slashcmd_List")()
	return b.api.Slash().UserList(b.ctx(), projectID)
}

func (b *Bindings) Slashcmd_Get(name, projectID string) (slashview.UserCommandWire, error) {
	defer sentry.WrapBinding("Slashcmd_Get")()
	return b.api.Slash().UserGet(b.ctx(), name, projectID)
}

func (b *Bindings) Slashcmd_Save(cmd slashview.UserCommandWire) error {
	defer sentry.WrapBinding("Slashcmd_Save")()
	return b.api.Slash().UserSave(b.ctx(), cmd)
}

func (b *Bindings) Slashcmd_Delete(name, projectID string) error {
	defer sentry.WrapBinding("Slashcmd_Delete")()
	return b.api.Slash().UserDelete(b.ctx(), name, projectID)
}

func (b *Bindings) Slashcmd_Run(name string, args map[string]string, sessionID, projectID, cwd, selection string) (slashview.RunResultWire, error) {
	defer sentry.WrapBinding("Slashcmd_Run")()
	return b.api.Slash().UserRun(b.ctx(), name, args, sessionID, projectID, cwd, selection)
}

// ── fleet skill RPCs (fleet-skills-sync-01NDFSEX18 WP02/03/04) ───────

func (b *Bindings) Slashcmd_SkillList() ([]slashview.SkillItemWire, error) {
	defer sentry.WrapBinding("Slashcmd_SkillList")()
	return b.api.Slash().SkillList(b.ctx())
}

func (b *Bindings) Slashcmd_SkillPublish(name, projectID, visibility string) error {
	defer sentry.WrapBinding("Slashcmd_SkillPublish")()
	return b.api.Slash().SkillPublish(b.ctx(), name, projectID, visibility)
}

// Slashcmd_SkillInstall installs a fleet catalog skill through the install
// framework (install-framework-01DOGF0B WP05): payload fetched once,
// verified by the single verifier, live-registered, consumer-confirmed,
// capability:installed emitted.
func (b *Bindings) Slashcmd_SkillInstall(catalogID, version string) error {
	defer sentry.WrapBinding("Slashcmd_SkillInstall")()
	return installSkill(b.ctx(), b.api.Capabilities().Framework(), catalogID, version)
}

// Slashcmd_SkillUninstall removes a skill (catalog id or store id) through
// the install framework: org-mandated skills are refused, the slash
// registry must confirm it is gone, capability:uninstalled is emitted.
func (b *Bindings) Slashcmd_SkillUninstall(skillID string) error {
	defer sentry.WrapBinding("Slashcmd_SkillUninstall")()
	fw := b.api.Capabilities().Framework()
	if fw == nil {
		return capabilitiesview.ErrUnavailable
	}
	return fw.Uninstall(b.ctx(), install.KindSkill, skillID)
}

func (b *Bindings) Slashcmd_SkillRenameLocalTrigger(skillID, newTrigger string) error {
	defer sentry.WrapBinding("Slashcmd_SkillRenameLocalTrigger")()
	return b.api.Slash().SkillRenameLocalTrigger(b.ctx(), skillID, newTrigger)
}

// ── feature flags (user-slash-commands-01KQ8TD9 WP09) ────────────────

// FeatureFlagInfo carries a single feature-flag name + enabled state.
// Read by the frontend's gating checks (SettingsView.vue,
// HooksSettingsView.vue, GeneratedImageBlock.vue); the Settings › Flags
// tab that listed them was deleted by settings-cleanup-01SETUX01 WP01.
type FeatureFlagInfo struct {
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	Description string `json:"description"`
	EnvVar      string `json:"envVar"`
}

// ComputeFeatureFlags returns the current state of all known feature flags.
// Side-effect-free: every value is a package-level read of an env-derived
// flag, never a database or settings-store access.
//
// Extracted so core/serve's dispatch switch can serve Config_GetFlags
// through the SAME projection the desktop Bindings method uses, rather than
// a second hand-maintained copy of this list drifting out of sync with it
// (served-mode-is-a-real-mode-01PMZ707 WP04).
func ComputeFeatureFlags() []FeatureFlagInfo {
	return []FeatureFlagInfo{
		{
			Name:        "user-slash-commands",
			Enabled:     coreslashcmd.UserSlashcmdEnabled(),
			Description: "User-defined / commands (text expansions, tool dispatch, prompt templates).",
			EnvVar:      "HARNESS_USER_SLASHCMD",
		},
		{
			Name:    "multimodal-out",
			Enabled: llmcap.MultimodalOutEnabled(),
			// CHAT-06 justify(blocker: "no adapter emits StreamGeneratedImage",
			// owner: alec, date: 2026-08-19; chat-turn-integrity-01PMZ606
			// WP13, spec.md E-005): this used to claim a live
			// "model-generated image output pipeline" that "silently
			// discards" events when off — implying the pipeline works and
			// this flag only gates it. Neither is true: no adapter in the
			// tree constructs a StreamGeneratedImage event at all, on or
			// off, so this flag currently controls nothing observable.
			Description: "Reserved for a model-generated image output pipeline. No adapter currently produces the events this would gate — flipping it has no observable effect yet.", // model-lit-allow: feature-flag description prose, not classification
			EnvVar:      "HARNESS_MULTIMODAL_OUT",
		},
		{
			Name:        "google-gemini",                                                                                                                                                          // model-lit-allow: feature-flag name, not classification
			Enabled:     gemini.IsEnabled(),                                                                                                                                                       // model-lit-allow: gemini package symbol, not a model-family literal
			Description: "Google Gemini adapter (AI Studio API key and Vertex AI service-account / ADC auth). Supports gemini-2.5-pro/flash with streaming, tool calling, vision, and reasoning.", // model-lit-allow: feature-flag description prose, not classification
			EnvVar:      gemini.EnvFlag,                                                                                                                                                           // model-lit-allow: gemini package symbol, not a model-family literal
		},
	}
}

// Config_GetFlags returns the current state of all known feature flags.
// This RPC is read-only; flags are controlled via environment variables.
func (b *Bindings) Config_GetFlags() ([]FeatureFlagInfo, error) {
	defer sentry.WrapBinding("Config_GetFlags")()
	return ComputeFeatureFlags(), nil
}

// ── corpora (agent-kernel-graph; Bundle C WP10/WP11) ──────────────────

func (b *Bindings) Corpus_ListCorpora(scope string) ([]corpusview.Corpus, error) {
	defer sentry.WrapBinding("Corpus_ListCorpora")()
	return b.api.Corpus().ListCorpora(b.ctx(), scope)
}
func (b *Bindings) Corpus_CreateCorpus(req corpusview.CreateRequest) (corpusview.Corpus, error) {
	defer sentry.WrapBinding("Corpus_CreateCorpus")()
	return b.api.Corpus().CreateCorpus(b.ctx(), req)
}
func (b *Bindings) Corpus_GetCorpus(corpusID string) (corpusview.Corpus, error) {
	defer sentry.WrapBinding("Corpus_GetCorpus")()
	return b.api.Corpus().GetCorpus(b.ctx(), corpusID)
}
func (b *Bindings) Corpus_DeleteCorpus(corpusID string) error {
	defer sentry.WrapBinding("Corpus_DeleteCorpus")()
	return b.api.Corpus().DeleteCorpus(b.ctx(), corpusID)
}
func (b *Bindings) Corpus_ListFiles(corpusID string) ([]corpusview.CorpusFile, error) {
	defer sentry.WrapBinding("Corpus_ListFiles")()
	return b.api.Corpus().ListFiles(b.ctx(), corpusID)
}
func (b *Bindings) Corpus_ListChunks(corpusID, fileID string) ([]corpusview.Chunk, error) {
	defer sentry.WrapBinding("Corpus_ListChunks")()
	return b.api.Corpus().ListChunks(b.ctx(), corpusID, fileID)
}
func (b *Bindings) Corpus_IngestPath(corpusID, path string, opts corpusview.IngestOptions) (corpusview.IngestStatus, error) {
	defer sentry.WrapBinding("Corpus_IngestPath")()
	return b.api.Corpus().IngestPath(b.ctx(), corpusID, path, opts)
}
func (b *Bindings) Corpus_JobStatus(jobID string) (corpusview.IngestStatus, error) {
	defer sentry.WrapBinding("Corpus_JobStatus")()
	return b.api.Corpus().JobStatus(b.ctx(), jobID)
}
func (b *Bindings) Corpus_Retrieve(corpusID string, req corpusview.RetrieveRequest) (corpusview.RetrieveResponse, error) {
	defer sentry.WrapBinding("Corpus_Retrieve")()
	return b.api.Corpus().Retrieve(b.ctx(), corpusID, req)
}

// ── agent graph (mission agent-kernel-graph; Bundle A WP06) ─────────

func (b *Bindings) Graph_ListGraphs(scope string) ([]graphview.GraphInfo, error) {
	defer sentry.WrapBinding("Graph_ListGraphs")()
	return b.api.Graph().ListGraphs(b.ctx(), scope)
}
func (b *Bindings) Graph_LoadGraph(id string) (graphview.GraphSpec, error) {
	defer sentry.WrapBinding("Graph_LoadGraph")()
	return b.api.Graph().LoadGraph(b.ctx(), id)
}
func (b *Bindings) Graph_SaveGraph(spec graphview.GraphSpec) error {
	defer sentry.WrapBinding("Graph_SaveGraph")()
	// initiator is hardcoded "user" — this is the desktop editor's
	// Wails-bound save path, the only initiator that exists on this
	// binding today. model-authored-graphs-01PMGA01 UNIT-4: a "user"
	// save is never gated by the FR-006 consent dial, so this call's
	// behaviour is byte-for-byte unchanged from before the gate existed
	// (AC-012).
	return b.api.Graph().SaveGraph(b.ctx(), spec, "user")
}
func (b *Bindings) Graph_DeleteGraph(id string) error {
	defer sentry.WrapBinding("Graph_DeleteGraph")()
	return b.api.Graph().DeleteGraph(b.ctx(), id)
}
func (b *Bindings) Graph_Validate(yaml string) (graphview.ValidationResult, error) {
	defer sentry.WrapBinding("Graph_Validate")()
	return b.api.Graph().Validate(b.ctx(), yaml)
}

// Graph_CheckEdge answers "may this edge be drawn?" for the visual
// canvas, at drag time (visual-graph-authoring-01PMUX01 WP03). Pure
// validation over the buffer the caller sends: it reads no state,
// starts nothing, and needs no lockdown guard.
func (b *Bindings) Graph_CheckEdge(graphJSON string, edge graphview.EdgeRef) (graphview.EdgeCheckResult, error) {
	defer sentry.WrapBinding("Graph_CheckEdge")()
	return b.api.Graph().CheckEdge(b.ctx(), graphJSON, edge)
}
func (b *Bindings) Graph_StartRun(req graphview.StartRunRequest) (graphview.StartRunResponse, error) {
	defer sentry.WrapBinding("Graph_StartRun")()
	// fleet-emergency-lockdown-01NDFSEX12 WP04: freeze graph execution during lockdown.
	if err := middleware.CheckLockdown(); err != nil {
		return graphview.StartRunResponse{}, err
	}
	return b.api.Graph().StartRun(b.ctx(), req)
}
func (b *Bindings) Graph_GetRunStatus(runID string) (graphview.RunStatus, error) {
	defer sentry.WrapBinding("Graph_GetRunStatus")()
	return b.api.Graph().GetRunStatus(b.ctx(), runID)
}
func (b *Bindings) Graph_GetRunTrace(runID string, since int64) ([]graphview.RunTraceEvent, error) {
	defer sentry.WrapBinding("Graph_GetRunTrace")()
	return b.api.Graph().GetRunTrace(b.ctx(), runID, since)
}
func (b *Bindings) Graph_Resume(runID, askResponse string) error {
	defer sentry.WrapBinding("Graph_Resume")()
	// fleet-emergency-lockdown-01NDFSEX12 WP04: freeze graph resume during lockdown.
	if err := middleware.CheckLockdown(); err != nil {
		return err
	}
	return b.api.Graph().Resume(b.ctx(), runID, askResponse)
}

// Graph_ResolveApproval resolves a paused run's pending approval node
// (approval-node-01PMZC12 UNIT-3, FR-003). Cedar-gated and audited
// inside the API layer; refuses when what's pending is an ask, not an
// approval.
func (b *Bindings) Graph_ResolveApproval(runID, nodeID string, approved bool, reason string) error {
	defer sentry.WrapBinding("Graph_ResolveApproval")()
	// fleet-emergency-lockdown-01NDFSEX12 WP04: freeze graph resume during lockdown.
	if err := middleware.CheckLockdown(); err != nil {
		return err
	}
	return b.api.Graph().ResolveApproval(b.ctx(), runID, nodeID, approved, reason)
}
func (b *Bindings) Graph_CancelRun(runID string) error {
	defer sentry.WrapBinding("Graph_CancelRun")()
	return b.api.Graph().CancelRun(b.ctx(), runID)
}

// Graph_MaterializeRun returns a completed run — including a chat turn —
// as a read-only graph spec (agentgraph-total-convergence-01PMGX01
// WP12). No lockdown guard: this reads recorded events, it starts
// nothing.
func (b *Bindings) Graph_MaterializeRun(runID string) (graphview.GraphSpec, error) {
	defer sentry.WrapBinding("Graph_MaterializeRun")()
	return b.api.Graph().MaterializeRun(b.ctx(), runID)
}

// ── compaction (agent-kernel-graph; Bundle D WP12/WP13) ───────────────

func (b *Bindings) Compaction_GetConfig(layer compactionview.Layer, scopeID string) (compactionview.Config, error) {
	defer sentry.WrapBinding("Compaction_GetConfig")()
	return b.api.Compaction().GetConfig(b.ctx(), layer, scopeID)
}
func (b *Bindings) Compaction_GetEffective(scope compactionview.ScopeKey) (compactionview.EffectiveConfig, error) {
	defer sentry.WrapBinding("Compaction_GetEffective")()
	return b.api.Compaction().GetEffective(b.ctx(), scope)
}
func (b *Bindings) Compaction_SetConfig(layer compactionview.Layer, scopeID string, cfg compactionview.Config) error {
	defer sentry.WrapBinding("Compaction_SetConfig")()
	return b.api.Compaction().SetConfig(b.ctx(), layer, scopeID, cfg)
}
func (b *Bindings) Compaction_TriggerManual(sessionID string, opts compactionview.ManualOpts) (compactionview.ManualResult, error) {
	defer sentry.WrapBinding("Compaction_TriggerManual")()
	return b.api.Compaction().TriggerManualCompaction(b.ctx(), sessionID, opts)
}
func (b *Bindings) Compaction_ListCustomStrategies() ([]compactionview.CustomStrategy, error) {
	defer sentry.WrapBinding("Compaction_ListCustomStrategies")()
	return b.api.Compaction().ListCustomStrategies(b.ctx())
}

// Compaction_GetTierExplain returns the static tier-explain payload the
// Settings panel renders in the "What does this mean?" disclosure on
// the compaction-aggressiveness dial (mission
// compaction-strategy-ui-01KQ8TDI §2.2 / §2.9). The numerics come from
// core/compactionpolicy.Tier() so the engine and UI never drift.
func (b *Bindings) Compaction_GetTierExplain() ([]compactionview.TierExplain, error) {
	defer sentry.WrapBinding("Compaction_GetTierExplain")()
	return b.api.Compaction().GetTierExplain(b.ctx())
}

// ── branches (agent-kernel-graph; Bundle B WP07/08) ───────────────────

func (b *Bindings) Branches_List(parentSessionID string) ([]branchesview.Branch, error) {
	defer sentry.WrapBinding("Branches_List")()
	return b.api.Branches().ListBranches(b.ctx(), parentSessionID)
}
func (b *Bindings) Branches_Create(opts branchesview.CreateBranchOptions) (branchesview.Branch, error) {
	defer sentry.WrapBinding("Branches_Create")()
	// The frontend may only stamp the human creation paths. "model_tool"
	// (kenaz__fork_conversation's adapter) and "auto_act" (the advice
	// hook) are internal provenance; a client-supplied value claiming
	// either would forge the audit record's answer to "who forked this".
	opts.CreationPath = branchesview.ClientCreationPath(opts.CreationPath)
	return b.api.Branches().CreateBranch(b.ctx(), opts)
}
func (b *Bindings) Branches_GetStatus(branchID string) (branchesview.BranchStatus, error) {
	defer sentry.WrapBinding("Branches_GetStatus")()
	return b.api.Branches().GetBranchStatus(b.ctx(), branchID)
}
func (b *Bindings) Branches_Merge(branchID string) error {
	defer sentry.WrapBinding("Branches_Merge")()
	return b.api.Branches().MergeBranch(b.ctx(), branchID)
}
func (b *Bindings) Branches_Abandon(branchID string) error {
	defer sentry.WrapBinding("Branches_Abandon")()
	return b.api.Branches().AbandonBranch(b.ctx(), branchID)
}
func (b *Bindings) Branches_RecommendModel(parentSessionID, taskHint, preference string) (branchesview.RecommendedModel, error) {
	defer sentry.WrapBinding("Branches_RecommendModel")()
	return b.api.Branches().RecommendModel(b.ctx(), parentSessionID, taskHint, preference)
}
func (b *Bindings) Branches_ProposeReintegrationSummary(branchSessionID string) (branchesview.ReintegrationProposal, error) {
	defer sentry.WrapBinding("Branches_ProposeReintegrationSummary")()
	return b.api.Branches().ProposeReintegrationSummary(b.ctx(), branchSessionID)
}
func (b *Bindings) Branches_CommitReintegration(opts branchesview.CommitReintegrationOptions) error {
	defer sentry.WrapBinding("Branches_CommitReintegration")()
	return b.api.Branches().CommitReintegration(b.ctx(), opts)
}
func (b *Bindings) Branches_SetAdvisorDismissed(sessionID string, dismissed bool) error {
	defer sentry.WrapBinding("Branches_SetAdvisorDismissed")()
	return b.api.Branches().SetAdvisorDismissed(b.ctx(), sessionID, dismissed)
}

// Branches_ListWithBranchTree returns a flat list of sessions with parent
// pointers for all branches in a project. The frontend builds the visual
// tree by grouping on parentSessionId. BranchDepth is pre-computed.
// (branching-ux-polish-01KQ8TD7 WP02/WP03)
func (b *Bindings) Branches_ListWithBranchTree(projectID string) ([]branchesview.SessionWithBranchPointer, error) {
	defer sentry.WrapBinding("Branches_ListWithBranchTree")()
	return b.api.Branches().ListWithBranchTree(b.ctx(), projectID)
}

// Subagent_Abort stops a dispatched sub-agent's underlying run and marks
// its task cancelled — the branch-scoped alias of Tasks_Abort
// (subagent-control-and-background-tasks-01PMZB11 UNIT-8). Gated by
// cedar.ActionToolSubagentAbort; idempotent against an already-terminal
// sub-agent.
func (b *Bindings) Subagent_Abort(branchID string) error {
	defer sentry.WrapBinding("Subagent_Abort")()
	return b.api.Branches().AbortSubagent(b.ctx(), branchID)
}

// Subagent_Steer appends a user message to a dispatched sub-agent's
// child session (UNIT-8). Gated by cedar.ActionToolSubagentSteer.
func (b *Bindings) Subagent_Steer(branchID, message string) error {
	defer sentry.WrapBinding("Subagent_Steer")()
	return b.api.Branches().SteerSubagent(b.ctx(), branchID, message)
}

// Subagent_Pause arms a dispatched sub-agent's turn-pause signal — it
// finishes the turn it is currently on and starts no further turn
// until Subagent_Resume clears the signal (subagent-control-and-
// background-tasks-01PMZB11 UNIT-8, owner ruling E-002). NOT
// immediate: a long turn already in flight keeps running; to stop
// spend right now use Subagent_Abort instead. Gated by
// cedar.ActionToolSubagentPause; idempotent against an already-paused
// sub-agent.
func (b *Bindings) Subagent_Pause(branchID string) error {
	defer sentry.WrapBinding("Subagent_Pause")()
	return b.api.Branches().PauseSubagent(b.ctx(), branchID)
}

// Subagent_Resume clears a dispatched sub-agent's turn-pause signal so
// its next turn begins again (UNIT-8). Gated by
// cedar.ActionToolSubagentResume; idempotent against a sub-agent that
// was not paused.
func (b *Bindings) Subagent_Resume(branchID string) error {
	defer sentry.WrapBinding("Subagent_Resume")()
	return b.api.Branches().ResumeSubagent(b.ctx(), branchID)
}

// ── workflows (mission workflows-01KQ8TDG, v0.3.0 beta) ───────────────

func (b *Bindings) Workflows_List() ([]workflowsview.Summary, error) {
	defer sentry.WrapBinding("Workflows_List")()
	return b.api.Workflows().List(b.ctx())
}
func (b *Bindings) Workflows_Get(id string) (workflowsview.Workflow, error) {
	defer sentry.WrapBinding("Workflows_Get")()
	return b.api.Workflows().Get(b.ctx(), id)
}
func (b *Bindings) Workflows_Run(id string, inputs map[string]string) (workflowsview.RunResult, error) {
	defer sentry.WrapBinding("Workflows_Run")()
	// fleet-emergency-lockdown-01NDFSEX12 WP04: freeze workflow execution during lockdown.
	if err := middleware.CheckLockdown(); err != nil {
		return workflowsview.RunResult{}, err
	}
	return b.api.Workflows().Run(b.ctx(), id, inputs)
}
func (b *Bindings) Workflows_Save(in workflowsview.SaveInput) (workflowsview.SaveOutput, error) {
	defer sentry.WrapBinding("Workflows_Save")()
	return b.api.Workflows().Save(b.ctx(), in)
}
func (b *Bindings) Workflows_Delete(id string) error {
	defer sentry.WrapBinding("Workflows_Delete")()
	return b.api.Workflows().Delete(b.ctx(), id)
}

// ── workflow scheduler (workflows-agentic-01KW2D3X WP02) ──────────────

func (b *Bindings) Workflows_ScheduleSet(in workflowsview.ScheduleSetInput) error {
	defer sentry.WrapBinding("Workflows_ScheduleSet")()
	return b.api.Workflows().ScheduleSet(b.ctx(), in)
}
func (b *Bindings) Workflows_ScheduleClear(workflowID string) error {
	defer sentry.WrapBinding("Workflows_ScheduleClear")()
	return b.api.Workflows().ScheduleClear(b.ctx(), workflowID)
}
func (b *Bindings) Workflows_ScheduleList() ([]workflowsview.ScheduleEntry, error) {
	defer sentry.WrapBinding("Workflows_ScheduleList")()
	return b.api.Workflows().ScheduleList(b.ctx())
}
func (b *Bindings) Workflows_RunNow(workflowID string) (workflowsview.RunSummary, error) {
	defer sentry.WrapBinding("Workflows_RunNow")()
	// fleet-emergency-lockdown-01NDFSEX12 WP04: freeze workflow execution during lockdown.
	if err := middleware.CheckLockdown(); err != nil {
		return workflowsview.RunSummary{}, err
	}
	return b.api.Workflows().RunNow(b.ctx(), workflowID)
}

// ── workflow scheduled-inbox (workflow-extensions-01KW2D3Y WP01) ──────

func (b *Bindings) Workflows_ScheduleRunHistory(workflowID string, limit int) ([]workflowsview.RunSummary, error) {
	defer sentry.WrapBinding("Workflows_ScheduleRunHistory")()
	return b.api.Workflows().ScheduleRunHistory(b.ctx(), workflowID, limit)
}
func (b *Bindings) Workflows_ScheduleNextFire(workflowID string) (string, error) {
	defer sentry.WrapBinding("Workflows_ScheduleNextFire")()
	t, err := b.api.Workflows().ScheduleNextFire(b.ctx(), workflowID)
	if err != nil || t.IsZero() {
		return "", err
	}
	return t.UTC().Format("2006-01-02T15:04:05Z"), nil
}
func (b *Bindings) Workflows_CancelRun(runID string) error {
	defer sentry.WrapBinding("Workflows_CancelRun")()
	return b.api.Workflows().CancelRun(b.ctx(), runID)
}

// ── workflow catalog bindings (p0-wiring-fixes WP02) ──────────────────────
// Workflows_CatalogList was deleted by install-framework-01DOGF0B WP05: the
// shipped templates are listed by Capability_List (the workflow provider
// reads the same catalog seam), and the Workflows › Catalog browse tab it
// fed is retired.

// Workflows_CatalogGet returns the full YAML source + entry metadata for
// the catalog item identified by id. The preview drawer uses this to render
// the install confirmation and the YAML diff.
func (b *Bindings) Workflows_CatalogGet(id string) (workflowsview.CatalogPreview, error) {
	defer sentry.WrapBinding("Workflows_CatalogGet")()
	return b.api.Workflows().Catalog_Get(b.ctx(), id)
}

// Workflows_CatalogInstall copies the catalog item identified by id into
// the user's workflow store and optionally arms a cron schedule. Returns
// ErrNotFound when id is unknown; returns ErrCatalogUnavailable when no
// catalog backend is wired.
func (b *Bindings) Workflows_CatalogInstall(id string) (workflowsview.CatalogInstallResult, error) {
	defer sentry.WrapBinding("Workflows_CatalogInstall")()
	return installWorkflowTemplate(b.ctx(), b.api.Capabilities().Framework(), id)
}

// ── scheduled chat runs (scheduled-chat-runs-01KX5R8B, WP04) ──────────

func (b *Bindings) ScheduledChat_Create(in scheduledchatview.CreateInput) (scheduledchatview.ChatRunEntry, error) {
	defer sentry.WrapBinding("ScheduledChat_Create")()
	return b.api.ScheduledChat().Create(b.ctx(), in)
}
func (b *Bindings) ScheduledChat_Update(in scheduledchatview.UpdateInput) (scheduledchatview.ChatRunEntry, error) {
	defer sentry.WrapBinding("ScheduledChat_Update")()
	return b.api.ScheduledChat().Update(b.ctx(), in)
}
func (b *Bindings) ScheduledChat_Delete(id string) error {
	defer sentry.WrapBinding("ScheduledChat_Delete")()
	return b.api.ScheduledChat().Delete(b.ctx(), id)
}
func (b *Bindings) ScheduledChat_List() ([]scheduledchatview.ChatRunEntry, error) {
	defer sentry.WrapBinding("ScheduledChat_List")()
	return b.api.ScheduledChat().List(b.ctx())
}
func (b *Bindings) ScheduledChat_Get(id string) (scheduledchatview.ChatRunEntry, error) {
	defer sentry.WrapBinding("ScheduledChat_Get")()
	return b.api.ScheduledChat().Get(b.ctx(), id)
}
func (b *Bindings) ScheduledChat_RunNow(id string) (scheduledchatview.RunSummary, error) {
	defer sentry.WrapBinding("ScheduledChat_RunNow")()
	return b.api.ScheduledChat().RunNow(b.ctx(), id)
}
func (b *Bindings) ScheduledChat_History(id string, limit int) ([]scheduledchatview.RunSummary, error) {
	defer sentry.WrapBinding("ScheduledChat_History")()
	return b.api.ScheduledChat().History(b.ctx(), id, limit)
}
func (b *Bindings) ScheduledChat_SetEnabled(id string, enabled bool) error {
	defer sentry.WrapBinding("ScheduledChat_SetEnabled")()
	return b.api.ScheduledChat().SetEnabled(b.ctx(), id, enabled)
}

// ScheduledChat_DefaultModel reports what "active default" resolves to
// for a schedule with no model override — the same resolution the
// dispatcher applies at fire time.
func (b *Bindings) ScheduledChat_DefaultModel() (scheduledchatview.DefaultModel, error) {
	defer sentry.WrapBinding("ScheduledChat_DefaultModel")()
	return b.api.ScheduledChat().DefaultModel(b.ctx())
}

// ── blocked permission requests (model-scheduled-jobs-01PMSJ01 WP07) ─

func (b *Bindings) BlockedRequests_ListPending() ([]blockedrequestsview.PendingRequest, error) {
	defer sentry.WrapBinding("BlockedRequests_ListPending")()
	return b.api.BlockedRequests().ListPending(b.ctx())
}
func (b *Bindings) BlockedRequests_Grant(id string) error {
	defer sentry.WrapBinding("BlockedRequests_Grant")()
	return b.api.BlockedRequests().Grant(b.ctx(), id)
}
func (b *Bindings) BlockedRequests_Dismiss(id string) error {
	defer sentry.WrapBinding("BlockedRequests_Dismiss")()
	return b.api.BlockedRequests().Dismiss(b.ctx(), id)
}

// ── update (mission auto-update, v0.4.0 WP03) ─────────────────────────
//
// TODO: regenerate via `wails generate module` once the WP04 + WP05 UI
// lands. Hand-added in WP03 so the frontend updateClient.ts has typed
// bindings to consume.

func (b *Bindings) Update_Status() (updateview.StatusOutput, error) {
	defer sentry.WrapBinding("Update_Status")()
	return b.api.Update().Status(b.ctx())
}
func (b *Bindings) Update_StartCheck() error {
	defer sentry.WrapBinding("Update_StartCheck")()
	return b.api.Update().StartCheck(b.ctx())
}
func (b *Bindings) Update_StartDownload() error {
	defer sentry.WrapBinding("Update_StartDownload")()
	return b.api.Update().StartDownload(b.ctx())
}
func (b *Bindings) Update_Apply() error {
	defer sentry.WrapBinding("Update_Apply")()
	return b.api.Update().Apply(b.ctx())
}
func (b *Bindings) Update_SkipVersion(version string) error {
	defer sentry.WrapBinding("Update_SkipVersion")()
	return b.api.Update().SkipVersion(b.ctx(), version)
}
func (b *Bindings) Update_ListSkippedVersions() ([]string, error) {
	defer sentry.WrapBinding("Update_ListSkippedVersions")()
	return b.api.Update().ListSkippedVersions(b.ctx())
}
func (b *Bindings) Update_UnskipVersion(version string) error {
	defer sentry.WrapBinding("Update_UnskipVersion")()
	return b.api.Update().UnskipVersion(b.ctx(), version)
}

// ── nodes (manifest-driven node catalog; WP07) ────────────────────────

func (b *Bindings) Nodes_Catalog() ([]nodesview.NodeManifestSummary, error) {
	defer sentry.WrapBinding("Nodes_Catalog")()
	return b.api.Nodes().Catalog(b.ctx())
}
func (b *Bindings) Nodes_Get(id string) (nodesview.NodeManifestDetail, error) {
	defer sentry.WrapBinding("Nodes_Get")()
	return b.api.Nodes().Get(b.ctx(), id)
}
func (b *Bindings) Nodes_ReloadOverrides() (nodesview.ReloadResult, error) {
	defer sentry.WrapBinding("Nodes_ReloadOverrides")()
	return b.api.Nodes().ReloadOverrides(b.ctx())
}
func (b *Bindings) Nodes_ListUserOverrides() ([]nodesview.UserOverrideInfo, error) {
	defer sentry.WrapBinding("Nodes_ListUserOverrides")()
	return b.api.Nodes().ListUserOverrides(b.ctx())
}
func (b *Bindings) Nodes_Doctor() (nodesview.DoctorReport, error) {
	defer sentry.WrapBinding("Nodes_Doctor")()
	return b.api.Nodes().Doctor(b.ctx())
}

// ── cedarpolicy (snippet writer/revoker; WP09) ────────────────────────

// CedarPolicy_WriteSnippet writes body to <DataDir>/policy/<name> after
// validating the filename. Triggers engine reload best-effort.
func (b *Bindings) CedarPolicy_WriteSnippet(name string, body string) error {
	defer sentry.WrapBinding("CedarPolicy_WriteSnippet")()
	return b.api.CedarPolicy().WritePolicySnippet(b.ctx(), name, body)
}

// CedarPolicy_RevokeSnippet deletes <DataDir>/policy/<name> after
// validating the filename. Triggers engine reload best-effort.
func (b *Bindings) CedarPolicy_RevokeSnippet(name string) error {
	defer sentry.WrapBinding("CedarPolicy_RevokeSnippet")()
	return b.api.CedarPolicy().RevokePolicySnippet(b.ctx(), name)
}

// ── cedarpolicy editor (cedar-policy-editor-ui-01KQ8TD6 WP01) ────────────

// CedarPolicy_Get reads the source of a single policy file.
// For embedded defaults, reads from the embedded FS and returns ReadOnly=true.
// For on-disk user policies, reads from <DataDir>/policy/<name>.
func (b *Bindings) CedarPolicy_Get(name string) (cedarpolicyview.PolicyFileDetail, error) {
	defer sentry.WrapBinding("CedarPolicy_Get")()
	return b.api.CedarPolicy().GetPolicy(b.ctx(), name)
}

// CedarPolicy_Save validates source via the Cedar parser and, on success,
// atomically writes it to <DataDir>/policy/<name>. Returns ParseResult with
// diagnostics; never writes when parse fails.
func (b *Bindings) CedarPolicy_Save(name string, source string) (cedarpolicyview.ParseResult, error) {
	defer sentry.WrapBinding("CedarPolicy_Save")()
	return b.api.CedarPolicy().SavePolicy(b.ctx(), name, source)
}

// CedarPolicy_Delete removes <DataDir>/policy/<name>. Fails for protected
// embedded defaults.
func (b *Bindings) CedarPolicy_Delete(name string) error {
	defer sentry.WrapBinding("CedarPolicy_Delete")()
	return b.api.CedarPolicy().DeletePolicy(b.ctx(), name)
}

// CedarPolicy_Validate parses source without touching disk. Used by the
// editor's debounced live-validation indicator.
func (b *Bindings) CedarPolicy_Validate(source string) (cedarpolicyview.ParseResult, error) {
	defer sentry.WrapBinding("CedarPolicy_Validate")()
	return b.api.CedarPolicy().ValidatePolicy(b.ctx(), source)
}

// CedarPolicy_InstallTemplate copies a shipped Cedar template from the
// embedded policies/ directory to <DataDir>/policy/<destName>.
// Returns an error when the destination already exists.
func (b *Bindings) CedarPolicy_InstallTemplate(templateName string, destName string) (cedarpolicyview.PolicyFileDetail, error) {
	defer sentry.WrapBinding("CedarPolicy_InstallTemplate")()
	return b.api.CedarPolicy().InstallTemplate(b.ctx(), templateName, destName)
}

// CedarPolicy_ListPlanModeActions returns the canonical Cedar action
// strings denied while plan_mode posture is active. Used by the Cedar
// editor UI's plan-mode reference panel.
// (plan-mode-posture-01KZNP3F WP08)
func (b *Bindings) CedarPolicy_ListPlanModeActions() ([]string, error) {
	defer sentry.WrapBinding("CedarPolicy_ListPlanModeActions")()
	return b.api.CedarPolicy().ListPlanModeActions(b.ctx())
}

// ── search (cross-session-search mission) ─────────────────────────────

// Search_Sessions executes a full-text search across all session
// messages via the FTS5 messages_fts virtual table.
//
// query is sanitised (empty/whitespace → empty result). filters is
// optional; zero values mean "no filter".
func (b *Bindings) Search_Sessions(query string, filters searchview.SearchFilters) ([]searchview.SearchHit, error) {
	defer sentry.WrapBinding("Search_Sessions")()
	return b.api.Search().Search(b.ctx(), query, filters)
}

// Search_Unified fans out across all five corpora (messages, artifacts,
// memory, corpus, audit) in parallel and returns a merged, scored result
// list. filters.Corpora narrows which corpora are queried; an empty slice
// enables all sources.
//
// query is sanitised server-side; empty/whitespace-only returns an empty
// result without error. The raw query never appears in audit emission.
func (b *Bindings) Search_Unified(query string, filters searchview.SearchFilters) ([]searchview.SearchHit, error) {
	defer sentry.WrapBinding("Search_Unified")()
	return b.api.Search().UnifiedSearch(b.ctx(), query, filters)
}

// ── autonomy (autonomy-dial-01KR3M2A WP03) ────────────────────────────

// Settings_GetAutonomy returns the persisted global autonomy.Layer.
func (b *Bindings) Settings_GetAutonomy() (autonomy.Layer, error) {
	defer sentry.WrapBinding("Settings_GetAutonomy")()
	return b.api.Settings().LoadAutonomyProfile(b.ctx())
}

// Settings_SetAutonomy persists the global autonomy.Layer.
func (b *Bindings) Settings_SetAutonomy(layer autonomy.Layer) error {
	defer sentry.WrapBinding("Settings_SetAutonomy")()
	return b.api.Settings().SaveAutonomyProfile(b.ctx(), layer)
}

// Projects_GetAutonomy returns the project's persisted autonomy.Layer
// override.
func (b *Bindings) Projects_GetAutonomy(projectID string) (autonomy.Layer, error) {
	defer sentry.WrapBinding("Projects_GetAutonomy")()
	return b.api.Projects().LoadAutonomyProfile(b.ctx(), projectID)
}

// Projects_SetAutonomy persists the project's autonomy.Layer override.
func (b *Bindings) Projects_SetAutonomy(projectID string, layer autonomy.Layer) error {
	defer sentry.WrapBinding("Projects_SetAutonomy")()
	return b.api.Projects().SaveAutonomyProfile(b.ctx(), projectID, layer)
}

// Projects_GetToolExposure returns the project's tool-exposure override
// layer; the empty layer when none is set.
func (b *Bindings) Projects_GetToolExposure(projectID string) (toolexposure.Exposure, error) {
	defer sentry.WrapBinding("Projects_GetToolExposure")()
	return b.api.Projects().GetToolExposure(b.ctx(), projectID)
}

// Projects_SetToolExposure persists the project's tool-exposure
// override layer; an empty layer clears it. Unknown tiers are refused.
func (b *Bindings) Projects_SetToolExposure(projectID string, exposure toolexposure.Exposure) error {
	defer sentry.WrapBinding("Projects_SetToolExposure")()
	return b.api.Projects().SetToolExposure(b.ctx(), projectID, exposure)
}

// Sessions_GetAutonomy returns the session's persisted autonomy.Layer
// override.
func (b *Bindings) Sessions_GetAutonomy(sessionID string) (autonomy.Layer, error) {
	defer sentry.WrapBinding("Sessions_GetAutonomy")()
	return b.api.Sessions().LoadAutonomyProfile(b.ctx(), sessionID)
}

// Sessions_SetAutonomy persists the session's autonomy.Layer override.
func (b *Bindings) Sessions_SetAutonomy(sessionID string, layer autonomy.Layer) error {
	defer sentry.WrapBinding("Sessions_SetAutonomy")()
	return b.api.Sessions().SaveAutonomyProfile(b.ctx(), sessionID, layer)
}

// Sessions_ResolveAutonomy folds global → project → session layers.
func (b *Bindings) Sessions_ResolveAutonomy(sessionID string) (sessions.ResolvedAutonomy, error) {
	defer sentry.WrapBinding("Sessions_ResolveAutonomy")()
	return b.api.Sessions().ResolveAutonomy(b.ctx(), sessionID)
}

// ── storage health (v0.5.1 migration-doctor) ───────────────────────────

// Storage_GetMigrationDriftReport reads the harness_migrations ledger and
// the registered migration set, compares them, and returns every
// discrepancy. Never modifies the database. Read by the Settings issue
// banner's database provider (frontend/src/lib/settingsIssues.ts, rendered
// by SettingsIssuesBanner.vue on every settings page).
func (b *Bindings) Storage_GetMigrationDriftReport() (storageview.DriftReport, error) {
	defer sentry.WrapBinding("Storage_GetMigrationDriftReport")()
	return b.api.Storage().GetMigrationDriftReport(b.ctx())
}

// Storage_ApplyDriftFix repairs an id_mismatch drift entry for the given
// version. It backs up data.db, then UPDATEs the ledger row's id to the
// expected value. Returns an error for ledger_only / code_only entries
// (those require manual intervention).
func (b *Bindings) Storage_ApplyDriftFix(version int) error {
	defer sentry.WrapBinding("Storage_ApplyDriftFix")()
	return b.api.Storage().ApplyDriftFix(b.ctx(), version)
}

// ── onboarding (harness-self-mcp-onboarding-01KQ8TDU WP08) ───────────────

// Onboarding_State returns the boot-time OnboardingState the frontend reads
// to decide whether to mount the dialog (firstRun) or show the
// "Reconfigure with assistant" entry in Settings.
func (b *Bindings) Onboarding_State() (onboardingview.OnboardingState, error) {
	defer sentry.WrapBinding("Onboarding_State")()
	return b.api.Onboarding().State(b.ctx())
}

// Onboarding_Begin returns the initial FSM card without consuming an event.
// The OnboardingDialog calls this when it mounts so the welcome screen
// renders immediately.
func (b *Bindings) Onboarding_Begin() (onboardingview.StepResponse, error) {
	defer sentry.WrapBinding("Onboarding_Begin")()
	return b.api.Onboarding().Begin(b.ctx())
}

// Onboarding_Step advances the Phase-1 FSM by one event (e.g. pick-provider,
// enter-api-key, test-connection). Returns the next Card descriptor.
func (b *Bindings) Onboarding_Step(req onboardingview.StepRequest) (onboardingview.StepResponse, error) {
	defer sentry.WrapBinding("Onboarding_Step")()
	return b.api.Onboarding().Step(b.ctx(), req)
}

// Onboarding_Dismiss marks onboarding as completed so the dialog will not
// auto-show again. Idempotent.
func (b *Bindings) Onboarding_Dismiss() error {
	defer sentry.WrapBinding("Onboarding_Dismiss")()
	return b.api.Onboarding().Dismiss(b.ctx())
}

// Onboarding_RestartPhase2 spawns a kind=onboarding session with the
// harness-self MCP enabled and the chosen starter's system prompt. Called
// when the user picks a starter from the dialog OR clicks "Reconfigure with
// assistant" in Settings. Returns the new session id.
func (b *Bindings) Onboarding_RestartPhase2(req onboardingview.RestartPhase2Request) (onboardingview.RestartPhase2Response, error) {
	defer sentry.WrapBinding("Onboarding_RestartPhase2")()
	return b.api.Onboarding().RestartPhase2(b.ctx(), req)
}

// Onboarding_ListStarters returns the curated starter prompts (title,
// description, recommended provider/model/recipes). The dialog renders
// these as cards; the system-prompt body is withheld and resolved
// server-side when RestartPhase2 fires.
func (b *Bindings) Onboarding_ListStarters() ([]onboardingview.StarterSummary, error) {
	defer sentry.WrapBinding("Onboarding_ListStarters")()
	return b.api.Onboarding().ListStarters(b.ctx())
}

// Onboarding_AcceptHandoffHint stores a non-authenticating hint from the Fleet
// welcome page. Called on startup when a kameas:// deep-link or --onboarding-token
// CLI flag is detected. Returns nil when fleet is disabled or the hint is empty.
//
// DEFERRED FLEET INTEGRATION (WP04): the Fleet welcome page is not yet deployed.
// This binding accepts hints now so a future fleet update can call it without a
// harness release.
func (b *Bindings) Onboarding_AcceptHandoffHint(hint onboardingview.HandoffHint) error {
	defer sentry.WrapBinding("Onboarding_AcceptHandoffHint")()
	return b.api.Onboarding().AcceptHandoffHint(b.ctx(), hint)
}

// Onboarding_GetHandoffHint returns the most recently stored HandoffHint.
// NARROWED (controls-and-readouts-that-tell-the-truth-01PMZ808 UNIT-14
// WP19, C2V-22, 2026-08-21): no account step exists in the frontend
// today and this binding has zero `.vue` callers.
func (b *Bindings) Onboarding_GetHandoffHint() (onboardingview.HandoffHint, error) {
	defer sentry.WrapBinding("Onboarding_GetHandoffHint")()
	return b.api.Onboarding().GetHandoffHint(b.ctx())
}

// Onboarding_RecordProgress records a named onboarding step as complete
// so the Fleet shared checklist can be kept in sync (best-effort; errors
// are non-fatal).
//
// NARROWED (controls-and-readouts-that-tell-the-truth-01PMZ808 UNIT-14
// WP19, C2V-23, 2026-08-21): this used to say "the frontend calls this
// after each milestone" — it does not; zero `.vue` callers. The Go
// implementation (core/rpc/views/onboarding/impl.go) calls it
// internally at its own milestone transitions
// (ProgressStepProviderConfigured, ProgressStepAccountConnected,
// ProgressStepGuidedActionShown, ProgressStepBootstrapRun). The binding
// is still exported on WailsBindingsLike/HarnessClient and is not dead
// — it is exercised, just not from where the doc claimed.
//
// DEFERRED FLEET INTEGRATION (WP07): the Fleet progress-mirror endpoint is not
// yet deployed. Recording is local-only until the fleet side ships.
func (b *Bindings) Onboarding_RecordProgress(step onboardingview.ProgressStep) error {
	defer sentry.WrapBinding("Onboarding_RecordProgress")()
	return b.api.Onboarding().RecordProgress(b.ctx(), step)
}

// Onboarding_RunBootstrap kicks a context-bootstrap run over the consented
// connector ids from the onboarding bootstrap step, blocks until it finishes,
// and marks the bootstrap_run milestone complete. Returns the run id.
// (context-bootstrap-harness-integration WP06)
func (b *Bindings) Onboarding_RunBootstrap(consentedSources []string) (string, error) {
	defer sentry.WrapBinding("Onboarding_RunBootstrap")()
	if err := middleware.CheckLockdown(); err != nil {
		return "", err
	}
	return b.api.Onboarding().RunBootstrap(b.ctx(), consentedSources)
}

// ── context-bootstrap (context-bootstrap-harness-integration, WP05) ───

// ContextBootstrap_Start kicks a context-bootstrap run over the consented
// connector ids. Returns the run id + recipe version. Gated by Cedar
// (ActionContextBootstrapRun) when the policy engine is initialized,
// default-allow otherwise (e.g. OSS builds without a Cedar data directory).
func (b *Bindings) ContextBootstrap_Start(req StartBootstrapRunRequest) (StartBootstrapRunResult, error) {
	defer sentry.WrapBinding("ContextBootstrap_Start")()
	if err := middleware.CheckLockdown(); err != nil {
		return StartBootstrapRunResult{}, err
	}
	return b.api.ContextBootstrap().StartRun(b.ctx(), req)
}

// ContextBootstrap_Status returns the latest run status snapshot for live
// progress polling (the primary progress channel is the
// "contextbootstrap:progress" broker stream).
func (b *Bindings) ContextBootstrap_Status() (contextbootstrap.RunStatus, error) {
	defer sentry.WrapBinding("ContextBootstrap_Status")()
	return b.api.ContextBootstrap().Status(b.ctx())
}

// ContextBootstrap_Resume resumes a paused/interrupted run by id.
func (b *Bindings) ContextBootstrap_Resume(runID string) (StartBootstrapRunResult, error) {
	defer sentry.WrapBinding("ContextBootstrap_Resume")()
	if err := middleware.CheckLockdown(); err != nil {
		return StartBootstrapRunResult{}, err
	}
	return b.api.ContextBootstrap().Resume(b.ctx(), runID)
}

// ContextBootstrap_Health returns the context-graph health rollup for the
// compact context-health card (total nodes, by-source counts, last sync,
// connected sources, latest run).
func (b *Bindings) ContextBootstrap_Health() (corefleet.ContextHealth, error) {
	defer sentry.WrapBinding("ContextBootstrap_Health")()
	return b.api.ContextBootstrap().Health(b.ctx())
}

// ContextBootstrap_Sources lists the connectors a bootstrap run could
// read right now (recipe connectors whose MCP server is running). The
// onboarding consent step offers only these, none pre-selected.
func (b *Bindings) ContextBootstrap_Sources() ([]BootstrapSource, error) {
	defer sentry.WrapBinding("ContextBootstrap_Sources")()
	return b.api.ContextBootstrap().Sources(b.ctx())
}

// ── elicit (ask-user-question-interactive-01KZNP3G, WP04) ─────────────

// Elicit_SubmitAnswer resolves a pending ask-user-question elicitation.
// requestID was emitted on the "elicit:pending" broker topic when the
// model called kenaz__ask_user_question; answerJSON is the user's answer
// (a JSON-encoded value matching the question kind), or null when
// cancelled is true. The blocking OpenDialog call on the Go side returns
// after this method resolves the pending channel.
func (b *Bindings) Elicit_SubmitAnswer(requestID string, answerJSON json.RawMessage, cancelled bool) error {
	defer sentry.WrapBinding("Elicit_SubmitAnswer")()
	return b.api.Elicit().SubmitAnswer(b.ctx(), requestID, answerJSON, cancelled)
}

// Elicit_SubmitWizardStep records one question's answer in a multi-step wizard
// (WP05). requestID identifies the in-flight OpenWizard call; questionID is
// the id of the question being answered; answerJSON is the user's answer;
// dismissed is true when the user cancels the wizard mid-flow.
//
// The wizard resolves automatically when all visible questions are answered.
// When dismissed, the partial set of answers is returned to the model as
// answered_so_far in the WizardAnswer.
func (b *Bindings) Elicit_SubmitWizardStep(requestID string, questionID string, answerJSON json.RawMessage, dismissed bool) error {
	defer sentry.WrapBinding("Elicit_SubmitWizardStep")()
	return b.api.Elicit().SubmitWizardStep(b.ctx(), requestID, questionID, answerJSON, dismissed)
}

// Elicit_RegisterDeferred registers a deferred ask for a session and returns
// immediately with DeferredResult{Deferred:true, AskID:…} (WP06).
// The model can use AskID to retrieve the answer later via
// __ask_get_result(ask_id). A chat-header pill appears for the user.
func (b *Bindings) Elicit_RegisterDeferred(sessionID string, req elicitview.ElicitRequest) (elicitview.DeferredResult, error) {
	defer sentry.WrapBinding("Elicit_RegisterDeferred")()
	return b.api.Elicit().RegisterDeferred(b.ctx(), sessionID, req)
}

// Elicit_AnswerDeferred records the user's answer for a deferred ask (WP06).
// Returns the system_reminder text to inject into the next LLM turn.
func (b *Bindings) Elicit_AnswerDeferred(askID string, answer any) (string, error) {
	defer sentry.WrapBinding("Elicit_AnswerDeferred")()
	return b.api.Elicit().AnswerDeferred(b.ctx(), askID, answer)
}

// Elicit_ListPending returns in-flight elicitation request IDs so the
// frontend can reconcile its dialog queue on reconnect / hot reload.
func (b *Bindings) Elicit_ListPending() ([]elicitview.ElicitRequest, error) {
	defer sentry.WrapBinding("Elicit_ListPending")()
	return b.api.Elicit().ListPending(b.ctx())
}

// ── confirm-each (confirm-each-enforcement-01PMAG05, WP02/WP03) ──────
//
// The return leg of the tool-confirmation pause. A `confirm_each`
// verdict parks the tool call and publishes a ConfirmRequest on
// "tool:confirm-pending"; these five methods are every way the user's
// answer can come back.
//
// Nothing here carries argument VALUES in either direction — the
// outbound payload is a structural args summary (toolloop.SummarizeArgs)
// and the inbound direction carries only ids, a boolean, and a short
// reason string.

// Confirm_Resolve answers one pending row.
//
// sessionID + callID identify the row (both arrived on the
// "tool:confirm-pending" event). approved=false denies: the parked call
// returns a tool error the model can read. reason is an optional short
// explanation carried into that error. rememberSession records a
// per-tool, per-session grant so the same tool does not ask again for
// the rest of the session — honoured only on an approval, and held in
// process memory, never written to disk.
//
// Returns toolloop.ErrUnknownConfirmation when the row was already
// answered (double-click, stale dialog, batch cancelled elsewhere).
func (b *Bindings) Confirm_Resolve(sessionID string, callID string, approved bool, reason string, rememberSession bool) error {
	defer sentry.WrapBinding("Confirm_Resolve")()
	return b.api.Confirm().Resolve(b.ctx(), sessionID, callID, approved, reason, rememberSession)
}

// Advice_Respond is laya-advisors-01LAYA001 WP07's chip response
// binding: action is "accept" or "dismiss". Returns the newly created
// child session id for a branch_now accept (empty string otherwise) —
// see core/rpc/advice_respond.go for the full contract.
func (b *Bindings) Advice_Respond(sessionID string, kindID string, action string) (string, error) {
	defer sentry.WrapBinding("Advice_Respond")()
	return b.api.Advice_Respond(b.ctx(), sessionID, kindID, action)
}

// Confirm_ResolveAlways approves one row AND writes a DURABLE allow rule
// for its (server, tool) — the modal's visually-separated "always allow"
// control.
//
// A separate binding rather than a flag on Confirm_Resolve because it is
// a separate act with a different blast radius: the rule survives
// restarts and is revoked from Settings → Permissions, not from the
// dialog. Keeping the surfaces distinct means a UI bug in the
// remember-checkbox wiring cannot silently persist a policy.
func (b *Bindings) Confirm_ResolveAlways(sessionID string, callID string, reason string) error {
	defer sentry.WrapBinding("Confirm_ResolveAlways")()
	return b.api.Confirm().ResolveAlways(b.ctx(), sessionID, callID, reason)
}

// Confirm_ApproveBatch approves every row still parked under batchID and
// returns how many it resolved. Backs the modal's approve-all button.
// Rows the user already answered individually are untouched.
func (b *Bindings) Confirm_ApproveBatch(batchID string, rememberSession bool) (int, error) {
	defer sentry.WrapBinding("Confirm_ApproveBatch")()
	return b.api.Confirm().ApproveBatch(b.ctx(), batchID, rememberSession)
}

// Confirm_CancelBatch DENIES every row still parked under batchID and
// returns how many it resolved. This is the dismissal / window-close
// path: explicit dismissal resolves to deny, never to allow (FR-003).
//
// Elapsed time never calls this. An unanswered dialog leaves the run
// parked until the user comes back — Confirm_ListPending is how the
// modal is rebuilt after a reload.
func (b *Bindings) Confirm_CancelBatch(batchID string, reason string) (int, error) {
	defer sentry.WrapBinding("Confirm_CancelBatch")()
	return b.api.Confirm().CancelBatch(b.ctx(), batchID, reason)
}

// Confirm_ListPending returns the rows currently parked so the frontend
// can re-render a modal that was open before a reload or a dropped
// connection. Empty sessionID returns every session's rows.
func (b *Bindings) Confirm_ListPending(sessionID string) ([]confirmview.PendingConfirmation, error) {
	defer sentry.WrapBinding("Confirm_ListPending")()
	return b.api.Confirm().ListPending(b.ctx(), sessionID)
}

// ── secrets (model-secret-references-01KW7M5A, WP10) ─────────────────

// Secrets_List returns all currently exposed secrets for the session.
// Plaintext is never included in the result (FR-005a). The Ref field
// contains the @secret:<locator> token the model writes in tool args.
func (b *Bindings) Secrets_List() ([]secretsview.SecretRow, error) {
	defer sentry.WrapBinding("Secrets_List")()
	return b.api.Secrets().ListSecrets(b.ctx())
}

// Secrets_Expose adds a new secret to the model-accessible exposure
// index. The plaintext in req is zeroed server-side before this method
// returns; it never re-enters the conversation context.
func (b *Bindings) Secrets_Expose(req secretsview.ExposeRequest) error {
	defer sentry.WrapBinding("Secrets_Expose")()
	return b.api.Secrets().ExposeSecret(b.ctx(), req)
}

// Secrets_Revoke removes a secret from the exposure index by locator.
// Returns an error when the locator is not currently exposed.
func (b *Bindings) Secrets_Revoke(locator string) error {
	defer sentry.WrapBinding("Secrets_Revoke")()
	return b.api.Secrets().RevokeSecret(b.ctx(), locator)
}

// ── local runtime settings (local-model-runtimes-01KQ8VMZ WP07) ─────────

// Settings_GetLocalRuntimeRAMOverrideGB returns the user-supplied RAM
// override in GiB (0 = use detected system RAM).
// (local-model-runtimes-01KQ8VMZ WP07)
func (b *Bindings) Settings_GetLocalRuntimeRAMOverrideGB() (float64, error) {
	defer sentry.WrapBinding("Settings_GetLocalRuntimeRAMOverrideGB")()
	if b.storeFn == nil {
		return 0, nil
	}
	s, err := b.storeFn().LoadAll()
	if err != nil {
		return 0, err
	}
	return s.LocalRuntimeRAMOverrideGB, nil
}

// Settings_SetLocalRuntimeRAMOverrideGB persists the RAM override. Zero
// disables the override (falls back to detected). Negative values are
// clamped to zero before save.
// (local-model-runtimes-01KQ8VMZ WP07)
func (b *Bindings) Settings_SetLocalRuntimeRAMOverrideGB(gb float64) error {
	defer sentry.WrapBinding("Settings_SetLocalRuntimeRAMOverrideGB")()
	if b.storeFn == nil {
		return nil
	}
	return settings.Update(b.storeFn(), func(s *settings.Settings) error {
		if gb < 0 {
			gb = 0
		}
		s.LocalRuntimeRAMOverrideGB = gb
		return nil
	})
}

// LLM_ListDetectedLocalRuntimes returns the current local runtime detection
// snapshot (cached for 5 min). Returns an empty slice when the feature flag
// is off (HARNESS_LOCAL_RUNTIMES=0).
// (local-model-runtimes-01KQ8VMZ WP04)
func (b *Bindings) LLM_ListDetectedLocalRuntimes() ([]llm.LocalRuntimeInfo, error) {
	defer sentry.WrapBinding("LLM_ListDetectedLocalRuntimes")()
	return b.api.LLMConnector().ListDetectedLocalRuntimes(b.ctx())
}

// LLM_AutoConfigureLocalRuntime detects the running runtime for the given
// kind and persists a personal provider profile using the custom-openai
// adapter. Returns an error when the runtime is not running or the feature
// flag is off.
// (local-model-runtimes-01KQ8VMZ WP04)
func (b *Bindings) LLM_AutoConfigureLocalRuntime(kind string) (llm.LocalRuntimeConfigResult, error) {
	defer sentry.WrapBinding("LLM_AutoConfigureLocalRuntime")()
	return b.api.LLMConnector().AutoConfigureLocalRuntime(b.ctx(), kind)
}

// LLM_RescanLocalRuntimes invalidates the detection cache and triggers a
// fresh scan. Returns the fresh snapshot.
// (local-model-runtimes-01KQ8VMZ WP04)
func (b *Bindings) LLM_RescanLocalRuntimes() ([]llm.LocalRuntimeInfo, error) {
	defer sentry.WrapBinding("LLM_RescanLocalRuntimes")()
	return b.api.LLMConnector().RescanLocalRuntimes(b.ctx())
}

// ── agents (branch-subagent-interactive-01KZNP3B, WP01) ──────────────────

// Agents_ListProfiles returns summary entries for all known sub-agent profiles
// (bundled + user-authored). The Settings → Agents panel calls this to
// populate the profile list.
func (b *Bindings) Agents_ListProfiles() ([]agentsview.ProfileSummaryWire, error) {
	defer sentry.WrapBinding("Agents_ListProfiles")()
	return b.api.Agents().ListProfiles(b.ctx())
}

// Agents_LoadProfile returns the full profile for the given id. The profile
// editor calls this to populate its form fields.
func (b *Bindings) Agents_LoadProfile(id string) (agentsview.ProfileWire, error) {
	defer sentry.WrapBinding("Agents_LoadProfile")()
	return b.api.Agents().LoadProfile(b.ctx(), id)
}

// Agents_SaveProfile creates or updates a user-authored profile. The profile
// editor calls this on Submit. Returns an error for bundled ids (the user
// must duplicate the profile first).
func (b *Bindings) Agents_SaveProfile(profile agentsview.ProfileWire) error {
	defer sentry.WrapBinding("Agents_SaveProfile")()
	return b.api.Agents().SaveProfile(b.ctx(), profile)
}

// Agents_DeleteProfile removes a user-authored profile by id. Returns an
// error for bundled ids or ids that do not exist.
func (b *Bindings) Agents_DeleteProfile(id string) error {
	defer sentry.WrapBinding("Agents_DeleteProfile")()
	return b.api.Agents().DeleteProfile(b.ctx(), id)
}

// ── Plan-mode approval bindings (plan-mode-posture-01KZNP3F WP05) ────────

// Planmode_Approve clears the session's plan_mode posture and signals
// approval to the toolloop. Called from PlanApprovalModal "Approve & continue".
func (b *Bindings) Planmode_Approve(req planmodeview.ApproveRequest) (planmodeview.ApproveResponse, error) {
	defer sentry.WrapBinding("Planmode_Approve")()
	return b.api.Planmode_Approve(b.ctx(), req)
}

// Planmode_Discard clears the session's plan_mode posture without approving
// the plan. The plan artifact is retained. Called from PlanApprovalModal "Discard".
func (b *Bindings) Planmode_Discard(req planmodeview.DiscardRequest) (planmodeview.DiscardResponse, error) {
	defer sentry.WrapBinding("Planmode_Discard")()
	return b.api.Planmode_Discard(b.ctx(), req)
}

// Planmode_Edit updates the plan artifact with edited content and then
// approves. Called from PlanApprovalModal "Save & approve" in the inline
// editor view.
func (b *Bindings) Planmode_Edit(req planmodeview.EditRequest) (planmodeview.EditResponse, error) {
	defer sentry.WrapBinding("Planmode_Edit")()
	return b.api.Planmode_Edit(b.ctx(), req)
}

// ── Sidecar (local ML engine) bindings (laya-advisors-01LAYA001 WP13) ──

// Sidecar_Status observes (read-only — never spawns) and returns the local
// ML engine's full picture for Settings → Recommendations: the honest
// state, the pre-download disclosure (size, version, location), and
// whether an update is pending.
func (b *Bindings) Sidecar_Status() (sidecarview.StatusView, error) {
	defer sentry.WrapBinding("Sidecar_Status")()
	return b.api.Sidecar().Status(b.ctx())
}

// Sidecar_Enable downloads, verifies, installs and starts the local ML
// engine. Blocks for the duration; the panel polls Sidecar_Status for the
// install phase.
func (b *Bindings) Sidecar_Enable() (sidecarview.StatusView, error) {
	defer sentry.WrapBinding("Sidecar_Enable")()
	return b.api.Sidecar().Enable(b.ctx())
}

// Sidecar_Update installs the newer pinned engine. Always an explicit
// user action — the harness never updates the engine silently.
func (b *Bindings) Sidecar_Update() (sidecarview.StatusView, error) {
	defer sentry.WrapBinding("Sidecar_Update")()
	return b.api.Sidecar().Update(b.ctx())
}

// Sidecar_Repair re-attempts to start an installed engine that is not
// answering.
func (b *Bindings) Sidecar_Repair() (sidecarview.StatusView, error) {
	defer sentry.WrapBinding("Sidecar_Repair")()
	return b.api.Sidecar().Repair(b.ctx())
}

// Sidecar_Uninstall stops the engine and removes it, its models and its
// config from this device.
func (b *Bindings) Sidecar_Uninstall() (sidecarview.StatusView, error) {
	defer sentry.WrapBinding("Sidecar_Uninstall")()
	return b.api.Sidecar().Uninstall(b.ctx())
}

// ── Sentry crash-reporting bindings (sentry-error-monitoring-01KX5R8G WP05)

// Sentry_GetLastFive returns the most-recent 5 (or fewer) captured events
// from the on-disk Last-5 cache. Oldest first.
func (b *Bindings) Sentry_GetLastFive() ([]sentryview.CachedEntry, error) {
	defer sentry.WrapBinding("Sentry_GetLastFive")()
	return b.api.Sentry().GetLastFive(b.ctx())
}

// Sentry_GenerateLocalReport builds a redacted JSON crash report at
// <DataDir>/crash-reports/YYYY-MM-DD-HHMMSS.json. Returns the path and
// byte count. Suitable for users who have tier=Off but want to capture
// a snapshot for manual support triage.
func (b *Bindings) Sentry_GenerateLocalReport() (sentryview.LocalReportResult, error) {
	defer sentry.WrapBinding("Sentry_GenerateLocalReport")()
	return b.api.Sentry().GenerateLocalReport(b.ctx())
}

// Sentry_TestDSN parses a Sentry DSN string and issues a HEAD request to
// the ingestion endpoint to verify reachability. Returns OK:true when the
// server responds 2xx/4xx (i.e. is reachable and accepts the project).
func (b *Bindings) Sentry_TestDSN(dsn string) (sentryview.DSNTestResult, error) {
	defer sentry.WrapBinding("Sentry_TestDSN")()
	return b.api.Sentry().TestDSN(b.ctx(), dsn)
}

// ── Fleet telemetry consent bindings (fleet-otel-archival-01NDFSEX11 WP07)

// Fleet_GetTelemetryConsent returns the device's effective telemetry consent
// level: "none" (default), "aggregate", or "full".
func (b *Bindings) Fleet_GetTelemetryConsent() (string, error) {
	defer sentry.WrapBinding("Fleet_GetTelemetryConsent")()
	return b.api.Fleet().GetTelemetryConsent(b.ctx())
}

// Fleet_SetTelemetryConsent persists the given consent level. Returns an error
// when the org tier is insufficient (aggregate requires Pro+, full requires
// Team+).
//
// noticeEdition is the Agent Telemetry notice edition the panel showed while
// the change was made ("" when none was shown): the opt-in PUT then carries
// notice_version "kenaz-harness/<edition>" (contract-harness-sync §17.2).
func (b *Bindings) Fleet_SetTelemetryConsent(level, noticeEdition string) error {
	defer sentry.WrapBinding("Fleet_SetTelemetryConsent")()
	return b.api.Fleet().SetTelemetryConsentWithNotice(b.ctx(), level, noticeEdition)
}

// Fleet_TelemetryStatus returns a payload-free export health snapshot, so
// "enrolled but not reporting" is diagnosable from Settings.
func (b *Bindings) Fleet_TelemetryStatus() (settings.FleetTelemetryStatusView, error) {
	defer sentry.WrapBinding("Fleet_TelemetryStatus")()
	return b.api.Settings().FleetTelemetryStatus(b.ctx())
}

// Fleet_MemorySyncStatus returns the learned-memory sync panel state
// (memory-sync-01MEMSY01 WP08): opt-in, Fleet scopes + usage, sync_blocked
// count, lane health.
func (b *Bindings) Fleet_MemorySyncStatus() (settings.MemorySyncStatusView, error) {
	defer sentry.WrapBinding("Fleet_MemorySyncStatus")()
	return b.api.Settings().FleetMemorySyncStatus(b.ctx())
}

// Fleet_MemorySyncEnable opts in to learned-memory sync with the given
// scopes (long_term / global) and the accepted disclosure version.
func (b *Bindings) Fleet_MemorySyncEnable(scopes []string, consentVersion string) (settings.MemorySyncStatusView, error) {
	defer sentry.WrapBinding("Fleet_MemorySyncEnable")()
	return b.api.Settings().FleetMemorySyncEnable(b.ctx(), scopes, consentVersion)
}

// Fleet_MemorySyncContinueOlderNotes answers the one-time line about older
// notes on this device (legal D164): they may now sync to this account.
func (b *Bindings) Fleet_MemorySyncContinueOlderNotes() (settings.MemorySyncStatusView, error) {
	defer sentry.WrapBinding("Fleet_MemorySyncContinueOlderNotes")()
	return b.api.Settings().FleetMemorySyncContinueOlderNotes(b.ctx())
}

// Fleet_MemorySyncDismissNotice clears a notice about a request an earlier
// version left unfinished.
func (b *Bindings) Fleet_MemorySyncDismissNotice(notice string) (settings.MemorySyncStatusView, error) {
	defer sentry.WrapBinding("Fleet_MemorySyncDismissNotice")()
	return b.api.Settings().FleetMemorySyncDismissNotice(b.ctx(), notice)
}

// Fleet_MemorySyncDisable opts out (Fleet keeps the data); with
// deleteFromFleet it first erases everything on Fleet — confirm must be
// "forget-all".
func (b *Bindings) Fleet_MemorySyncDisable(deleteFromFleet bool, confirm string) (settings.MemorySyncStatusView, error) {
	defer sentry.WrapBinding("Fleet_MemorySyncDisable")()
	return b.api.Settings().FleetMemorySyncDisable(b.ctx(), deleteFromFleet, confirm)
}

// Fleet_MemberNotices lists the notice texts Fleet serves to this member on
// the kenaz-harness surface (memory-access, agent-telemetry) with their read
// state in the current org (contract-harness-sync §17). Empty while nothing
// is registered.
func (b *Bindings) Fleet_MemberNotices() (settings.MemberNoticesView, error) {
	defer sentry.WrapBinding("Fleet_MemberNotices")()
	return b.api.Settings().FleetMemberNotices(b.ctx())
}

// Fleet_RespondMemberNotice records "I have read this" (action "ack") or a
// withdraw for the memory-access text the panel showed, echoing the served
// edition and text hash.
func (b *Bindings) Fleet_RespondMemberNotice(family, edition, textHash, action string) (settings.MemberNoticesView, error) {
	defer sentry.WrapBinding("Fleet_RespondMemberNotice")()
	return b.api.Settings().FleetRespondMemberNotice(b.ctx(), family, edition, textHash, action)
}

// Fleet_MLStatus returns the Cloud ML consent panel state
// (ml-producer-01MLPRD01 WP01): a fresh GET /me/ml read, the rendered
// required notice, and the ML producer's shipping status.
func (b *Bindings) Fleet_MLStatus() (settings.MLStatusView, error) {
	defer sentry.WrapBinding("Fleet_MLStatus")()
	return b.api.Settings().FleetMLStatus(b.ctx())
}

// Fleet_MLAckNotice acknowledges the hosted-inference notice version the
// panel displayed, through the notice button clicked ("Turn on Offload" or
// "I have read this"; it picks the ack action Fleet records). On 409
// policy_changed the fresh state comes back with noticeChanged set so the
// panel shows the new notice again.
func (b *Bindings) Fleet_MLAckNotice(noticeVersion int, button string) (settings.MLStatusView, error) {
	defer sentry.WrapBinding("Fleet_MLAckNotice")()
	return b.api.Settings().FleetMLAckNotice(b.ctx(), noticeVersion, button)
}

// Fleet_SetWorkflowEventsOptIn writes the member's own workflow_events
// opt-in (org policy member_choice) and returns the re-read panel state.
func (b *Bindings) Fleet_SetWorkflowEventsOptIn(optedIn bool) (settings.MLStatusView, error) {
	defer sentry.WrapBinding("Fleet_SetWorkflowEventsOptIn")()
	return b.api.Settings().FleetSetWorkflowEventsOptIn(b.ctx(), optedIn)
}

// Fleet_PendingApprovals returns the pending-approvals hub
// (ml-producer-01MLPRD01 WP06): everything the member must agree to, as
// Settings' approvals banner and modal render it.
func (b *Bindings) Fleet_PendingApprovals() (settings.PendingApprovalsView, error) {
	defer sentry.WrapBinding("Fleet_PendingApprovals")()
	return b.api.Settings().FleetPendingApprovals(b.ctx())
}

// Fleet_ApproveItem approves one hub item by id. The approve action is
// looked up server-side from a fresh list (never taken from the frontend)
// and refused unless its method + path is in the harness allowlist.
func (b *Bindings) Fleet_ApproveItem(id string) (settings.PendingApprovalsView, error) {
	defer sentry.WrapBinding("Fleet_ApproveItem")()
	return b.api.Settings().FleetApproveItem(b.ctx(), id)
}

// Fleet_DismissItemLocally hides an informational hub item ("Not now") on
// this device until the item's version changes. Nothing is sent to Fleet.
func (b *Bindings) Fleet_DismissItemLocally(id string) (settings.PendingApprovalsView, error) {
	defer sentry.WrapBinding("Fleet_DismissItemLocally")()
	return b.api.Settings().FleetDismissItemLocally(b.ctx(), id)
}

// ── Phase-3 unit collaboration bindings (unified-context-artifacts-01NCTXU01) ─

// Unit_PromoteAsMergeRequest promotes a unit UP a classification level:
// personal→team is a straight push; team→org pushes then opens a merge
// request (review F2). toClassification is "team" | "org".
func (b *Bindings) Unit_PromoteAsMergeRequest(unitID, toClassification, title, body string) (fleetview.MergeRequestResult, error) {
	defer sentry.WrapBinding("Unit_PromoteAsMergeRequest")()
	return b.api.Fleet().Unit_PromoteAsMergeRequest(b.ctx(), unitID, toClassification, title, body)
}

// Unit_ListConflicts returns the unresolved same-unit pull conflicts surfaced
// by the syncer (the resolution worklist).
func (b *Bindings) Unit_ListConflicts() ([]fleetview.UnitConflictView, error) {
	defer sentry.WrapBinding("Unit_ListConflicts")()
	return b.api.Fleet().Unit_ListConflicts(b.ctx())
}

// Unit_ResolveMerge applies a whole-body MERGE resolution to a conflicted unit
// (WP17a): the resolved body is written as a new version and the conflict clears.
func (b *Bindings) Unit_ResolveMerge(unitID, resolvedBody string) error {
	defer sentry.WrapBinding("Unit_ResolveMerge")()
	return b.api.Fleet().Unit_ResolveMerge(b.ctx(), unitID, resolvedBody)
}

// Unit_ResolveEnshrine applies an ENSHRINE resolution (WP17b): a coexisting unit
// plus a conflicts_with marker edge so both sides load. Returns the new unit id.
func (b *Bindings) Unit_ResolveEnshrine(srcUnitID, enshrinedTitle, enshrinedBody, reason string) (string, error) {
	defer sentry.WrapBinding("Unit_ResolveEnshrine")()
	return b.api.Fleet().Unit_ResolveEnshrine(b.ctx(), srcUnitID, enshrinedTitle, enshrinedBody, reason)
}

// Unit_ResolveLoadable returns the precedence-ordered loadable set for a scope
// with enshrined conflicts flagged (WP18). scope is "" | "global" | "project" |
// "session"; scopeID narrows further.
func (b *Bindings) Unit_ResolveLoadable(scope, scopeID string) ([]fleetview.ResolvedUnitView, error) {
	defer sentry.WrapBinding("Unit_ResolveLoadable")()
	return b.api.Fleet().Unit_ResolveLoadable(b.ctx(), scope, scopeID)
}

// Unit_SyncStatus returns a snapshot of the unit syncer state: cursor,
// last pull/push timestamps, errors, and conflict count. Returns a zero-value
// view when the syncer is not wired (fleet disabled / OSS build).
// (fleet-integrity-observability WP08)
func (b *Bindings) Unit_SyncStatus() (fleetview.UnitSyncStatusView, error) {
	return b.api.Fleet().Unit_SyncStatus(b.ctx())
}

// ── Catalog bindings (fleet-share-and-sync-01NDFSEX14 WP02) ──────────────────

// Catalog_Publish signs and publishes a workflow/agent-pack/bundle to the
// fleet catalog. Returns the canonical catalog item with its assigned ID.
func (b *Bindings) Catalog_Publish(input catalogview.PublishInput) (catalogview.CatalogItemView, error) {
	defer sentry.WrapBinding("Catalog_Publish")()
	return b.api.Catalog().Catalog_Publish(b.ctx(), input)
}

// Catalog_List returns items in the fleet catalog, optionally filtered by kind
// or visibility.
func (b *Bindings) Catalog_List(filter catalogview.CatalogFilter) ([]catalogview.CatalogItemView, error) {
	defer sentry.WrapBinding("Catalog_List")()
	return b.api.Catalog().Catalog_List(b.ctx(), filter)
}

// Catalog_Install refuses every catalog kind with
// fleet.ErrCatalogKindNotInstallable (install-framework-01DOGF0B WP02): no
// kind has an install on this path that a runtime consumer reads. Skills
// install via Slashcmd_SkillInstall, workflows via the Add-capability
// surface (both through the install framework). Writes nothing.
func (b *Bindings) Catalog_Install(catalogID, version string) error {
	defer sentry.WrapBinding("Catalog_Install")()
	return b.api.Catalog().Catalog_Install(b.ctx(), catalogID, version)
}

// Catalog_Uninstall removes a previously-installed catalog item from the local
// DataDir. Idempotent when the item is not installed.
func (b *Bindings) Catalog_Uninstall(kind, catalogID, version string) error {
	defer sentry.WrapBinding("Catalog_Uninstall")()
	return b.api.Catalog().Catalog_Uninstall(b.ctx(), kind, catalogID, version)
}

// Catalog_Installed lists all catalog items currently installed in the local
// DataDir, across all kinds.
func (b *Bindings) Catalog_Installed() ([]catalogview.CatalogItemView, error) {
	defer sentry.WrapBinding("Catalog_Installed")()
	return b.api.Catalog().Catalog_Installed(b.ctx())
}

// Catalog_Unpublish withdraws catalogID from the org listing. Distinct
// from Catalog_Uninstall (local copy only). Server-authorized (register
// C-3/C-8); returns a distinct forbidden error on a 403, not the tier
// error.
//
// (fleet-enforcement-truth-01PMZ505 WP11.) Go-side surface only as of
// this commit — see docs/unwired-ledger.md for the frontend-binding
// deferral this WP records: the operating constraints for this pass
// disallowed hand-editing frontend/wailsjs/**, which a NEW Wails-bound
// method's JS/TS mirror requires. The backend is fully wired and
// tested; wiring the last-mile mirror + a Marketplace action is the
// smallest possible follow-up.
func (b *Bindings) Catalog_Unpublish(catalogID string) error {
	defer sentry.WrapBinding("Catalog_Unpublish")()
	return b.api.Catalog().Catalog_Unpublish(b.ctx(), catalogID)
}

// ── Sync bindings (fleet-share-and-sync-01NDFSEX14 WP05) ─────────────────────

// Sync_Toggle enables or disables sync for the given category string
// (e.g. "provider_profiles", "ui_theme"). On enable, triggers an immediate push.
func (b *Bindings) Sync_Toggle(category string, enabled bool) error {
	defer sentry.WrapBinding("Sync_Toggle")()
	return b.api.Sync().Sync_Toggle(b.ctx(), category, enabled)
}

// Sync_Status returns the sync status for all categories.
func (b *Bindings) Sync_Status() ([]syncview.SyncStatusView, error) {
	defer sentry.WrapBinding("Sync_Status")()
	return b.api.Sync().Sync_Status(b.ctx())
}

// Sync_ForcePush immediately pushes local state for the given category to fleet.
func (b *Bindings) Sync_ForcePush(category string) error {
	defer sentry.WrapBinding("Sync_ForcePush")()
	return b.api.Sync().Sync_ForcePush(b.ctx(), category)
}

// Sync_ForcePull immediately pulls remote state for the given category and applies it.
func (b *Bindings) Sync_ForcePull(category string) error {
	defer sentry.WrapBinding("Sync_ForcePull")()
	return b.api.Sync().Sync_ForcePull(b.ctx(), category)
}

// Sync_ConfirmUploads records the user's one-time confirmation that enabled
// settings categories may upload to Fleet, then uploads the held ones
// (provider-credentials-client-01PCCLI01 A2, owner ruling H1).
func (b *Bindings) Sync_ConfirmUploads() error {
	defer sentry.WrapBinding("Sync_ConfirmUploads")()
	return b.api.Sync().Sync_ConfirmUploads(b.ctx())
}

// Settings_ResetUnreadable is the "Reset settings" recovery for a
// settings.json that cannot be read: it moves the file aside to
// settings.json.corrupt-<UTC timestamp>, writes the defaults and turns the
// live settings-sync opt-ins off to match (settings_reset.go). It refuses,
// changing nothing, when the file reads fine. Desktop-only: the settings
// file is the host's own.
func (b *Bindings) Settings_ResetUnreadable() (settings.ResetUnreadableResult, error) {
	defer sentry.WrapBinding("Settings_ResetUnreadable")()
	r, ok := b.api.(unreadableSettingsResetter)
	if !ok {
		return settings.ResetUnreadableResult{}, settings.ErrResetUnsupported
	}
	return r.ResetUnreadableSettings(b.ctx())
}

// Sync_PendingMCPSecrets returns MCPs that arrived via sync but need credentials
// from the user before they can start. Shown in the SyncPanel "Provide credentials" banner.
func (b *Bindings) Sync_PendingMCPSecrets() ([]syncview.PendingMCPSecret, error) {
	defer sentry.WrapBinding("Sync_PendingMCPSecrets")()
	return b.api.Sync().Sync_PendingMCPSecrets(b.ctx())
}

// ── CedarPublish bindings (fleet-share-and-sync-01NDFSEX14 WP07) ─────────────

// Cedar_PublishToTeam publishes a Cedar rule source to the team via fleet.
// The current user must have the policy_admin role; returns ErrCapabilityNotInTier
// when the server responds 403.
func (b *Bindings) Cedar_PublishToTeam(ruleID, ruleSource string) error {
	defer sentry.WrapBinding("Cedar_PublishToTeam")()
	return b.api.CedarPublish().Cedar_PublishToTeam(b.ctx(), ruleID, ruleSource)
}

// ── Sites bindings (sites-ui-01NSITE06) ────────────────────────────────────

// Sites_List returns the current org's deployed sites as a slice of SiteSummary.
// Returns ErrFleetDisabled when HARNESS_FLEET_DISABLED=1, ErrNotSignedIn when
// no tokens exist, or ErrCapabilityNotInTier when sites_hosting is absent.
func (b *Bindings) Sites_List() ([]sitesview.SiteSummary, error) {
	defer sentry.WrapBinding("Sites_List")()
	return b.api.Sites().Sites_List(b.ctx())
}

// Sites_Deploy validates the manifest in rootDir, packs it, uploads, and polls
// for completion. Deploy progress events are emitted on "sites:deploy:progress"
// as DeployProgressEvent payloads. The frontend subscribes via Wails EventsOn.
func (b *Bindings) Sites_Deploy(rootDir string) (sitesview.SiteSummary, error) {
	defer sentry.WrapBinding("Sites_Deploy")()
	return b.api.Sites().Sites_Deploy(b.ctx(), rootDir)
}

// Sites_Status returns the current state of a single site by slug/name.
func (b *Bindings) Sites_Status(site string) (sitesview.SiteSummary, error) {
	defer sentry.WrapBinding("Sites_Status")()
	return b.api.Sites().Sites_Status(b.ctx(), site)
}

// Sites_Logs returns up to tailLines lines of build+runtime logs for site.
// tailLines is clamped to 2000 (contract maximum) by the impl.
func (b *Bindings) Sites_Logs(site string, tailLines int) (string, error) {
	defer sentry.WrapBinding("Sites_Logs")()
	return b.api.Sites().Sites_Logs(b.ctx(), site, tailLines)
}

// Sites_Delete deletes the named site. The frontend enforces a two-step
// confirm dialog before calling this binding (FR-004).
func (b *Bindings) Sites_Delete(site string) error {
	defer sentry.WrapBinding("Sites_Delete")()
	return b.api.Sites().Sites_Delete(b.ctx(), site)
}

// Sites_EnvSet sets one or more declared environment variable values for
// site. This is the ONLY way secrets reach a site.
//
// (fleet-enforcement-truth-01PMZ505 WP09.) Go-side surface only as of
// this commit — see docs/unwired-ledger.md for the frontend-binding
// deferral this WP records: the operating constraints for this pass
// disallowed hand-editing frontend/wailsjs/**, which a NEW Wails-bound
// method's JS/TS mirror requires. The backend is fully wired and
// tested; wiring the last-mile mirror + a settings surface is the
// smallest possible follow-up.
func (b *Bindings) Sites_EnvSet(site string, vars map[string]string) error {
	defer sentry.WrapBinding("Sites_EnvSet")()
	return b.api.Sites().Sites_EnvSet(b.ctx(), site, vars)
}

// Sites_EnvList returns declared env var names + metadata for site. Never
// returns a value (WP09).
func (b *Bindings) Sites_EnvList(site string) ([]sitesview.SiteEnvEntry, error) {
	defer sentry.WrapBinding("Sites_EnvList")()
	return b.api.Sites().Sites_EnvList(b.ctx(), site)
}

// ── Tasks bindings (background-task-monitor-01KZNP3C WP05) ──────────────────

// Tasks_List returns all known background tasks sorted newest-first.
func (b *Bindings) Tasks_List() ([]tasksview.TaskRow, error) {
	defer sentry.WrapBinding("Tasks_List")()
	return b.api.Tasks().Tasks_List(b.ctx())
}

// Tasks_Get returns a single task by ID.
func (b *Bindings) Tasks_Get(id string) (tasksview.TaskRow, error) {
	defer sentry.WrapBinding("Tasks_Get")()
	return b.api.Tasks().Tasks_Get(b.ctx(), id)
}

// Tasks_Tail returns output lines captured since fromOffset.
func (b *Bindings) Tasks_Tail(id string, fromOffset int64) ([]tasksview.LineRow, error) {
	defer sentry.WrapBinding("Tasks_Tail")()
	return b.api.Tasks().Tasks_Tail(b.ctx(), id, fromOffset)
}

// Tasks_Abort sends SIGTERM to the task's process and marks it cancelled.
func (b *Bindings) Tasks_Abort(id string) error {
	defer sentry.WrapBinding("Tasks_Abort")()
	return b.api.Tasks().Tasks_Abort(b.ctx(), id)
}

// Tasks_AbortBySession aborts all running tasks owned by the given session.
func (b *Bindings) Tasks_AbortBySession(sessionID string) error {
	defer sentry.WrapBinding("Tasks_AbortBySession")()
	return b.api.Tasks().Tasks_AbortBySession(b.ctx(), sessionID)
}

// Tasks_ListBySession returns tasks owned by the given session.
func (b *Bindings) Tasks_ListBySession(sessionID string) ([]tasksview.TaskRow, error) {
	defer sentry.WrapBinding("Tasks_ListBySession")()
	return b.api.Tasks().Tasks_ListBySession(b.ctx(), sessionID)
}

// ── ACP bindings (acp-orchestration-integration-01NDFSEX06) ─────────────────

// ACP_ListPeers returns the current peer list with trust state and last-seen
// timestamps. FR-001.
func (b *Bindings) ACP_ListPeers() ([]acpview.Peer, error) {
	defer sentry.WrapBinding("ACP_ListPeers")()
	return b.api.ACP().ACP_ListPeers(b.ctx())
}

// ACP_TrustPeer verifies the signed card in cardBlob and — on success —
// adds the peer to the runtime store at trust tier "verified". Returns
// the resulting TrustResult. cardBlob is a JSON-encoded AgentCard.
// FR-002.
func (b *Bindings) ACP_TrustPeer(cardBlob string) (acpview.TrustResult, error) {
	defer sentry.WrapBinding("ACP_TrustPeer")()
	return b.api.ACP().ACP_TrustPeer(b.ctx(), cardBlob)
}

// ACP_RevokePeer removes the peer from the runtime store and invalidates
// outstanding envelopes. FR-003.
func (b *Bindings) ACP_RevokePeer(peerID string) error {
	defer sentry.WrapBinding("ACP_RevokePeer")()
	return b.api.ACP().ACP_RevokePeer(b.ctx(), peerID)
}

// ACP_Dispatch builds an envelope, runs the Cedar acp_send gate, sends via
// the matched transport, and returns an envelope_id. turnPayload must be
// valid JSON (or a plain string that will be JSON-wrapped). FR-004.
func (b *Bindings) ACP_Dispatch(peerID, turnPayload string) (acpview.DispatchResult, error) {
	defer sentry.WrapBinding("ACP_Dispatch")()
	return b.api.ACP().ACP_Dispatch(b.ctx(), peerID, turnPayload)
}

// ACP_GetTrace returns the full envelope lifecycle for the given
// envelope_id. FR-005.
func (b *Bindings) ACP_GetTrace(envelopeID string) (acpview.EnvelopeTrace, error) {
	defer sentry.WrapBinding("ACP_GetTrace")()
	return b.api.ACP().ACP_GetTrace(b.ctx(), envelopeID)
}

// ACP_ListTraces returns the most-recent envelope traces for the given
// peer, newest first. Returns an empty slice when no traces exist yet.
// FR-005.
func (b *Bindings) ACP_ListTraces(peerID string) ([]acpview.EnvelopeTrace, error) {
	defer sentry.WrapBinding("ACP_ListTraces")()
	return b.api.ACP().ACP_ListTraces(b.ctx(), peerID)
}

// ── ContextSync bindings (fleet-context-sync-01NDFSEX15 WP06) ────────────────

// SessionSync_Toggle enables or disables fleet sync for a session. When
// enabling, existing events are backfilled (encrypted) to the fleet.
// Privacy: no plaintext event content crosses this boundary.
func (b *Bindings) SessionSync_Toggle(sessionID string, enable bool) (contextsyncview.SessionSyncStatus, error) {
	defer sentry.WrapBinding("SessionSync_Toggle")()
	return b.api.ContextSync().SessionSync_Toggle(b.ctx(), sessionID, enable)
}

// SessionSync_DeleteRemote purges the remote stream for a session from the
// fleet and clears the sync toggle. The local session is untouched.
func (b *Bindings) SessionSync_DeleteRemote(sessionID string) error {
	defer sentry.WrapBinding("SessionSync_DeleteRemote")()
	return b.api.ContextSync().SessionSync_DeleteRemote(b.ctx(), sessionID)
}

// SessionSync_ResumeFrom replays fleet events from sinceSeq. Returns the
// number of events applied; no content crosses the RPC boundary.
func (b *Bindings) SessionSync_ResumeFrom(sessionID string, sinceSeq uint64) (int, error) {
	defer sentry.WrapBinding("SessionSync_ResumeFrom")()
	return b.api.ContextSync().SessionSync_ResumeFrom(b.ctx(), sessionID, sinceSeq)
}

// ProjectSync_Toggle enables or disables fleet sync for a project.
func (b *Bindings) ProjectSync_Toggle(projectID string, enable bool) (contextsyncview.ProjectSyncStatus, error) {
	defer sentry.WrapBinding("ProjectSync_Toggle")()
	return b.api.ContextSync().ProjectSync_Toggle(b.ctx(), projectID, enable)
}

// ProjectSync_DeleteRemote purges the remote stream for a project.
func (b *Bindings) ProjectSync_DeleteRemote(projectID string) error {
	defer sentry.WrapBinding("ProjectSync_DeleteRemote")()
	return b.api.ContextSync().ProjectSync_DeleteRemote(b.ctx(), projectID)
}

// ProjectSync_SetArtifactClass updates per-artifact-class sync opt-in for a
// project and returns the current status.
func (b *Bindings) ProjectSync_SetArtifactClass(projectID string, opts contextsyncview.ArtifactClassOptionsView) (contextsyncview.ProjectSyncStatus, error) {
	defer sentry.WrapBinding("ProjectSync_SetArtifactClass")()
	return b.api.ContextSync().ProjectSync_SetArtifactClass(b.ctx(), projectID, opts)
}

// Handoff_ListTeam returns team members available as handoff recipients.
func (b *Bindings) Handoff_ListTeam() ([]contextsyncview.TeamMemberView, error) {
	defer sentry.WrapBinding("Handoff_ListTeam")()
	return b.api.ContextSync().Handoff_ListTeam(b.ctx())
}

// Handoff_Share re-encrypts a session for recipientUserID and posts it to the
// fleet handoff inbox. No plaintext content crosses this boundary.
func (b *Bindings) Handoff_Share(sessionID, recipientUserID string) error {
	defer sentry.WrapBinding("Handoff_Share")()
	return b.api.ContextSync().Handoff_Share(b.ctx(), sessionID, recipientUserID)
}

// Handoff_RecipientDevices lists a teammate's receiving devices (key ids +
// fingerprints) for the share dialog's trust display. No key bytes cross
// this boundary (device-keys-handoff-01DEVKH01 FR-6).
func (b *Bindings) Handoff_RecipientDevices(recipientUserID string) ([]contextsyncview.RecipientDeviceView, error) {
	defer sentry.WrapBinding("Handoff_RecipientDevices")()
	return b.api.ContextSync().Handoff_RecipientDevices(b.ctx(), recipientUserID)
}

// Handoff_Delete dismisses an inbox item without accepting it (fleet
// DELETE /handoff/{id}, idempotent).
func (b *Bindings) Handoff_Delete(inboxItemID string) error {
	defer sentry.WrapBinding("Handoff_Delete")()
	return b.api.ContextSync().Handoff_Delete(b.ctx(), inboxItemID)
}

// Handoff_Inbox returns the current fleet handoff inbox for the current user.
func (b *Bindings) Handoff_Inbox() ([]contextsyncview.InboxItemView, error) {
	defer sentry.WrapBinding("Handoff_Inbox")()
	return b.api.ContextSync().Handoff_Inbox(b.ctx())
}

// Handoff_Accept decrypts an inbox item with this device's key, saves it
// as a new local session (deduped by inbox item id) and returns that
// session's id; no content crosses the RPC boundary.
func (b *Bindings) Handoff_Accept(inboxItemID string) (contextsyncview.AcceptedSessionView, error) {
	defer sentry.WrapBinding("Handoff_Accept")()
	return b.api.ContextSync().Handoff_Accept(b.ctx(), inboxItemID)
}

// ContextSync_GenerateRecoveryCode mints a recovery code for the device
// context seed. The code is displayed once and must be acknowledged.
func (b *Bindings) ContextSync_GenerateRecoveryCode() (string, error) {
	defer sentry.WrapBinding("ContextSync_GenerateRecoveryCode")()
	return b.api.ContextSync().ContextSync_GenerateRecoveryCode(b.ctx())
}

// ContextSync_ApplyRecoveryCode imports a recovery code, overwriting the local
// context seed. After this the device shares encryption keys with the device
// that generated the code.
func (b *Bindings) ContextSync_ApplyRecoveryCode(code string) error {
	defer sentry.WrapBinding("ContextSync_ApplyRecoveryCode")()
	return b.api.ContextSync().ContextSync_ApplyRecoveryCode(b.ctx(), code)
}

// ── Compliance bindings (fleet-audit-archival-01NDFSEX13 WP05) ───────────────

// Compliance_Status returns a snapshot of the audit-archival state for the
// Compliance panel: last archived timestamp, pending event count, chain-break
// flag, and the configured retention window.
func (b *Bindings) Compliance_Status() (complianceview.ComplianceStatus, error) {
	defer sentry.WrapBinding("Compliance_Status")()
	return b.api.Compliance().Status(b.ctx())
}

// Compliance_ArchiveNow triggers an immediate audit archive flush.
// Returns an error when the archiver is halted (chain-break) or the
// audit_log_immudb capability is not active.
func (b *Bindings) Compliance_ArchiveNow() error {
	defer sentry.WrapBinding("Compliance_ArchiveNow")()
	return b.api.Compliance().ArchiveNow(b.ctx())
}

// Compliance_SetRetention updates the local retention window.
// days must be one of 30, 60, 90, or 365.
func (b *Bindings) Compliance_SetRetention(days int) error {
	defer sentry.WrapBinding("Compliance_SetRetention")()
	return b.api.Compliance().SetRetention(b.ctx(), days)
}

// Compliance_SkipToID is the operator recovery action after a hash-chain
// break: advances the archiver's cursor to toID and clears the halt.
//
// (fleet-enforcement-truth-01PMZ505 WP06.) Go-side surface only as of
// this commit — see docs/unwired-ledger.md for the frontend-binding
// deferral this WP records: the operating constraints for this pass
// disallowed hand-editing frontend/wailsjs/**, which a NEW Wails-bound
// method's JS/TS mirror requires. The backend is fully wired and
// tested; wiring the last-mile mirror + Sync panel control is the
// smallest possible follow-up.
func (b *Bindings) Compliance_SkipToID(toID string) error {
	defer sentry.WrapBinding("Compliance_SkipToID")()
	return b.api.Compliance().SkipToID(b.ctx(), toID)
}
