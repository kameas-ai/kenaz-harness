// Package rpc is the Wails-binding façade for the harness frontend.
//
// HarnessAPI mirrors Kenaz's KenazAPI shape — top-level cross-cutting
// methods (ShellStatus, AppInfo) plus 12 view-scoped sub-interfaces
// returning stable Go pointers for the lifetime of the API value.
//
// DIRECTIVE_001: the frontend talks to core/ ONLY through this package.
// No core/ package imports anything from frontend/.
package rpc

import (
	"context"
	cryptorand "crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kameas-ai/kenaz-harness/core"
	acpenvelope "github.com/kameas-ai/kenaz-harness/core/acp/envelope"
	acppeers "github.com/kameas-ai/kenaz-harness/core/acp/peers"
	"github.com/kameas-ai/kenaz-harness/core/advice"
	// Imported for both their init()-time advice.MustRegister call
	// (laya-advisors-01LAYA001 WP04-06: each package registers exactly
	// one AdviceKind) AND their exported Heuristic function, which
	// newLLMStack wires onto the production HeuristicAdvisor below
	// (chatAdvisor) via RegisterHeuristic — see that construction site's
	// own comment for where each Heuristic gets attached.
	advicebranchnow "github.com/kameas-ai/kenaz-harness/core/advice/kinds/branchnow"
	advicecompactnow "github.com/kameas-ai/kenaz-harness/core/advice/kinds/compactnow"
	adviceescalatemodel "github.com/kameas-ai/kenaz-harness/core/advice/kinds/escalatemodel"
	// advicelabels is laya-advisors-01LAYA001 WP08's label-capture
	// bridge (core/advice/labels.CaptureAdvisor) — wraps chatAdvisor so
	// every Recommend outcome + user action becomes an advice_labels
	// row, gated on Settings.AdviceLabelCaptureDisabled.
	advicelabels "github.com/kameas-ai/kenaz-harness/core/advice/labels"
	coreag "github.com/kameas-ai/kenaz-harness/core/agentgraph"
	"github.com/kameas-ai/kenaz-harness/core/agentgraph/compaction"
	compactionwiring "github.com/kameas-ai/kenaz-harness/core/agentgraph/compaction/wiring"
	corenodes "github.com/kameas-ai/kenaz-harness/core/agentgraph/nodes"
	"github.com/kameas-ai/kenaz-harness/core/agentgraph/prompts"
	coreart "github.com/kameas-ai/kenaz-harness/core/artifacts"
	coreatt "github.com/kameas-ai/kenaz-harness/core/attachments"
	"github.com/kameas-ai/kenaz-harness/core/autonomy"
	bundlehttp "github.com/kameas-ai/kenaz-harness/core/bundle/channels/http"
	bundleintegrity "github.com/kameas-ai/kenaz-harness/core/bundle/integrity"
	"github.com/kameas-ai/kenaz-harness/core/compactionpolicy"
	contextaudit "github.com/kameas-ai/kenaz-harness/core/context/audit"
	corecontexts "github.com/kameas-ai/kenaz-harness/core/contexts"
	coreconv "github.com/kameas-ai/kenaz-harness/core/conversation"
	corecorpus "github.com/kameas-ai/kenaz-harness/core/corpus"
	credstoreRefs "github.com/kameas-ai/kenaz-harness/core/credstore/refs"
	coredocs "github.com/kameas-ai/kenaz-harness/core/docs"
	"github.com/kameas-ai/kenaz-harness/core/eval"
	"github.com/kameas-ai/kenaz-harness/core/event"
	kindpkg "github.com/kameas-ai/kenaz-harness/core/event/kind"
	eventlog "github.com/kameas-ai/kenaz-harness/core/event/log"
	"github.com/kameas-ai/kenaz-harness/core/fleet"
	corefleet "github.com/kameas-ai/kenaz-harness/core/fleet"
	"github.com/kameas-ai/kenaz-harness/core/harnessmodels"
	"github.com/kameas-ai/kenaz-harness/core/hooks"
	"github.com/kameas-ai/kenaz-harness/core/install"
	"github.com/kameas-ai/kenaz-harness/core/keyring"
	corellm "github.com/kameas-ai/kenaz-harness/core/llm"
	llmcap "github.com/kameas-ai/kenaz-harness/core/llm/capabilities"
	"github.com/kameas-ai/kenaz-harness/core/llm/cost"
	"github.com/kameas-ai/kenaz-harness/core/llm/credref"
	"github.com/kameas-ai/kenaz-harness/core/llm/personal"
	llmregistry "github.com/kameas-ai/kenaz-harness/core/llm/registry"
	"github.com/kameas-ai/kenaz-harness/core/logging"
	"github.com/kameas-ai/kenaz-harness/core/logstore"
	coremcp "github.com/kameas-ai/kenaz-harness/core/mcp"
	harnessmcp "github.com/kameas-ai/kenaz-harness/core/mcp/builtin/harness"
	"github.com/kameas-ai/kenaz-harness/core/mcp/connectors"
	"github.com/kameas-ai/kenaz-harness/core/mcp/dispatch"
	"github.com/kameas-ai/kenaz-harness/core/mcp/recipes"
	"github.com/kameas-ai/kenaz-harness/core/mcp/stdio"
	mcptransport "github.com/kameas-ai/kenaz-harness/core/mcp/transport"
	mcphttp "github.com/kameas-ai/kenaz-harness/core/mcp/transport/http"
	mcpsse "github.com/kameas-ai/kenaz-harness/core/mcp/transport/sse"
	corememory "github.com/kameas-ai/kenaz-harness/core/memory"
	"github.com/kameas-ai/kenaz-harness/core/memory/narrative"
	"github.com/kameas-ai/kenaz-harness/core/memory/prune"
	"github.com/kameas-ai/kenaz-harness/core/mlsidecar"
	"github.com/kameas-ai/kenaz-harness/core/modelcalls"
	"github.com/kameas-ai/kenaz-harness/core/policy/blockedrequests"
	"github.com/kameas-ai/kenaz-harness/core/policy/cedar"
	"github.com/kameas-ai/kenaz-harness/core/policy/risk"
	"github.com/kameas-ai/kenaz-harness/core/projects"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/a2a"
	acpview "github.com/kameas-ai/kenaz-harness/core/rpc/views/acp"
	graphview "github.com/kameas-ai/kenaz-harness/core/rpc/views/agentgraph"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/agentgraph/chat"
	agentsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/agents"
	artifactsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/artifacts"
	attachmentsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/attachments"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/audit"
	blockedrequestsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/blockedrequests"
	branchesview "github.com/kameas-ai/kenaz-harness/core/rpc/views/branches"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/bundle"
	capabilitiesview "github.com/kameas-ai/kenaz-harness/core/rpc/views/capabilities"
	catalogview "github.com/kameas-ai/kenaz-harness/core/rpc/views/catalog"
	cedarview "github.com/kameas-ai/kenaz-harness/core/rpc/views/cedar"
	cedarpolicyview "github.com/kameas-ai/kenaz-harness/core/rpc/views/cedarpolicy"
	compactionview "github.com/kameas-ai/kenaz-harness/core/rpc/views/compaction"
	complianceview "github.com/kameas-ai/kenaz-harness/core/rpc/views/compliance"
	confirmview "github.com/kameas-ai/kenaz-harness/core/rpc/views/confirm"
	contextsview "github.com/kameas-ai/kenaz-harness/core/rpc/views/contexts"
	contextsyncview "github.com/kameas-ai/kenaz-harness/core/rpc/views/contextsync"
	contextview "github.com/kameas-ai/kenaz-harness/core/rpc/views/contextview"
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
	sidecarview "github.com/kameas-ai/kenaz-harness/core/rpc/views/sidecar"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/sessions"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/settings"
	"github.com/kameas-ai/kenaz-harness/core/rpc/views/shell"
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
	schedulerPkg "github.com/kameas-ai/kenaz-harness/core/scheduler"
	"github.com/kameas-ai/kenaz-harness/core/secrets"
	secretsref "github.com/kameas-ai/kenaz-harness/core/secrets/ref"
	"github.com/kameas-ai/kenaz-harness/core/session"
	autotitle "github.com/kameas-ai/kenaz-harness/core/sessions/autotitle"
	autotitlewiring "github.com/kameas-ai/kenaz-harness/core/sessions/autotitle/wiring"
	coreslashcmd "github.com/kameas-ai/kenaz-harness/core/slashcmd"
	"github.com/kameas-ai/kenaz-harness/core/storage"
	coretasks "github.com/kameas-ai/kenaz-harness/core/tasks"
	"github.com/kameas-ai/kenaz-harness/core/toolloop"
	corebash "github.com/kameas-ai/kenaz-harness/core/tools/bash"
	corefs "github.com/kameas-ai/kenaz-harness/core/tools/fs"
	"github.com/kameas-ai/kenaz-harness/core/tools/loadtools"
	coreplanmode "github.com/kameas-ai/kenaz-harness/core/tools/planmode"
	coreskill "github.com/kameas-ai/kenaz-harness/core/tools/skill"
	coresubagent "github.com/kameas-ai/kenaz-harness/core/tools/subagentdispatch"
	coretrust "github.com/kameas-ai/kenaz-harness/core/trust"
	"github.com/kameas-ai/kenaz-harness/core/units"
	coreupdate "github.com/kameas-ai/kenaz-harness/core/update"
	"github.com/kameas-ai/kenaz-harness/core/usage"
	corewf "github.com/kameas-ai/kenaz-harness/core/workflows"
	wfcatalogpkg "github.com/kameas-ai/kenaz-harness/core/workflows/catalog"
	wfsched "github.com/kameas-ai/kenaz-harness/core/workflows/scheduler"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// HarnessAPI is the boundary between the Wails-hosted Vue frontend and
// the Go core. Top-level cross-cutting methods (ShellStatus, AppInfo)
// live here; view-specific surfaces are accessed through stable,
// view-scoped sub-interfaces. Implementations MUST be safe for
// concurrent use.
type HarnessAPI interface {
	ShellStatus(ctx context.Context) (ShellStatus, error)
	AppInfo(ctx context.Context) (AppInfo, error)
	// CompactionOverhead returns the running compaction-driven LLM cost
	// tally the SessionsView header row renders (chat-turn-integrity-
	// 01PMZ606 WP12, owner ruling X-7 / CK-08). A direct method rather
	// than living on Compaction() — the compaction-panel RPC surface is
	// owned by a sibling mission (compaction-strategy-ui-01KQ8TDI) and
	// this reader has nothing to do with strategy config.
	CompactionOverhead(ctx context.Context) (CompactionOverheadInfo, error)

	// ToolSchemaCosts reports every tool server's schema cost and
	// resolved exposure tier for a session, or (sessionID empty) for a
	// project or the user's default (tool-context-budget-01TCBUD01 §2.5).
	ToolSchemaCosts(ctx context.Context, sessionID, projectID string) ([]loadtools.ServerCost, error)

	// ModelCallsForSession lists the session's most recent stored model
	// provider calls for the read-only "Model calls" view
	// (llm-call-telemetry-01LLMTEL01 WP02).
	ModelCallsForSession(ctx context.Context, sessionID string, limit int) ([]modelcalls.CallView, error)

	// MLLocalActivity / SetMLLocalActivityRetention / DeleteMLLocalActivity
	// are the local ML activity store's Settings surface
	// (ml-producer-01MLPRD01 WP11, mlproducer_wiring.go).
	MLLocalActivity(ctx context.Context) (MLLocalActivityView, error)
	SetMLLocalActivityRetention(ctx context.Context, days int) (MLLocalActivityView, error)
	DeleteMLLocalActivity(ctx context.Context) (MLLocalActivityView, error)

	// Advice_Respond is laya-advisors-01LAYA001 WP07's chip response RPC:
	// action is "accept" or "dismiss". Returns the newly created child
	// session id for a branch_now accept (empty string otherwise). See
	// core/rpc/advice_respond.go for the full contract.
	Advice_Respond(ctx context.Context, sessionID, kindID, action string) (string, error)

	LLMConnector() llm.LLMConnectorAPI
	MCP() mcp.MCPAPI
	// MCPImport returns the clipboard-import RPC surface (mission
	// mcp-server-install-01KQ8TDP, WP08). It is a separate sub-API
	// rather than a method on MCPAPI so the existing MCP view's
	// stub-server contract stays minimal. May return nil when the boot
	// wiring did not configure the import dependencies (catalog +
	// data-dir); the binding layer handles nil with a typed
	// ErrImportNotConfigured.
	MCPImport() *mcp.ImportAPI
	A2A() a2a.A2AAPI
	Workflow() workflow.WorkflowAPI
	// Workflows is the agentic workflows surface (mission
	// workflows-01KQ8TDG, v0.3.0 beta). Distinct from Workflow
	// (scheduler/jobs) — the names will reconcile in a follow-up.
	Workflows() workflowsview.WorkflowsAPI
	Sessions() sessions.SessionsAPI
	Trust() trust.TrustAPI
	// TrustAnchors is the writer for core/trust's persisted AnchorStore
	// (bundle-download-and-verify-01PMZ909 UNIT-3) — distinct from
	// Trust() above, which is an unrelated secret-reference surface
	// that claimed the shorter name first.
	TrustAnchors() trustanchor.TrustAnchorAPI
	Context() contextview.ContextAPI
	Contexts() contextsview.ContextsAPI
	Bundle() bundle.BundleAPI
	Policy() policy.PolicyAPI
	Audit() audit.AuditAPI
	// Logs exposes the in-app runtime log store (mission 01NLOGS01 WP04).
	// Returns the bounded, redacted ring-buffer log surface for Settings →
	// Security → Logs tab.
	Logs() logsview.LogsAPI
	Settings() settings.SettingsAPI
	Memory() memoryview.MemoryAPI
	Hooks() hooksview.HooksAPI
	Projects() projectsview.ProjectsAPI
	Documents() documentsview.DocumentsAPI
	Attachments() attachmentsview.AttachmentsAPI
	Artifacts() artifactsview.ArtifactsAPI
	Tools() tools.ToolsAPI
	Shell() shell.ShellAPI
	Slash() slashview.SlashAPI
	Corpus() corpusview.CorpusAPI
	Graph() graphview.API
	Compaction() compactionview.CompactionAPI
	Branches() branchesview.BranchesAPI
	// CedarPolicy exposes the cedarpolicy view-scoped RPC surface
	// (mission cedar-credential-policy-01KQ8TDE, WP02). It lists
	// loaded policy files, triggers reload, and surfaces recent
	// gate decisions to the frontend Policy panel.
	CedarPolicy() cedarpolicyview.CedarPolicyAPI

	// Permissions exposes the universal interactive permission RPC
	// surface (mission cedar-credential-policy-01KQ8TDE, WP02).
	// Resolves modal decisions from the four prompt topics, lists
	// accumulated grants, and revokes them.
	Permissions() permissionsview.PermissionsAPI
	Nodes() nodesview.NodesAPI
	Search() searchview.SearchAPI
	// Update is the auto-update view (mission auto-update, v0.4.0 WP03).
	// Backed by core/update.Service; nil-service chassis path returns a
	// surface that surfaces ErrServiceUnavailable on every state-mutating
	// method.
	Update() updateview.UpdateAPI

	// ReconfigureUpdatePoll (re-)launches the auto-update background
	// poller against the current AutoCheckUpdates / UpdateChannel /
	// UpdateCheckInterval settings, cancelling any prior poller first.
	// controls-and-readouts-that-tell-the-truth-01PMZ808 WP07: called
	// from SetContext at boot and from Bindings.Settings_Set so a live
	// settings save takes effect without an app restart — BackgroundPoll
	// reads its interval/channel once at loop start and cannot pick up a
	// changed dial any other way. No-op when there is no update service.
	ReconfigureUpdatePoll(ctx context.Context)
	// Storage exposes the storage-health RPC surface (v0.5.1
	// migration-doctor). Surfaces drift between the live ledger and the
	// registered migration set; provides an automated repair for
	// id_mismatch entries. Wired when a real Core (storage.DB) is
	// available; otherwise returns ErrStorageUnavailable on every call.
	Storage() storageview.StorageAPI

	// Onboarding exposes the first-run onboarding RPC surface (mission
	// harness-self-mcp-onboarding-01KQ8TDU WP08). The frontend's
	// OnboardingDialog binds here to drive the Phase-1 FSM, read
	// OnboardingState on boot, dismiss the dialog, and restart Phase 2
	// via "Reconfigure with assistant".
	Onboarding() onboardingview.OnboardingAPI

	// ContextBootstrap exposes the context-bootstrap run + health surface
	// (context-bootstrap-harness-integration). The frontend's onboarding
	// bootstrap step drives StartRun/Status; the context-health card reads
	// Health. Returns a null impl when no model is configured.
	ContextBootstrap() ContextBootstrapAPI

	// Elicit exposes the ask-user-question RPC surface (mission
	// ask-user-question-interactive-01KZNP3G WP04). The frontend's
	// AskUserQuestion dialog submits answers via Elicit_SubmitAnswer;
	// the kenaz__ask_user_question tool blocks on OpenDialog until
	// the answer arrives.
	Elicit() elicitview.ElicitAPI

	// Confirm exposes the confirm-each tool-confirmation surface
	// (confirm-each-enforcement-01PMAG05 WP02). The frontend's batched
	// ConfirmToolModal answers parked tool calls through it; the chat
	// runner's tool adapter is the side that parked them. Both halves
	// MUST share one toolloop.ConfirmBus instance or answers land on a
	// registry nothing is waiting on.
	Confirm() confirmview.ConfirmAPI

	// ScheduledChat exposes the scheduled-chat-runs CRUD + dispatch surface
	// (mission scheduled-chat-runs-01KX5R8B, v0.10.0). The frontend's
	// Workflows › Schedules tab (Settings → Scheduled Chats until
	// nav-ia-sweep-01DOGF0F) creates and manages prompt-template
	// jobs fired by the existing core/scheduler cron engine.
	ScheduledChat() scheduledchatview.ScheduledChatAPI

	// BlockedRequests exposes the pending-permission-requests surfacing
	// view (model-scheduled-jobs-01PMSJ01 WP07, FR-004's second half).
	// The frontend's pending-permissions panel lists denied filesystem
	// writes/reads and lets the user grant a durable permit or dismiss.
	BlockedRequests() blockedrequestsview.BlockedRequestsAPI

	// Secrets exposes the model-accessible secrets RPC surface (mission
	// model-secret-references-01KW7M5A WP10). The frontend's
	// ModelAccessibleSecretsPanel reads SecretRows, exposes new secrets
	// via ExposeSecret, and revokes them via RevokeSecret. No plaintext
	// is ever returned to the frontend.
	Secrets() secretsview.SecretsAPI

	// Agents exposes the sub-agent profile registry RPC surface (mission
	// branch-subagent-interactive-01KZNP3B WP01). The Settings → Agents
	// panel lists, edits, and duplicates bundled + user-authored profiles.
	Agents() *agentsview.API

	// Planmode_Approve clears the plan_mode posture and allows the model
	// to continue with write-capable tools. Called by the frontend's
	// PlanApprovalModal when the user clicks "Approve & continue".
	// (plan-mode-posture-01KZNP3F WP05)
	Planmode_Approve(ctx context.Context, req planmodeview.ApproveRequest) (planmodeview.ApproveResponse, error)

	// Planmode_Discard clears the plan_mode posture and returns the model
	// to normal execution without approving its plan. The plan artifact
	// is retained for history. Called by the frontend's PlanApprovalModal.
	// (plan-mode-posture-01KZNP3F WP05)
	Planmode_Discard(ctx context.Context, req planmodeview.DiscardRequest) (planmodeview.DiscardResponse, error)

	// Planmode_Edit updates the plan artifact with edited markdown and
	// then approves. Called by the frontend's PlanApprovalModal inline
	// editor when the user clicks "Save & approve".
	// (plan-mode-posture-01KZNP3F WP05)
	Planmode_Edit(ctx context.Context, req planmodeview.EditRequest) (planmodeview.EditResponse, error)

	// Sessions_StartCapture begins recording an eval capture for the
	// given sessionID. Idempotent: calling on an already-active session
	// is a no-op. The capture file is written to
	// <DataDir>/eval-captures/<sessionID>.jsonl. (eval-harness-replay)
	Sessions_StartCapture(ctx context.Context, sessionID string) error

	// Sessions_StopCapture finalizes and closes the eval capture for
	// sessionID. No-op when no active capture exists. (eval-harness-replay)
	Sessions_StopCapture(ctx context.Context, sessionID string) error

	// Sentry exposes the crash-reporting RPC surface (mission
	// sentry-error-monitoring-01KX5R8G WP05). Provides GetLastFive,
	// GenerateLocalReport, and TestDSN for the Settings → Privacy panel.
	Sentry() sentryview.SentryAPI

	// Sidecar exposes the local ML engine install/status/uninstall/update
	// RPC surface (laya-advisors-01LAYA001 WP13, spec §2c) for the
	// Settings → Recommendations panel.
	Sidecar() sidecarview.SidecarAPI

	// Fleet exposes the fleet telemetry consent RPC surface (mission
	// fleet-otel-archival-01NDFSEX11 WP07). Provides GetTelemetryConsent
	// and SetTelemetryConsent for the Settings → Privacy panel.
	Fleet() fleetview.FleetAPI

	// Catalog exposes the fleet catalog publish/list/install/uninstall surface
	// (fleet-share-and-sync-01NDFSEX14 WP02). Backed by core/fleet/catalog.go.
	Catalog() catalogview.CatalogAPI

	// Capabilities exposes the one install framework's surface
	// (install-framework-01DOGF0B): the Capability_* bindings and, via
	// Framework(), the pipeline every per-kind install binding routes
	// through.
	Capabilities() *capabilitiesview.API

	// Sync exposes the per-category settings sync surface
	// (fleet-share-and-sync-01NDFSEX14 WP05). Backed by core/fleet/sync.go.
	Sync() syncview.SyncAPI

	// CedarPublish exposes the team Cedar policy publish surface
	// (fleet-share-and-sync-01NDFSEX14 WP07). Admin-gated.
	CedarPublish() cedarview.CedarAPI

	// Sites exposes the fleet-hosted sites RPC surface (sites-ui-01NSITE06).
	// The view is gated on the sites_hosting capability; it is the same
	// core/sites + core/fleet/sites.go layer used by the MCP server.
	Sites() sitesview.SitesAPI

	// Tasks exposes the background-task registry RPC surface
	// (background-task-monitor-01KZNP3C WP05). Provides List, Get, Tail,
	// Abort, and AbortBySession for the Tasks panel.
	Tasks() tasksview.TasksAPI

	// ACP exposes the ACP peer management + envelope dispatch surface
	// (acp-orchestration-integration-01NDFSEX06). Provides ListPeers,
	// TrustPeer, RevokePeer, Dispatch, and GetTrace.
	ACP() acpview.ACPAPI

	// ContextSync exposes the private E2E-encrypted session/project context
	// continuity surface (fleet-context-sync-01NDFSEX15 WP06). Provides
	// SessionSync_Toggle, ProjectSync_Toggle, Handoff_Share, Handoff_Accept,
	// ContextSync_GenerateRecoveryCode, and related methods.
	ContextSync() contextsyncview.ContextSyncAPI

	// Compliance exposes the fleet audit-archival compliance panel
	// (fleet-audit-archival-01NDFSEX13 WP05). Provides Status,
	// ArchiveNow, and SetRetention for the Settings → Compliance panel.
	// Gated on CapAuditLogImmuDB; returns ErrComplianceNotEnabled when
	// the capability is not active.
	Compliance() complianceview.ComplianceAPI
}

// ShellStatus drives the Toolbar status pills + LegendBar live-rate
// indicators. Polled every 5 s while focused; future optimization
// replaces the poll with a `shell:status-changed` push event.
type ShellStatus struct {
	ActiveProvider string  `json:"activeProvider"` // FR-001f
	TrustTier      string  `json:"trustTier"`      // FR-001f
	HarnessBuild   string  `json:"harnessBuild"`   // FR-001f
	Connection     string  `json:"connection"`     // connecting | ready | degraded | lost (FR-013, FR-017)
	EventRate      float64 `json:"eventRate"`      // events/sec (FR-001g)
	PolicyApplied  bool    `json:"policyApplied"`  // FR-001e
	RedactionOn    bool    `json:"redactionOn"`    // FR-001e
	LocalFirstOn   bool    `json:"localFirstOn"`   // FR-001e
}

// AppInfo is read once on app start; cached frontend-side for the session.
type AppInfo struct {
	Build      string     `json:"build"`
	Commit     string     `json:"commit"`
	BuildTime  string     `json:"buildTime"`
	GoVersion  string     `json:"goVersion"`
	Platform   string     `json:"platform"`
	WindowSize WindowSize `json:"windowSize"`
	// PolicyEditorEnabled is true when HARNESS_POLICY_EDITOR_UI != "0".
	// Controls whether the /policy route registers and write-path RPCs are
	// available (cedar-policy-editor-ui-01KQ8TD6 WP01).
	PolicyEditorEnabled bool `json:"policyEditorEnabled"`
	// KeychainRotationEnabled is true when the HARNESS_KEYCHAIN_ROTATION env
	// var is not set to "off", "0", or "false". The frontend uses this to
	// hide the "Auto-resume after rotating an API key" Settings toggle and
	// the AuthFailureToast rotate button when the feature is disabled.
	// (provider-keychain-rotation-01KQ8TD9 WP07)
	KeychainRotationEnabled bool `json:"keychainRotationEnabled"`
	// CustomOpenAIEnabled is true when HARNESS_CUSTOM_OPENAI is not "0".
	// The frontend uses this to hide the "Custom OpenAI-compatible" kind
	// in the provider-add form when the feature is disabled.
	// (custom-openai-compatible-endpoint-01KQ8VN0 WP08)
	CustomOpenAIEnabled bool `json:"customOpenAIEnabled"`
	// Capabilities is the current fleet capability gate state, keyed by the
	// snake_case wire keys (e.g. "hosted_inference"). Empty map when the user
	// is signed out or fleet is disabled. Populated from the capability poller
	// so the frontend does not need a separate RPC call on first load.
	// (fleet-capability-surface-01NDFSEX09 WP11)
	Capabilities map[string]bool `json:"capabilities,omitempty"`
	// Tier is the user's current fleet subscription tier (e.g. "pro", "team",
	// "enterprise"). Empty string when signed out or fleet is disabled.
	Tier string `json:"tier,omitempty"`
}

// WindowSize mirrors the charter shape.
type WindowSize struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// API is the concrete HarnessAPI implementation backed by core.
// Currently a stub: each view accessor returns a no-op implementation
// stable for the lifetime of API. Real wiring lands in feature missions.
type API struct {
	core *core.Core

	// toolExposure is the on-demand tool-exposure core behind
	// ToolSchemaCosts; nil on the nil-core chassis.
	toolExposure *loadtools.Service

	// builtins holds the in-binary tool registry so the chat-input
	// `!cmd` shell-escape can dispatch directly to kenaz__bash without
	// going through the toolloop. Populated at boot from the same
	// registry the LLM tool catalog reads.
	builtins *toolloop.BuiltinRegistry
	// builtinFilter is the EnabledFilter every model-facing tool listing
	// and builtin dispatch reads (the predicate deciding which registered
	// builtins are on). Held so wiring tests assert against the production
	// instance — e.g. served-mode bash following fleet policy — rather than
	// a reconstructed predicate. nil on the stub path.
	builtinFilter *toolloop.EnabledFilter

	// Stable view-accessor instances (plan §4.2).
	llmAPI llm.LLMConnectorAPI
	mcpAPI mcp.MCPAPI
	// mcpImportAPI is the clipboard-import sub-surface (WP08 of
	// mission mcp-server-install-01KQ8TDP). Wired in New when the
	// merged catalog + data-dir are available; nil otherwise (the
	// binding returns ErrImportNotConfigured).
	mcpImportAPI *mcp.ImportAPI
	// mcpUserStore backs every merged-recipe-catalog consumer's user
	// source (mcp-connector-lifecycle-01PMMC01 WP03/FR-003): the chassis
	// catalog (mcpAPI), the import collision reader, the boot-time
	// recipe bootstrap, and the Tools view's live catalog all read
	// through mcpUserRecipeSource(a.mcpUserStore) so an import written by
	// this process is visible to all four in the same process, without a
	// restart. nil when c == nil or DataDir is empty (test-harness path)
	// — mcpUserRecipeSource degrades to a nil source in that case, which
	// recipes.MergedCatalog treats as "contributes zero recipes".
	mcpUserStore   *recipes.UserStore
	a2aAPI         a2a.A2AAPI
	workflowAPI    workflow.WorkflowAPI
	workflowsAPI   workflowsview.WorkflowsAPI
	sessionsAPI    sessions.SessionsAPI
	trustAPI       trust.TrustAPI
	trustAnchorAPI trustanchor.TrustAnchorAPI
	// trustEngine is the core/trust.TrustEngine backing trustAnchorAPI
	// AND the bundle-install verifier (UNIT-4). Persisted (SQLite) when
	// c has a DataDir; in-memory otherwise (test-harness path) — same
	// convention as the bundle wiring at api.go's NewAPI body.
	trustEngine coretrust.TrustEngine
	contextAPI  contextview.ContextAPI
	contextsAPI contextsview.ContextsAPI
	bundleAPI   bundle.BundleAPI
	policyAPI   policy.PolicyAPI
	auditImpl   *audit.API
	auditAPI    audit.AuditAPI
	// scheduledRunOrigins is the session-keyed side channel shared
	// between LiveChatRunDispatcher (writer, via ChatRunDispatcherDeps
	// .Origins) and the fs gate's RecordingPrompter (reader, via
	// registerFSBuiltinTools's originResolve parameter) — see
	// ScheduledRunOriginRegistry's doc (model-scheduled-jobs-01PMSJ01
	// WP06).
	scheduledRunOrigins *ScheduledRunOriginRegistry
	// scheduledRunContainment is the per-session tool allowlist a fired
	// scheduled run executes under (model-harness-toolset-01MHTS001 WP02,
	// finding H-1). Writer: LiveChatRunDispatcher (ChatRunDispatcherDeps
	// .Containment) and the subagent run spawner (Inherit). Reader: the
	// session arm of the merged tool-permission resolver
	// (cedarSessionKindResolver.SetScheduledRunContainment, below
	// newLLMStack). See ScheduledRunContainmentRegistry's doc.
	scheduledRunContainment *ScheduledRunContainmentRegistry
	// logStore + logsAPI back the Settings → Logs panel (mission 01NLOGS01 WP01/WP04).
	logStore     *logstore.Store
	logsAPI      logsview.LogsAPI
	settingsImpl *settings.API
	// policyDefault is the host policy default (launch spec L09):
	// starter or legacy on the host, workbench when served.
	policyDefault *policyDefault
	settingsAPI  settings.SettingsAPI
	memoryAPI    memoryview.MemoryAPI
	hooksAPI     hooksview.HooksAPI
	projectsAPI  projectsview.ProjectsAPI
	// documentsAPI backs the Documents_* family (contracts/documents-rpc.md).
	// nil when no database is wired; Documents() then returns
	// documentsview.Unavailable() so callers get an honest error.
	documentsAPI   documentsview.DocumentsAPI
	attachmentsMgr *coreatt.Manager
	attachmentsAPI attachmentsview.AttachmentsAPI
	artifactsMgr   *coreart.Manager
	artifactsStore coreart.Store
	artifactsAPI   artifactsview.ArtifactsAPI
	mediaStore     coreatt.MediaStore
	toolsAPI       tools.ToolsAPI
	shellImpl      *shell.API
	shellAPI       shell.ShellAPI
	slashAPI       slashview.SlashAPI
	corpusMgr      *corecorpus.Manager
	corpusAPI      corpusview.CorpusAPI
	// personalStore is the same personal.Store instance newEmbedder(c,
	// personalForLLM, settingsImpl) reads at boot, held here so
	// RefreshEmbedder (AN-12, chat-turn-integrity-01PMZ606 WP13) can
	// recompute the embedder from whatever profiles + Settings selection
	// exist NOW, not only at construction time.
	personalStore personal.Store
	graphMgr      *graphview.Manager
	graphAPI      graphview.API
	compactionAPI compactionview.CompactionAPI
	// compactionLLM / compactionAudit are the SAME instances newLLMStack
	// constructs and stores on llmStack. Prior to
	// chat-turn-integrity-01PMZ606 WP12 those stack fields were read
	// nowhere after newLLMStack returned, so Overhead()/Recent() had no
	// caller and the SessionsView compaction-overhead header row was
	// permanently hidden (CK-08 + owner ruling X-7). Copied here in
	// New() so CompactionOverhead() can read them. nil when compaction
	// is disabled at boot (HARNESS_COMPACTION=off or no session store).
	compactionLLM   *compactionwiring.LLMCaller
	compactionAudit *compactionwiring.AuditEmitter
	// scheduledBudget is the per-schedule context budget over the SAME
	// compaction deps the chat runner's dial uses (newLLMStack ->
	// buildCompactionWiring), handed to the scheduled-chat dispatcher
	// (scheduled-chat-context-budget). nil when compaction is disabled.
	scheduledBudget *chat.ScheduledBudgetCompactor
	// autotitleLLM is the SAME *autotitlewiring.LLMCaller instance
	// newLLMStack constructs for the chat runner's automatic post-run
	// auto-title trigger (chatAutoTitleGen), held here so
	// CompactionOverhead() can also read its Overhead() tally
	// (model-settings-reach-the-model-01PMZ101 WP07). Before this WP,
	// autotitlewiring.LLMCaller.Overhead() had zero non-test callers —
	// the auto-title cost was accumulated by recordOverhead on every
	// call and then discarded, falsifying the type's own doc comment
	// ("so the rpc layer can surface it in the same per-session cost
	// panel"). nil when no LLM registry is wired (stack.reg == nil).
	//
	// Scoping note: two OTHER *autotitlewiring.LLMCaller instances exist
	// in production (the manual "Suggest Title" RPC path in New(), and
	// the context-bootstrap model completer, which reuses this adapter
	// type for an unrelated feature). Neither is held here — the manual
	// path is a secondary, rarely-invoked surface and the context-
	// bootstrap reuse isn't semantically "auto-title" cost at all.
	// Folding those in is future work, not a silent omission.
	autotitleLLM *autotitlewiring.LLMCaller
	// chatRunner is the chat path's run driver (stack.chatRunner), held so
	// Shutdown can cancel + drain in-flight runs BEFORE the caller closes
	// core's storage: a run's exit path (checkpoint delete, turn outcome)
	// writes after StartStream returns. nil on a degraded boot.
	chatRunner *chat.ChatRunner
	convMgr      *coreconv.Manager
	branchesAPI  branchesview.BranchesAPI
	// branchSeam is the SAME BranchSeamAdapter instance
	// newGraphManagerWithDeps builds as EnvDeps.Branch for ForkNode /
	// MergeNode. Held here so New() can late-bind a RunSpawner onto it
	// (SetRunSpawner) once the LLM stack exists — a.graphMgr is built
	// BEFORE a.llmAPI, so that dependency isn't available at
	// construction time — and so registerBuiltinTools can be given the
	// real seam instead of the locally-declared-nil variable it used to
	// test against (subagent-control-and-background-tasks-01PMZB11
	// UNIT-6). nil when convMgr was nil at construction (degraded/no-DB
	// boot) — callers must guard against the Go typed-nil-in-interface
	// trap before handing this to anything typed as the
	// agentgraph.BranchSeam interface; see the registerBuiltinTools call
	// site.
	branchSeam *graphview.BranchSeamAdapter
	// cedarPolicyAPI is the policy-panel RPC surface (mission
	// cedar-credential-policy-01KQ8TDE, WP02). Constructed in New
	// when a real *cedar.Engine is available; nil falls back to the
	// cedarpolicy.NewAPI(nil) graceful-empty surface.
	cedarPolicyAPI cedarpolicyview.CedarPolicyAPI
	// policyEditorEnabled mirrors the HARNESS_POLICY_EDITOR_UI env flag.
	// Read once at boot; cached here so AppInfo can report it without
	// an os.Getenv on every call (cedar-policy-editor-ui-01KQ8TD6 WP01).
	policyEditorEnabled bool
	// keychainRotationEnabled mirrors the HARNESS_KEYCHAIN_ROTATION env flag.
	// Read once at boot; cached here so AppInfo can report it without
	// an os.Getenv on every call (provider-keychain-rotation-01KQ8TD9 WP07).
	keychainRotationEnabled bool
	// customOpenAIEnabled mirrors the HARNESS_CUSTOM_OPENAI env flag.
	// Read once at boot (custom-openai-compatible-endpoint-01KQ8VN0 WP08).
	customOpenAIEnabled bool

	// permissionsAPI is the universal interactive-permission RPC
	// surface (mission cedar-credential-policy-01KQ8TDE, WP02). Backed
	// by the process-singleton *cedar.Registry below, which HAS
	// producers: cedar.GateMCPSpawn fires through it from
	// makeMCPRecipeBootstrap, and registerBuiltinTools threads it into
	// the builtin gate constructors. ListPending returns whatever those
	// have parked.
	//
	// (This comment used to say "the gate callers in WP03–WP06 (not yet
	// wired). Until then the registry has no producers and ListPending
	// returns empty." Those WPs landed. Corrected under
	// agentgraph-total-convergence-01PMGX01 invariant I8, 2026-08-13.)
	permissionsAPI permissionsview.PermissionsAPI

	// promptRegistry is the process-singleton cedar prompt registry.
	// Held on the stack so future WPs (cedar WP03 bash gate, WP04 fs
	// gate, etc.) can pass it into their gate constructors without
	// re-plumbing through api.New.
	promptRegistry *cedar.Registry

	// hookRunner is the process-singleton *hooks.Runner returned by
	// newHooksStack (nil when memStore is nil — see newHooksStack's guard
	// clause). Held on the stack, same pattern as promptRegistry above, so
	// future WPs can construct hooks.LifecycleRunnerAdapter,
	// hooks.PermissionRunnerAdapter and hooks.SessionRunnerAdapter — all of
	// which require the concrete *hooks.Runner, not the llm.HookRunner
	// interface — without re-plumbing through api.New
	// (trust-surfaces-that-fire-01PMZ202 WP06 / UNIT-5, R-07: before this,
	// the *hooks.Runner was trapped inside the unexported
	// hooksRunnerAdapter.r field and unconstructible anywhere in the
	// binary).
	hookRunner *hooks.Runner

	// permissionHookAdapter is the *hooks.PermissionRunnerAdapter passed
	// into a.promptRegistry's cedar.WithPermissionHookRunner option
	// (trust-surfaces-that-fire-01PMZ202 WP10 / UNIT-9). Retained here
	// because of an ordering hazard: a.promptRegistry is built early
	// (right after a.broker), but a.hookRunner does not exist until
	// newHooksStack runs, ~300 lines later. Rather than reorder either
	// construction or give the adapter a func()*hooks.Runner late-bound
	// accessor (both solve a problem that does not exist — R-07's fix
	// for the LifecycleHooks seam already established construction ORDER
	// is fine), the adapter is constructed here with Runner left nil and
	// passed into cedar.NewRegistry by pointer; once a.hookRunner is set
	// below, permissionHookAdapter.Runner is backfilled in place. Cedar
	// only ever reads through the pointer (FirePermissionRequest /
	// FirePermissionDenied both have pointer receivers), so the registry
	// sees the live Runner from the first real request onward without a
	// second hooks.Runner ever being constructed.
	permissionHookAdapter *hooks.PermissionRunnerAdapter

	// cedarEngine is the process-singleton Cedar policy engine (WP05
	// hoist, consent-surfaces-truth-01PMTR01 — "Recorded, not fixed" in
	// the v0.63.1 release commit). Constructed exactly once in New from
	// coreDataDir(c); nil when there is no DataDir (the nil-core test
	// chassis) or construction failed at boot (logged, same fail-open
	// contract buildCedarGate always had).
	//
	// Before this field existed, every one of the thirteen gate call
	// sites below (memory write, workflows, scheduled chat, session
	// export, the LLM model_select guard, the bash/fs/tool/recipe-spawn
	// gates, the agentgraph policy adapter, ACP send/receive, MCP recipe
	// spawn, and the cedarpolicy view itself) called
	// buildCedarGate/buildCedarEngineOrNil INDEPENDENTLY — thirteen
	// distinct *cedar.Engine instances, each with its own private
	// atomic PolicySet. SavePolicy + ReloadPolicies (called by the
	// cedarpolicy view's editor RPCs) only ever reloaded ONE of them,
	// so a policy a user authored, saved, and watched ListPolicies
	// report as "loaded" reached none of the other twelve gates without
	// a process restart. Every site below now reads THIS instance
	// (directly, or through the nil-safe cedarGate() accessor) instead
	// — see check-cedar-engine-singleton.sh (I15), which fails when a
	// second construction site reappears.
	cedarEngine *cedar.Engine
	// cedarDecisions is the durable backing for cedarEngine's
	// audit-decision log (finding-58-cedar-decision-persistence). nil
	// on the test chassis (no real storage.DB) — Engine then falls back
	// to its in-memory NewMemoryDecisionStore(0), the documented nil
	// fallback. Held here (not just inside cedarEngine's private
	// Options) so Shutdown can flush the background writer.
	cedarDecisions *cedar.SQLDecisionStore
	searchAPI      searchview.SearchAPI
	storageAPI     storageview.StorageAPI
	// memStoreRef is the long-term memory store held for the search adapter
	// (unified-search-01KX5R8C WP03). The main memory path (memoryAPI) is
	// already wired; this ref lets the search lazy-init access it without
	// re-opening the gob file.
	memStoreRef corememory.Store
	// memClock is the per-install hybrid logical clock that stamps every
	// local memory mutation for Fleet memory sync (memory-sync-01MEMSY01
	// WP02). Built from fleet.NodeID(dataDir) at boot and injected into
	// the store (core/memory never imports core/fleet). nil when there is
	// no on-disk store or the clock state is unreadable.
	memClock *corememory.HLC
	// memForgets is the persisted Fleet memory-sync forget outbox
	// (<dataDir>/fleet/memory_outbox.json, memory-sync-01MEMSY01). Every
	// user-intent chunk removal reports through it; the memory sync lane
	// drains it. nil when there is no on-disk store.
	memForgets *corememory.ForgetOutbox
	// memorySync is the Fleet learned-memory sync lane
	// (memory-sync-01MEMSY01 WP07). nil when there is no memory store,
	// clock or outbox (nil-core chassis, unreadable clock state).
	memorySync *corefleet.MemorySync

	// modelCalls is the local model-call store and its workers
	// (llm-call-telemetry-01LLMTEL01 WP02, model_calls_wiring.go). nil
	// when there is no storage (nil-core chassis) — Sessions_ModelCalls
	// then returns an empty list.
	modelCalls *modelCallsWiring

	// Node manifest catalog (mission agent-kernel-graph-node-catalog;
	// WP07). The manager owns the resolved catalog + user-override
	// directory. The optional hot-reload watcher polls when the
	// chassis-level --enable-manifest-hot-reload flag is set.
	nodesMgr     *nodesview.Manager
	nodesAPI     nodesview.NodesAPI
	nodesWatcher *corenodes.Watcher

	// stdioPool is the production *stdio.Pool wired into newLLMStack.
	// Held on the API value so the tools view's InstallRecipe /
	// UninstallRecipe path can call OpenOne / CloseOne against the
	// same pool the toolloop dispatches against.
	stdioPool *stdio.Pool

	// dispatchPool is the transport-routing pool that wraps stdioPool
	// (and the http/sse sub-pools). The tools view's InstallRecipe /
	// UninstallRecipe and the core.Core MCP seam consume this so
	// remote (http/sse) recipes route to the correct transport.
	dispatchPool *dispatch.Pool

	// usageMgr is the per-session token + cost aggregate store
	// (token-cost-telemetry-01KQ8TD7). Wired in New when a real
	// Core is available; noop manager when not.
	usageMgr usage.Manager

	// broker fans typed source channels to Wails event topics. Held for
	// the lifetime of the API value; per-view bridges (llm, sessions,
	// audit, mcp, …) emit through it so the privacy CI invariant —
	// only emitter.go / stream_broker.go call runtime.EventsEmit —
	// stays intact.
	broker *StreamBroker

	// eventBus is the in-process non-Wails emission sink.  It receives
	// every event the broker publishes via the MultiEmitter fan-out, so
	// served-mode WebSocket connections can subscribe to real-time pushes
	// without needing the Wails runtime context.  The desktop path is
	// unaffected: WailsEmitter still fires for every event.
	eventBus *EventBus

	// bindings is the Wails-reflected surface; held for the lifetime of
	// API so OnStartup can call SetContext on it.
	bindings *Bindings

	// updateAPI is the auto-update view (mission auto-update, v0.4.0
	// WP03). Wraps a core/update.Service plus an in-memory state
	// mirror for the StatusOutput shape.
	updateAPI *updateview.Manager
	// updateSvc is the concrete update.Service held so the
	// SetContext hook can kick off BackgroundPoll on the Wails-supplied
	// app context (the only context that can produce the broker emit
	// runtime.EventsEmit accepts).
	updateSvc coreupdate.Service
	// updatePollCancel cancels the BackgroundPoll goroutine on chassis
	// shutdown / context replacement.
	//
	// updatePollMu guards updatePollCancel. It is the one field the boot
	// drift-detection review (docs/unwired-ledger.md, FR-3g,
	// upgrade-path-coverage-01PMUG01 WP04) found genuinely unsynchronised:
	// SetContext can run on repeated Wails re-init and Shutdown can run
	// from main.go's OnShutdown callback, and nothing serialised a read
	// of updatePollCancel in one against a write in the other. The
	// storageAPI/auditImpl reads the same review looked at first are
	// TOCTOU-shaped but not actually racy — both are assigned exactly
	// once, inside New(), which happens-before every SetContext call.
	updatePollMu     sync.Mutex
	updatePollCancel context.CancelFunc

	// harnessServer is the in-process harness-self MCP server (WP04/WP05).
	// Constructed once in New with real manager adapters; held here so the
	// in-process transport (WP09) can attach it to the session's MCP pool
	// without re-constructing.
	harnessServer *harnessServer

	// toolPermsResolver is the merged permission resolver (static arm +
	// the harness-self-attach-01PMHS01 UNIT-4 Cedar session-kind arm)
	// newLLMStack constructs and hands back via llmStack.perms. Held so
	// tests can drive the ACTUAL production wire directly rather than
	// reconstructing an equivalent resolver by hand. Never nil once New
	// has run — see newLLMStack's UNIT-4 wiring comment for why.
	toolPermsResolver toolloop.PermissionResolver

	// onboardingAPI is the first-run onboarding view (WP08). Wired in
	// New when a real Core is available; falls back to a zero-config
	// stub that returns sensible defaults so the chassis-only test
	// fixture compiles.
	onboardingAPI onboardingview.OnboardingAPI

	// confirmBus is the confirm-each pause registry
	// (confirm-each-enforcement-01PMAG05 WP02). ONE instance is shared
	// between the chat runner's kernelToolAdapter (which parks calls and
	// blocks on them) and confirmAPI (which resolves them). Constructed
	// with a publisher that fans ConfirmRequests onto the broker's
	// "tool:confirm-pending" topic, which is what gives the modal
	// anything to render.
	confirmBus *toolloop.ConfirmBus

	// confirmAPI is the resolve leg of the confirm-each round trip.
	confirmAPI *confirmview.API

	// confirmSessionGrants backs "allow for this session" (WP03).
	// Process-lifetime, never written to disk.
	confirmSessionGrants *toolloop.SessionGrantCache

	// slashDispatch is the shared core/slashcmd Dispatch instance: the
	// human-invoked RPC path (Slash().UserRun) and the model-invoked
	// kenaz__skill builtin (via RunModelInvoked) both call methods on
	// this SAME pointer. automation-actually-runs-01PMZ404 UNIT-4 wires
	// its tool dispatcher onto it after newLLMStack returns (the tool
	// pool / permission resolver / confirm bus stack.wrappedPool /
	// stack.perms / stack.confirmBus need to exist first — slashDispatch
	// itself is constructed earlier, before newLLMStack runs). Held here
	// so tests can drive the actual production wire directly instead of
	// constructing an equivalent Dispatch by hand.
	slashDispatch *coreslashcmd.Dispatch

	// elicitAPI is the ask-user-question RPC surface (mission
	// ask-user-question-interactive-01KZNP3G WP04). Constructed in New
	// and wired with a concrete Delegate into the askuserquestion tool.
	elicitAPI *elicitview.API

	// secretsAPI is the model-accessible secrets RPC surface (mission
	// model-secret-references-01KW7M5A WP10). Backed by exposureIdx.
	secretsAPI secretsview.SecretsAPI
	// exposureIdx is the process-singleton ExposureIndex used by the
	// list_secrets and web_fetch built-in tools. Constructed once in
	// New() so every component that needs to read or write the exposure
	// set (builtins, secrets view, future slash commands) sees the same
	// instance.
	exposureIdx *secrets.ExposureIndex

	// wfScheduler is the cron-backed workflow scheduler
	// (workflows-agentic-01KW2D3X WP02). Started on SetContext; stopped
	// on Shutdown. nil when the workflows feature is disabled or when the
	// chassis has no DB.
	wfScheduler *wfsched.CronScheduler

	// scheduledChatAPI is the scheduled-chat-runs RPC surface
	// (mission scheduled-chat-runs-01KX5R8B, WP04). Wired in New when
	// a real Core with a DB is available; nil DB path returns ErrStoreUnavailable.
	scheduledChatAPI scheduledchatview.ScheduledChatAPI

	// blockedRequestsAPI is the pending-permission-requests surfacing RPC
	// surface (model-scheduled-jobs-01PMSJ01 WP07). Wired in New when a
	// real Core with a DB is available.
	blockedRequestsAPI blockedrequestsview.BlockedRequestsAPI

	// chatCronEngine is the cron engine that arms scheduled_chat_runs rows
	// (mission model-scheduled-jobs-01PMSJ01 WP03). Started on SetContext,
	// stopped on Shutdown, alongside wfScheduler. nil when there is no DB.
	// Its Dispatcher is left unassigned until WP05's unattended-posture
	// commit (plan.md Rule 2: a dispatcher must not be armed against an
	// engine that can park a run on a human forever).
	chatCronEngine *schedulerPkg.ChatCronEngine

	// agentsAPI is the sub-agent profile registry RPC surface
	// (branch-subagent-interactive-01KZNP3B WP01). Backed by core/agents
	// loaded from <DataDir>/agents/*.yaml + bundled profiles.
	agentsAPI *agentsview.API

	// planmodeAPI is the plan-mode approval RPC surface (mission
	// plan-mode-posture-01KZNP3F WP05). Exposes Approve, Discard, and
	// Edit to the frontend's PlanApprovalModal. Wired in New when a real
	// sessionsAPI + sessionsAPI is available; nil on the test harness path.
	planmodeAPI *planmodeview.API

	// evalRecorder is the per-session eval-capture writer (eval-harness-replay).
	// Wired in New when a real Core with a DataDir is available; nil on the
	// test-chassis path, in which case Sessions_StartCapture / StopCapture
	// return ErrEvalNotConfigured.
	evalRecorder *eval.Recorder

	// sentryAPI is the crash-reporting RPC surface (sentry-error-monitoring-
	// 01KX5R8G WP05). Provides GetLastFive, GenerateLocalReport, TestDSN.
	sentryAPI sentryview.SentryAPI

	// sidecarAPI is the local ML engine RPC surface (laya-advisors-
	// 01LAYA001 WP13); sidecarMgr is the process's single
	// *mlsidecar.Manager behind it and sidecarProbe the demand-driven
	// advisor-facing probe over that Manager (copied from newLLMStack's
	// stack, below). All nil on the nil-core chassis.
	sidecarAPI   sidecarview.SidecarAPI
	sidecarMgr   *mlsidecar.Manager
	sidecarProbe advice.SidecarProbe

	// fleetAPI is the fleet telemetry consent RPC surface
	// (fleet-otel-archival-01NDFSEX11 WP07).
	fleetAPI fleetview.FleetAPI

	// catalogAPI is the fleet catalog publish/list/install/uninstall surface
	// (fleet-share-and-sync-01NDFSEX14 WP02).
	catalogAPI catalogview.CatalogAPI

	// installFw is the one install framework (install-framework-01DOGF0B
	// WP03/WP04); capabilitiesAPI is its Capability_* surface.
	installFw       *install.Framework
	capabilitiesAPI *capabilitiesview.API

	// syncAPI is the per-category settings sync surface
	// (fleet-share-and-sync-01NDFSEX14 WP05).
	syncAPI syncview.SyncAPI

	// cedarPublishAPI is the team Cedar policy publish surface
	// (fleet-share-and-sync-01NDFSEX14 WP07).
	cedarPublishAPI cedarview.CedarAPI

	// sitesAPI is the fleet-hosted sites RPC surface (sites-ui-01NSITE06).
	// Backed by core/sites/packager.go + core/fleet/sites.go.
	sitesAPI sitesview.SitesAPI

	// settingsSyncer is the per-category settings Syncer started by
	// registerSyncCategories. Held for Shutdown teardown (FR-001).
	settingsSyncer *corefleet.Syncer

	// syncKindRegistry is the SyncKind registry populated by
	// registerSyncCategories (fleet-generic-sync-framework-01NSYNC02 WP01).
	// Held for future use by diagnostics / the Settings → Sync surface (WP06).
	syncKindRegistry *corefleet.KindRegistry

	// ctxGraphSyncer is the fleet context-graph pull syncer started in New.
	// Held for Shutdown teardown (FR-011).
	ctxGraphSyncer *corefleet.ContextGraphSyncer

	// unitSyncer is the Phase-3 unified-Unit fleet sync engine (promote-as-MR
	// client + pull-conflict surface). Held for Shutdown teardown.
	// (unified-context-artifacts-01NCTXU01 / Phase 3)
	unitSyncer *corefleet.UnitSyncer

	// sharedCtx serves teammates' Fleet context to the model (see
	// shared_context_wiring.go). Set from the LLM stack; nil-safe.
	sharedCtx *sharedContextSource

	// unitsMgr is the fleet-free unified Unit store manager. Held so the
	// fleet view's resolution/enshrine RPCs reach it.
	unitsMgr *units.Manager

	// contextsLib is the open Context Library. Held so the fleet merger
	// closure (FR-012) can call MergeFleetEntries without re-opening the lib.
	contextsLib *corecontexts.Library

	// contextBootstrapAPI is the context-bootstrap orchestration surface
	// (context-bootstrap-harness-integration). nil when no model is configured;
	// the Onboarding() accessor returns a null impl in that case so the RPC
	// surface degrades gracefully. Wired in New after the LLM stack + fleet
	// client are resolved.
	contextBootstrapAPI ContextBootstrapAPI

	// taskReg is the background-task registry (background-task-monitor-01KZNP3C).
	// Created at boot with RecoverOrphansWithPIDCheck so orphaned running rows
	// are marked crashed before any new runs register (FR-003 / WP03).
	taskReg  *coretasks.Registry
	tasksAPI tasksview.TasksAPI

	// acpAPI is the ACP peer management + envelope dispatch surface
	// (acp-orchestration-integration-01NDFSEX06). Wired in New when the
	// ACP layer is available; falls back to NullAPI for graceful empty
	// operation on the test-chassis path.
	acpAPI acpview.ACPAPI

	// contextSyncAPI is the E2E-encrypted session/project context continuity
	// surface (fleet-context-sync-01NDFSEX15 WP06). Wired in New when the
	// fleet client is available; all backends nil-guard so the surface
	// degrades gracefully when fleet is disabled.
	contextSyncAPI contextsyncview.ContextSyncAPI

	// complianceAPI is the fleet audit-archival compliance RPC surface
	// (fleet-audit-archival-01NDFSEX13 WP05). Wired in New when the
	// fleet archiver is configured; returns ErrComplianceNotEnabled
	// when CapAuditLogImmuDB is not active.
	complianceAPI complianceview.ComplianceAPI

	// auditArchiver is the fleet audit archival background loop
	// (fleet-audit-archival-01NDFSEX13 WP02). Nil when
	// CapAuditLogImmuDB is not active or fleet is not configured.
	// Held for Start (in SetContext) and Stop (in Shutdown).
	auditArchiver *corefleet.AuditArchiver
	// auditSweeper is the local retention sweep background loop
	// (fleet-audit-archival-01NDFSEX13 WP04). Nil under the same
	// conditions as auditArchiver.
	auditSweeper *corefleet.AuditRetentionSweeper
	// auditTailBuf bridges the audit observer pipeline to the
	// fleet archiver's TailReader. Populated by ObserveTailEvent
	// which is called from AuditObserver when auditArchiver is wired.
	auditTailBuf *auditTailBuffer

	// mlProducer is the harness ML producer (ml-producer-01MLPRD01 WP03,
	// mlproducer_wiring.go): recorder + consent gate + OTLP shipper. Built
	// in New right after the fleet client and the merged recipe catalog
	// exist; started in SetContext; drained in Shutdown. nil on the
	// no-DataDir chassis (every accessor is nil-safe).
	mlProducer *mlProducerWiring

	// compactionScheduler is the soft-archive sweep scheduler (CK-09,
	// chat-turn-integrity-01PMZ606 WP13). Held so Shutdown can call
	// Stop() — before this field existed, newLLMStack's local
	// sweepScheduler var was started (Start) but never captured
	// anywhere the shutdown path could reach, so the background
	// goroutine + ticker ran until process exit on every boot instead
	// of stopping cleanly.
	//
	// Correction (review of finding #61, 2026-09-11): capturing the
	// field only fixed half of "stopping cleanly" — API.Shutdown()
	// itself had zero production callers until Blocker 3's fix (see
	// Shutdown's doc comment), so this scheduler leaked past process
	// exit on every real quit right up until that fix landed, same as
	// pruneScheduler below. Real now.
	compactionScheduler *compaction.SweepScheduler

	// localAuditRetentionScheduler is the LOCAL audit-retention sweep
	// background loop (audit-that-tells-the-truth-01PMZA10 UNIT-8).
	// Unlike auditSweeper above (the fleet ACK sweeper — constructed
	// ONLY when a fleet client is present and non-nop), this is
	// constructed and started on EVERY install with a real DataDir,
	// unconditionally (spec D-7: "local retention is not fleet-gated").
	// Held for Start (in SetContext) and Stop (in Shutdown).
	localAuditRetentionScheduler *eventlog.LocalRetentionScheduler

	// pruneScheduler is the long-term-memory prune sweep scheduler
	// (finding #61 GAP-1). Mirrors compactionScheduler immediately
	// above, including the bug it fixes: prune.NewScheduler had a
	// complete, tested Start/Stop/RunOnce implementation and ZERO
	// production callers — only the manual "Prune preview" / "Prune
	// now" inspector RPCs ever constructed a Pruner, so the store's
	// default 10k-row cap was never enforced automatically. It grew
	// until a user happened to open the memory inspector and prune by
	// hand. Constructed (and Started) in New() only when a real
	// on-disk memory store exists (memStore != nil — the same gate
	// openMemoryStore already applies for the nil-core test chassis
	// and DataDir-less boots), so ordinary unit tests that construct
	// API without a real DataDir never spin up this goroutine. Held
	// here so Shutdown can call Stop() and the in-flight sweep (if
	// any) returns cleanly instead of leaking past process exit.
	//
	// Correction (review of finding #61, 2026-09-11): "Shutdown can
	// call Stop()" was true from day one, but nothing in production
	// ever called API.Shutdown() itself until Blocker 3's fix wired it
	// into main.go's OnShutdown / runServeMode and
	// cmd/harness-served/main.go — so until then this goroutine DID
	// leak past process exit on every real quit, same as every
	// real-DataDir test that never called Shutdown (see
	// core/rpc/blocker2_goroutine_leak_test.go). It is real now.
	pruneScheduler *prune.Scheduler

	// chatAdvisor / adviceDeps: laya-advisors-01LAYA001 WP07. Copied from
	// llmStack in New() below; back Advice_Respond
	// (core/rpc/advice_respond.go), the RPC method a chip's accept/
	// dismiss click calls. nil-safe throughout — see that file's own
	// nil guards.
	chatAdvisor advice.Advisor
	adviceDeps  *chat.AdviceDeps
}

// Builtins returns the in-binary tool registry. Used by the chat-input
// `!cmd` shell-escape binding to dispatch directly to kenaz__bash.
// Concrete-type method; the HarnessAPI interface does not expose it
// because no view-scoped consumer needs it.
func (a *API) Builtins() *toolloop.BuiltinRegistry { return a.builtins }

// SetContext threads the Wails app context to the Bindings surface
// AND to the StreamBroker, which needs the OnStartup-supplied context
// so runtime.EventsEmit dispatches correctly (background contexts
// crash Wails). main.go calls this from OnStartup.
//
// The shell view also captures this ctx — runtime.BrowserOpenURL has
// the same context-validation behaviour as EventsEmit.
func (a *API) SetContext(ctx context.Context) {
	if a.bindings != nil {
		a.bindings.SetContext(ctx)
	}
	if a.broker != nil {
		a.broker.SetContext(ctx)
	}
	if a.shellImpl != nil {
		a.shellImpl.SetContext(ctx)
	}
	// Elicitation RPC bridge: thread the Wails context so OpenDialog can
	// emit events on TopicElicitPending via the broker. Without a valid
	// Wails context, EventsEmit would crash ("invalid context passed").
	if a.elicitAPI != nil {
		a.elicitAPI.SetContext(ctx)
	}
	// Start the workflow cron scheduler (workflows-agentic-01KW2D3X WP02).
	// SetContext is called with the Wails-supplied app context, which is
	// the correct lifetime for background goroutines. Idempotent.
	if a.wfScheduler != nil {
		a.wfScheduler.Start()
	}
	// Start the chat-run cron scheduler (model-scheduled-jobs-01PMSJ01
	// WP03). An engine that is never Start()ed would pass every unit
	// test — this is the AC-003 "first half" wiring, and it is what makes
	// a zero-schedule build byte-identical at boot either way (FR-008):
	// Start on an engine with no registered entries starts a cron loop
	// that never fires.
	if a.chatCronEngine != nil {
		a.chatCronEngine.Start()
	}

	// Boot-time pending-permission-requests query (model-scheduled-jobs-
	// 01PMSJ01 WP07, owner decision 2: "surfaced to the user next time
	// they open the app"). Runs synchronously — NOT in a goroutine — it
	// is a single bounded local DB read (no network round trip to hide
	// behind async, unlike the fleet-lockdown bootstrap below). Uses the
	// AtBoot variant, which stays silent when nothing is pending: AC-013
	// (WP12, FR-008) requires a zero-schedule build to start "no new
	// broker emissions", and every existing scheduled_chat_runs producer
	// of this table means a build with none also has zero pending rows —
	// publishing an empty slice on every single launch forever would be
	// a permanent, avoidable regression of that byte-identical claim.
	if a.blockedRequestsAPI != nil {
		a.publishPendingBlockedRequestsAtBoot(ctx)
	}

	// Bootstrap lockdown state before any user-facing surface mounts so
	// the harness boots into locked state when fleet says so. Runs in a
	// goroutine so the SetContext critical path is never delayed by a
	// network round-trip. The Watcher's long-poll loop catches any state
	// that changes after boot. (fleet-emergency-lockdown-01NDFSEX12 WP02)
	//
	// Not started under `go test`, for the same reason SetFleetClient does
	// not start its pollers: BootstrapLockdownStatus -> Client.Get ->
	// Client.do -> fleet.LoadTokens -> keyring.Get is a real network call,
	// and background network workers do not run under `go test` regardless
	// of the keyring question.
	//
	// The keyring-race half of this comment's original rationale (go-keyring's
	// MOCK provider mutates a bare map[string]map[string]string with no
	// mutex, so any background goroutine reaching it raced any sibling
	// test's keyring.Set/keychainSet -- the "views/sites keyring flake" and
	// the CapabilityPoller race were both this) is now fixed structurally by
	// core/keyring, the single seam every keyring caller routes through:
	// every Get/Set/Delete takes core/keyring's package-level mutex, and
	// scripts/ci/check-keyring-seam.sh forbids any other file under core/ or
	// cmd/ from importing zalando/go-keyring directly. This guard stays for
	// the network-worker reason above, independent of that fix.
	//
	// The under-test check is flag.Lookup("test.v"), NOT testing.Testing(),
	// and that is deliberate: scripts/ci/cmd/checknilopts's
	// isTestDoublePackage() treats ANY package with a non-_test.go file that
	// imports "testing" as a fixture package and drops it from the I18
	// production-assignment scan. Importing "testing" here silently excluded
	// all of core/rpc -- the largest wiring site in the repo -- and produced
	// 25 phantom "documented optional but never assigned" violations across
	// nine packages. flag.Lookup is the pre-Go1.21 idiom for this and is
	// equally reliable: testing.Init() registers test.v before TestMain
	// runs, so it is set for any test binary, including tests in other
	// packages that construct an API. Do not "modernise" this to
	// testing.Testing() without first fixing that gate.
	if a.settingsImpl != nil && flag.Lookup("test.v") == nil {
		go func() {
			c := a.settingsImpl.FleetClientForBootstrap()
			if c != nil {
				fleet.BootstrapLockdownStatus(ctx, c)
			}
		}()
	}

	// Audit the bypass env var on every process start so operators can
	// detect runs that skipped the lockdown gate. Runs inline (fast: just
	// an os.Getenv + a ring-buffer Push). (fleet-emergency-lockdown-01NDFSEX12 WP03)
	fleet.AuditLockdownBypass(ctx, lockdownAuditEmitter{impl: a.auditImpl})

	// Boot-time migration drift detection (v0.5.1 migration-doctor).
	// Run in a goroutine so the SetContext critical path (which must
	// complete before the UI renders) is not delayed by the ledger read.
	// See runMigrationDriftCheck for what it does and why (upgrade-path-
	// coverage-01PMUG01 WP04 truth-up of this comment: the drift entries
	// land in the audit view's 1024-entry in-memory ring buffer
	// (core/rpc/views/audit/impl.go Push), which drops oldest-first when
	// full — NOT a durable log. It correlates an incident for as long as
	// the process has been up and the ring hasn't wrapped, nothing more).
	if a.storageAPI != nil {
		go a.runMigrationDriftCheck(ctx)
	}

	// Start (or refuse to start) the auto-update background poller on the
	// Wails-supplied app context. See ReconfigureUpdatePoll for the gate
	// on AutoCheckUpdates and the channel/interval dials
	// (controls-and-readouts-that-tell-the-truth-01PMZ808 WP07 — this used
	// to hardcode 6h/"stable" unconditionally, ignoring AutoCheckUpdates
	// entirely).
	a.ReconfigureUpdatePoll(ctx)

	// Start fleet audit archiver + retention sweeper background loops
	// (fleet-audit-archival-01NDFSEX13). Constructed in New only when
	// CapAuditLogImmuDB is available; started here because SetContext is
	// called with the Wails-supplied app context, which is the correct
	// lifetime for background goroutines. Idempotent (Start is a no-op
	// when the archiver is already running).
	if a.auditArchiver != nil {
		a.auditArchiver.Start(ctx)
		logging.L().Info("fleet.audit_archiver.started")
	}
	if a.auditSweeper != nil {
		a.auditSweeper.Start(ctx)
		logging.L().Info("fleet.audit_sweeper.started")
	}
	// ml-producer-01MLPRD01 WP03: the ML producer's consent-gate refresher
	// on the app context; the shipper runs while the gate is open.
	// Idempotent, nil-safe.
	a.mlProducer.start(ctx)
	// audit-that-tells-the-truth-01PMZA10 UNIT-8: the local retention
	// sweeper, unconditionally on every install with a real backend —
	// no fleet-client gate (spec D-7), unlike auditSweeper above.
	if a.localAuditRetentionScheduler != nil {
		a.localAuditRetentionScheduler.Start(ctx)
		logging.L().Info("event_log.local_retention_scheduler.started")
	}
}

// ReconfigureUpdatePoll (re-)launches the auto-update background poller
// against the CURRENT persisted dials, cancelling any prior poller
// first. Called from SetContext (app boot / Wails re-init) and from
// Bindings.Settings_Set (a live settings save while the app is
// running) — BackgroundPoll takes interval and channel by value, read
// once at loop start (core/update/service.go), so a running poller
// cannot pick up a changed dial on its own; the only way to apply a new
// interval or channel is cancel-and-relaunch.
//
// controls-and-readouts-that-tell-the-truth-01PMZ808 WP07 (FR-008):
// this used to be an unconditional `if a.updateSvc != nil { ... 6h ...
// "stable" ... }` inside SetContext — AutoCheckUpdates was read nowhere
// on this path, and the interval/channel were hardcoded despite three
// settings-store accessors (LoadAutoCheckUpdates / LoadUpdateChannel /
// LoadUpdateCheckInterval) existing with zero non-test callers outside
// core/rpc/views/settings.
//
// No-op when there is no update service (nil-service chassis path) or
// no settings store to read the dials from.
func (a *API) ReconfigureUpdatePoll(ctx context.Context) {
	if a.updateSvc == nil {
		return
	}

	// Defaults mirror the pre-WP07 hardcoded values so a chassis with no
	// settings store (some test constructions) keeps its prior always-on
	// stable/6h behaviour rather than silently going dark.
	enabled := true
	interval := 6 * time.Hour
	channel := settings.UpdateChannelStable
	if a.settingsImpl != nil {
		if store := a.settingsImpl.Store(); store != nil {
			if v, err := store.LoadAutoCheckUpdates(); err == nil {
				enabled = v
			}
			if v, err := store.LoadUpdateCheckInterval(); err == nil && v > 0 {
				interval = v
			}
			if v, err := store.LoadUpdateChannel(); err == nil && v != "" {
				channel = v
			}
		}
	}

	a.updatePollMu.Lock()
	if a.updatePollCancel != nil {
		a.updatePollCancel()
		a.updatePollCancel = nil
	}
	if !enabled {
		a.updatePollMu.Unlock()
		logging.L().Info("update.poll.disabled_by_settings")
		return
	}
	pollCtx, cancel := context.WithCancel(ctx)
	a.updatePollCancel = cancel
	a.updatePollMu.Unlock()
	go func() {
		if err := a.updateSvc.BackgroundPoll(pollCtx, interval, channel); err != nil &&
			!errors.Is(err, context.Canceled) {
			logging.L().Warn("update.poll.exit", "err", err.Error())
		}
	}()
}

// runMigrationDriftCheck reads the boot-time migration drift report and
// reacts to it (v0.5.1 migration-doctor; truth-up in
// upgrade-path-coverage-01PMUG01 WP04). Called from SetContext in its own
// goroutine so the ledger read never delays the critical path that must
// complete before the UI renders.
//
// Severity drives everything here — before this WP the caller only looked
// at len(report.Drifts), so a database sitting in its ordinary
// about-to-be-applied state (code_only, severity "info") was
// indistinguishable from ledger corruption (id_mismatch, severity
// "error"):
//
//   - code_only-only drift is the normal pending state ahead of a boot
//     that will apply it (and since v0.63.1, Open refuses to start rather
//     than run with any of it left unapplied — see verifyFullyApplied).
//     No WARN, no audit row, no broker publish: it is not an incident.
//
//   - Any id_mismatch (error) or ledger_only (warning) entry IS
//     noteworthy — it means the ledger disagrees with the registered
//     migration set in a way Open's own checks don't catch. WARN-logs and
//     pushes one audit row summarising the report.
//
//   - id_mismatch specifically also gets a broker publish on
//     TopicMigrationDriftDetected (FR-3c), so that a subscriber does not
//     have to know Settings → Health exists to learn about it.
//
//     KNOWN GAP, recorded in review 2026-08-18 rather than overclaimed:
//     this publish is FIRE-AND-FORGET AND IS ALMOST CERTAINLY DROPPED
//     TODAY. It is spawned from SetContext (i.e. at OnStartup), and
//     EventBus.Publish (core/rpc/bus.go) iterates the CURRENT subscriber
//     list — with none registered the frame is discarded and not even
//     counted. On desktop the only caller of useEventToasts() is
//     frontend/src/views/sessions/SessionsView.vue, which mounts long
//     after OnStartup; in served mode no WebSocket client exists at
//     OnStartup at all. The wiring, the topic, the served-mode parity
//     and the payload are all correct and tested — what is missing is
//     late-join delivery (a replay buffer, or an RPC pull when the toast
//     composable mounts). Until that lands, treat Settings → Health as
//     the surface that actually reaches a user, and do not cite this
//     branch as evidence that boot-time drift is visible.
//
//     ledger_only does NOT publish — it is the
//     normal shape of a downgrade or a removed migration (see FR-3's
//     explicit non-goal against making drift fatal at Open), and pushing
//     a toast for it would just move the false alarm from the
//     code_only-suggestion lie this WP is fixing into a new one.
//
// A failure to even read the report (driftErr) is logged and now also
// audited, but stays non-fatal: this must never block or fail boot — the
// drift report is advisory, and Open (not this goroutine) is the only
// place a bad schema refuses to start.
//
// Extracted out of the goroutine literal (it used to be one) so tests can
// call it synchronously against a fake storageAPI / auditImpl / broker
// instead of racing a real goroutine to observe its side effects.
func (a *API) runMigrationDriftCheck(ctx context.Context) {
	if a.storageAPI == nil {
		return
	}
	report, driftErr := a.storageAPI.GetMigrationDriftReport(ctx)
	if driftErr != nil {
		logging.L().Warn("migration.drift.detect.failed", "err", driftErr.Error())
		if a.auditImpl != nil {
			a.auditImpl.Push(audit.Entry{
				ID:        fmt.Sprintf("migration-drift-detect-failed-%d", time.Now().UnixNano()),
				Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
				Category:  "STORAGE",
				Subject:   string(kindpkg.KindMigrationDriftDetected),
				Trailing:  fmt.Sprintf("detect_failed=true err=%s", driftErr.Error()),
			})
		}
		return
	}
	n := len(report.Drifts)
	if n == 0 {
		return
	}

	versions := make([]int, 0, n)
	hasError := false
	hasWarning := false
	for _, d := range report.Drifts {
		versions = append(versions, d.Version)
		switch d.Severity {
		case "error":
			hasError = true
		case "warning":
			hasWarning = true
		}
	}

	// code_only-only (info-only) drift is the normal pending state; it
	// produces neither a WARN nor an audit row. Collapsing this branch
	// back to "any drift at all" is exactly the v0.5.1 bug this WP fixes
	// — see TestRunMigrationDriftCheck_CodeOnlyIsSilent's mutation proof.
	if hasError || hasWarning {
		logging.L().Warn("migration.drift.detected",
			"count", n,
			"versions", fmt.Sprint(versions),
			"has_error", hasError,
		)
		if a.auditImpl != nil {
			a.auditImpl.Push(audit.Entry{
				ID:        fmt.Sprintf("migration-drift-%d", time.Now().UnixNano()),
				Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
				Category:  "STORAGE",
				Subject:   string(kindpkg.KindMigrationDriftDetected),
				Trailing:  fmt.Sprintf("count=%d has_error=%t", n, hasError),
			})
		}
	}

	// FR-3c: surface severity:"error" drift at boot without requiring the
	// user to navigate to Settings → Health. Never fires for ledger_only
	// or code_only.
	if hasError && a.broker != nil {
		a.broker.Publish(TopicMigrationDriftDetected, MigrationDriftDetectedPayload{
			DriftCount: n,
			Versions:   versions,
			HasError:   hasError,
		})
	}
}

// chatRunnerDrainTimeout bounds Shutdown's wait for in-flight chat runs.
// A cancelled run's exit path is a handful of bounded (5s) writes.
const chatRunnerDrainTimeout = 15 * time.Second

// shutdownStepHook, when non-nil, observes Shutdown's ordering-sensitive
// steps. Test seam only (TestAPI_Shutdown_StopsSchedulersBeforeChatDrain);
// nil in production.
var shutdownStepHook func(step string)

func shutdownStep(step string) {
	if h := shutdownStepHook; h != nil {
		h(step)
	}
}

// Shutdown stops every background goroutine this API wired at
// construction time: the auto-update poller, the workflow cron
// scheduler, the chat-run cron scheduler, the compaction sweep
// scheduler (CK-09), the memory prune sweep scheduler (finding #61
// GAP-1), the settings/context-graph/unit sync pollers, the eval
// recorder, and — via a.hookRunner.Shutdown() — the async hooks
// worker pool, which drains any post_send dispatch still in flight
// (finding #61 GAP-2, e.g. a queued memory.persist embedding call) so
// it cannot outlive process shutdown.
//
// Idempotent and nil-safe: a is nil-checked below, and every
// scheduler's own Stop()/Shutdown() (including hooks.Runner.Shutdown,
// core/hooks/fire.go) tolerates being called more than once or on a
// never-started instance.
//
// Called from main.go's Wails OnShutdown (desktop), main.go's
// runServeMode, and cmd/harness-served/main.go (both served entry
// points) — corrected 2026-09-11 (review of finding #61): this
// docstring previously claimed "main.go calls this from OnShutdown"
// while no production call site anywhere actually did; OnShutdown only
// ever called core.Core.Shutdown, a different type. That gap is what
// made the commit message introducing the async post_send embed queue
// ("no queued embed outlives process shutdown") untrue for real users.
// Wiring a real call site required Shutdown to be double-call-safe
// first (Blocker 1) — see hooks.Runner.Shutdown's own doc for why.
func (a *API) Shutdown() {
	if a == nil {
		return
	}
	a.updatePollMu.Lock()
	if a.updatePollCancel != nil {
		a.updatePollCancel()
		a.updatePollCancel = nil
	}
	a.updatePollMu.Unlock()
	if a.wfScheduler != nil {
		a.wfScheduler.Stop()
	}
	// CK-09 (chat-turn-integrity-01PMZ606 WP13): Stop() had zero
	// callers anywhere in the tree before this — the sweep scheduler's
	// background goroutine + ticker ran until process exit on every
	// boot instead of stopping on shutdown like every other scheduler
	// here.
	if a.compactionScheduler != nil {
		a.compactionScheduler.Stop()
	}
	// The chat-cron Stop refuses new fires, cancels in-flight dispatches
	// and waits (bounded) for their history writes, so no fire touches
	// storage after the caller closes it. The run a dispatch started is
	// not stopped by this — the chat runner drain below owns that.
	if a.chatCronEngine != nil {
		a.chatCronEngine.Stop()
	}
	shutdownStep("run_schedulers_stopped")
	// Cancel + drain in-flight chat runs: their exit paths write session
	// storage, which the caller closes after Shutdown returns (main.go /
	// serve.ShutdownServedCore: api.Shutdown THEN core shutdown). AFTER
	// the workflow + chat-cron schedulers stop (the workflow Stop does not
	// wait on a job), so a firing cannot start a run mid-drain; ChatRunner.Shutdown
	// also refuses any later StartStream (chat.ErrRunnerShutdown). Bounded
	// so a wedged run cannot hang app exit.
	if a.chatRunner != nil {
		dctx, dcancel := context.WithTimeout(context.Background(), chatRunnerDrainTimeout)
		if err := a.chatRunner.Shutdown(dctx); err != nil {
			logging.L().Warn("chat.runner.shutdown_drain_incomplete", "err", err.Error())
		}
		dcancel()
	}
	shutdownStep("chat_runs_drained")
	// llm-call-telemetry-01LLMTEL01 WP02: after the chat runs drain (their
	// last provider calls are recorded), flush the model-call recorder into
	// storage — which the caller closes after Shutdown returns — and stop
	// the pruner and the stats pull.
	a.modelCalls.stop()
	// laya-advisors-01LAYA001 WP13: a clean stop on app exit means "stop
	// pinning the shared engine alive" — cancel + drain any in-flight
	// demand-driven Ensure, then release this client's lease (the engine's own 120s
	// zero-lease self-termination does the rest; the harness never kills
	// an engine another client may still be using). Nil-safe, idempotent.
	if d, ok := a.sidecarProbe.(*mlsidecar.DemandProbe); ok {
		d.Close()
	}
	if a.sidecarMgr != nil {
		_ = a.sidecarMgr.Shutdown(context.Background())
	}
	// Flush any active eval captures so partial files get a KindCaptureStop
	// record even on clean shutdown.
	if a.evalRecorder != nil {
		a.evalRecorder.StopAll()
	}
	// FR-001: stop the settings sync background poller.
	if a.settingsSyncer != nil {
		a.settingsSyncer.Stop()
	}
	// FR-011: stop the context-graph pull background poller.
	if a.ctxGraphSyncer != nil {
		a.ctxGraphSyncer.Stop()
	}
	// Phase-3: stop the unified-Unit pull background poller.
	if a.unitSyncer != nil {
		a.unitSyncer.Stop()
	}
	// ml-producer-01MLPRD01 WP03: drain the ML producer — flush the
	// recorder, one final ship bounded to 5 s, remove agent_pids. BEFORE
	// StopFleetBackground below, which clears the enrolled identity the
	// consent gate needs for that last batch (and before the database
	// closes: core/serve and main.go close it after Shutdown). Nil-safe.
	a.mlProducer.shutdown()
	// Fleet background goroutines (capability poller, config poller, lockdown
	// watcher). StopFleetBackground is idempotent and nil-safe.
	if a.settingsImpl != nil {
		// Clean exit: report open conversation segments and flush the usage
		// lanes while the session is still valid. StopFleetBackground then
		// deactivates export (which would otherwise discard what is queued).
		a.settingsImpl.FlushFleetTelemetryForShutdown()
		a.settingsImpl.StopFleetBackground()
	}
	// The memory sync lane (StopFleetBackground stops it too when it was
	// installed into settings; this covers the no-settings chassis).
	// Idempotent, nil-safe.
	a.memorySync.Stop()
	// fleet-audit-archival-01NDFSEX13: stop the archiver and sweeper so
	// no in-flight batch is abandoned on clean shutdown.
	if a.auditArchiver != nil {
		a.auditArchiver.Stop()
	}
	if a.auditSweeper != nil {
		a.auditSweeper.Stop()
	}
	// audit-that-tells-the-truth-01PMZA10 UNIT-8.
	if a.localAuditRetentionScheduler != nil {
		a.localAuditRetentionScheduler.Stop()
	}
	// finding-58-cedar-decision-persistence: flush the Cedar
	// decision-store background writer so a decision queued right
	// before shutdown is not lost.
	if a.cedarDecisions != nil {
		if err := a.cedarDecisions.Close(); err != nil {
			logging.L().Warn("cedar.decision_store.shutdown_close_failed", "err", err.Error())
		}
	}
	// finding #61 GAP-1: stop the memory prune sweep scheduler so no
	// in-flight sweep is abandoned on shutdown, mirroring
	// compactionScheduler (CK-09) above.
	if a.pruneScheduler != nil {
		a.pruneScheduler.Stop()
	}
	// finding #61 GAP-2: drain the hooks async pool so a queued
	// post_send dispatch (memory.persist's embedding call, now async —
	// see hooks.Runner.RunPostSend) cannot outlive process shutdown.
	// hookRunner is nil under the same memStore==nil condition that
	// keeps pruneScheduler nil above (see newHooksStack's guard
	// clause), so this is nil-safe on the same test paths.
	if a.hookRunner != nil {
		a.hookRunner.Shutdown()
	}
}

// ErrEvalNotConfigured is returned by Sessions_StartCapture /
// Sessions_StopCapture when the eval recorder was not wired at boot
// (e.g. test-chassis path where c == nil or DataDir is empty).
var ErrEvalNotConfigured = errors.New("rpc: eval capture not configured (no DataDir)")

// Sessions_StartCapture implements HarnessAPI. Begins recording the eval
// capture for sessionID to <DataDir>/eval-captures/<sessionID>.jsonl.
// Idempotent: repeated calls for the same session are no-ops.
func (a *API) Sessions_StartCapture(ctx context.Context, sessionID string) error {
	if a.evalRecorder == nil {
		return ErrEvalNotConfigured
	}
	return a.evalRecorder.StartCapture(ctx, sessionID)
}

// Sessions_StopCapture implements HarnessAPI. Finalizes and closes the eval
// capture for sessionID. No-op when no active capture exists for the session.
func (a *API) Sessions_StopCapture(ctx context.Context, sessionID string) error {
	if a.evalRecorder == nil {
		return ErrEvalNotConfigured
	}
	return a.evalRecorder.StopCapture(ctx, sessionID)
}

// New constructs a HarnessAPI implementation. Sub-interfaces start as
// stubs and are replaced by real impls as each feature mission lands.
//
// Sessions wiring: when c is non-nil, New wires the real
// session.Manager-backed impl; otherwise the surface falls back to a
// safe stub so test fixtures can call New(nil) without booting core.
//
// LLMConnector wiring:
//   - A connector Registry is constructed with the embedded capability
//     catalog and a credref bridge pointing at a memory secrets backend
//     so env-var-resolved API keys (e.g. ANTHROPIC_API_KEY) flow through
//     without bundle support.
//   - The view-scoped llm.API is constructed with a streamSinkAdapter
//     that wraps a lazily-created StreamBroker — chunks emit on the
//     "llm:stream-chunk" topic via the broker so the privacy CI
//     invariant (only emitter.go and stream_broker.go call
//     runtime.EventsEmit) stays intact.
//
// Option customises API construction. Options exist so a caller can vary the
// chassis WITHOUT changing what every other caller gets: the zero option set
// reproduces the historical rpc.New(c) behaviour exactly.
type Option func(*options)

// options is the accumulated Option state.
type options struct {
	// hostProviders are provider profiles supplied by the surrounding
	// control plane. See WithHostProviders.
	hostProviders []corellm.ProviderProfile

	// servedConnectors is the served-mode connector supervisor. See
	// WithServedConnectors.
	servedConnectors *connectors.Supervisor

	// connectorTokens is the broker-backed token source for OAuth
	// connectors. See WithConnectorTokens.
	connectorTokens tools.ConnectorTokenSource

	// fleetGatedBash makes kenaz__bash availability a fleet Cedar policy
	// decision. See WithFleetGatedBash.
	fleetGatedBash bool

	// hostModelDefaults is the host layer of the model slots. See
	// WithHostModelDefaults.
	hostModelDefaults harnessmodels.Overrides

	// worktreeIsolation enables isolation:"worktree" for
	// kenaz__subagent_dispatch. See WithWorktreeIsolation.
	worktreeIsolation bool

	// settingsStore overrides the settings store New would otherwise
	// build via settings.NewFileStoreFromEnv(). See WithSettingsStore.
	settingsStore settings.SettingsStore

	// mcpHTTPPoolOptions overrides the construction options for the HTTP
	// MCP sub-pool newLLMStack builds (below). nil in every production
	// call site, so the default (mcphttp.PoolOptions{Logger: nil}, which
	// falls back to a 30s real-wall-clock health-ping cadence — see
	// transport.DefaultPingPeriod) is unchanged.
	//
	// This is a same-package, unexported test seam (there is no exported
	// With* function for it — nothing outside core/rpc should ever need
	// to override health-probe cadence) added for PR #336 review MUST
	// FIX 3: driving a real probe TRIP through rpc.New()'s actual
	// SetHealthObserver wiring (the `a.dispatchPool.SetHealthObserver`
	// closure a few hundred lines below) requires an http sub-pool that
	// ticks fast enough for a test to wait on, and nothing upstream of
	// this field could reach into newLLMStack's httpPool construction
	// otherwise. See api_mcp_health_observer_wiring_test.go.
	mcpHTTPPoolOptions *mcphttp.PoolOptions
}

// WithHostProviders seeds provider profiles that the surrounding control
// plane configured, rather than the user configuring them inside this
// process.
//
// The served harness (--serve, the default workbench app) uses this to turn
// the Kenaz-delivered EnvGrant environment (Spec 078:
// KENAZ_ENVGRANT_ANTHROPIC_API_KEY → ANTHROPIC_API_KEY in the unit's
// environment) into a working provider, so a workbench boots configured
// instead of showing an empty Providers screen with no in-VM way to fix it.
//
// Host profiles surface in ListProviders with Source "host", are loaded into
// the registry so StartStream resolves them, and are rejected by
// Add/Update/RemoveProvider — the operator manages them in Kenaz.
//
// The DESKTOP path never passes this option, so desktop behaviour is
// unchanged: no ambient env var can conjure a provider row on a developer's
// machine.
func WithHostProviders(profiles []corellm.ProviderProfile) Option {
	return func(o *options) { o.hostProviders = profiles }
}

// WithHostModelDefaults seeds the host layer of the harness model slots
// (default sub-agent model + per-role models) from the control plane —
// the served harness passes harnessmodels.ParseHostEnv over
// KENAZ_HARNESS_SUBAGENT_MODEL / KENAZ_HARNESS_ROLE_MODELS (kenaz-meta.env).
// Values are validated against the host provider's models at resolve
// time; an unknown id is ignored. Desktop never passes this option.
func WithHostModelDefaults(o harnessmodels.Overrides) Option {
	return func(opts *options) { opts.hostModelDefaults = o }
}

// WithWorktreeIsolation turns on isolation:"worktree" for
// kenaz__subagent_dispatch: each such sub-agent gets its own
// `git worktree` under <workspace>/.worktrees/<agent-id> on branch
// agent/<agent-id>. Served mode only — the workspace is /workspace there.
// Without it the option is refused with a clear error.
func WithWorktreeIsolation() Option {
	return func(opts *options) { opts.worktreeIsolation = true }
}

// WithServedConnectors installs the served-mode connector supervisor
// (spec 091). When set, the persisted-enabled MCP recipe bootstrap is
// REPLACED by the supervisor's whitelist-driven bootstrap — the profile
// whitelist is the only thing that enables a connector in served mode
// (FR-004) — and the dispatch pool's call observer is wired for the
// FR-014 connector.tool_call ledger events.
//
// The DESKTOP path never passes this option; host behaviour is unchanged.
func WithServedConnectors(sup *connectors.Supervisor) Option {
	return func(o *options) { o.servedConnectors = sup }
}

// WithFleetGatedBash makes the bash built-in's availability an org fleet
// policy decision instead of the local Settings.BashEnabled toggle.
//
// Served/workbench mode passes this (both served entry points: main.go's
// runServeMode and cmd/harness-served). There, kenaz__bash is ON BY
// DEFAULT (decision D-h, 2026-11-10) and a Cedar forbid on `use_tool` /
// Tool::"kenaz__bash" — the org's fleet rule set, pushed in the signed
// config bundle as "fleet-team/..." snippets — turns it off: not
// advertised and not dispatchable, never advertised-but-always-denied.
// The served UI has no Settings toggle, so Settings.BashEnabled cannot be
// the gate there. Re-evaluated on every listing/dispatch, so a Fleet
// change takes effect on the next poll + next turn, no restart.
//
// Which commands run is unchanged: Cedar run_bash_command (fleet permit
// runs, forbid blocks, unmatched prompts the workbench user).
//
// The DESKTOP path never passes this option; Settings.BashEnabled stays
// the source of truth there.
func WithFleetGatedBash() Option {
	return func(o *options) { o.fleetGatedBash = true }
}

// WithConnectorTokens installs the broker-backed token source the tools
// view's OAuth bearer injection falls back to when a recipe has no
// locally-stored credential (served mode, spec 091 D8). The DESKTOP path
// never passes this option.
func WithConnectorTokens(src tools.ConnectorTokenSource) Option {
	return func(o *options) { o.connectorTokens = src }
}

// WithSettingsStore injects the settings.SettingsStore New wires into
// settings.NewAPI, bypassing settings.NewFileStoreFromEnv() (which
// resolves os.UserConfigDir() — the DEVELOPER'S REAL config directory —
// and, on the way there, MigrateLegacyConfigDir()'s one-shot
// sync.Once-guarded os.Rename).
//
// Production never passes this option, so the zero-option-set default
// (NewFileStoreFromEnv) is unchanged (upgrade-path-coverage-01PMUG01
// FR-4a). Tests use it to swap in a hermetic store — e.g.
// settings.NewFileStore(t.TempDir()) — instead of redirecting the
// process HOME/XDG_CONFIG_HOME/AppData environment. Without either,
// even New(nil) opens and can write to the real settings.json on
// whatever machine runs the test binary.
func WithSettingsStore(store settings.SettingsStore) Option {
	return func(o *options) { o.settingsStore = store }
}

func New(c *core.Core, opts ...Option) *API {
	var opt options
	for _, o := range opts {
		if o != nil {
			o(&opt)
		}
	}
	// Capture the user's login PATH and prepend it to the process PATH
	// before any tool construction or LookPath call site runs. macOS
	// app-bundle launches inherit a stripped PATH (/usr/bin:/bin:...)
	// so Homebrew + user-installed binaries are invisible to the bash
	// tool. The shell spawn happens once at boot (~50–200ms); the
	// merged PATH is process-wide so every subsequent exec.LookPath
	// and child process sees the user's full setup.
	if captured, err := corebash.CaptureLoginShellPath(context.Background()); err == nil {
		if changed, merged := corebash.AugmentProcessPATH(captured); changed {
			logging.L().Info("rpc.boot.path_augmented",
				"prepended_chars", len(captured),
				"merged_chars", len(merged),
			)
		}
	} else {
		logging.L().Warn("rpc.boot.path_augment_skipped", "err", err.Error())
	}

	media := newMediaStore(c)
	attMgr := newAttachmentsManager(c, media)
	artStore, artMgr := newArtifactsStack(c, media)

	// Token + cost telemetry manager (token-cost-telemetry-01KQ8TD7).
	// Backed by the same storage.DB as every other session-table writer.
	// usage.New returns a noop manager when c is nil or HARNESS_COST_TELEMETRY=off.
	var db storage.DB
	if c != nil {
		db = c.Storage()
	}
	usageMgr := usage.New(db)

	// Storage health view (v0.5.1 migration-doctor). Wired only when a
	// real Core (= a real storage.DB) is available; otherwise the API
	// returns ErrStorageUnavailable on every call so the Settings panel
	// can display a graceful "not available" state.
	var dataDir string
	if c != nil {
		dataDir = c.DataDir()
	}

	// Unified Unit store manager (unified-context-artifacts-01NCTXU01). Backed
	// by the same storage.DB; nil on the test chassis (no real storage.DB). The
	// Phase-3 fleet view resolution/enshrine RPCs reach it; the UnitSyncer is
	// wired later (once the fleet client is resolved).
	var unitsMgr *units.Manager
	if db != nil {
		unitsMgr = units.NewManager(units.NewSQLStore(db))
	}

	// Background-task registry (background-task-monitor-01KZNP3C WP05 / WP03).
	// Create early so RecoverOrphansWithPIDCheck marks orphaned running rows
	// crashed before any new task runs register (FR-003).
	var taskReg *coretasks.Registry
	var tasksAPI tasksview.TasksAPI
	{
		var taskStore coretasks.SQLStore
		if db != nil {
			type sqlHandle interface{ SQL() *sql.DB }
			if h, ok := db.(sqlHandle); ok {
				if rawDB := h.SQL(); rawDB != nil {
					taskStore = coretasks.NewSQLiteStore(rawDB)
				}
			}
		}
		logDir := ""
		if dataDir != "" {
			logDir = filepath.Join(dataDir, "task_logs")
		}
		taskReg = coretasks.NewRegistry(coretasks.Options{
			Store:  taskStore,
			LogDir: logDir,
			Logger: logging.L(),
		})
		// FR-003: mark orphaned running rows crashed at boot. Best-effort;
		// errors are absorbed — the registry operates in-memory-only on
		// failures.
		aliveCount := coretasks.RecoverOrphansWithPIDCheck(context.Background(), taskReg, logDir)
		logging.L().Info("rpc.boot.task_orphan_recovery",
			"alive_tasks", aliveCount,
		)
		tasksAPI = tasksview.NewAPI(taskReg)
	}

	a := &API{
		core:           c,
		a2aAPI:         &stubA2A{},
		workflowAPI:    &stubWorkflow{},
		sessionsAPI:    newSessionsAPI(c, attMgr, artStore, media, usageMgr),
		trustAPI:       &stubTrust{},
		contextAPI:     &stubContext{},
		policyAPI:      &stubPolicy{},
		projectsAPI:    newProjectsAPI(c),
		attachmentsMgr: attMgr,
		artifactsMgr:   artMgr,
		artifactsStore: artStore,
		mediaStore:     media,
		usageMgr:       usageMgr,
		storageAPI:     storageview.NewAPI(db, dataDir),
		unitsMgr:       unitsMgr,
		taskReg:        taskReg,
		tasksAPI:       tasksAPI,
		acpAPI:         acpview.NewNullAPI(),
		contextSyncAPI: &contextsyncview.Impl{}, // nil backends degrade gracefully
		// complianceAPI: wired with a no-capability guard until
		// the archiver + sweeper are started post-fleet-init.
		complianceAPI: complianceview.NewAPI(nil, nil, func() bool { return false }),
	}
	a.attachmentsAPI = newAttachmentsAPI(c, attMgr)
	a.artifactsAPI = newArtifactsAPI(c, artStore, artMgr, media)
	if unitsMgr != nil && c != nil && a.sessionsAPI != nil {
		sessionsForDocs := a.sessionsAPI
		a.documentsAPI = documentsview.New(documentsview.Options{
			Store: coredocs.NewService(unitsMgr),
			SessionExists: func(ctx context.Context, id string) error {
				_, err := sessionsForDocs.Get(ctx, id)
				return err
			},
			WorkspaceDir: c.WorkspaceDir,
		})
	}
	a.eventBus = NewEventBus()
	a.broker = NewStreamBroker(NewMultiEmitter(WailsEmitter{}, &busEmitter{bus: a.eventBus}))

	// Cedar prompt registry — process-singleton shared by every gate
	// site (bash, fs, cred, tool) AND by the permissions view. Built
	// here, right after the broker, so both newLLMStack (bash gate) and
	// the cedar block below see the same instance. The dispatcher
	// closure emits each pending request on the family's broker topic
	// (`bash:permission-pending` / `fs:...` / `cred:...` / `tool:...`)
	// using the broker's OnStartup-captured context — that's the only
	// context Wails accepts for EventsEmit. Without this dispatcher
	// the registry enqueues but never notifies the frontend, so the
	// permission modal never renders and the gate hangs until timeout.
	// permissionHookAdapter's Runner is nil until a.hookRunner is set
	// below (see the field doc) — WithPermissionHookRunner still installs
	// it now so the registry's r.permHooks nil-check is satisfied from
	// construction, and FirePermissionRequest / FirePermissionDenied's
	// own nil-Runner guards make an early interactive prompt (before
	// hookRunner is backfilled) a safe no-op rather than a panic.
	a.permissionHookAdapter = &hooks.PermissionRunnerAdapter{}
	a.promptRegistry = cedar.NewRegistry(cedar.WithDispatcher(
		cedar.PromptDispatcherFunc(func(_ context.Context, topic string, payload cedar.PendingRequest) {
			if a.broker == nil {
				return
			}
			// Project the typed surface into the flat PermissionRequest
			// shape the frontend modal binds to (`resource_display`,
			// `dangerous_tier`, etc.). The raw nested `surface` field
			// stays included so future modal features (e.g. arg-list
			// preview, working-dir display) can read it without a
			// second backend trip.
			a.broker.emitter.Emit(a.broker.EmitCtx(), topic, FlattenPendingRequest(payload))
		}),
	), cedar.WithPermissionHookRunner(a.permissionHookAdapter))

	// Cedar policy engine — process-singleton (WP05 hoist,
	// consent-surfaces-truth-01PMTR01). Constructed exactly ONCE, here,
	// before any gate site below can ask for one. Every gate site in
	// this constructor (and the free functions it calls: newToolsAPI,
	// newLLMStack, newGraphManagerWithDeps, makeMCPRecipeBootstrap) now
	// reads a.cedarEngine (or the nil-safe a.cedarGate() accessor)
	// instead of independently calling buildCedarGate /
	// buildCedarEngineOrNil — that independence is exactly what left an
	// in-session policy edit unable to reach twelve of the thirteen
	// gates it should have. See the field's doc comment on the API
	// struct and check-cedar-engine-singleton.sh (I15).
	//
	// finding-58-cedar-decision-persistence: the audit-decision log
	// (Engine.decisions) previously had no persistent backing — both
	// buildCedarEngineOrNil and buildCedarGate omitted Options.Decisions,
	// so every install silently fell back to a 256-entry in-memory ring
	// (NewMemoryDecisionStore(0)), lost on every restart. Construct the
	// durable store here (nil-safe: nil on the test chassis / no
	// storage.DB, same fail-open posture as every other builder in this
	// file) and thread it through explicitly rather than assigning the
	// concrete *cedar.SQLDecisionStore straight into an interface field
	// — a nil *SQLDecisionStore boxed into a non-nil cedar.DecisionStore
	// interface would defeat Engine's `if opts.Decisions != nil` guard
	// (the same nil-interface trap WithSweepableBackend's own comment
	// documents a few hundred lines below).
	a.cedarDecisions = buildCedarDecisionStore(c)
	var cedarDecisionsOpt cedar.DecisionStore
	if a.cedarDecisions != nil {
		cedarDecisionsOpt = a.cedarDecisions
	}
	a.cedarEngine = buildCedarEngineOrNil(coreDataDir(c), cedarDecisionsOpt)

	// harness-self-attach-01PMHS01 UNIT-2: install the three shipped
	// harness-self Cedar policies (harness_read_default.cedar,
	// harness_write_onboarding.cedar, harness_write_forbid.cedar —
	// harnessmcp.EmbeddedCedar) into the SAME singleton engine every
	// other ActionUse* gate above reads. Engine.LoadHarnessSnippets has
	// existed and been unit-tested since WP06 of
	// harness-self-mcp-onboarding-01KQ8TDU, but nothing called it at
	// boot: every ActionUseTool evaluation for a harness-self tool was
	// NotApplicable, which this engine's DefaultDeny=false posture maps
	// to Allow — the write-tool forbid floor was compiled into the
	// binary but never reached the live engine. A silent skip here is
	// indistinguishable from "installed and permissive" to every
	// existing listing test, so failures are logged loud (Error, not
	// Warn) rather than swallowed, and the install is asserted against
	// the exact expected count rather than just "no error".
	if a.cedarEngine != nil {
		if snippets, err := harnessmcp.CedarSnippets(); err != nil {
			logging.L().Error("cedar.harness_snippets_read_failed", "err", err.Error())
		} else if err := a.cedarEngine.LoadHarnessSnippets(snippets); err != nil {
			logging.L().Error("cedar.harness_snippets_load_failed", "err", err.Error())
		} else if n := len(snippets); n != 3 {
			logging.L().Error("cedar.harness_snippets_count_unexpected", "count", n, "want", 3)
		} else {
			logging.L().Info("cedar.harness_snippets_installed", "count", n)
		}
	}

	// model-authored-graphs-01PMGA01 UNIT-3: install the four shipped
	// graph-authoring Cedar policies (graph_author_forbid.cedar,
	// graph_author_permit.cedar, graph_author_no_write_file.cedar,
	// graph_run_unreviewed_forbid.cedar — graphview.EmbeddedCedar) into
	// the SAME singleton engine every other ActionUse*/graph.* gate
	// reads. Shares the harness-self install mechanism above rather than
	// building a second one (spec §9 / tasks.md UNIT-3: "whichever lands
	// first owns the helper, the other adds its embed.FS to it" —
	// LoadHarnessSnippets is already a general "add named policy
	// sources" primitive, see core/fleet/cedar_apply.go's
	// CedarBundleApplier). Until UNIT-4 lands the callers
	// (GateGraphAuthor/GateGraphRun), nothing evaluates these policies —
	// installing them here first means UNIT-4's gate tests fail loudly
	// against a missing call site rather than passing vacuously against
	// a missing install (plan.md's ordering rationale for WP03 before
	// WP04). A silent skip here is indistinguishable from "installed and
	// permissive" to every existing listing test, so failures are logged
	// loud (Error, not Warn) and the install is asserted against the
	// exact expected count.
	if a.cedarEngine != nil {
		if snippets, err := graphview.CedarSnippets(); err != nil {
			logging.L().Error("cedar.graph_snippets_read_failed", "err", err.Error())
		} else if err := a.cedarEngine.LoadHarnessSnippets(snippets); err != nil {
			logging.L().Error("cedar.graph_snippets_load_failed", "err", err.Error())
		} else if n := len(snippets); n != 4 {
			logging.L().Error("cedar.graph_snippets_count_unexpected", "count", n, "want", 4)
		} else {
			logging.L().Info("cedar.graph_snippets_installed", "count", n)
		}
	}

	// Wire the Cedar gate for BulkPurge (F-001 security fix). The gate is
	// built from the same DataDir as every other Cedar gate in the chassis.
	// When DataDir is empty (e.g. test mode) a.cedarGate() returns AllowAll
	// which is overridden by CheckAuditBulkPurge's fail-closed NotApplicable
	// handling — a nil gate passed to WithGate means "ungated" (test posture).
	var auditGate cedar.Gate
	if c != nil && c.DataDir() != "" {
		auditGate = a.cedarGate()
	}
	// Durable event-log store (audit-that-tells-the-truth-01PMZA10
	// UNIT-4 — "the honesty threshold": before this, the Audit view was
	// an in-memory ring that did not survive a relaunch). Wired only
	// when a real storage.DB is available — the same `db` variable
	// usage.New/units.NewManager above condition on — so the test
	// chassis (db == nil) stays ring-only, honestly. UNIT-2 registered
	// event-log's migrations into this same db's registry (sqlite.go),
	// so by the time db is non-nil here its schema is already applied.
	var auditStore *eventlog.Store
	var auditBackend *eventlog.SQLBackend
	if db != nil {
		auditBackend = eventlog.NewSQLBackend(db)
		auditStore = eventlog.NewStore(auditBackend)
	}
	// audit-that-tells-the-truth-01PMZA10 UNIT-6 (WP07): WithSweepableBackend
	// also sets the plain Backend when unset (impl.go's own doc comment on
	// the option), so this one call feeds BOTH Export (views/audit/impl.go:298,
	// which returned "audit: Export requires a backend" for every caller
	// until now — audit export has never worked in a shipped build) and
	// BulkPurge's actual delete path.
	auditOpts := []audit.Option{audit.WithSubscriber(a.broker), audit.WithGate(auditGate), audit.WithStore(auditStore)}
	if auditBackend != nil {
		// Guard against the classic Go nil-interface trap: passing a nil
		// *eventlog.SQLBackend through eventlog.SweepableBackend would
		// produce a NON-nil interface holding a nil pointer, defeating
		// impl.go's own `if backend == nil` checks and panicking on the
		// first method call. Only add the option when there is a real
		// backend to add.
		auditOpts = append(auditOpts, audit.WithSweepableBackend(auditBackend))
	}
	if db != nil {
		// UNIT-6: saved queries persist in saved_audit_queries
		// (migration event-log/0105) instead of an in-memory map.
		auditOpts = append(auditOpts, audit.WithSavedQueryStore(eventlog.NewSavedQueryStore(db)))
	}
	a.auditImpl = audit.NewAPI(auditOpts...)
	a.auditAPI = a.auditImpl

	// Local audit-retention sweeper (audit-that-tells-the-truth-01PMZA10
	// UNIT-8). Constructed unconditionally whenever a real backend
	// exists — spec D-7, "local retention is not fleet-gated": this is
	// deliberately NOT inside the fleet-client-present branch below that
	// gates auditArchiver/auditSweeper. Started in SetContext, stopped
	// in Shutdown, same lifecycle pattern as every other background
	// loop in this file.
	if auditBackend != nil {
		a.localAuditRetentionScheduler = eventlog.NewLocalRetentionScheduler(auditBackend, db, dataDir)
	}

	// mission 01NLOGS01 WP01: construct the bounded in-memory log store and
	// TEE the current active slog handler through it. We use logging.Handler()
	// (not logging.FileHandler()) so that test-seam captureLog replacements
	// are preserved: the logstore handler wraps whatever is currently wired,
	// so the test buffer still receives records via the chain.
	a.logStore = logstore.New(0)
	a.logsAPI = logsview.New(a.logStore)
	logH := logstore.NewHandler(a.logStore, logging.Handler())
	logging.Replace(logH)

	a.mcpAPI = mcp.NewAPI(mcp.WithSubscriber(a.broker))
	// MCP boot-time directory creation (mission mcp-server-install-01KQ8TDP,
	// WP10). Best-effort: a failure here must never prevent the chassis from
	// booting. The directory is needed by UserStore.Load; without it a fresh
	// install would see a missing-dir warning on every load tick.
	if c != nil && c.DataDir() != "" {
		mcpRecipesDir := filepath.Join(c.DataDir(), "mcp", "recipes")
		if err := os.MkdirAll(mcpRecipesDir, 0o700); err != nil {
			logging.L().Warn("rpc: boot: could not create mcp/recipes dir",
				"dir", mcpRecipesDir,
				"err", err.Error(),
			)
		}
	}
	// mcp-connector-lifecycle-01PMMC01 WP03/FR-003: construct the user
	// recipe store once, before the merged catalog, so every consumer
	// below shares one on-disk view instead of each independently
	// re-discovering DataDir. nil when there is no real DataDir (test
	// harness) — mcpUserRecipeSource(nil) below returns a nil source,
	// matching the pre-WP03 behaviour for that path exactly.
	if c != nil && c.DataDir() != "" {
		a.mcpUserStore = recipes.NewUserStore(c.DataDir(), logging.L())
	}
	// Build the merged catalog once so both TestRecipe and the import
	// surface share the same shipped + registry + user view. The user
	// source reloads UserStore from disk on every Recipes()/Get() call
	// (mcpUserRecipeSource), matching CatalogWithUserRecipes's per-
	// snapshot freshness contract (C-004) — so a paste-config import
	// written moments ago by this same process is visible here without
	// a restart.
	mergedCat := recipes.NewMergedCatalog(
		func() []recipes.Recipe { return recipes.Shipped().List() },
		func() []recipes.Recipe { return recipes.Registry().List() },
		mcpUserRecipeSource(a.mcpUserStore),
	)
	mcpOpts := []mcp.Option{mcp.WithSubscriber(a.broker), mcp.WithCatalog(mergedCat)}
	// CHAT-05 writer wiring (trust-surfaces-that-fire-01PMZ202 WP24):
	// SetToolPolicy/ListToolPolicies need the same DataDir the static
	// permission resolver below reads at boot. A func, not a captured
	// string, matching mcpImportAPI's DataDir: c.DataDir a few lines
	// down — c may be nil in the rpc.New(nil) test harness, in which
	// case the option is simply omitted and the API methods degrade to
	// ErrDataDirNotConfigured.
	if c != nil {
		mcpOpts = append(mcpOpts, mcp.WithDataDir(c.DataDir))
	}
	// Only install the saver when there is a real store behind it. Passing
	// a nil *recipes.UserStore straight into WithRecipeSaver would wrap it
	// in a non-nil RecipeSaver interface value holding a nil pointer, so
	// SaveCustomRecipe's `saver == nil` guard would not fire and
	// ErrRecipeSaverNotConfigured — the sentinel its docstring promises,
	// and which callers match with errors.Is — could never be returned.
	// The call would instead fall through to (*UserStore)(nil).Save and
	// surface an internal "nil receiver" string.
	if a.mcpUserStore != nil {
		mcpOpts = append(mcpOpts, mcp.WithRecipeSaver(a.mcpUserStore))
	}
	a.mcpAPI = mcp.NewAPI(mcpOpts...)
	// MCP clipboard-import surface (mission mcp-server-install-01KQ8TDP,
	// WP08). Wired only when we have a real Core (= a real DataDir);
	// rpc.New(nil) test harness leaves it nil and the binding returns
	// ErrImportNotConfigured.
	if c != nil && c.DataDir() != "" {
		a.mcpImportAPI = mcp.NewImportAPI(mcp.ImportConfig{
			Catalog: importCatalogReader{userSource: mcpUserRecipeSource(a.mcpUserStore)},
			DataDir: c.DataDir,
		})
	}
	contextsAPI, contextsLib := newContextsAPI(c)
	a.contextsAPI = contextsAPI
	a.contextsLib = contextsLib
	startContextsWatcher(contextsLib, a.broker)
	// Wire the attachments manager into the contexts view so AttachModule
	// can persist context_attachments rows. Uses a type assertion because
	// newContextsAPI always returns *contextsview.API (the interface is
	// widened only for the field type). A nil attMgr leaves the adder
	// unwired — AttachModule will still resolve module content but won't
	// persist an attachment row (test/nil-core path).
	if impl, ok := contextsAPI.(*contextsview.API); ok && attMgr != nil {
		impl.WithAttachmentAdder(&contextsAttachmentAdder{mgr: attMgr})
	}

	// Settings: file-backed when we have a user config dir; in-memory
	// fallback for the test harness path so New(nil) keeps working.
	//
	// opt.settingsStore (WithSettingsStore) takes priority when set —
	// this is NOT gated on c being non-nil, matching the pre-existing
	// NewFileStoreFromEnv branch below, which also runs unconditionally
	// of c. That symmetry is why New(nil) alone was never a safe way to
	// avoid touching the developer's real config file (FR-4a); only an
	// explicit override is.
	var settingsStore settings.SettingsStore
	if opt.settingsStore != nil {
		settingsStore = opt.settingsStore
	} else if fs, err := settings.NewFileStoreFromEnv(); err == nil {
		settingsStore = fs
	}
	settingsImpl := settings.NewAPI(settingsStore)
	a.settingsAPI = settingsImpl
	a.settingsImpl = settingsImpl
	// Launch spec L09: decide the host policy default before any tool can
	// run. Served (workbench) mode — the WithFleetGatedBash entry points —
	// never applies the starter policy.
	// Under `go test` the decision is not persisted: the store may be the
	// developer's real settings file (check-tests-are-hermetic.sh).
	a.policyDefault = newPolicyDefault(settingsImpl.Store(), opt.fleetGatedBash, flag.Lookup("test.v") == nil)
	// fleet-workbench-next-plan-2026-11-10 B11: model slots. The session
	// provider a served workbench derives from is its host profile; the
	// desktop path has none, so nothing is derived there (its slots keep
	// their historical per-consumer fallbacks) and only an explicit
	// setting or the org layer resolves.
	{
		var sessionProvider func() *corellm.ProviderProfile
		if len(opt.hostProviders) > 0 {
			hp := opt.hostProviders[0]
			sessionProvider = func() *corellm.ProviderProfile { p := hp; return &p }
		}
		settingsImpl.SetModelSlots(harnessmodels.NewResolver(opt.hostModelDefaults, logging.L()), sessionProvider)
	}
	// Fleet-delivered provider keys follow the signed-in account: a sign-in
	// as someone else (or into another org) purges what the previous
	// account left (provider-credentials-client-01PCCLI01 WP04).
	settingsImpl.OnFleetSessionReset(settings.ReconcileFleetCredentialsOnSessionReset)
	// Hand the process-singleton Cedar engine to the fleet config applier
	// (fleet-enforcement-truth-01PMZ505 WP03, spec §1.1/§5.2). Without
	// this, compositeConfigApplier.ApplyBundle's cedarEngine read
	// (core/rpc/views/settings/fleet.go) is always nil, so a
	// signature-verified cedar_delta bundle is never installed into the
	// live engine — WP02 now surfaces that as a named apply error instead
	// of a clean ACK, but this is the wire that removes the error and
	// makes team Cedar policy actually enforce. a.cedarEngine is the same
	// singleton assigned above (buildCedarEngineOrNil) and read
	// elsewhere in this file — check-cedar-engine-singleton.sh fails on a
	// second construction site, so pass the existing pointer, never build
	// a new one. May be nil (no dataDir / construction failure);
	// SetCedarEngine and the applier both handle that.
	settingsImpl.SetCedarEngine(a.cedarEngine)
	// AuditSettings.RetentionEnforced (audit-that-tells-the-truth-01PMZA10
	// UNIT-4, spec D-8): false until UNIT-8 lands a real sweep. This is
	// the wiring site that makes the value honest — GetAuditSettings
	// itself never hardcodes it. UNIT-8 is this exact call: it now
	// reports true whenever localAuditRetentionScheduler was actually
	// constructed (a real backend exists) — matching AC-006/D-8 exactly,
	// with zero frontend edit.
	settingsImpl.SetAuditRetentionEnforced(a.localAuditRetentionScheduler != nil)
	if auditBackend != nil {
		// UNIT-8, spec §5.6 item 3: retention_config, not the settings
		// blob, is now the persisted policy's real home. Wiring this
		// makes Settings_{Get,Set}AuditSettings and
		// localAuditRetentionScheduler read/write the exact same row —
		// AC-013's "the dial reaches the deleter".
		settingsImpl.SetAuditRetentionDB(db)
	}

	// Wire the Settings-backed MemoryNarrativeEnabled dial into
	// core/memory/narrative (agentgraph-total-convergence-01PMGX01 WP17,
	// I10 triage).
	//
	// narrative.SetSettingsGate existed with a doc comment reading "Call
	// this once at harness boot after the settings store is opened" and
	// zero non-test callers, so Enabled() never consulted the dial and
	// always fell through to its hard-coded `false` default. The user
	// could flip MemoryNarrativeEnabled in Settings and nothing changed:
	// narrative.Enabled() gates the promoter (promoter.go) and citation
	// detection (citation.go), and both stayed off. Only the
	// HARNESS_MEMORY_NARRATIVE_LAYER env var could turn the feature on.
	//
	// This is the boot point the comment asked for. The closure is read
	// on every Enabled() call, so a runtime toggle takes effect on the
	// next turn without a restart. A read error degrades to false, which
	// matches the pre-wiring behaviour rather than silently enabling a
	// feature on a failed load.
	narrative.SetSettingsGate(func() bool {
		enabled, err := settingsImpl.GetMemoryNarrativeEnabled(context.Background())
		return err == nil && enabled
	})

	// FR-008 (agent-loop-robustness-parity WP08): boot health error strings
	// collected during subsystem init. Passed to SetBootErrors at the end of
	// api.New so the frontend's BootHealthBanner can display targeted warnings.
	// bootPermsErr is populated below from stack.staticPermsLoadError once
	// newLLMStack returns (trust-surfaces-that-fire-01PMZ202 WP24 review
	// finding: a corrupt mcp_servers.json must surface to the user, not
	// only to the log).
	var bootMCPErr, bootSkillsErr, bootFleetErr, bootPermsErr string

	// Wire the fleet client (fleet-auth-foundation-01NDFSEX08 chassis-boot wire-
	// up). Without this every fleet RPC returns ErrFleetDisabled because
	// SettingsAPI.fleetClient() is nil. NewClient returns a nopClient when
	// HARNESS_FLEET_DISABLED=1, which preserves the OSS-first behaviour: the
	// settings RPC code still short-circuits via the isNop check.
	// fleet-session-truth-01DOGF0A FR-9: enroll reports the real build
	// version (it sent a hard-coded "0.18.0" on every enroll).
	settingsImpl.SetFleetClientVersion(buildLabel(c))
	// HARNESSBE-009: MCP servers see the real build in clientInfo.version.
	mcptransport.SetClientVersion(buildLabel(c))
	if fleetClient, ferr := fleet.NewClient(fleet.ClientOpts{DataDir: dataDir}); ferr == nil {
		settingsImpl.SetFleetClient(fleetClient, dataDir)
	} else {
		logging.L().Warn("fleet.client.init_error", "err", ferr.Error())
		bootFleetErr = ferr.Error()
	}
	// Wire the shared merged recipe catalog into the fleet state so the
	// compositeConfigApplier can install org-provisioned recipes when a
	// bundle carries a provisioned_mcp section
	// (fleet-org-config-inheritance-01NORGX01 WP02). Independent of
	// whether the fleet client construction above succeeded — an OSS
	// build with fleet disabled still wires the catalog; ApplyBundle is
	// simply never invoked for it in that case.
	settingsImpl.SetMCPCatalog(mergedCat)

	// ml-producer-01MLPRD01 WP03: the harness ML producer. Here because it
	// needs the fleet client (for its invalidation hooks) and the merged
	// catalog (custom-MCP-server classification), and must exist before
	// newGraphManagerWithDeps / newLLMStack below, which hand its observer
	// halves to the kernel, the chat runner and the bash tool.
	a.mlProducer = newMLProducerWiring(c, settingsImpl)

	// Wire the lockdown broker so fleet:lockdown:changed events reach the
	// frontend banner. Must be called after both a.broker and a.settingsImpl
	// are assigned. SetLockdownBroker is idempotent; if SetFleetClient was
	// already called (rare in tests) it updates the running Watcher's sink.
	// (fleet-emergency-lockdown-01NDFSEX12 WP02)
	if a.broker != nil {
		settingsImpl.SetLockdownBroker(chatBrokerAdapter{broker: a.broker})
	}

	// Threshold scheduler wiring (token-cost-telemetry-01KQ8TD7 WP06).
	// Built once; reads the dial fresh on every Manager.Add tail via
	// the LoadMonthlyCostNotifyUSD callback so changes to the setting
	// take effect on the next chat turn without restarting. The
	// publisher routes events through the same broker used by the
	// permission-pending topics, so the privacy-CI single-emitter
	// invariant stays intact.
	if mwc, ok := usageMgr.(usage.ManagerWithChecker); ok && a.broker != nil {
		thresholdReader := usage.ThresholdReader(func() (float64, error) {
			if settingsImpl == nil || settingsImpl.Store() == nil {
				return 0, nil
			}
			return settingsImpl.Store().LoadMonthlyCostNotifyUSD()
		})
		publisher := &thresholdPublisher{broker: a.broker}
		if checker, err := usage.NewCheckerFromManager(mwc, thresholdReader, publisher); err == nil {
			usageMgr.SetThresholdChecker(checker)
		} else {
			logging.L().Warn("usage.threshold.wire_failed", "err", err.Error())
		}
	}

	// LLM stack uses the settings store as the opt-in gate for
	// retrieval, and shares the memory store with the MemoryAPI so a
	// pin in the chat surface and a retrieval at send-time see the
	// same gob file.
	memStore := openMemoryStore(c)
	// Cedar gate-hook wiring (FR-026): wrap every memory.Store.Add with
	// cedar.CheckMemoryWrite, evaluated against the SAME policy bundle
	// every other gate in this constructor uses. buildCedarGate returns
	// AllowAll only when there is no DataDir to load policy from (the
	// nil-core test chassis) — on the desktop path a user's
	// `forbid memory_write` rule reaches this hook.
	//
	// This is the ONLY non-test SetGate call site; there is no later
	// swap-in path, so whatever is installed here is what enforces for
	// the process lifetime.
	if gs, ok := memStore.(corememory.GateSetter); ok && gs != nil {
		gs.SetGate(&memoryGateAdapter{gate: a.cedarGate()})
	}
	a.memClock = openMemoryClock(c, memStore)
	// Every new note records whose it is (legal D164). A store that can't
	// carry the stamp can't sync either.
	if as, ok := memStore.(corememory.AccountStamper); ok && c != nil && c.DataDir() != "" {
		accountDir := c.DataDir()
		as.SetAccountSource(func() corememory.AccountView { return corefleet.CurrentAccountView(accountDir) })
	}
	a.memForgets = openMemoryForgetOutbox(c, memStore, a.memClock)
	personalForLLM := newPersonalStore(c)
	a.personalStore = personalForLLM
	// controls-and-readouts-that-tell-the-truth-01PMZ808 WP10 (FR-014):
	// decorate the single embedder so every Embed() call — regardless of
	// which downstream consumer triggers it (the retriever, the hooks
	// stack, or Memory_TestEmbedder above) — records into
	// corememory.GlobalCaptureTracker(). Before this, RecordEmbedCall /
	// RecordEmbedError had zero production callers, so lastEmbedDuration
	// stayed 0 and embedErrors stayed empty forever, and the 'slow' /
	// 'error' arms of MemoryCaptureRatePill.vue were unreachable — the
	// pill could only ever render "Memory capturing OK".
	//
	// Do NOT wrap corememory.NoopEmbedder{} (no provider configured):
	// three downstream consumers — slashMemoryGateway (below),
	// newCorpusManager, and TestEmbedder's own pre-check — type-assert
	// their held corememory.Embedder against corememory.NoopEmbedder to
	// short-circuit before calling Embed. A decorator wrapping a Noop
	// would change the CONCRETE type, so that assertion would never
	// match again — newCorpusManager specifically branches on it to
	// decide whether to pass a non-nil corpusEmb at all, which is a
	// real behavioural difference, not just a slower path to the same
	// answer.
	embedder := newEmbedder(c, personalForLLM, settingsImpl)
	if _, isNoop := embedder.(corememory.NoopEmbedder); !isNoop {
		embedder = &embedderCaptureDecorator{inner: embedder}
	}
	memoryEnabled := func() bool {
		if settingsImpl == nil || settingsImpl.Store() == nil {
			return false
		}
		v, err := settingsImpl.Store().LoadMemory()
		if err != nil {
			return false
		}
		return v
	}
	retriever := corememory.NewRetriever(memStore, embedder, memoryEnabled, 0.7)

	// model-invoked-skills-catalog-01KZNP3E + user-slash-commands-01KQ8TD9:
	// user command Store + Dispatch are constructed early so they can be
	// passed to both newHooksStack (skill catalog hook) and newLLMStack
	// (__skill tool registration). Gated by HARNESS_USER_SLASHCMD
	// (default on, slash-commands WP09).
	var slashStore *coreslashcmd.Store
	var slashDispatch *coreslashcmd.Dispatch
	if c != nil && c.Storage() != nil && c.DataDir() != "" && coreslashcmd.UserSlashcmdEnabled() {
		slashStore = coreslashcmd.NewStore(c.Storage(), c.DataDir())
		slashDispatch = coreslashcmd.NewDispatch(slashStore, nil)
		// audit-that-tells-the-truth-01PMZA10 UNIT-5: dispatch.go:113's
		// KindSlashCommandExecuted emit site (and its argument-redaction
		// path, core/slashcmd/audit.go) has been unreachable since it
		// was written — the nil above was the only value ever passed.
		// a.auditImpl already exists (constructed above). Shape 1
		// (contextaudit.Emitter) — acpAuditBridge already is this
		// shape; reused rather than a new bridge type.
		slashDispatch.WithAuditEmitter(&acpAuditBridge{impl: a.auditImpl})

		// Install bundled skill templates on first launch (idempotent).
		// Best-effort: a failure here never prevents the chassis from booting.
		go func() {
			if err := coreskill.InstallBundledSkills(context.Background(), slashStore); err != nil {
				logging.L().Warn("slashcmd.bundled_skills.install_failed", "err", err.Error())
			}
		}()
	}

	// fleet-skills-sync-01NDFSEX18 WP01/WP02: SkillStore persists fleet-installed
	// skills to <DataDir>/slashcmds/*.json. Constructed early alongside slashStore
	// so BootLoad can run before the chassis serves requests. Declared here so the
	// fleet block below can wire SkillDeps onto slashAPI without a scope violation.
	var skillStore *coreslashcmd.SkillStore
	if c != nil && c.DataDir() != "" {
		skillStore = coreslashcmd.NewSkillStore(c.DataDir())
	}

	// model-secret-references-01KW7M5A WP10: construct the process-singleton
	// ExposureIndex. All secrets exposed via /secret add or the Settings
	// Secrets panel are stored here. The list_secrets and web_fetch built-in
	// tools, the refs.Resolver, and the secrets view all share this instance.
	a.exposureIdx = secrets.NewExposureIndex()
	a.secretsAPI = secretsview.NewAPI(a.exposureIdx)
	logging.L().Info("rpc.boot.exposure_index_created")

	// finding #71: constructed empty and backfilled with the real MCP
	// dispatch pool once newLLMStack builds it (see the a.dispatchPool =
	// stack.dispatchPool assignment below) — hooks_mcp_invoker.go's
	// mcpHookInvokerAdapter doc explains why the ordering forces a
	// backfill rather than a constructor argument here.
	hookMCPInvoker := &mcpHookInvokerAdapter{}
	hooksRunner, hookRegistry, hookBuiltins, hookRunnerImpl := newHooksStack(c, retriever, memStore, embedder, hookMCPInvoker)
	// WP06 / UNIT-5: hold the concrete *hooks.Runner on the stack (see the
	// a.hookRunner field doc) so future WPs can construct the three hook
	// adapters without re-plumbing through api.New.
	a.hookRunner = hookRunnerImpl
	// WP10 / UNIT-9: backfill the Runner field on the adapter already
	// installed into a.promptRegistry (see permissionHookAdapter's field
	// doc for why this is a backfill rather than a constructor arg — the
	// registry is built ~300 lines above this point, before hookRunnerImpl
	// exists). cedar.Registry reads r.permHooks through the interface,
	// which reads through this pointer, so every RequestInteractive call
	// from here on sees a live Runner even though the registry itself was
	// never reconstructed.
	if a.permissionHookAdapter != nil {
		a.permissionHookAdapter.Runner = a.hookRunner
	}
	// WP10 / UNIT-9: install the v2 session lifecycle hook runner
	// (session_start, setup, cwd_changed) before anything can call
	// c.SessionManager() for the first time — SessionManager() is lazily
	// constructed and caches its instance, so SetSessionHookRunner is a
	// no-op once that first call has happened. The first SessionManager()
	// call in this file is below (buildResumeStarter's guard), so this is
	// safely early. core.Core never imports core/hooks (see
	// SetSessionHookRunner's doc) — the adapter is built here, in core/rpc,
	// and passed in as the session.SessionHookRunner interface.
	if c != nil && a.hookRunner != nil {
		// v0.86.0 unwired sweep: decorated so session_start's
		// additional_context is attached to the new session instead of
		// discarded by Manager.Create (see hook_context_attacher.go).
		c.SetSessionHookRunner(&sessionStartContextRunner{
			SessionHookRunner: &hooks.SessionRunnerAdapter{Runner: a.hookRunner},
			attach:            newHookContextAttacher(a.attachmentsMgr),
		})
	}
	// subagent-control-and-background-tasks-01PMZB11 UNIT-4: late-bind
	// the task registry's HookFirer now that the process-singleton
	// *hooks.Runner exists. taskReg is constructed earlier in this
	// function (before hookRunnerImpl, so RecoverOrphansWithPIDCheck
	// runs before this) — Registry.SetHookFirer exists specifically so
	// this doesn't require reordering either subsystem's boot. Firing
	// through the real Runner is what turns background_task_complete
	// from a declared-only event constant into one that actually
	// fires (FR-004).
	if taskReg != nil && a.hookRunner != nil {
		hookRunnerForTasks := a.hookRunner
		taskReg.SetHookFirer(func(ctx context.Context, payload coretasks.BackgroundTaskCompletePayload) {
			_, _ = hookRunnerForTasks.Fire(ctx, hooks.EventBackgroundTaskComplete, hooks.BackgroundTaskCompleteEvent{
				SessionID:  payload.OwnerSessionID,
				TaskID:     payload.TaskID,
				TaskKind:   payload.Kind,
				ExitCode:   payload.ExitCode,
				DurationMs: payload.DurationMs,
				StdoutTail: payload.StdoutTail,
				StderrTail: payload.StderrTail,
				Success:    payload.ExitCode == 0,
			})
		})
	}
	// Register skill-catalog pre_send hook so the model sees the
	// model-invokable commands at send time (model-invoked-skills-catalog-01KZNP3E WP03).
	if hookBuiltins != nil && slashStore != nil {
		hooks.RegisterSkillCatalogBuiltin(hookBuiltins, hooks.SkillCatalogDeps{
			Store: slashStore,
		})
	}

	confirmEachEnabled := func() bool {
		if settingsImpl == nil || settingsImpl.Store() == nil {
			return true
		}
		v, err := settingsImpl.Store().LoadConfirmEach()
		if err != nil {
			return true
		}
		return v
	}
	// Artifacts sink — wires the code-block detector at the
	// assistant-finalize site and the tool-output detector against
	// the toolloop's post-tool-use hook listener fan-out. The sink is
	// shared between the LLM view's Config.Artifacts and the
	// toolloop's RegisterPostListener registration so a single
	// instance owns both capture paths.
	var artifactSink artifactsview.ArtifactSink
	var artifactSinkConcrete *artifactsview.Sink
	if a.artifactsMgr != nil {
		cfgFn := func() coreart.CaptureConfig {
			cfg := coreart.DefaultCaptureConfig()
			if settingsImpl != nil && settingsImpl.Store() != nil {
				if loaded, err := settingsImpl.Store().LoadAll(); err == nil {
					cfg.AutoCaptureCodeBlocks = loaded.AutoCaptureCodeBlocks()
					cfg.AutoCaptureToolOutputs = loaded.AutoCaptureToolOutputs()
					cfg.CodeBlockMinLines = loaded.EffectiveCodeBlockMinLines()
					cfg.CodeBlockMinBytes = loaded.EffectiveCodeBlockMinBytes()
					// multimodal-io-extended-01KQ8TD2 WP02: image-capture dials.
					// Settings fields added below in this file; default ON (zero-value
					// of bool = false, and we invert via the Disabled bit pattern).
					cfg.AutoCaptureGeneratedImages = loaded.AutoCaptureGeneratedImages()
					cfg.MaxGeneratedImageBytes = loaded.EffectiveMaxGeneratedImageBytes()
				}
			}
			return cfg
		}
		artifactSinkConcrete = artifactsview.NewSinkConcrete(a.artifactsMgr, cfgFn, nil)
		// edit-file-artifact-sync-01KQ8TD5 WP05: wrap the concrete sink
		// with the edit-file sync pipeline. The wrapper intercepts
		// kenaz__edit_file post-tool calls when HARNESS_EDIT_FILE_ARTIFACT_SYNC=on
		// and the per-user settings dial is enabled, then captures a
		// post-edit snapshot of the file as an artifact with AbsolutePath set
		// in the SourceRef. The CoalesceBuffer deduplicates edits to the same
		// file within one turn.
		editSyncBuf := artifactsview.NewCoalesceBuffer()
		var editFileSyncEnabled artifactsview.EditFileArtifactSyncEnabled
		if settingsStore != nil {
			editFileSyncEnabled = func() bool {
				v, err := settingsStore.LoadEditFileArtifactSyncEnabled()
				if err != nil {
					return true // default-on: soft-fail to enabled
				}
				return v
			}
		}
		if swe := artifactsview.NewSinkWithEditSync(artifactSinkConcrete, editSyncBuf, editFileSyncEnabled); swe != nil {
			artifactSink = swe
		} else {
			artifactSink = artifactSinkConcrete
		}
	}

	// Bash output cache — shared between the bash built-in tool (writes
	// transcripts at Call time) and the agent-graph kernel's
	// read_bash_output executor (reads transcripts by run-id). Both
	// halves of the FR-057b loop bind to the SAME store instance so a
	// transcript written by a bash call is visible to a downstream
	// read_bash_output node in the same chat session.
	a_bashStore := corebash.NewStore()

	// Agent-graph subsystem (mission agent-kernel-graph; Bundle A WP06).
	// Constructed BEFORE the LLM stack so the chat-migration ChatRunner
	// can share the kernel + EnvDeps with the graph view's runtime.
	// Manager construction is best-effort; on failure the API surface
	// falls back to ErrManagerUnavailable so the chassis still boots.
	a.convMgr = newConversationManager(c)
	a.corpusMgr = newCorpusManager(c, embedder)
	// AN-12 (chat-turn-integrity-01PMZ606 WP13, ruling X-4 — corpus is a
	// live kernel consumer via exec_state.go's env.Corpus.Search, not a
	// retired subsystem): SetEmbedder previously had zero non-test
	// callers, so a Noop/nil embedder computed here at boot (the common
	// case — most installs have no eligible profile yet) was frozen for
	// the rest of the process lifetime. Ingest and search returned
	// ErrEmbedderUnavailable even after the user picked a provider in
	// the embedder-config panel, because nothing ever recomputed the
	// embedder and re-pushed it onto a.corpusMgr. SetEmbedderNotifier
	// fires RefreshEmbedder on every Settings_SetEmbedderConfig call —
	// the exact RPC the panel calls — so the live corpus.Manager picks
	// up the newly-selected profile without a restart.
	if settingsImpl != nil {
		settingsImpl.SetEmbedderNotifier(a.RefreshEmbedder)
	}
	var compactionPipeline *compaction.Pipeline
	var graphPolicy *graphview.PolicyGateAdapter
	a.graphMgr, compactionPipeline, a.branchSeam, graphPolicy = newGraphManagerWithDeps(c, a.convMgr, a.corpusMgr, memStore, embedder, a_bashStore, settingsImpl, a.cedarEngine, a.hookRunner, a.auditImpl, a.mlProducer)
	// Wire the same FR-041 pipeline instance the kernel runs onto the
	// Settings RPC surface, so edits made through
	// core/rpc/views/compaction reach the live kernel path instead of
	// landing on a disconnected Pipeline (SetCompactionAPI previously
	// had zero production call sites — see
	// compaction-convergence-01PMDL05 WP01).
	a.SetCompactionAPI(compactionview.New(compactionPipeline))

	// Elicitation view + ask_user_question tool bridge (mission
	// ask-user-question-interactive-01KZNP3G WP04). The elicitAPI is
	// constructed unconditionally so the tool's Delegate is always
	// available; it just emits no events when wailsCtx is nil (test path).
	// WailsEmitter is the same authorised EventsEmit wrapper used by the
	// stream broker — the CI check allows it in this file.
	//
	// ORDERING IS LOAD-BEARING, and was wrong until 2026-08-14: this
	// assignment sat ~500 lines BELOW the newLLMStack call on the next
	// line, so `a.elicitAPI` was still nil when registerBuiltinTools read
	// it. kenaz__ask_user_question was therefore registered — default-on,
	// advertised to the model in every catalog — with a nil Delegate, and
	// every call the model made came back
	// "not_wired … will return once WP04 lands" long after WP04 had
	// landed. Nothing failed loudly; the model simply could never ask the
	// user anything. Keep this above newLLMStack.
	a.elicitAPI = elicitview.New(elicitview.Config{
		Emitter: WailsEmitter{},
	})

	// model-scheduled-jobs-01PMSJ01 WP06: constructed here, BEFORE
	// newLLMStack (which wires the fs gate's RecordingPrompter deep
	// inside registerFSBuiltinTools), because the SAME
	// scheduledRunOrigins instance is also threaded into
	// ChatRunDispatcherDeps.Origins below — the dispatcher SETS a
	// session's origin, the gate's origin resolver READS it, and both
	// sides must share one registry. blockedRequestSink wraps the
	// durable store (nil-tolerant: a nil db degrades to "record nothing")
	// and the audit ring (a.auditImpl, already constructed above — see
	// New()'s own ordering comment on a.elicitAPI for why call order in
	// this function is load-bearing).
	a.scheduledRunOrigins = NewScheduledRunOriginRegistry()
	var blockedRequestStore blockedrequests.Store
	if db != nil {
		blockedRequestStore = blockedrequests.NewSQLiteStore(db)
	}
	// notify is a closure over `a`, not over a.blockedRequestsAPI's
	// current (nil) value — a.blockedRequestsAPI is only assigned later
	// in this function (after a.cedarPolicyAPI exists), but RecordBlocked
	// is never CALLED until a real chat turn runs, long after New()
	// returns, so the closure reads the field's final value at call time.
	blockedSink := newBlockedRequestSink(blockedRequestStore, &acpAuditBridge{impl: a.auditImpl},
		func(ctx context.Context) { a.publishPendingBlockedRequests(ctx) })

	stack := newLLMStack(c, a.broker, personalForLLM, hooksRunner, attMgr, confirmEachEnabled, artifactSink, artifactSinkConcrete, settingsImpl, a_bashStore, artMgr, a.graphMgr, a.promptRegistry, usageMgr, a.elicitAPI, slashDispatch, a.exposureIdx, a.sessionsAPI, contextsLib, opt.hostProviders, confirmAuditEmitter{impl: a.auditImpl}, &acpAuditBridge{impl: a.auditImpl}, a.cedarEngine, taskReg, opt.mcpHTTPPoolOptions, blockedSink, a.scheduledRunOrigins.Resolve, a.mlProducer)
	// Served/workbench mode: bash availability follows the org fleet Cedar
	// policy (WithFleetGatedBash). Set before any turn can list tools.
	// Launch spec L09: the host starter policy, read live per request.
	if !opt.fleetGatedBash {
		if stack.fsGate != nil {
			stack.fsGate.SetStarterDefaults(a.policyDefault.StarterActive)
		}
		if stack.starterNet != nil {
			stack.starterNet.SetActive(a.policyDefault.StarterActive)
		}
	}
	if opt.fleetGatedBash {
		stack.bashAvail.useFleetPolicy(a.cedarEngine)
		logging.L().Info("rpc.builtins.bash_availability", "source", "fleet_policy", "cedar_engine", a.cedarEngine != nil)
	}
	// model-harness-toolset-01MHTS001 WP02 (H-1): the scheduled-run tool
	// allowlist arm. Bound into the SAME session arm every tool call's
	// permission resolution already goes through (the merged resolver
	// newLLMStack built — harness-self-attach-01PMHS01 WP04), not a second
	// resolver: the chat kernel adapter, the slash dispatcher and the
	// workflow tool gate all share stack.perms, so all three are contained.
	// Refusals record through the same blockedSink the fs gate uses.
	a.scheduledRunContainment = NewScheduledRunContainmentRegistry(blockedSink)
	stack.sessionArm.SetScheduledRunContainment(a.scheduledRunContainment)
	a.llmAPI = stack.api
	a.sharedCtx = stack.sharedCtx
	a.sharedCtx.setUnits(a.unitsMgr)
	// llm-call-telemetry-01LLMTEL01 WP02: the local model-call store. The
	// registry is its source for the OpenRouter stats pull
	// (*llmregistry.Registry implements FetchProviderStats and keeps the
	// credential to itself; the stub LLM does not, and then there is no
	// pull).
	{
		var mcStats modelcalls.StatsSource
		if ss, ok := stack.reg.(modelcalls.StatsSource); ok {
			mcStats = ss
		}
		a.modelCalls = newModelCallsWiring(c, mcStats, settingsImpl)
		a.modelCalls.startUnlessTesting()
	}
	// trust-surfaces-that-fire-01PMZ202 WP24 review finding: fold the
	// static tool-permission load error (if any) into the boot-health
	// report so BootHealthBanner tells the user their configured
	// allow/deny rules are not in force, instead of only a log line.
	bootPermsErr = stack.staticPermsLoadError
	// chat-turn-integrity-01PMZ606 WP12: the join CK-08 + owner ruling
	// X-7 wanted. Both were already constructed above (inside
	// newLLMStack -> buildCompactionWiring); copying them here is what
	// gives CompactionOverhead() something to read.
	a.compactionLLM = stack.compactionLLM
	a.compactionAudit = stack.compactionAudit
	a.scheduledBudget = stack.scheduledBudget
	// laya-advisors-01LAYA001 WP07: Advice_Respond (core/rpc/advice_respond.go)
	// needs both to drive a chip's accept/dismiss click.
	a.chatAdvisor = stack.chatAdvisor
	a.adviceDeps = stack.adviceDeps
	// laya-advisors-01LAYA001 WP13: the real sidecar Manager + its
	// demand-driven probe, and the Settings RPC surface over them.
	a.sidecarMgr = stack.sidecarMgr
	a.sidecarProbe = stack.sidecarProbe
	sidecarImpl := &sidecarview.Impl{Manager: stack.sidecarMgr, Release: mlsidecar.PinnedEngineRelease,
		Lanes: stack.labelPusher.LaneStatus}
	// v0.86.0 unwired sweep: Uninstall wipes the engine's label mirror,
	// so it must also rewind the push cursor (LabelPusher.ResetCursor had
	// no production caller).
	// Enable/Update/Repair nudge the event-driven lane so a freshly
	// healthy engine receives the backlog without waiting for the next
	// label write.
	if stack.labelPusher != nil {
		sidecarImpl.ResetLabelCursor = stack.labelPusher.ResetCursor
		sidecarImpl.NudgeLabels = stack.labelPusher.Nudge
	}
	a.sidecarAPI = sidecarImpl
	// model-settings-reach-the-model-01PMZ101 WP07: same pattern as the
	// compaction pair above, for the chat runner's auto-title caller.
	a.autotitleLLM = stack.autotitleLLM
	a.chatRunner = stack.chatRunner
	// tool-context-budget-01TCBUD01: bind the load core's late
	// dependencies (the audit log and user-imported recipes, both built
	// outside newLLMStack) and install it behind Sessions_LoadTools and
	// the three exposure write paths' kenaz__load_tools guard (FR-E3).
	if stack.loadTools != nil {
		stack.toolsAudit.bind(a.auditImpl)
		stack.toolServers.setUserRecipes(mcpUserRecipeSource(a.mcpUserStore))
		a.sessionsAPI = sessions.WithToolLoading(a.sessionsAPI, stack.loadTools, stack.loadTools)
		a.sessionsAPI = sessions.WithOrgPins(a.sessionsAPI, settingsImpl)
		a.projectsAPI = projectsview.WithToolExposureGuard(a.projectsAPI, stack.loadTools)
		settingsImpl.SetToolExposureGuard(stack.loadTools)
		a.toolExposure = stack.loadTools
	}
	// CK-09 (chat-turn-integrity-01PMZ606 WP13): capture the sweep
	// scheduler newLLMStack already started so Shutdown can Stop() it.
	a.compactionScheduler = stack.compactionScheduler

	// subagent-control-and-background-tasks-01PMZB11 UNIT-6: late-bind
	// the child-run spawner onto the SAME BranchSeamAdapter instance
	// newGraphManagerWithDeps already built for ForkNode/MergeNode
	// (a.branchSeam), THEN register kenaz__subagent_dispatch —
	// deliberately in that order, in this one conditional branch, and
	// deliberately NOT inside registerBuiltinTools.
	//
	// Why not registerBuiltinTools: that call happens INSIDE
	// newLLMStack, several hundred lines before this function returns
	// stack.api — llmview.API itself is built from chatRunner, which is
	// built from the tool registry registerBuiltinTools populates, so
	// the LLM connector this spawner needs cannot possibly exist yet at
	// registerBuiltinTools time. That's a real dependency cycle (graph
	// manager → tool registry → chat runner → LLM connector → spawner
	// → back onto the graph manager's own branch seam), not a wiring
	// oversight, and the same boot-order break tasks.Registry.
	// SetHookFirer (core/tasks/registry.go) exists to cross.
	//
	// Why the registration call is IN this branch rather than
	// unconditional: registering the tool whenever a.branchSeam merely
	// exists (regardless of whether a spawner ever got armed) would be
	// exactly the manufactured-success class this mission exists to
	// end — a real seam that forks a session and then, because
	// getRunSpawner() returns nil, silently falls back to the
	// pre-UNIT-6 no-run-spawned behaviour while reporting success. Tying
	// registration to the SAME nil-checks that gate SetRunSpawner
	// guarantees FR-007's invariant: the tool is in the catalog if and
	// only if dispatching it would spawn a real run.
	//
	// nil-guarded on all three: a.branchSeam is nil when convMgr was nil
	// (degraded/no-DB boot); a.llmAPI is nil only if newLLMStack somehow
	// left it unset (defensive — it does not today); a.eventBus is
	// constructed unconditionally earlier in New() so this third check
	// is belt-and-suspenders.
	if a.branchSeam != nil && a.llmAPI != nil && a.eventBus != nil {
		capturedPersonalStoreForSubagent := personalForLLM
		var subagentDerivationsLogged sync.Map // log each derivation once
		a.branchSeam.SetRunSpawner(NewSubagentRunSpawner(SubagentRunSpawnerDeps{
			UsageParent: newFleetUsageObserver(a.settingsImpl).AttributeTo,
			LLM:         a.llmAPI,
			Bus:         a.eventBus,
			Tasks:       taskReg,
			// ml-producer-01MLPRD01 WP03: attended subagent children count
			// toward their root's ML task (spec §12 A-3).
			MLParent: a.mlProducer.parentLinker(),
			// UNIT-7 (FR-007): the SAME process-singleton *hooks.Runner
			// a.hookRunner already holds (set earlier in this function,
			// above the background_task_complete SetHookFirer block) —
			// one Runner, fired from two independent sites.
			HookRunner: a.hookRunner,
			// v0.86.0 unwired sweep: subagent_start's
			// additional_context becomes a system attachment on the
			// child session before its first turn.
			AttachHookContext: newHookContextAttacher(a.attachmentsMgr),
			// Lazy, mirroring ChatRunDispatcherDeps.DefaultProfile
			// (this file's scheduled-chat wiring, below): first
			// personal-provider profile wins, re-read on every spawn
			// so a profile added after boot is picked up without a
			// restart.
			DefaultProfile: func() string {
				if capturedPersonalStoreForSubagent == nil {
					return ""
				}
				profs, err := capturedPersonalStoreForSubagent.List()
				if err != nil || len(profs) == 0 {
					return ""
				}
				return profs[0].ID
			},
			// B11: a served workbench has no personal provider — derive
			// the sub-agent's model from the host provider instead.
			DerivedModel: func(declared string) (string, string, bool) {
				p, m, src, ok := a.settingsImpl.MapSubagentModel(declared)
				if _, seen := subagentDerivationsLogged.LoadOrStore(declared+"\x00"+p+"\x00"+m, true); ok && !seen {
					logging.L().Info("rpc.subagent_run_spawner.model_derived",
						"profile_id", p, "model", m, "source", string(src), "declared", declared)
				}
				return p, m, ok
			},
			// owner directive 2026-09-09, mission requirement 3: the SAME
			// registry instance buildChatRunner wired into
			// chat.Config.SubagentBudgets, obtained through the accessor
			// rather than reconstructing a second one — a second registry
			// would be written into here and never read by StartStream.
			BudgetOverrides: stack.chatRunner.SubagentBudgets(),
			// model-harness-toolset-01MHTS001 WP02 (H-1): a child
			// dispatched from a contained scheduled run inherits its
			// allowlist — a contained run cannot widen itself through
			// kenaz__subagent_dispatch.
			Containment: a.scheduledRunContainment,
		}))
		logging.L().Info("rpc.subagent_run_spawner.armed")
		var worktrees []coresubagent.WorktreeManager
		if opt.worktreeIsolation && c != nil && c.WorkspaceDir() != "" {
			worktrees = append(worktrees, &coresubagent.GitWorktrees{Root: c.WorkspaceDir()})
		}
		registerSubagentDispatchTool(c, stack.builtins, a.branchSeam, worktrees...)
	}

	// confirm-each-enforcement-01PMAG05 WP02: the resolve leg. Bound to
	// the SAME bus the chat runner's tool adapter parks on — a second bus
	// would accept answers for rows nothing is waiting on, which reads
	// exactly like the bug this mission fixed.
	a.confirmBus = stack.confirmBus
	a.confirmSessionGrants = stack.confirmSessionGrants
	a.confirmAPI = confirmview.New(confirmview.Config{Bus: stack.confirmBus})
	a.stdioPool = stack.pool
	a.dispatchPool = stack.dispatchPool
	// finding #71: backfill the hooks MCP invoker now that the live pool
	// exists — see hookMCPInvoker's construction comment above (near
	// newHooksStack) and hooks_mcp_invoker.go for why this can't be a
	// constructor argument. This is the SAME *dispatch.Pool that
	// c.SetMCP(a.dispatchPool) (below) hands to core.Core, so a kind=mcp
	// hook dispatch and core.Core.Shutdown's MCP teardown share one pool
	// instance — see mcpHookInvokerAdapter.InvokeTool's doc for the
	// shutdown-race analysis.
	hookMCPInvoker.setPool(stack.dispatchPool)
	a.builtins = stack.builtins
	a.builtinFilter = stack.builtinFilter
	// Spec 092: document tools + knowledge-site builder. Needs a.unitsMgr
	// (built above, not passed to newLLMStack) and the fs gate the stack
	// built — see registerDocumentTools.
	{
		var docSettings settings.SettingsStore
		if settingsImpl != nil {
			docSettings = settingsImpl.Store()
		}
		var workspaceDir func() string
		if c != nil {
			workspaceDir = c.WorkspaceDir
		}
		registerDocumentTools(a.builtins, a.unitsMgr, docSettings, stack.fsGate, workspaceDir)
	}
	// graph-fs-gate-01GFSG01 WP02 (FR-1/FR-2, owner ruling 2026-10-03):
	// the agent-graph read_file / write_file executors consult the SAME
	// fs.Gate the fs builtin tools use — confirmed roots, the same
	// prompt modal when attended, an immediate deny when unattended
	// (CedarPrompter -> Registry.RequestInteractive's runposture check).
	// Late-bound here because stack.fsGate does not exist until
	// newLLMStack, which itself takes a.graphMgr. stack.fsGate is nil
	// on the nil-registry test chassis; SetFileGate(nil) keeps the
	// Cedar-only behaviour there.
	graphPolicy.SetFileGate(stack.fsGate)
	// harness-self-attach-01PMHS01 UNIT-4: hold the merged resolver
	// newLLMStack constructed so tests can exercise the actual
	// production wire (see harness_session_kind_resolver_wiring_test.go)
	// instead of reconstructing an equivalent by hand.
	a.toolPermsResolver = stack.perms
	// automation-actually-runs-01PMZ404 UNIT-4: wire the tool dispatcher
	// onto the Dispatch built earlier (before newLLMStack ran, so it
	// could not have this yet). Owner ruling G-2
	// (docs/escalation-register-2026-08-19.md Part 9, E-004): the SAME
	// pool (stack.wrappedPool), the SAME merged permission resolver
	// (stack.perms — Cedar-backed, the exact value a.toolPermsResolver
	// above now also holds), the SAME confirm-each apparatus
	// (stack.confirmBus + stack.confirmDeps), and the SAME process
	// Cedar gate (a.cedarGate()) the chat tool loop uses — so a
	// slash-invoked tool call cannot become a privilege-escalation
	// route that reaches a tool without the confirmation or the Cedar
	// check a chat tool call would trigger for the exact same tool.
	//
	// The gate field closes a hole an independent review of PR #307
	// found: stack.perms's Cedar-backed arm only ever evaluates
	// Action::"use_tool"; without gate wired here,
	// slashToolDispatcherAdapter.DispatchTool never consulted
	// Action::"tool_exec" — the sibling action
	// default_policy.cedar:38-46 explicitly invites a user to forbid
	// per-tool — so a tool_exec forbid installed exactly as that
	// comment describes reached the tool pool unevaluated on this
	// path even though PolicyGateAdapter.CheckTool already denied the
	// identical chat tool call.
	if slashDispatch != nil && stack.wrappedPool != nil {
		slashDispatch.WithToolDispatcher(&slashToolDispatcherAdapter{
			pool:             stack.wrappedPool,
			perms:            stack.perms,
			gate:             a.cedarGate(),
			confirm:          stack.confirmBus,
			confirmEnabled:   stack.confirmDeps.Enabled,
			sessionGrants:    stack.confirmSessionGrants,
			persistGrants:    stack.confirmDeps.PersistGrants,
			headless:         stack.confirmDeps.Headless,
			headlessExplicit: stack.confirmDeps.HeadlessExplicit,
			auditEmitter:     stack.confirmDeps.Audit,
			now:              stack.confirmDeps.Now,
		})
	}
	a.slashDispatch = slashDispatch
	// long-turn-resilience-01KR3PRS WP03: now that both the chat
	// runner and the session manager are constructed, wire the
	// ResumeStarter onto the existing sessionsAPI so
	// Sessions_ResumeMessage can open continuation streams against
	// the partial assistant rows the runner persists on backend-error.
	if stack.chatRunner != nil && c != nil && c.SessionManager() != nil {
		starter := buildResumeStarter(stack.chatRunner, c.SessionManager(), "", "")
		if starter != nil {
			a.sessionsAPI = sessions.WithResumeStarter(a.sessionsAPI, starter)
		}
	}
	// controls-and-readouts-that-tell-the-truth-01PMZ808 WP04 (FR-004):
	// wire the branch-cascade delete implementation
	// (conversation.Manager.DeleteChildrenOf, previously test-only)
	// behind the Settings.DeleteBranchesWithParent gate. a.convMgr was
	// just constructed above; settingsImpl.Store() may be nil in
	// reduced test chassis, in which case the gate always reads false
	// (the safe default) rather than panicking.
	if a.convMgr != nil {
		a.sessionsAPI = sessions.WithDeleteChildrenOf(
			a.sessionsAPI,
			a.convMgr.DeleteChildrenOf,
			func() bool {
				if settingsImpl == nil || settingsImpl.Store() == nil {
					return false
				}
				all, err := settingsImpl.Store().LoadAll()
				if err != nil {
					return false
				}
				return all.DeleteBranchesWithParent
			},
		)
	}
	// autonomy-dial-01KR3M2A WP03: wire the AutonomyContextProvider so
	// Sessions_ResolveAutonomy folds global → project → session layers
	// using the live settings store + project manager. Tolerates a nil
	// store (returns the empty Layer for that side of the chain).
	if c != nil && c.SessionManager() != nil {
		store := settingsStore
		projects := c.ProjectManager()
		sessionMgr := c.SessionManager()
		ctxProvider := sessions.AutonomyContextFunc{
			Global: func(ctx context.Context) (autonomy.Layer, error) {
				if store == nil {
					return autonomy.Layer{}, nil
				}
				return store.LoadAutonomyProfile()
			},
			ProjectForSession: func(ctx context.Context, sessionID string) (autonomy.Layer, error) {
				rec, err := sessionMgr.Get(ctx, sessionID)
				if err != nil {
					return autonomy.Layer{}, nil
				}
				if rec.ProjectID == nil || *rec.ProjectID == "" || projects == nil {
					return autonomy.Layer{}, nil
				}
				layer, err := projects.GetAutonomyProfile(ctx, *rec.ProjectID)
				if err != nil {
					return autonomy.Layer{}, nil
				}
				return layer, nil
			},
		}
		a.sessionsAPI = sessions.WithAutonomyContext(a.sessionsAPI, ctxProvider)
	}
	// Bug #1 fix: wire TitleGenerator so Sessions_SuggestTitle works.
	// The manual "Suggest title" path uses the same autotitle.Generator
	// and wiring as the chat-runner's automatic post-run trigger, but is
	// attached here (on the sessions API) rather than inside the chat
	// runner.  A ProfileResolver that picks the first registered profile
	// as the fallback ensures the generator works with ANY provider the
	// user has configured (OpenRouter-only, Anthropic-only, etc.) and
	// picks whichever model the chat runner is already using so manual
	// titling matches the conversation experience.
	if stack.reg != nil {
		capturedPersonalStore := personalForLLM
		llmCaller := autotitlewiring.NewLLMCaller(stack.reg,
			autotitlewiring.WithProfileResolver(func(_ context.Context, profileID, modelOverride string) (string, string, bool) {
				// If a specific profileID was requested (e.g. forwarded
				// from a chat session context), use it unchanged.
				if profileID != "" {
					return profileID, modelOverride, true
				}
				// Fallback: pick the first personal provider profile so
				// a "Suggest title" click in any session (even one whose
				// profileID wasn't threaded down to this closure) still
				// calls through to a real model.  This ensures titling
				// matches the active chat model without hard-coding a kind.
				if capturedPersonalStore != nil {
					profs, perr := capturedPersonalStore.List()
					if perr == nil && len(profs) > 0 {
						return profs[0].ID, profs[0].Model, true
					}
				}
				return "", "", false
			}),
		)
		gen := autotitle.New(llmCaller)
		a.sessionsAPI = sessions.WithTitleGeneratorOpt(a.sessionsAPI, gen)
		logging.L().Info("sessions.titlegenerator.wired")
	}
	// Wire the broker into the sessions API so every session-list mutation
	// (create, rename, delete, move, title-set, title-cleared) emits
	// TopicSessionListChanged. The LeftRail's useSessions() composable
	// subscribes and debounces a refresh() call on receipt (v0.5.3 fix).
	if a.broker != nil {
		a.sessionsAPI = sessions.WithBrokerOpt(a.sessionsAPI, a.broker)
	}
	// Session teardown: revoke the confirm-each "allow for this session"
	// grants when their session is deleted, so a deleted-then-recreated
	// session id cannot inherit approvals the user threw away
	// (confirm-each-enforcement-01PMAG05 review finding 7, wired by the
	// 2026-08-13 adversarial review).
	//
	// v0.86.0 sweep review (L5): the same teardown forgets any hook
	// additional_context still queued for the session in the chat runner.
	// One hook, both duties — WithDeleteHookOpt replaces, not chains.
	//
	// memory-sync-01MEMSY01 WP09 (H10): deleting a session also deletes its
	// session-scoped memory chunks — before this the delete cascade covered
	// artifacts only and the chunks outlived their session indefinitely.
	// Read through a.memStoreRef at call time (it is assigned later in New).
	grants := a.confirmSessionGrants
	chatRunnerForDelete := stack.chatRunner
	a.sessionsAPI = sessions.WithDeleteHookOpt(a.sessionsAPI, func(sessionID string) {
		if grants != nil {
			grants.RevokeSession(sessionID)
		}
		if chatRunnerForDelete != nil {
			chatRunnerForDelete.ForgetSession(sessionID)
		}
		if gone, err := corememory.DeleteSessionMemory(context.Background(), a.memStoreRef, memForgetRecorder(a.memForgets), sessionID); err != nil {
			logging.L().Warn("memory.session_cascade_failed", "err", err.Error(), "deleted", len(gone))
		}
	})
	// Wire export dependencies (Cedar gate) at boot time so the Cedar
	// check is ready before the first Export call. The FilePicker is
	// intentionally left nil here; it is wired per-invocation in the
	// bindings layer via sessions.WithExportPicker because it captures
	// the Wails runtime context. The audit emitter is nil for now —
	// core/context/audit.Emitter is not yet bridged to the ring-buffer
	// path in the rpc layer (consistent with workflows, cedarpolicy,
	// branches which also pass nil today); tracked for follow-up
	// (session-export-01NDFSEX05 WP02).
	if c != nil {
		// audit-that-tells-the-truth-01PMZA10 UNIT-5 (spec R-1, D-9): this
		// site was owned by NOBODY before this mission — it appears in no
		// mission's tasks.md — and its emitter param 4 was nil, so
		// views/sessions/impl.go:1054's KindSessionExport ("fires on every
		// successful Sessions_Export call", audit.go:205) has never fired.
		// Shape 1 (contextaudit.Emitter).
		a.sessionsAPI = sessions.WithExportOpts(a.sessionsAPI, a.cedarGate(), nil, &acpAuditBridge{impl: a.auditImpl})
	}
	if c != nil && a.dispatchPool != nil {
		// Wire the dispatch pool (all transports) onto Core.MCP so the
		// context-sync engine and other core consumers can call both
		// stdio and remote (http/sse) servers transparently.
		c.SetMCP(a.dispatchPool)
		if opt.servedConnectors != nil {
			// Served mode (spec 091): the profile-whitelist connector
			// supervisor REPLACES the persisted-enabled bootstrap —
			// the whitelist is the only enable path (FR-004). The call
			// observer feeds the FR-014 connector.tool_call ledger
			// events (metadata only; no arguments cross).
			opt.servedConnectors.SetPool(a.dispatchPool)
			a.dispatchPool.SetCallObserver(opt.servedConnectors.ObserveToolCall)
			c.SetMCPRecipeBootstrap(opt.servedConnectors.Bootstrap)
		} else {
			// Persisted-recipes bootstrap — Core.Start invokes this once
			// Storage() is up, so the pool is populated before the chat
			// surface accepts a turn (FR-030).
			// Pass the concrete stdio pool here so the bootstrap path only
			// re-opens stdio recipes (it uses pool.Open(stdioSpecs)); remote
			// recipes are re-opened through the tools view's InstallRecipe
			// which already uses the dispatch pool's OpenOne.
			c.SetMCPRecipeBootstrap(makeMCPRecipeBootstrap(c, a.stdioPool, stack.secrets, a.promptRegistry, a.cedarEngine, mcpUserRecipeSource(a.mcpUserStore)))
		}
	}
	// Late-wire the health pool onto the mcp view (constructed before the
	// transport pools exist) so HealthSnapshot reflects live recipe state —
	// the served Connectors_List/Status surface reads it (spec 091 D11).
	if a.dispatchPool != nil {
		if mcpImpl, ok := a.mcpAPI.(*mcp.API); ok {
			mcpImpl.SetHealthPool(a.dispatchPool)
			// connector-lifecycle-truth-01PMZ303 UNIT-8 (ruling A-2):
			// before this, mcp:health-changed had a Subscribe call and
			// zero publishers (spec.md §1.10, §11 R-8) — a dead server
			// never told anyone. dispatch.Pool.SetHealthObserver is the
			// push signal UNIT-7's probe-state tracking produces on
			// every real transition (http/sse only — stdio's existing
			// poll-based AllRecipeStatuses already reflects live state,
			// see transport.HealthObserver's doc comment). Two things
			// happen on every transition: the desktop-facing broker
			// publish, and the audit-log record — same shape as
			// acpAuditBridge's reuse a few lines above (Shape 1,
			// contextaudit.Emitter).
			a.dispatchPool.SetHealthObserver(func(id, previousState string, current stdio.RecipeStatus) {
				entry := mcp.HealthEntry{
					ID:              current.ID,
					State:           current.State,
					LastError:       current.LastError,
					RestartAttempts: current.RestartAttempts,
					StderrTail:      current.StderrTail,
					ToolCount:       current.ToolCount,
					ServerName:      current.ServerName,
					ServerVersion:   current.ServerVersion,
					ProtocolVersion: current.ProtocolVersion,
				}
				mcpImpl.PublishHealthChange(entry)
				logging.L().Debug("mcp.health.published", "topic", mcp.TopicMCPHealthChanged, "id", id, "new_state", current.State)
				contextaudit.MustEmit(context.Background(), &acpAuditBridge{impl: a.auditImpl}, contextaudit.KindMCPHealthChanged, contextaudit.MCPHealthChangedPayload{
					RecipeID:        id,
					PreviousState:   previousState,
					NewState:        current.State,
					RestartAttempts: current.RestartAttempts,
				}, time.Now())
			})
		}
	}
	// Pass the dispatch pool as the tools-view PoolController so
	// InstallRecipe/UninstallRecipe route http/sse recipes to the right
	// transport sub-pool.
	// audit-that-tells-the-truth-01PMZA10 UNIT-5: &searchAuditEmitter{impl: a.auditImpl}
	// is Shape 3 (toolsview.AuditEmitter) — copied from the search
	// view's own bridge, which already forwards this exact shape.
	// Before this, tools.Config.Audit was `nil, // TODO(audit-wired):
	// reuse process-wide event.Emitter once it's available` — that
	// precondition was already met at a.auditImpl's construction above
	// when the TODO was written. views/tools/impl.go:401,649,669,
	// device_auth.go:179, oauth.go:109,132,179 have never fired.
	a.toolsAPI = newToolsAPI(c, a.dispatchPool, stack.secrets, a.promptRegistry, a.cedarPolicyAPI, opt.connectorTokens, mcpUserRecipeSource(a.mcpUserStore), a.cedarGate(), &searchAuditEmitter{impl: a.auditImpl})
	// install-framework-01DOGF0B WP04: the one install framework, built as
	// soon as its first provider's consumer (the tools view) exists so every
	// later consumer of an install path — the bindings, the fleet MCP sync
	// applier below — can route through it. capability:installed /
	// capability:uninstalled go out on the same broker every other desktop
	// topic uses. Skill and workflow providers register later in New(),
	// in the fleet block, once their consumers and the fleet client exist
	// (WP05). The signature verifier reads the catalog key per call.
	a.installFw = install.New(chatBrokerAdapter{broker: a.broker}, installSignatureVerifier(a.catalogPubKey))
	a.capabilitiesAPI = capabilitiesview.New(a.installFw)
	if err := a.installFw.Register(install.KindMCPRecipe, capabilitiesview.NewMCPProvider(a.toolsAPI)); err != nil {
		logging.L().Error("install.register.failed", "kind", string(install.KindMCPRecipe), "err", err)
	}
	// Register the fsrequest built-in after toolsAPI is wired so the
	// tool's delegate can be the real (non-stub) implementation. The
	// tool is registered unconditionally; the EnabledFilter gates
	// dispatch based on the LoadFSRequestAccessEnabled setting.
	registerFSRequestTool(a.builtins, a.toolsAPI)
	// Live fleet MCP allow-list enforcement on running servers
	// (fleet-policy push-down): a narrowed allow-list stops servers it no
	// longer permits through the tools view's CloseOne lifecycle.
	if stopper, ok := a.toolsAPI.(interface {
		StopDisallowedRecipes(ctx context.Context) []tools.AllowlistStopResult
	}); ok && settingsImpl != nil {
		settingsImpl.SetMCPAllowlistEnforcer(func(ctx context.Context) []settings.MCPAllowlistStop {
			res := stopper.StopDisallowedRecipes(ctx)
			out := make([]settings.MCPAllowlistStop, 0, len(res))
			for _, r := range res {
				out = append(out, settings.MCPAllowlistStop{RecipeID: r.RecipeID, Stopped: r.Stopped, Err: r.Err})
			}
			return out
		})
	}
	// Wire the recipe-config trimmer into the permissions view now that
	// toolsAPI is available. The tools.API implements
	// permissions.RecipeConfigTrimmer via its TrimAllowedDir method.
	if toolsImpl, ok := a.toolsAPI.(interface {
		TrimAllowedDir(ctx context.Context, recipeID, path string)
	}); ok {
		if permsImpl, ok2 := a.permissionsAPI.(*permissionsview.API); ok2 {
			permsImpl.SetConfigTrimmer(trimmerAdapter{toolsImpl})
		}
	}
	a.shellImpl = shell.New(nil)
	a.shellAPI = a.shellImpl
	a.memoryAPI = memoryview.New(memoryview.Config{
		Store:    memStore,
		Embedder: embedder,
		Reader:   newMemoryMessageReader(c),
		Profiles: &personalProfileLister{store: personalForLLM},
		Forgets:  memForgetRecorder(a.memForgets),
	})
	// Keep a ref for the search adapter (unified-search-01KX5R8C WP03).
	a.memStoreRef = memStore
	// finding #61 GAP-1: wire the automatic prune sweep so the memory
	// store's default 10k-row cap is actually enforced without a user
	// manually opening the inspector and pruning by hand. See the
	// pruneScheduler field doc for the full history. buildMemoryPruneScheduler
	// returns nil when memStore is nil (nil-core test chassis or a boot
	// with no DataDir) so this never starts a background goroutine in
	// the ordinary unit-test path.
	a.pruneScheduler = buildMemoryPruneScheduler(memStore)
	if a.pruneScheduler != nil {
		// Same Start(ctx, lastRun) contract compaction's sweepScheduler
		// uses just above in newLLMStack. lastRun is the zero value —
		// unlike compaction there is no on-disk sidecar recording the
		// previous sweep time (prune/scheduler.go's own doc comment:
		// "does NOT persist LastRunAt anywhere"), so Start's overdue
		// check (lastRun.IsZero() || now.Sub(lastRun) >= interval) is
		// always true on boot and a catch-up sweep fires once on every
		// launch. That is a deliberately conservative default — it
		// costs one List+maybe-Delete pass over the store, not a
		// per-turn cost — rather than skipping enforcement until a
		// sidecar mechanism is built.
		a.pruneScheduler.Start(context.Background(), time.Time{})
	}
	if hookRegistry != nil {
		a.hooksAPI = hooksview.New(hooksview.Config{
			Registry: hookRegistry,
			Builtins: &hooksBuiltinDescriber{r: hookBuiltins},
		})
	} else {
		a.hooksAPI = hooksview.New(hooksview.Config{})
	}

	// Trust anchors (bundle-download-and-verify-01PMZ909 UNIT-3, spec
	// §1.7 F-1). A durable AnchorStore when the chassis exposes a real
	// *sql.DB (same structural-interface dance buildJournalWriter /
	// buildAgentGraphEventLog use so storage.DB doesn't need to grow a
	// public method); otherwise the engine falls back to its v1.0
	// in-memory default (trust.Config{}.Anchors nil-default in
	// engine.go), matching the bundle wiring's own convention below.
	// Before this, an anchor installed before a relaunch was
	// unobservable on the next boot — confirmed by execution in
	// research/corrections.md.
	var anchorStore coretrust.AnchorStore
	if c != nil {
		if store := c.Storage(); store != nil {
			type sqlHandle interface{ SQL() *sql.DB }
			if h, ok := store.(sqlHandle); ok {
				if rawDB := h.SQL(); rawDB != nil {
					if s, sErr := coretrust.NewSQLiteAnchorStore(rawDB); sErr == nil {
						anchorStore = s
					} else {
						slog.Warn("trust anchor store construction failed; falling back to in-memory", "err", sErr)
					}
				}
			}
		}
	}
	if trustEngine, tErr := coretrust.NewEngineWithEmitter(coretrust.Config{Anchors: anchorStore}, nil, coretrust.NewMemoryEmitter()); tErr != nil {
		// NewEngineWithEmitter only errors on a nil dispatcher combined
		// with a sign attempt; verify-only construction (dispatcher=nil
		// here, matching NewEngine's own contract) does not fail in
		// practice. Degrade to a nil engine rather than aborting API
		// construction: TrustAnchors() and the UNIT-4 bundle-install
		// verifier path both tolerate a nil engine (empty list / skip
		// verification under SigningOptional).
		slog.Warn("trust engine construction failed", "err", tErr)
	} else {
		a.trustEngine = trustEngine
		a.trustAnchorAPI = trustanchor.New(trustEngine)
		// engine-publication-01ENPUB01 WP-H2: seed the compiled-in Kameas
		// ML release key as an anchor IF nothing already knows it (never
		// overwriting operator/fleet anchors, never resurrecting a
		// revoked one). A placeholder build seeds nothing.
		seedBakedReleaseAnchor(context.Background(), trustEngine)
	}

	// Wire the bundle reader against the core data dir. nil core (test
	// harness path) leaves the impl with a nil reader — List returns an
	// empty slice and Get returns "not found", which is the contract the
	// frontend's empty-state path expects.
	bundleOpts := []bundle.Option{}
	if c != nil {
		bundleOpts = append(bundleOpts,
			bundle.WithReader(bundle.NewFSReader(c.DataDir())),
			bundle.WithWriter(bundle.NewFSWriter(c.DataDir())),
		)
		if cas, err := c.BundleCache(); err == nil && cas != nil {
			bundleOpts = append(bundleOpts, bundle.WithCAS(bundle.CASFromCache(cas)))
		}
	}
	// UNIT-4 (bundle-download-and-verify-01PMZ909, spec §2): wire the
	// verifier + anchor lookup so Install actually calls
	// VerifyManifestSignatures — before this it had zero callers.
	// a.trustEngine was constructed above (nil on construction failure,
	// which degrades to "no verifier configured", matching pre-UNIT-4
	// behaviour rather than aborting API construction).
	if a.trustEngine != nil {
		if verifier, vErr := coretrust.NewEngineVerifier(a.trustEngine); vErr == nil {
			bundleOpts = append(bundleOpts, bundle.WithVerifier(verifier))
		} else {
			slog.Warn("bundle signature verifier construction failed", "err", vErr)
		}
		trustEngineForBundle := a.trustEngine
		bundleOpts = append(bundleOpts, bundle.WithAnchorsFunc(func(ctx context.Context) ([]coretrust.Anchor, error) {
			return trustEngineForBundle.ListAnchors(ctx)
		}))
	}
	// The signing policy is a Settings dial, not a hardcoded constant
	// (spec D-2) — read fresh on every Install call via LoadAll, the
	// same "no dedicated store method needed" pattern reasoningBudget
	// above uses, so a Settings edit takes effect on the very next
	// install without a restart. Falls back to SigningOptional (the
	// safe default per Settings.EffectiveBundleSigningPolicy) whenever
	// settingsImpl or its store is unavailable.
	settingsForBundlePolicy := settingsImpl
	bundleOpts = append(bundleOpts, bundle.WithSigningPolicyFunc(func() bundleintegrity.SigningPolicy {
		if settingsForBundlePolicy == nil || settingsForBundlePolicy.Store() == nil {
			return bundleintegrity.SigningOptional
		}
		got, sErr := settingsForBundlePolicy.Store().LoadAll()
		if sErr != nil {
			return bundleintegrity.SigningOptional
		}
		switch got.EffectiveBundleSigningPolicy() {
		case "required":
			return bundleintegrity.SigningRequired
		case "forbidden":
			return bundleintegrity.SigningForbidden
		default:
			return bundleintegrity.SigningOptional
		}
	}))
	// UNIT-7 (bundle-download-and-verify-01PMZ909, spec §1.7 F-3, plan.md
	// Rule 2): Bundle_Install had NO Cedar gate at all before this — a
	// hazard the moment the registered channel set includes a network
	// fetch. a.cedarGate() is the SAME process-singleton every other
	// gate site consults (WP05 hoist); it default-allows
	// (cedar.AllowAll{}) only when no engine was constructed at all,
	// never silently for a constructed-but-non-matching policy — the
	// shipped default_bundle_policy.cedar (core/policy/cedar/engine.go)
	// is what keeps a REAL engine's evaluation from being
	// NotApplicable-and-therefore-allowed by accident.
	bundleOpts = append(bundleOpts, bundle.WithGate(a.cedarGate()))
	bundleOpts = append(bundleOpts, bundle.WithAuditEmitter(&bundleAuditBridge{impl: a.auditImpl}))
	// This is the ONLY place http_mirror's factory is registered into a
	// production channels.Registry — deliberately not in UNIT-6's
	// commit (plan.md Rule 2 / this mission's hard sequencing
	// constraint: UNIT-7's gate above must exist before a caller-
	// supplied URL becomes fetchable in production). NewDefaultRegistry
	// already carries local_path; Register only adds http_mirror on
	// top. Credential resolution for http_mirror's AuthRef is left at
	// its safe default (secrets.NoopResolver{}, inside WithSecretsResolver's
	// nil-default in core/rpc/views/bundle) — no production
	// secrets.Resolver singleton is wired anywhere else in this
	// constructor for WithSecretsResolver to reuse; an AuthRef-bearing
	// http_mirror install fails closed with a clear "no resolver
	// configured" error rather than silently skipping credential
	// resolution. Tracked as a known follow-up, not a hidden gap.
	channelRegistry := bundle.NewDefaultRegistry()
	if regErr := channelRegistry.Register(bundlehttp.Kind, bundlehttp.Factory); regErr != nil {
		slog.Warn("bundle http_mirror channel registration failed", "err", regErr)
	}
	bundleOpts = append(bundleOpts, bundle.WithChannelRegistry(channelRegistry))
	a.bundleAPI = bundle.NewAPI(bundleOpts...)
	// laya-advisors-01LAYA001 WP13: the ML engine's explicit install path
	// reuses this exact channel registry and the trust engine's anchors
	// (SigningRequired) — one verifier, not a second.
	attachSidecarInstallDeps(a.sidecarMgr, channelRegistry, a.trustEngine)

	// Corpora subsystem (mission agent-kernel-graph; Bundle C). Wired
	// only when the chassis has a real DataDir + storage; otherwise the
	// view falls back to ErrManagerUnavailable so the frontend renders
	// an empty state. corpusMgr was constructed earlier so the graph
	// manager could thread it through as a kernel EnvDep.
	a.corpusAPI = corpusview.New(a.corpusMgr)

	// Branches subsystem (mission agent-kernel-graph; Bundle B WP07/08).
	// Wired only when storage is up — falls back to a nil-manager
	// surface (ErrManagerUnavailable) when c is nil so test harness
	// callers (New(nil)) don't crash.
	//
	// recommenderCat is loaded independently of the later capCatalog
	// (buildLLMSubsystem) since the branches subsystem is wired earlier
	// in this constructor; a nil catalog degrades newBranchRecommender
	// to its medium-tier default rather than failing construction
	// (versioned-model-profile-01PMDL04 WP04).
	recommenderCat, _ := llmcap.LoadDefault()
	a.branchesAPI = branchesview.New(branchesview.Config{
		Conversations: a.convMgr,
		Sessions:      sessionManagerOrNil(c),
		Recommender:   newBranchRecommender(recommenderCat),
		// audit-that-tells-the-truth-01PMZA10 UNIT-5: this field was
		// never set, so branches/impl.go's KindBranchAdvisorAccepted /
		// KindBranchCreated emit sites had never fired. ZA10 WP06 then
		// added the legacy-path emit at impl.go:257 and shifted the
		// rest; the sites are :159, :241, :257, :580, :604 as of
		// 2026-08-22. Shape 1 (contextaudit.Emitter).
		//
		// Line numbers in a comment go stale the moment anyone inserts
		// above them — this one already had (finding N5, review of
		// PR #306). Kept because they are genuinely useful for a reader
		// tracing the wiring, corrected because a wrong citation is
		// worse than none.
		Audit: &acpAuditBridge{impl: a.auditImpl},
		// Broker enables LeftRail real-time updates on branch creation
		// (branch creates a new child session row): v0.5.3 fix.
		Broker: a.broker,
		// Tasks / TaskLookup wire AbortSubagent + SteerSubagent
		// (subagent-control-and-background-tasks-01PMZB11 UNIT-8).
		// taskReg and a.branchSeam are both already constructed by this
		// point in New() (taskReg at this function's top, a.branchSeam
		// at newGraphManagerWithDeps a few hundred lines above) — the
		// SAME instances the sub-agent dispatch/spawn path (UNIT-6,
		// core/rpc/subagent_run_spawner.go) already threads through
		// EnvDeps.Branch and SubagentRunSpawnerDeps.Tasks, not a second
		// registry or a second seam.
		Tasks:      taskReg,
		TaskLookup: a.branchSeam,
		// Cedar gates all four sub-agent control verbs — Abort, Steer,
		// Pause, Resume (subagent-control-and-background-tasks-01PMZB11
		// UNIT-8) — through the same accessor every other gate-hook call
		// site in this file uses. A single Config.Cedar field serves
		// both AbortSubagent/SteerSubagent (above) and
		// PauseSubagent/ResumeSubagent (below, via PauseControl).
		Cedar: a.cedarGate(),
		// Settings gives ProposeReintegrationSummary the persisted
		// BranchReintegrationMaxTokens instead of a hardcoded 2000
		// (engineer-truth-pass-01PMTP01 WP02, finding B2).
		// settingsStore is nil-safe (New(nil) test-harness path, or a
		// user-config-dir resolution failure); LoadAll's error is
		// swallowed into the zero Settings, which
		// EffectiveBranchReintegrationMaxTokens already treats as
		// "use the default" — same behaviour the hardcoded constant
		// gave every caller before this WP.
		Settings: func() settings.Settings {
			if settingsStore == nil {
				return settings.Settings{}
			}
			s, err := settingsStore.LoadAll()
			if err != nil {
				return settings.Settings{}
			}
			return s
		},
		// subagent-control-and-background-tasks-01PMZB11 UNIT-8:
		// PauseSubagent/ResumeSubagent delegate to the SAME
		// SubagentPauseRegistry instance StartStream reads from --
		// obtained through stack.chatRunner.SubagentPause() rather than
		// constructing a second, unread registry (mirrors
		// BudgetOverrides: stack.chatRunner.SubagentBudgets() at this
		// file's SetRunSpawner call site above). stack.chatRunner is
		// constructed earlier in this function (newLLMStack); a nil
		// chatRunner (degraded boot) makes SubagentPause() return nil,
		// which degrades Pause/Resume to ErrSubagentPauseUnavailable --
		// the same posture every other nil-dependency branch in this
		// Config takes. Gated by the SAME Config.Cedar field set above.
		PauseControl: stack.chatRunner.SubagentPause(),
		// Usage backs SubagentBranch.tokensUsed (UNIT-9) — the SAME
		// usage.Manager instance the chat runner already writes
		// per-turn aggregates into (token-cost-telemetry-01KQ8TD7),
		// not a second tracker.
		Usage: usageMgr,
	})
	// kenaz__fork_conversation: the model's conversation-fork surface,
	// bound to the branches view just built (see
	// registerForkConversationTool for the reuse/gating contract).
	registerForkConversationTool(a.builtins, a.branchesAPI, sessionManagerOrNil(c), a.convMgr != nil)

	// Agent-graph view surface — graph manager already built above so
	// the chat-migration ChatRunner could share its kernel.
	a.graphAPI = graphview.New(a.graphMgr)

	// Workflows subsystem (mission workflows-01KQ8TDG, v0.3.0 beta).
	// Loads embedded builtin/*.yaml at boot; HARNESS_WORKFLOWS=off
	// disables the surface entirely.
	{
		disabled := strings.EqualFold(os.Getenv("HARNESS_WORKFLOWS"), "off") ||
			os.Getenv("HARNESS_WORKFLOWS") == "0"
		var catalog []corewf.Workflow
		if !disabled {
			catalog, _ = corewf.LoadBuiltins()
		}
		// WP07: thread the WP06 SQLite storage layer through so Save +
		// Delete can persist user workflows. nil DB (test chassis) leaves
		// Store unset; the view returns ErrStorageUnavailable on those
		// methods rather than crashing.
		var wfStore corewf.Store
		if db != nil && !disabled {
			wfStore = corewf.NewSQLiteStore(db)
		}
		// WP02 (workflows-agentic-01KW2D3X): cron scheduler with DB
		// persistence. Constructed before the view so the Config.Scheduler
		// field can reference it. Nil when disabled or no DB.
		var sched *wfsched.CronScheduler
		if !disabled && db != nil {
			schedStore := wfsched.NewSQLiteStorage(db)
			var err error
			sched, err = wfsched.New(context.Background(), wfsched.Config{
				Store: schedStore,
				// automation-actually-runs-01PMZ404 UNIT-2: wfSchedDispatcher
				// drives cron ticks and RunNow through the same live engine
				// (a.workflowsAPI.RunWithOptions) the manual Run button uses.
				// DispatcherFunc — not a plain Dispatcher field — because
				// a.workflowsAPI is constructed 77 lines below this call, in
				// this same function; the closure captures *API and resolves
				// a.workflowsAPI lazily on each fire, once boot has finished.
				DispatcherFunc: func() wfsched.Dispatcher {
					return &wfSchedDispatcher{api: a}
				},
			})
			if err != nil {
				logging.L().Warn("wf.scheduler.init_failed", "err", err.Error())
				sched = nil
			} else {
				a.wfScheduler = sched
				logging.L().Info("wf.scheduler.init_ok")
			}
		}
		// WP03 (workflows-agentic-01KW2D3X): catalog backend wired with
		// the same Store + Scheduler constructed above so Install can
		// persist and arm schedules. nil Store / Scheduler degrade
		// gracefully inside the catalog implementation.
		//
		// automation-actually-runs-01PMZ404 UNIT-10: RecipeRegistry was
		// never assigned, so every mcp_call.server reported as missing
		// regardless of install state — the catalog preview drawer's
		// credential chip could only ever render red. wfRecipeRegistryAdapter
		// re-reads recipes.enabled.json per call (dataDir=="" degrades to
		// Has()==false, matching the prior always-missing behaviour on the
		// test-chassis / disabled path).
		// install-framework-01DOGF0B WP05 review H1/H2/H4: one install
		// provenance store shared by the catalog (records template installs
		// and their shipped version → installed_outdated) and the workflows
		// view (InstallDocument's collision refusal, Delete's cleanup).
		wfProvenance := corewf.NewFileProvenanceStore(dataDir)
		wfCatalog := wfcatalogpkg.New(wfcatalogpkg.Config{
			Store:          wfStore,
			Scheduler:      sched,
			RecipeRegistry: &wfRecipeRegistryAdapter{dataDir: dataDir},
			Provenance:     wfProvenance,
			// The same template list the workflows view lists, so the
			// catalog's "installed_outdated" compares against exactly what
			// this binary ships.
			Builtins: catalog,
		})
		// WP01 (workflows-finalization-01NWFX01): wire a concrete MCPCaller
		// and LLMStreamer into the workflow engine so mcp_call and model_turn
		// steps dispatch through the same MCP pool / LLM registry the chat
		// tool loop uses. Without this the runner errors with "no MCPCaller
		// wired" on every mcp_call step. The pool and registry come from the
		// LLM stack (constructed above); either may be nil (test chassis or
		// disabled subsystem) — DefaultRunnersWithDeps handles nil gracefully.
		wfDeps := corewf.Deps{}
		// workflow-tool-permission-gate: ONE shared gate for both workflow
		// tool-dispatch surfaces (mcp_call's wfMCPCallerAdapter and
		// model_turn's wfToolDispatcherAdapter), wired with the EXACT same
		// collaborators slashToolDispatcherAdapter above uses — stack.perms
		// (the merged resolver), a.cedarGate() (the process-singleton Cedar
		// engine), and stack.confirmBus/stack.confirmDeps (the SAME
		// confirm-each apparatus chat and slash park on). Before this gate
		// existed, both adapters called pool.Call directly with no
		// Cedar/permission check at all — a scheduled workflow could invoke
		// any configured MCP tool, including write-capable ones, with no
		// enforcement whatsoever.
		wfGate := &wfToolGate{
			perms:            stack.perms,
			gate:             a.cedarGate(),
			confirm:          stack.confirmBus,
			confirmEnabled:   stack.confirmDeps.Enabled,
			sessionGrants:    stack.confirmSessionGrants,
			persistGrants:    stack.confirmDeps.PersistGrants,
			headless:         stack.confirmDeps.Headless,
			headlessExplicit: stack.confirmDeps.HeadlessExplicit,
			auditEmitter:     stack.confirmDeps.Audit,
			now:              stack.confirmDeps.Now,
		}
		if stack.dispatchPool != nil {
			// Use the dispatch pool so workflow mcp_call steps can reach
			// remote (http/sse) servers as well as stdio ones.
			wfDeps.MCP = &wfMCPCallerAdapter{pool: stack.dispatchPool, gate: wfGate}
		}
		if stack.reg != nil {
			wfDeps.LLM = &wfLLMStreamerAdapter{reg: stack.reg}
		}
		// 01NWFT01: wire ToolDiscoverer + ToolDispatcher so model_turn steps
		// that opt into tools: share the SAME discoverer (one catalog, one
		// permission filter) and dispatch path as chat (FR-002/FR-003).
		if stack.toolDiscoverer != nil {
			wfDeps.ToolDiscoverer = &wfToolDiscovererAdapter{inner: stack.toolDiscoverer}
		}
		if stack.wrappedPool != nil {
			wfDeps.ToolDispatcher = &wfToolDispatcherAdapter{pool: stack.wrappedPool, gate: wfGate}
			// automation-actually-runs-01PMZ404 UNIT-6: Tools (ToolCaller)
			// was never assigned, so a tool_call step always failed with
			// "no ToolCaller wired" regardless of the pool's state. Same
			// pool, same wfToolGate ladder as ToolDispatcher above — one
			// Cedar/permission/confirm-each path for mcp_call, model_turn
			// and tool_call alike (spec D-5).
			wfDeps.Tools = &wfToolCallerAdapter{pool: stack.wrappedPool, gate: wfGate}
		}
		// FR-001/FR-002 (01NBUG03): wire DefaultProfileFunc so model_turn steps
		// resolve the active LLM profile lazily at run time. This avoids the
		// "no profile" error that fires when DefaultLLMProfile is never set, and
		// allows a first provider added after launch to be picked up without an
		// app restart (lazy evaluation). The closure mirrors the auto-title
		// fallback at line 1352: first personal-provider profile wins.
		if personalForLLM != nil {
			capturedWFStore := personalForLLM
			wfDeps.DefaultProfileFunc = func() string {
				profs, err := capturedWFStore.List()
				if err != nil || len(profs) == 0 {
					return ""
				}
				return profs[0].ID
			}
		}
		// Wire the OS-notification adapter so notify steps with surface:[os]
		// dispatch real OS notifications via the Wails runtime (desktop) or
		// return a soft-fail unconfigured error in headless serve mode.
		// The ctxFn defers ctx resolution to Notify-call time so construction
		// before OnStartup is safe.
		wfDeps.Notifier = &wfNotifierAdapter{ctxFn: a.broker.EmitCtx}
		// automation-actually-runs-01PMZ404 UNIT-8: Audit (corewf's own
		// narrow, notify-only AuditEmitter) was never assigned, so a
		// notify step's EmitNotifySent call was always a silent no-op —
		// notify is the one workflow step kind that reaches outside the
		// process and it was the one with no audit trail. a.auditImpl is
		// the same ring every other bridge in this file writes to.
		wfDeps.Audit = &wfNotifyAuditBridge{impl: a.auditImpl}
		// automation-actually-runs-01PMZ404 UNIT-5: read_artifact /
		// write_artifact steps had no ArtifactsReadWriter — the shipped
		// doc_generator builtin burns a full model turn and then fails on
		// its final write_artifact step. artStore/artMgr/media are the
		// SAME instances newArtifactsAPI wires the artifacts RPC surface
		// with (constructed above), so a workflow-written artifact shows
		// up through the normal artifacts surface too. nil-guarded the
		// same way newArtifactsAPI is: both artStore and artMgr are nil
		// on the disabled/no-DB test-chassis path.
		if artStore != nil && artMgr != nil {
			wfDeps.Artifacts = &wfArtifactsAdapter{store: artStore, mgr: artMgr, media: media}
		}
		// automation-actually-runs-01PMZ404 UNIT-7: NetAuthz was never
		// assigned, so cedarStrictWorkflowMode could not deny a
		// web_fetch/web_scrape step no matter how it was set. Same
		// live-read mode resolver as workflowsAPI's CedarModeFn below —
		// see workflowCedarModeFn's doc for why a boot snapshot is wrong
		// here.
		wfDeps.NetAuthz = &wfNetworkAuthorizerAdapter{gate: a.cedarGate(), modeFn: workflowCedarModeFn(settingsImpl)}
		// audit-that-tells-the-truth-01PMZA10 UNIT-5: KindWorkflowNetworkFetch
		// (core/context/audit/audit.go:108) had zero emit sites in the
		// tree. Shape 1 (contextaudit.Emitter) — a SEPARATE field from
		// wfDeps.Audit above (that one is corewf's own narrow,
		// notify-only AuditEmitter, out of scope here per spec R-3).
		wfDeps.NetworkAudit = &acpAuditBridge{impl: a.auditImpl}
		// Cedar policy gate for workflow run / save / delete. Without
		// this the workflows surface consulted no policy at all: the
		// gate helpers short-circuit a nil Gate to
		// Allow("no engine wired (default-allow)"), so the shipped
		// Workflow-family bundle — which every engine loads, embedded —
		// never ran.
		//
		// CedarModeFn supplies the `mode` context attribute the bundle
		// branches on, read per call so flipping the dial takes effect
		// without an app restart (same shape as credstore's StrictMode
		// callback).
		a.workflowsAPI = workflowsview.New(workflowsview.Config{
			Engine:          corewf.NewEngineWithDeps(wfDeps),
			Catalog:         catalog,
			Publisher:       brokerPublisher{broker: a.broker},
			Disabled:        disabled,
			Store:           wfStore,
			Scheduler:       sched,
			WorkflowCatalog: wfCatalog,
			Provenance:      wfProvenance,
			Cedar:           a.cedarGate(),
			CedarModeFn:     workflowCedarModeFn(settingsImpl),
			// audit-that-tells-the-truth-01PMZA10 UNIT-5: this field
			// was never set, so workflows/impl.go's six emit sites
			// (:443, :444, :473, :474, :522, :563) have never fired.
			// Shape 1 (contextaudit.Emitter).
			Audit: &acpAuditBridge{impl: a.auditImpl},
		})
	}

	// Slash-command surface — registry constructed after the workflows
	// subsystem so the /wf gateway can reference a.workflowsAPI. A
	// construction failure soft-fails to a nil-registry surface; the
	// chassis still boots and Execute returns a friendly "not wired"
	// error per command.
	//
	// slashStore + slashDispatch are constructed earlier (before newHooksStack)
	// so the skill-catalog builtin hook is already registered on hookBuiltins.
	// When either is nil (test-chassis path or HARNESS_USER_SLASHCMD=false),
	// the view degrades to the registry-only API which returns "not wired"
	// for user commands.
	{
		slashRegistry := newSlashRegistry(c, a.llmAPI, memStore, embedder, memForgetRecorder(a.memForgets), a.branchesAPI, a.workflowsAPI, a.exposureIdx)
		if slashStore != nil && slashDispatch != nil {
			a.slashAPI = slashview.NewWithStore(slashRegistry, slashStore, slashDispatch)
			logging.L().Info("rpc.slashcmd.user_wired",
				"data_dir", c.DataDir())
		} else {
			a.slashAPI = slashview.New(slashRegistry)
			logging.L().Info("rpc.slashcmd.user_skipped",
				"reason", "no core / no storage / disabled by flag")
		}

		// fleet-skills-sync-01NDFSEX18 WP01: BootLoad fleet skills from disk
		// into the registry at startup. Best-effort: errors are logged but do
		// not block the chassis from booting.
		if skillStore != nil {
			go func() {
				n, err := coreslashcmd.BootLoad(skillStore, slashRegistry)
				if err != nil {
					logging.L().Warn("slashcmd.skills.boot_load.failed", "err", err.Error())
				} else if n > 0 {
					logging.L().Info("slashcmd.skills.boot_load.ok", "count", n)
				}
			}()
		}

		// fleet-skills-sync-01NDFSEX18 WP05: wire skill refs into the fleet
		// settings state so the compositeConfigApplier can call
		// fleet.MandatedApplier for kind=skill items of a bundle's mandated_items.
		if skillStore != nil && a.settingsImpl != nil {
			a.settingsImpl.SetSkillRefs(skillStore, slashRegistry)
		}
	}

	// Owner wire-contract ruling 2026-10-06 (WP02): mandated kind=workflow
	// items install through the workflows view's InstallDocument path with
	// mandated provenance, and are removed when no longer mandated.
	if wfImpl, ok := a.workflowsAPI.(*workflowsview.API); ok && wfImpl != nil && a.settingsImpl != nil {
		a.settingsImpl.SetMandatedWorkflows(mandatedWorkflowsAdapter{wf: wfImpl})
		// skill-library-01SKLIB01 WP03: the catalog revocation sweep's
		// workflow half (user catalog installs only, provenance re-checked
		// at removal).
		a.settingsImpl.SetRevocationWorkflows(revocationWorkflowsAdapter{wf: wfImpl})
	}
	if a.settingsImpl != nil {
		// A revocation uninstall repaints an open Capabilities surface the
		// same way any other uninstall does.
		pub := chatBrokerAdapter{broker: a.broker}
		a.settingsImpl.SetRevocationAnnouncer(func(t corefleet.RevocationTarget) {
			pub.Emit(install.TopicCapabilityUninstalled, install.Event{
				Kind: install.Kind(corefleet.CapabilityKindForCatalog(t.Kind)), ID: t.CatalogID,
				Version: t.Version, Installed: false, Via: "revoked",
			})
		})
	}

	// Auto-update subsystem (mission auto-update, v0.4.0 WP03).
	// Constructs the production core/update.Service when a real Core
	// is available; the test-chassis path (c == nil / empty DataDir /
	// empty BuildVersion) leaves both updateSvc and updateAPI nil, in
	// which case the Update() accessor falls back to a graceful-empty
	// surface that returns ErrServiceUnavailable on every state-mutating
	// method.
	if c != nil && c.DataDir() != "" && c.BuildVersion() != "" {
		svc, err := coreupdate.NewService(coreupdate.Config{
			CurrentVersion: c.BuildVersion(),
			DataDir:        c.DataDir(),
			Publisher:      brokerPublisher{broker: a.broker},
			// audit-that-tells-the-truth-01PMZA10 UNIT-5: this field
			// was never set ("today the chassis runs with Audit=nil"
			// per the field's own doc comment) — core/update/audit.go's
			// six emit sites have never fired. Shape 1
			// (contextaudit.Emitter).
			Audit: &acpAuditBridge{impl: a.auditImpl},
		})
		if err != nil {
			logging.L().Warn("update.service.init_failed", "err", err.Error())
		} else {
			a.updateSvc = svc
			a.updateAPI = updateview.New(updateview.Config{
				Service:        svc,
				Publisher:      brokerPublisher{broker: a.broker},
				CurrentVersion: c.BuildVersion(),
			})
			logging.L().Info("update.service.init_ok")
		}
	} else {
		// Log a loud warning so that misconfiguration (missing BuildVersion
		// or DataDir) is never silent. This is the class of bug that silently
		// broke auto-update in v0.4.0–v0.4.2.
		logging.L().Warn("update.service.skipped",
			"core_nil", c == nil,
			"data_dir_empty", c == nil || c.DataDir() == "",
			"build_version_empty", c == nil || c.BuildVersion() == "",
		)
	}

	// Node manifest catalog (mission agent-kernel-graph-node-catalog
	// WP07). Loads shipped manifests + user-overrides at chassis boot;
	// the hot-reload watcher is only started when the chassis-level
	// `--enable-manifest-hot-reload` flag is enabled (FR-023).
	a.nodesMgr, a.nodesAPI = newNodesStack(c)
	if c != nil && c.HotReloadEnabled() && a.nodesMgr != nil {
		a.nodesWatcher = startNodesWatcher(c, a.nodesMgr)
	}

	// CedarPolicy view (mission cedar-credential-policy-01KQ8TDE, WP02 + WP09).
	// Reads the SAME a.cedarEngine every other gate site consults (WP05
	// hoist) so the policy-panel RPC surface's ListPolicies / Reload /
	// RecentDecisions operate on the instance that actually gates
	// memory writes, workflows, bash, tools, etc. — not a private
	// engine of its own.
	//
	// Before the hoist this block called buildCedarEngineOrNil AGAIN,
	// producing a second, independent *cedar.Engine that no gate ever
	// called Evaluate on. That is precisely why RecentDecisions was
	// structurally always empty (spec's §1.1 finding): e.decisions.Append
	// only fires inside Engine.Evaluate, and nothing ever evaluated
	// against the view's private copy. Sharing a.cedarEngine here is
	// what makes WP06's denial panel show real decisions.
	//
	// nil Core / empty DataDir leaves a.cedarEngine nil, and this block
	// falls back to NewAPIWithDataDir(nil, "") exactly as before, which
	// serves empty slices and rejects snippet writes with a typed error.
	{
		var cedarDataDir string
		if c != nil {
			cedarDataDir = c.DataDir()
		}
		var cedarEng cedarpolicyview.Engine
		if eng := a.cedarEngine; eng != nil {
			if e2, ok := any(eng).(cedarpolicyview.Engine); ok {
				cedarEng = e2
			}
		}
		// Read HARNESS_POLICY_EDITOR_UI once at boot. Default = on ("").
		// Set to "0" or "false" to disable editor write paths.
		editorEnv := os.Getenv("HARNESS_POLICY_EDITOR_UI")
		policyEditorEnabled := editorEnv != "0" && editorEnv != "false"
		a.policyEditorEnabled = policyEditorEnabled
		// audit-that-tells-the-truth-01PMZA10 UNIT-5 (spec R-1, D-9):
		// this site was owned by NOBODY before this mission — param 3
		// was nil, so views/cedarpolicy/impl.go's three policy.* emit
		// sites (:283, :315, :372) have never fired. Shape 1
		// (contextaudit.Emitter).
		a.cedarPolicyAPI = cedarpolicyview.NewAPIWithOptions(cedarEng, cedarDataDir, &acpAuditBridge{impl: a.auditImpl}, policyEditorEnabled)

		// Read HARNESS_KEYCHAIN_ROTATION once at boot. Default = on ("").
		// Set to "off", "0", or "false" to disable the rotation UI.
		// (provider-keychain-rotation-01KQ8TD9 WP07)
		kcrEnv := os.Getenv("HARNESS_KEYCHAIN_ROTATION")
		switch kcrEnv {
		case "off", "0", "false":
			a.keychainRotationEnabled = false
		default:
			a.keychainRotationEnabled = true
		}

		// Read HARNESS_CUSTOM_OPENAI once at boot. Default = on ("").
		// Set to "0" to disable the custom endpoint adapter + UI.
		// (custom-openai-compatible-endpoint-01KQ8VN0 WP08)
		customOpenAIEnv := os.Getenv("HARNESS_CUSTOM_OPENAI")
		a.customOpenAIEnabled = customOpenAIEnv != "0"

		// Permissions view — uses the process-singleton prompt registry
		// constructed at api.New() time (right after the broker) so the
		// gate sites (bash, fs, cred, tool) and the permissions view
		// share one pending-request map. Without sharing, a Resolve()
		// call would hit a different registry from the one the gate
		// enqueued in, and the resolution would never reach the waiter.
		//
		// M1 (unwired sweep, release/v0.72.0): permissionsview.Config.Engine
		// is the Engine INTERFACE, not *cedar.Engine directly. Assigning
		// a.cedarEngine straight into it — as this site used to — boxes a
		// nil *cedar.Engine into a NON-nil interface value whenever
		// a.cedarEngine is nil (nil Core / empty DataDir path): the
		// interface's type word is set even though its value word is nil.
		// RevokeGrant's `a.engine != nil` check (impl.go) is an interface
		// nil check, so it would pass and call Reload on a nil receiver —
		// AFTER RevokeGrant has already os.Remove'd the .cedar grant file,
		// leaving a half-revoked state (file gone, engine call panics).
		// Guarded exactly like the two adjacent hoist sites in this same
		// function (cedarEng above, acpOpts.Cedar below) and like WP19's
		// own secretLookup/secretGate guards later in this file: assign
		// only when the concrete pointer is non-nil, so a nil case leaves
		// the interface field a TRUE nil that RevokeGrant's existing
		// nil-skip path already handles gracefully.
		var permissionsEngine permissionsview.Engine
		if eng := a.cedarEngine; eng != nil {
			permissionsEngine = eng
		}
		a.permissionsAPI = permissionsview.New(permissionsview.Config{
			DataDir:  cedarDataDir,
			Registry: a.promptRegistry,
			// Share the SAME a.cedarEngine every other gate site
			// consults (WP05 hoist), so RevokeGrant's Reload actually
			// swaps the atomic PolicySet pointer Evaluate reads —
			// trust-surfaces-that-fire-01PMZ202 WP16. Before that fix
			// the field was left nil, RevokeGrant deleted the .cedar
			// snippet but never told the cached PolicySet, and a
			// revoked grant stayed live for the rest of the process.
			Engine: permissionsEngine,
			// ConfigTrimmer is wired after toolsAPI is constructed; see
			// the wiring step below that calls setPermissionsConfigTrimmer.
		})
	}

	// ACP peer management + envelope dispatch (mission
	// acp-orchestration-integration-01NDFSEX06). Wire the real API when
	// DataDir is available; keep the NullAPI stub on the test-chassis
	// path (c == nil or empty DataDir) so all five verbs return a clear
	// "not configured" error rather than panicking.
	if c != nil && c.DataDir() != "" {
		// Two deliberately-nil arguments, two different dispositions
		// (fleet-enforcement-truth-01PMZ505 WP15, §1.15/§5.14):
		//
		//   - secrets.Backend (1st arg): ESCALATED, not wired — E-008
		//     (docs/unwired-ledger.md). Every AuthRef peer fails
		//     credential resolution without it, but whether ACP peers
		//     should resolve credentials through the same app-wide
		//     secrets.Backend the rest of the harness uses is a product
		//     scoping question a mission does not own unilaterally:
		//     handing a remote-peer registry the app-wide resolver
		//     silently widens what a remote peer can reach. Under the
		//     A-0 freeze the options are wire-with-a-real-answer or
		//     escalate — guessing a value here to quiet a lint would be
		//     exactly the failure mode the campaign exists to end, aimed
		//     at a credential path.
		//   - AuthEventEmitter (2nd arg): peers.NoopEmitter{} is correct
		//     as-is, not a placeholder for a missing wire. Its own doc
		//     says "the real wiring comes from core/acp/events" — that
		//     package does not exist anywhere in this repo (verified:
		//     no directory, no PeerAuthAttempted implementer outside
		//     core/acp/peers itself). There is no consumer to hand this
		//     to yet; recorded in the ledger rather than fabricated.
		acpReg := acppeers.NewRegistry(nil, acppeers.NoopEmitter{})
		acpEnv := acpenvelope.New()
		acpOpts := acpview.Options{
			// Audit emitter — bridge the audit API ring buffer.
			Audit: &acpAuditBridge{impl: a.auditImpl},
		}
		// Wire the shared Cedar engine (WP05 hoist) so the acp_send and
		// acp_receive gates actually enforce policy — and so a policy
		// reload reaches them like every other gate. a.cedarEngine is
		// nil on construction failure (logged as a warning at boot); the
		// API tolerates nil and falls back to permissive (default-allow
		// posture).
		if eng := a.cedarEngine; eng != nil {
			acpOpts.Cedar = acpview.NewEngineAdapter(eng)
		}
		a.acpAPI = acpview.NewAPI(acpReg, acpEnv, acpOpts)
	}

	// Pending-permission-requests surfacing view (model-scheduled-jobs-
	// 01PMSJ01 WP07). blockedRequestStore was already constructed above
	// (before newLLMStack, so RecordingPrompter's Sink could be wired);
	// a.cedarPolicyAPI is now available (constructed just above this
	// block) for Grant's WritePolicySnippet call. nil db / nil
	// cedarPolicyAPI both degrade gracefully — the view's own Config
	// nil-tolerance handles it.
	a.blockedRequestsAPI = blockedrequestsview.New(blockedrequestsview.Config{
		Store:       blockedRequestStore,
		CedarPolicy: a.cedarPolicyAPI,
	})

	// Scheduled-chat-runs view (mission scheduled-chat-runs-01KX5R8B, WP04;
	// cron engine added by model-scheduled-jobs-01PMSJ01 WP03; dispatcher
	// armed by WP05). Wired with the SQLiteChatStore when a real DB is
	// available; test chassis path (c == nil or no storage) silently
	// leaves the store nil which causes the accessor to return a
	// graceful-empty surface.
	{
		var chatStore schedulerPkg.ScheduledChatStore
		if c != nil {
			if db := c.Storage(); db != nil {
				chatStore = schedulerPkg.NewSQLiteChatStore(db)
			}
		}
		// Chat-run cron engine (model-scheduled-jobs-01PMSJ01 WP03): the
		// ticking counterpart to wfScheduler above, for scheduled_chat_runs
		// instead of workflow_schedules.
		//
		// chatEngine is assigned through a local interface variable, not
		// directly from a.chatCronEngine, so a nil *ChatCronEngine never
		// becomes a non-nil scheduledchatview.Registrar (the classic Go
		// typed-nil-interface trap) when construction fails.
		var chatEngine scheduledchatview.Registrar
		var chatCronEngine *schedulerPkg.ChatCronEngine
		if chatStore != nil {
			eng, err := schedulerPkg.NewChatCronEngine(context.Background(), schedulerPkg.ChatCronEngineConfig{
				Store: chatStore,
				// model-scheduled-jobs-01PMSJ01 WP09: before this field
				// was wired, a cron-triggered fire never consulted Cedar
				// at all (only the RunNow path did) — see
				// ChatCronEngineConfig.Cedar's doc.
				Cedar: a.cedarGate(),
			})
			if err != nil {
				logging.L().Warn("scheduler.chat_cron.init_failed", "err", err.Error())
			} else {
				a.chatCronEngine = eng
				chatEngine = eng
				chatCronEngine = eng
				logging.L().Info("scheduler.chat_cron.init_ok")
			}
		}
		// The real ChatRunDispatcher (model-scheduled-jobs-01PMSJ01 WP04)
		// and its assignment into both the RunNow path
		// (scheduledchatview.Config.Dispatcher) and the cron engine
		// (SetDispatcher), together with the WP05 unattended posture
		// LiveChatRunDispatcher marks on every dispatch's ctx
		// (runposture.Unattended — read by kernelToolAdapter.
		// resolveConfirmEach and cedar.Registry.RequestInteractive).
		// Per plan.md Rule 2 this assignment happens in the SAME commit
		// as that posture, never before it: a dispatcher armed without
		// the posture can park a scheduled run on a human forever
		// (spec.md §2 H-1/H-2/H-3). a.sessionsAPI and a.llmAPI are both
		// fully wired by this point in New() (every With* wrap above has
		// already run).
		var chatDispatcher schedulerPkg.ChatRunDispatcher
		// scheduledDefaultModel is the one resolution of a scheduled
		// chat's "active default": the first personal profile and the
		// model a request on it is dispatched with. The dispatcher records
		// it on each run and the New-schedule form displays it via
		// ScheduledChat_DefaultModel, so the two cannot disagree.
		capturedPersonalForSched := personalForLLM
		scheduledDefaultModel := func() (string, string) {
			if capturedPersonalForSched == nil {
				return "", ""
			}
			profs, err := capturedPersonalForSched.List()
			if err != nil || len(profs) == 0 {
				return "", ""
			}
			return profs[0].ID, profs[0].DispatchModel("")
		}
		if chatStore != nil && a.sessionsAPI != nil && a.llmAPI != nil {
			capturedPersonalStore := personalForLLM
			// sessions/0348: a fire whose conversation still has a turn
			// executing is skipped, not run concurrently — the chat runner
			// is the one place that knows. A nil runner (no LLM stack)
			// leaves the interface nil, not a typed-nil pointer.
			var activeRuns llm.ActiveRunChecker
			var pausedTurns PausedTurnChecker
			if a.chatRunner != nil {
				activeRuns = a.chatRunner
				pausedTurns = a.chatRunner
			}
			live := NewChatRunDispatcher(ChatRunDispatcherDeps{
				Store:      chatStore,
				Sessions:   a.sessionsAPI,
				ActiveRuns: activeRuns,
				// A turn paused for key rotation can be redriven in the
				// conversation at any time: a fire there is skipped too.
				PausedTurns: pausedTurns,
				LLM:         a.llmAPI,
				Bus:         a.eventBus,
				// Lazy, mirroring wfDeps.DefaultProfileFunc (line ~2046
				// above): first personal-provider profile wins, re-read
				// on every dispatch so a profile added after boot is
				// picked up without a restart.
				DefaultProfile: func() string {
					if capturedPersonalStore == nil {
						return ""
					}
					profs, err := capturedPersonalStore.List()
					if err != nil || len(profs) == 0 {
						return ""
					}
					return profs[0].ID
				},
				DefaultModel: func(profileID string) string {
					id, model := scheduledDefaultModel()
					if id != profileID {
						return ""
					}
					return model
				},
				// model-scheduled-jobs-01PMSJ01 WP06: the SAME registry
				// registerFSBuiltinTools's RecordingPrompter reads from
				// (wired above, before newLLMStack) — this dispatcher is
				// the writer.
				Origins: a.scheduledRunOrigins,
				// model-harness-toolset-01MHTS001 WP02 (H-1): the
				// dispatcher contains each fired run's session to the
				// allowlist scheduler.ResolveRunContainment computes;
				// the merged resolver's session arm (wired above, beside
				// newLLMStack) enforces it per tool call.
				Containment: a.scheduledRunContainment,
				// model-scheduled-jobs-01PMSJ01 WP07, FR-007: deliver the
				// "banner" output sink onto the same broker every other
				// frontend-visible push topic in this file uses.
				Broker: a.broker,
				// scheduled-chat-context-budget: the schedule's context
				// budget, over the chat runner's own compaction deps. A
				// nil compactor (compaction disabled) leaves the
				// interface nil, not a typed-nil pointer.
				Compactor: scheduledCompactor(a.scheduledBudget),
			})
			chatDispatcher = live
			if chatCronEngine != nil {
				chatCronEngine.SetDispatcher(live)
			}
			logging.L().Info("scheduler.chat_dispatch.armed")
		}
		// Cedar policy gate for scheduled-chat create / update / delete
		// / execute. Omitting it left cfg.Cedar nil, and every
		// GateScheduledChat* helper short-circuits a nil Gate to
		// Allow("no engine wired (default-allow)") — so the surface
		// that runs prompts on a cron consulted no policy at all.
		a.scheduledChatAPI = scheduledchatview.New(scheduledchatview.Config{
			Store:      chatStore,
			Engine:     chatEngine,
			Dispatcher: chatDispatcher,
			Cedar:      a.cedarGate(),
			DefaultModel: func() scheduledchatview.DefaultModel {
				id, model := scheduledDefaultModel()
				return scheduledchatview.DefaultModel{ProfileID: id, Model: model}
			},
			// scheduled-chat-context-budget: the ceiling of a schedule's
			// context budget is its model's window — the same lookup the
			// dispatcher's budget pass caps with.
			ContextWindow: func(model string) (int, bool) {
				id, def := scheduledDefaultModel()
				if id == "" {
					return 0, false
				}
				if model == "" {
					model = def
				}
				return a.scheduledBudget.ContextWindow(id, model)
			},
		})
	}

	// Sub-agent profile registry (branch-subagent-interactive-01KZNP3B WP01).
	// Wire with DataDir when available; falls back to bundled-only when nil Core.
	{
		dataDir := ""
		if c != nil {
			dataDir = c.DataDir()
		}
		a.agentsAPI = agentsview.New(dataDir)
		logging.L().Info("rpc.agents.wired", "data_dir", dataDir)
	}

	// Plan-mode approval view (plan-mode-posture-01KZNP3F WP05). Wired
	// whenever a real sessionsAPI is available. The EventEmitter bridges
	// to the StreamBroker so plan_mode_changed events reach the frontend
	// via the same authorised Publish path as all other broker events.
	// The updater is nil-tolerant (Edit works but skips artifact mutation
	// when no artifacts manager is wired — test-chassis path).
	if a.sessionsAPI != nil {
		var planEmitter planmodeview.EventEmitter = &brokerPlanEmitter{broker: a.broker}
		var planUpdater planmodeview.ArtifactUpdater
		if a.artifactsMgr != nil {
			planUpdater = a.artifactsMgr
		}
		a.planmodeAPI = planmodeview.NewAPI(a.sessionsAPI, planEmitter, planUpdater)
	}

	// Eval-capture recorder (eval-harness-replay). Wired when we have a
	// real DataDir; the test-chassis path (c == nil) leaves it nil and
	// Sessions_StartCapture returns ErrEvalNotConfigured.
	if c != nil && c.DataDir() != "" {
		a.evalRecorder = eval.NewRecorder(
			filepath.Join(c.DataDir(), "eval-captures"),
			c.BuildVersion(),
		)
		logging.L().Info("eval.recorder.wired", "data_dir", c.DataDir())
	}

	// Wire Sentry view (sentry-error-monitoring-01KX5R8G WP05).
	if c != nil && c.DataDir() != "" {
		a.sentryAPI = &sentryview.Impl{DataDir: c.DataDir()}
	} else {
		a.sentryAPI = &sentryview.Impl{DataDir: ""}
	}

	// Wire Fleet telemetry consent view (fleet-otel-archival-01NDFSEX11 WP07).
	if c != nil && c.DataDir() != "" {
		// Back the consent tier off the live capability poller (settingsImpl was
		// wired + SetFleetClient'd above, so the poller exists). Without this the
		// consent clamps every level to "none" at tier=free — EffectiveLevel
		// fails closed — so ConsentFull/Aggregate could never activate the OTLP
		// pipeline regardless of the user's real (enterprise) tier. Lazy read so
		// the poller's first refresh (which carries the enrolled tier) is picked
		// up by activation time. (completes the StaticTierReader placeholder)
		tierReader := corefleet.TierReaderFunc(func() string {
			if a.settingsImpl == nil {
				return "free"
			}
			// Poller tier first, enrolled-identity tier as the fallback:
			// see settings.API.FleetOrgTier for why the poller alone left
			// served-mode consent clamped to "none" at enroll time.
			return a.settingsImpl.FleetOrgTier()
		})
		tc, err := corefleet.NewTelemetryConsent(c.DataDir(), tierReader)
		if err != nil {
			logging.L().Warn("fleet.consent.init.failed", "err", err)
			tc, _ = corefleet.NewTelemetryConsent(os.TempDir(), tierReader)
		}

		// Wire the tier→opt-ins pusher (fleet telemetry tier fix): picking a
		// consent tier now writes the per-class opt-in vector it implies
		// (corefleet.TierOptInUpdates) to the fleet store, closing the gap
		// where SetFleetTelemetryConsent only ever persisted the LOCAL tier
		// and LogKindsAdmittedBy's fleet-side opt-in snapshot stayed empty
		// forever. The client accessor is lazy (mirrors tierReader above):
		// settingsImpl.SetFleetClient already ran earlier in this
		// constructor, but reading it through a closure rather than a
		// snapshot means a later re-login/client swap is picked up too.
		optInPusher := corefleet.NewTelemetryOptInPusher(c.DataDir(), func() *corefleet.Client {
			if a.settingsImpl == nil {
				return nil
			}
			return a.settingsImpl.FleetClientForBootstrap()
		})
		fleetImpl := &fleetview.Impl{Consent: tc, OptIns: optInPusher}
		if settingsImpl != nil {
			// A consent change takes effect NOW: opting in activates export
			// for the already-enrolled identity, opting out deactivates it
			// and discards what is queued. Before this, consent was only
			// read once, inside enroll.
			fleetImpl.OnConsentChanged = settingsImpl.ReconcileTelemetry
		}
		a.fleetAPI = fleetImpl
		if settingsImpl != nil {
			// The "next app start" half of the retry contract: fleetEnroll
			// calls Reconcile against this same pusher instance.
			settingsImpl.SetTelemetryOptInPusher(optInPusher)
			// Feed a successful push straight into the OTLP log lane's
			// narrowing snapshot + settings-layer cache, without a redundant
			// GET round trip (AdoptTelemetryOptIns mirrors the tail of
			// refreshTelemetryOptIns).
			optInPusher.SetOnPushed(func(items []corefleet.TelemetryOptInItem) {
				settingsImpl.AdoptTelemetryOptIns(items)
			})
			// Org control (owner rule 2026-12-08): a PUT Fleet answered with
			// ignored_classes did not apply the member's vector, so the
			// pusher re-reads Fleet and the org's state is adopted instead.
			optInPusher.SetOnServerState(func(st corefleet.TelemetryOptInsState) {
				settingsImpl.AdoptTelemetryOptInsState(context.Background(), st)
			})
		}

		// Wire the fleet OTLP export pipeline (harness-fleet-otlp-export-01NTLMEX01).
		//
		// OSS-first boundary (fleet-auth-foundation-01NDFSEX08 WP07): core must
		// not import core/fleet. The concrete pipeline is constructed here in
		// the rpc layer (which is allowed to import core/fleet) and wired into
		// core via the FleetPipeline interface setter before c.Start runs
		// initTelemetry. The rpc layer also holds a typed ref for the Activate
		// call in settings/fleet.go.
		//
		// c.Start() has NOT run yet at this point (it fires in the Wails
		// OnStartup callback). SetFleetPipeline must be called here so
		// initTelemetry (inside c.Start) finds the exporters already registered.
		if !corefleet.Disabled() {
			profile := corefleet.ResolveProfile()
			if profile.Configured() {
				fleetPipeline := corefleet.NewFleetOTLPPipeline(nil)
				// Wire into core via the interface so core stays fleet-free.
				if c != nil {
					c.SetFleetPipeline(fleetPipeline)
				}
				// Wire into settings (Activate hook post-enroll) with the concrete type.
				if settingsImpl != nil {
					// Capture the startup OTel resource eagerly — it is
					// available even before c.Start if initTelemetry has run,
					// but if not yet ready we pass nil and let the pipeline
					// fall back to the base resource at Activate time.
					var otlpRes *resource.Resource
					if tel := c.Telemetry(); tel != nil {
						otlpRes = tel.Resource
					}
					// Pass a lazy accessor for the TracerProvider rather than
					// a direct pointer. c.Telemetry() is called here BEFORE
					// c.Start() / initTelemetry, so the TracerProvider is nil
					// at this point. The function is resolved at Activate time
					// (post-login, post-c.Start) when the real provider exists.
					// (harness-fleet-otlp-export-01NTLMEX01 tp-nil timing fix)
					tpFunc := func() *sdktrace.TracerProvider {
						if tel := c.Telemetry(); tel != nil {
							return tel.TracerProvider
						}
						return nil
					}
					settingsImpl.SetFleetOTLPPipeline(
						fleetPipeline,
						otlpRes,
						tpFunc,
						tc,
					)
					// otlpRes above is nil in production (c.Start has not run
					// yet), which left exported records without service.name /
					// service.version. Resolve it lazily, like the provider.
					settingsImpl.SetFleetTelemetryResourceFunc(func() *resource.Resource {
						if tel := c.Telemetry(); tel != nil {
							return tel.Resource
						}
						return nil
					})
				}
			}
		}
	} else {
		// Test-chassis path: create a consent with a temp dir so the
		// RPC surface is non-nil (callers get "none" and SetLevel is a no-op
		// at tier=free, which is correct for the test chassis).
		tc, _ := corefleet.NewTelemetryConsent(os.TempDir(), corefleet.StaticTierReader{})
		a.fleetAPI = &fleetview.Impl{Consent: tc}
	}

	// Wire Catalog / Sync / CedarPublish views (fleet-share-and-sync-01NDFSEX14).
	// All three degrade gracefully (fleet.ErrFleetDisabled) when the fleet client
	// is a nop or settingsImpl is nil, so the nil-check pattern mirrors Sentry.
	{
		var flCl *corefleet.Client
		var flDataDir string
		if a.settingsImpl != nil {
			flCl = a.settingsImpl.FleetClientForBootstrap()
			flDataDir = dataDir
		}
		flAudit := &fleetAuditEmitter{impl: a.auditImpl}

		// fleet-org-config-inheritance-01NORGX01 WP05 (FR-010): the same
		// bridge instance also backs compositeConfigApplier's
		// fleet.config.applied event — no separate construction needed,
		// this is exactly the interface shape settings.auditEmitter wants
		// (EmitFleetEvent(ctx, kind, payload) error).
		if a.settingsImpl != nil {
			a.settingsImpl.SetAuditEmitter(flAudit)
		}

		// Catalog (WP02)
		var catalogSigner *corefleet.DeviceSigner // kept for SkillDeps wiring below
		if flDataDir != "" {
			signer, signerErr := corefleet.NewDeviceSigner(flDataDir)
			if signerErr != nil {
				logging.L().Warn("fleet.signer.init.failed", "err", signerErr)
				// Still wire with nil signer — Publish will return an error on
				// attempt; List/Install/Installed remain functional.
				a.catalogAPI = catalogview.NewAPI(flCl, nil, flDataDir).WithEmitter(flAudit)
			} else {
				catalogSigner = signer
				a.catalogAPI = catalogview.NewAPI(flCl, signer, flDataDir).WithEmitter(flAudit)
			}
		} else {
			a.catalogAPI = catalogview.NewAPI(nil, nil, "").WithEmitter(flAudit)
		}
		// install-framework-01DOGF0B WP01: kind=skill installed state is
		// read from the skill store (the consumer), not installed/.
		if cv, ok := a.catalogAPI.(*catalogview.API); ok && skillStore != nil {
			cv.WithSkillStore(skillStore)
		}

		// Sync (WP05) — wired with a nil Syncer when fleet is disabled.
		// The Syncer is a lightweight object; we create it unconditionally but
		// its Push/Pull methods short-circuit via ErrFleetDisabled when flCl is nil.
		syncer := corefleet.NewSyncer(flCl)
		// Persist each category's LWW stamp in the Fleet data dir, loaded
		// before anything pulls or pushes, so a restart remembers what this
		// device last agreed with Fleet on. No data dir: in memory only.
		if flDataDir != "" {
			if err := syncer.SetStateStore(corefleet.NewFileSyncStateStore(flDataDir)); err != nil {
				logging.L().Warn("rpc.settings_sync.state_load_failed", "err", err.Error())
			}
		}
		syncPending := &corefleet.SecretPromptQueue{}
		a.syncAPI = syncview.NewAPI(syncer, syncPending)

		// harness-fleet-sync-activation-01NSYNC01 gap #1: register the five
		// sync categories on the Syncer and start the debounced background
		// poll loop. Without this the Syncer foundation was dormant — no
		// categories registered + StartPolling never called. The MCP category
		// shares syncPending so the SyncPanel banner sees MCPs that arrive via
		// pull and still need credentials. registerSyncCategories no-ops when
		// the syncer or store is nil, preserving the offline posture.
		var syncStore settings.SettingsStore
		if a.settingsImpl != nil {
			syncStore = a.settingsImpl.Store()
		}
		// WP07 (fleet-enforcement-truth-01PMZ505): id + Reader + Writer +
		// SecretKeys land together — a Reader without a non-nil SecretKeys
		// set would ship unredacted secret env values off the device (see
		// sync_mcp_registry.go and the redaction guard at
		// core/fleet/sync_mcp.go:137).
		// install-framework-01DOGF0B WP04: recipes a fleet sync pull applies
		// install through the framework like a user install (same consumer
		// check, same capability:installed event) — this is the one
		// production caller of ToolsAPI.InstallRecipe outside the bindings.
		mcpRegistry := newToolsMCPRegistry(frameworkRoutedTools{ToolsAPI: a.toolsAPI, fw: a.installFw})
		mcpSyncCat := corefleet.NewMCPSyncCategory(mcpRegistry, mcpRegistry, func() map[string]bool {
			// Resolved per Collect, not once at boot: a.mcpUserStore accepts
			// recipe imports at runtime, and a boot-time snapshot shipped the
			// tokens of every recipe added after startup.
			return mcpRecipeSecretKeys(mcpUserRecipeSource(a.mcpUserStore))
		}, syncPending)
		a.syncKindRegistry = registerSyncCategories(context.Background(), syncer, syncStore, mcpSyncCat, mergedCat)

		// fleet-generic-sync-framework-01NSYNC02 WP05: register slash_commands
		// as a new user-scoped kind through the same registry — the
		// genericity proof (one SyncKind + one collector/applier, no
		// endpoint or Syncer changes). slashStore is constructed earlier in
		// New() (feature-gated by HARNESS_USER_SLASHCMD) so it may be nil.
		registerSlashCommandsSyncKind(syncer, a.syncKindRegistry, slashStore)

		// fleet-generic-sync-framework-01NSYNC02 WP02: wire the same
		// registry into settingsImpl's fleetState so compositeConfigApplier
		// can dispatch a bundle's org_config keyed section to each entry's
		// registered kind. Safe to call with either registry state — the
		// registry above is never nil (registerSyncCategories always
		// returns a *fleet.KindRegistry, empty or populated).
		if a.settingsImpl != nil {
			a.settingsImpl.SetSyncKindRegistry(a.syncKindRegistry)
		}
		// fleet-generic-sync-framework-01NSYNC02 WP06: wire the same
		// registry into the Sync view so Sync_Status can enrich each row
		// with its declared Scopes and org provenance (FR-007). syncAPI
		// is a *syncview.API concrete type here (constructed a few lines
		// above), not the SyncAPI interface — SetSyncKindRegistry is not
		// part of that interface's contract, only this constructor needs
		// the concrete setter.
		if syncAPI, ok := a.syncAPI.(*syncview.API); ok {
			syncAPI.SetSyncKindRegistry(a.syncKindRegistry)
			// provider-credentials-client-01PCCLI01 A2 / owner ruling H1:
			// uploads wait for the one-time confirmation persisted in
			// Settings.SettingsSyncUploadsConfirmed. Fails closed when
			// syncStore is nil (no store, no upload).
			syncAPI.SetUploadConsent(settingsUploadConsent{store: syncStore})
			// Persist per-category opt-ins and re-apply last launch's
			// choices now: every category (incl. slash_commands) is
			// registered and the upload gate is installed, and the first
			// poll is syncBaseInterval away. RestoreOptIns never uploads,
			// so the gate above still holds for restored categories.
			wireSyncOptIns(syncAPI, syncStore)
		}

		// Connect settings mutations to the Syncer's debounced push so a theme
		// change schedules a push-up (no-op when the category is disabled).
		if a.settingsImpl != nil {
			a.settingsImpl.SetSyncNotifier(func(category string) {
				syncer.NotifyMutation(corefleet.SyncCategory(category))
			})
		}

		// Store for Shutdown teardown (FR-001).
		a.settingsSyncer = syncer

		// CedarPublish (WP07)
		identityFn := func() (string, error) {
			if flDataDir == "" {
				return "", nil
			}
			id, err := corefleet.LoadIdentity(flDataDir)
			if err != nil {
				return "", err
			}
			return id.Email, nil
		}
		a.cedarPublishAPI = cedarview.NewAPI(flCl, identityFn, flAudit)

		// Sites (sites-ui-01NSITE06): capability-gated sites RPC surface.
		// Deploy progress events are published via the existing broker.
		a.sitesAPI = sitesview.New(flCl, flDataDir, brokerPublisher{broker: a.broker})

		// fleet-context-graph-sync-01NDFSEX17: wire the ContextGraphSyncer so
		// Context_Publish / Context_Promote / Context_SyncStatus actually reach
		// fleet. Without this wire the methods short-circuit via ErrFleetDisabled
		// because contextsview.New() is called early (before flCl is resolved)
		// and the syncer is left nil.
		//
		// Gating: a type assertion to *contextsview.API is safe because
		// newContextsAPI always returns *contextsview.API (the interface is only
		// widened for the field type). A nil flCl / isNop client is deliberately
		// allowed — NewContextGraphSyncer handles the nop case via canPull /
		// canPush which return ErrFleetDisabled, preserving the offline posture.
		if impl, ok := a.contextsAPI.(*contextsview.API); ok {
			var caps *corefleet.CapabilityPoller
			if a.settingsImpl != nil {
				caps = a.settingsImpl.CapabilityPoller()
			}
			ctxSyncer := corefleet.NewContextGraphSyncer(flCl, flDataDir, caps).
				WithAuditEmitter(&contextSyncAuditBridge{impl: a.auditImpl})
			impl.WithSyncer(ctxSyncer)
			// Teammates' Curated entries become readable by the model
			// (read_context_file shared=…), framed as data.
			selfDir := flDataDir
			a.sharedCtx.setCurated(ctxSyncer.PulledEntries, func() string {
				if selfDir == "" {
					return ""
				}
				id, err := corefleet.LoadIdentity(selfDir)
				if err != nil {
					return ""
				}
				return id.UserID
			})
			// The enrolled identity supplies the user id (to hide pulled
			// copies of the user's own entries, review F3) and the team id
			// a "team"-layer publish lands in.
			impl.WithSelfIdentityFromDataDir(flDataDir)
			// Where each entry was last shared, so a re-share starts on its
			// current team, not the org root (spec 018 H-1 review).
			impl.WithShareLedgerDir(flDataDir)

			// FR-012: wire the library merger so each successful PullDelta
			// applies team/org entries to the local context library. The
			// closure converts ContextNodeEntry → contexts.FleetEntry here in
			// the rpc layer (the only layer allowed to import both packages).
			// a.contextsLib is set just above from newContextsAPI; may be nil
			// when the chassis booted without a DataDir (test path) — the
			// merger closure nil-guards against that.
			lib := a.contextsLib // captured for the closure below
			ctxSyncer.SetLibraryMerger(func(entries []corefleet.ContextNodeEntry) {
				if lib == nil {
					return
				}
				// Convert fleet.ContextNodeEntry → contexts.FleetEntry (mirror
				// type; avoids importing core/fleet from core/contexts).
				converted := make([]corecontexts.FleetEntry, 0, len(entries))
				for _, e := range entries {
					fe := corecontexts.FleetEntry{
						ID:        e.ID,
						Layer:     e.Layer,
						Kind:      e.Kind,
						Title:     e.Title,
						Body:      e.Body,
						Metadata:  e.Metadata,
						Version:   e.Version,
						DeletedAt: e.DeletedAt,
					}
					converted = append(converted, fe)
				}
				lib.MergeFleetEntries(converted)
			})

			// FR-013: wire the conflict notifier so pull-time conflicts are
			// emitted as broker events that the frontend can surface.
			if lib != nil && a.broker != nil {
				brokerRef := a.broker
				lib.SetConflictNotifier(func(c corecontexts.ContextConflict) {
					brokerRef.emitter.Emit(brokerRef.EmitCtx(), "contexts:pull-conflict", c)
				})
			}

			// harness-fleet-sync-activation-01NSYNC01 gap #2 /
			// context-graph-e2e-01NINTG03 WP02: start the background
			// context-pull loop so f->h team/org read-layer deltas merge into
			// the local pulled cache (surfaced via PulledEntries) without a
			// manual Context_SyncStatus poke. Self-gates on sign-in + team-graph
			// capability; personal stays local.
			// 0 means "use the default 60s cadence" (StartPoller FR-001).
			ctxSyncer.StartPoller(context.Background(), 0)

			// fleet-welcome-01NWEL01 context_synced seam: fire a best-effort
			// PATCH /api/v1/me/onboarding {context_synced:true} once after the
			// first successful context push. The hook is non-blocking (goroutine
			// inside the PATCH call). If the PATCH fails, the error is logged and
			// swallowed — fleet also auto-derives context_synced from context_nodes>0.
			capturedFlCl := flCl // captured for the closure (flCl is block-scoped)
			ctxSyncer.SetFirstPushHook(func() {
				go func() {
					if capturedFlCl == nil || capturedFlCl.IsNop() {
						return
					}
					err := capturedFlCl.PatchOnboardingState(
						context.Background(),
						corefleet.OnboardingStateWire{Schema: 1, ContextSynced: true},
					)
					if err != nil {
						logging.L().Warn("rpc.context_synced.patch_failed", "err", err.Error())
					} else {
						logging.L().Info("rpc.context_synced.patch_ok")
					}
				}()
			})

			// Store for Shutdown teardown (FR-011).
			a.ctxGraphSyncer = ctxSyncer

			logging.L().Info("rpc.context_graph_syncer.wired",
				"fleet_client_nil", flCl == nil,
				"data_dir", flDataDir,
			)
		}

		// unified-context-artifacts-01NCTXU01 / Phase 3: wire the UnitSyncer so
		// the fleet view's promote-as-MR + conflict-resolution RPCs reach fleet
		// and surface pull-time conflicts. Gated like the context syncer: a nil
		// flCl / isNop client degrades to local-only (canSync short-circuits).
		// The units.Manager is fleet-free and was constructed earlier from the
		// storage.DB; the syncer is the fleet-touching half. teamID is sourced
		// from the enrolled identity (empty when signed-out).
		if a.unitsMgr != nil {
			var caps *corefleet.CapabilityPoller
			if a.settingsImpl != nil {
				caps = a.settingsImpl.CapabilityPoller()
			}
			teamID := ""
			if flDataDir != "" {
				if id, idErr := corefleet.LoadIdentity(flDataDir); idErr == nil {
					teamID = id.TeamID
				}
			}
			unitMapper := corefleet.NewUnitMapper(teamID)
			// WP03: fleet lets only org_admin / org_owner push
			// load_policy=always (403 load_policy_requires_admin otherwise);
			// for everyone else the mapper sends on_demand. Read live so a
			// role change after boot takes effect.
			adminDataDir := flDataDir
			// Review F9: roles ABSENT (pre-roles enroll, or no identity) is
			// "unknown", not "non-admin" — such units are held, not downgraded.
			unitMapper.SetRoleCheck(func() (bool, bool) {
				if adminDataDir == "" {
					return false, false
				}
				id, err := corefleet.LoadIdentity(adminDataDir)
				if err != nil || len(id.Roles) == 0 {
					return false, false
				}
				for _, r := range id.Roles {
					if r == "org_admin" || r == "org_owner" {
						return true, true
					}
				}
				return false, true
			})
			unitSyncer := corefleet.NewUnitSyncer(flCl, a.unitsMgr, unitMapper, caps, flDataDir)
			// fleet-session-truth-01DOGF0A FR-6: the poll reports into the
			// shared lane board (FleetSession.sync.unitPoll).
			if a.settingsImpl != nil {
				unitSyncer.SetLanes(a.settingsImpl.FleetSyncLanes())
			}
			// Spec 018 H-2: withdrawn tombstones are per stream. The Unit lane
			// is filtered by ?kind=, so before dropping a unit on one it asks
			// the Curated lane's stream whether that node is still live.
			if a.ctxGraphSyncer != nil {
				unitSyncer.SetServesLive(a.ctxGraphSyncer.ServesLive)
			}
			// Audience labels for the model framing of shared units.
			a.sharedCtx.setUnitLabels(func(ctx context.Context, unitID string) (string, bool, bool) {
				l, ok := unitSyncer.NodeLabels(ctx, unitID)
				return l.Audience, l.Governed, ok && l.Audience != ""
			})
			// Read-down-auto: pull org/team units into the local clone as read
			// layers. Self-gates on sign-in + team-graph capability.
			unitSyncer.StartPoller(context.Background())
			a.unitSyncer = unitSyncer

			// Attach the manager + syncer to the already-wired fleet view Impl so
			// the Phase-3 RPCs (Unit_PromoteAsMergeRequest / Unit_ResolveMerge /
			// Unit_ResolveEnshrine / Unit_ResolveLoadable / Unit_ListConflicts) are
			// live. a.fleetAPI is always a *fleetview.Impl (set above on both the
			// real and test paths).
			if fi, ok := a.fleetAPI.(*fleetview.Impl); ok {
				fi.Units = a.unitsMgr
				fi.Syncer = unitSyncer
			}

			logging.L().Info("rpc.unit_syncer.wired",
				"fleet_client_nil", flCl == nil,
				"data_dir", flDataDir,
			)
		}

		// memory-sync-01MEMSY01 WP07: the learned-memory sync lane. Built
		// whenever there is a real memory store + clock + outbox; it gates
		// itself per cycle on the memory_sync capability AND this device's
		// opt-in, so an un-entitled or un-opted user makes no request.
		a.memorySync = buildMemorySync(a, flCl, flDataDir)
		if a.settingsImpl != nil && a.memorySync != nil {
			a.settingsImpl.SetMemorySync(a.memorySync)
			// Sync waits for the enroll that names the account; don't leave
			// it waiting for the next tick after that.
			a.settingsImpl.OnFleetEnrolled(a.memorySync.Kick)
		}

		// fleet-skills-sync-01NDFSEX18 WP02: wire fleet skill dependencies onto
		// the slashAPI. The capability snapshot is read lazily from the poller at
		// call time via GetCaps so tier changes propagate within one poll
		// interval without restart.
		if slashAPI, ok := a.slashAPI.(*slashview.API); ok && skillStore != nil {
			// Capture a reference to settingsImpl so the GetCaps closure holds
			// the exact API instance used for capability polling.
			settingsRef := a.settingsImpl
			getCaps := func() *corefleet.Capabilities {
				if settingsRef == nil {
					return nil
				}
				p := settingsRef.CapabilityPoller()
				if p == nil {
					return nil
				}
				c := p.Current()
				return &c
			}
			slashAPI.WithSkillDeps(slashview.SkillDeps{
				SkillStore:  skillStore,
				FleetClient: flCl,
				Signer:      catalogSigner,
				GetCaps:     getCaps,
				// fleet-enforcement-truth-01PMZ505 WP10, register C-2
				// (2026-08-19, owner alec): SHIP THE HONESTY CHANGE; the
				// key source is a separate, later decision. This is not
				// a settled "empty means skip" configuration. Design truth
				// (kenaz-fleet owner, 2026-10-05): no per-device / per-org
				// catalog key will exist; mandated skills verify via the
				// pinned config-bundle signature, non-mandated catalog
				// payloads are unsigned today. See
				// docs/unwired-ledger.md's catalog/skill pubkey entry
				// and core/rpc/views/catalog/impl.go's pubKeyBase64 doc.
				// The install-verification key now lives in ONE place:
				// installSignatureVerifier (install_wiring.go), which reads
				// catalogview.API.PubKey per call (install-framework-01DOGF0B
				// WP05) — the former PubKeyBase64: "" placeholder here.
				Emitter: flAudit, // FR-501: wire audit for skill_published/installed/uninstalled
			})
			logging.L().Info("rpc.slashcmd.skill_deps_wired",
				"fleet_client_nil", flCl == nil,
				"signer_nil", catalogSigner == nil,
			)
			// install-framework-01DOGF0B WP05: fleet catalog skills install
			// through the framework — Verify fetches the signed payload, the
			// single verifier checks it, the slashcmd view LiveRegisters the
			// same bytes; installed state is the skill store + slash
			// registry. Slashcmd_SkillInstall / _SkillUninstall route here.
			if err := a.installFw.Register(install.KindSkill,
				capabilitiesview.NewSkillProvider(fleetCatalogSeam{client: flCl}, skillStore, slashAPI, slashAPI)); err != nil {
				logging.L().Error("install.register.failed", "kind", string(install.KindSkill), "err", err)
			}
		}

		// install-framework-01DOGF0B WP05: workflows install through the
		// framework — shipped templates via the wfcatalog Store.Save + cron
		// path (Workflows_CatalogInstall routes here), fleet workflow
		// payloads via WorkflowsAPI.InstallDocument. Installed state is
		// Workflows_List's persisted (user) rows.
		if err := a.installFw.Register(install.KindWorkflow,
			capabilitiesview.NewWorkflowProvider(a.Workflows(), fleetCatalogSeam{client: flCl})); err != nil {
			logging.L().Error("install.register.failed", "kind", string(install.KindWorkflow), "err", err)
		}

		// fleet-context-sync-01NDFSEX15 WP06: wire the E2E-encrypted
		// session/project context continuity backends.
		//
		// Capability gating is done in the fleet layer (SessionSyncer,
		// ProjectSyncer, HandoffHandler all check caps internally). We
		// pass nil caps here so the fleet layer reads the live snapshot
		// at each call — consistent with the pattern above (getCaps closure).
		{
			capsFn := func() *corefleet.Capabilities {
				if a.settingsImpl == nil {
					return nil
				}
				p := a.settingsImpl.CapabilityPoller()
				if p == nil {
					return nil
				}
				c := p.Current()
				return &c
			}
			// Build syncers with nil caps — the syncers call capsFn-provided
			// snapshot at enable-time via the fleet client. For v0.21.0 we
			// pass nil caps directly and let capabilities be checked lazily.
			_ = capsFn // caps are surfaced to the fleet layer via the backends below

			contextSyncAudit := &contextSyncAuditBridge{impl: a.auditImpl}
			sessionSyncer := corefleet.NewSessionSyncer(flCl, contextSyncAudit, nil)
			projectSyncer := corefleet.NewProjectSyncer(flCl, contextSyncAudit, nil)
			handoffHandler := corefleet.NewHandoffHandler(flCl, contextSyncAudit, nil)

			// fleet-session-truth-01DOGF0A FR-6 (dogfood F7): bounded,
			// visible appends. One breaker per process, reporting into the
			// shared lane board; reset when sync is toggled for a session and
			// when a fleet session ends or begins.
			var appendLanes *corefleet.SyncLanes
			if a.settingsImpl != nil {
				appendLanes = a.settingsImpl.FleetSyncLanes()
			}
			appendBreaker := corefleet.NewAppendBreaker(appendLanes)
			if a.settingsImpl != nil {
				// Sign-in / sign-out clears the unsupported-endpoint latch
				// (core/fleet/unsupported_endpoint.go) on the client AND
				// the breaker, so a fleet that has since shipped the
				// session-sync route is re-probed without a restart.
				// Client first: the breaker's reset republishes the lane.
				a.settingsImpl.OnFleetSessionReset(flCl.ResetUnsupportedEndpoints)
				// A new session may be a different org: forget the old
				// session's pause (no unpause fan-out — nothing lifted).
				a.settingsImpl.OnFleetSessionReset(flCl.ResetOrgPause)
				a.settingsImpl.OnFleetSessionReset(appendBreaker.ResetAll)
				// The org pause lifting (kenaz-fleet #206) reopens every
				// session circuit an org_paused refusal held — without a
				// sign-in, toggle or restart.
				a.settingsImpl.OnOrgUnpaused(appendBreaker.ResetOrgPaused)
			}

			a.contextSyncAPI = &contextsyncview.Impl{
				Session: &sessionSyncBackendAdapter{ss: sessionSyncer, breaker: appendBreaker},
				Project: &projectSyncBackendAdapter{ps: projectSyncer},
				Handoff: &handoffBackendAdapter{hh: handoffHandler},
				// device-keys-handoff-01DEVKH01 WP04: Handoff_Share sends
				// the REAL session (unwired-ledger 2026-10-06 item 1).
				SessionEvents: newHandoffSessionLoader(c),
				// device-keys-handoff-01DEVKH01 WP05: accepted handoffs
				// become real local sessions (OQ-2).
				Accepted: newHandoffAcceptStore(chassisSessions(c), flDataDir),
				Recovery: &recoveryBackendAdapter{
					client:  flCl,
					dataDir: flDataDir,
					onNodeRemoved: func() {
						if a.settingsImpl != nil {
							a.settingsImpl.FleetNodeRemoved()
						}
					},
					onKeysChanged: func() {
						if a.settingsImpl != nil {
							a.settingsImpl.FleetDeviceKeysChanged()
						}
					},
				},
				// fleet-enforcement-truth-01PMZ505 WP13 (owner ruling
				// G-7): a.cedarGate() is the SAME process-singleton every
				// other gate site consults (nil-safe — degrades to
				// cedar.AllowAll{} when no engine is wired), so an
				// operator-authored forbid rule against
				// context_sync.session.purge / context_sync.project.purge
				// actually reaches SessionSync_DeleteRemote /
				// ProjectSync_DeleteRemote instead of being silently
				// unconsultable.
				Gate: a.cedarGate(),
			}

			// FR-003 (fleet-context-sync-01NDFSEX15): wire the append hook so
			// every session.Message persisted by the LLM write path is also
			// streamed to the fleet event stream when sync is enabled for the
			// session. The hook is a no-op when sync is disabled (guarded inside
			// SessionSyncer.AppendEvent). We marshal only opaque IDs (message ID
			// + role); no plaintext content crosses this boundary.
			if stack.historyAdapter != nil {
				capturedSyncer := sessionSyncer
				stack.historyAdapter.syncHook = func(ctx context.Context, sessionID string, _ uint64, payload []byte) {
					// The breaker bounds retries, opens the circuit on a
					// permanent answer (404 missing remote context), logs once
					// per transition and surfaces the failure in
					// FleetSession.sync.contextSync — it used to be a WARN per
					// message and nothing else (fleet-session-truth-01DOGF0A).
					_ = appendBreaker.Do(ctx, sessionID, func(ctx context.Context) error {
						return capturedSyncer.AppendEvent(ctx, sessionID, corefleet.SessionEventRecord{
							Seq:   0, // seq 0 signals "append as new tail"; fleet assigns the monotonic seq
							Bytes: payload,
						})
					})
				}
				logging.L().Info("rpc.context_sync.append_hook_wired")
			}

			logging.L().Info("rpc.context_sync.wired",
				"fleet_client_nil", flCl == nil,
			)
		}
	}

	// fleet-audit-archival-01NDFSEX13: construct the real AuditArchiver +
	// AuditRetentionSweeper and replace the stub complianceAPI. Gate on
	// CapAuditLogImmuDB: when the capability is active and the fleet
	// client + data dir are available, the archiver streams local audit
	// events to fleet's immudb backend. When not available the stub
	// (nil archiver, nil sweeper) keeps returning ErrComplianceNotEnabled
	// cleanly.
	{
		var flCl *corefleet.Client
		if a.settingsImpl != nil {
			flCl = a.settingsImpl.FleetClientForBootstrap()
		}
		// capCheck reads the live capability poller so tier changes
		// propagate within one poll interval without restart.
		capCheck := func() bool {
			if a.settingsImpl == nil {
				return false
			}
			p := a.settingsImpl.CapabilityPoller()
			if p == nil {
				return false
			}
			cap := p.Current()
			return cap.Has(corefleet.CapAuditLogImmudb)
		}
		// withheldCheck: the plan includes the archive (audit_ledger_read
		// carries the tier value) but Fleet advertises audit_log_immudb
		// false for this org (legal D173). The panel must not say
		// "upgrade" to an org that already has the plan.
		withheldCheck := func() bool {
			if a.settingsImpl == nil {
				return false
			}
			p := a.settingsImpl.CapabilityPoller()
			if p == nil {
				return false
			}
			cap := p.Current()
			return !cap.Has(corefleet.CapAuditLogImmudb) && cap.Has(corefleet.CapAuditLedgerRead)
		}
		// Construct only when we have a fleet client (non-nop) and a
		// DataDir for cursor persistence. Degrade gracefully when the
		// user is not enrolled or fleet is disabled.
		if dataDir != "" && flCl != nil && !flCl.IsNop() {
			// auditTailBuf is a thread-safe TailReader that receives
			// events from the audit observer pipeline. The archiver
			// reads from this buffer to build batches.
			tailBuf := newAuditTailBuffer()
			a.auditTailBuf = tailBuf

			// DeviceSigner signs each batch with the device ed25519 key
			// (re-use the key from catalog wiring; NewDeviceSigner is
			// idempotent and reads the same key file).
			var archiveSigner corefleet.Signer
			if s, sigErr := corefleet.NewDeviceSigner(dataDir); sigErr != nil {
				logging.L().Warn("fleet.audit_archiver.signer_init_failed", "err", sigErr)
				// Nil signer: archiver will batch and send without a
				// device signature (fleet accepts unsigned for now).
			} else {
				archiveSigner = s
			}

			// AuditArchiver: batches events from tailBuf → fleet endpoint.
			archiver := corefleet.NewAuditArchiver(corefleet.AuditArchiverConfig{
				Client:   flCl,
				DataDir:  dataDir,
				Tail:     tailBuf,
				Signer:   archiveSigner,
				Verifier: &corefleet.BatchChainVerifier{},
				Emitter:  &auditArchiverEmitter{impl: a.auditImpl},
				CapCheck: capCheck,
			})
			a.auditArchiver = archiver
			// A loop that exited because fleet has no audit-append route
			// restarts on the next fleet sign-in / sign-out (review R4).
			if a.settingsImpl != nil {
				a.settingsImpl.OnFleetSessionReset(archiver.ResetUnsupported)
				// The org pause lifting wakes archival out of its backoff.
				a.settingsImpl.OnOrgUnpaused(archiver.ResumeAfterOrgUnpause)
			}

			// AuditRetentionSweeper: runs hourly, deletes ACK'd + aged
			// rows. Backend is now the event-log SQL backend, adapted
			// through settings.NewFleetAuditRetentionBackend (the
			// fleet-boundary conversion — core/event/log must not
			// import core/fleet, check-no-fleet-imports.sh) —
			// audit-that-tells-the-truth-01PMZA10 UNIT-7, AC-015. The
			// no-op path this comment used to describe ("Backend is nil
			// here... SweepOnce returns 0 rows when backend is nil") is
			// unreachable in production wiring as of this unit: it can
			// still occur with auditBackend == nil (dataDir set without
			// a real storage.DB — not a production configuration, but a
			// defensive fallback rather than a panic).
			var fleetRetentionBackend corefleet.AuditRetentionBackend
			if auditBackend != nil {
				fleetRetentionBackend = settings.NewFleetAuditRetentionBackend(auditBackend, dataDir)
			}
			sweeper := corefleet.NewAuditRetentionSweeper(corefleet.AuditRetentionConfig{
				Backend: fleetRetentionBackend,
				Cursor:  archiver.CurrentCursor,
				Emitter: &auditArchiverEmitter{impl: a.auditImpl},
			})
			a.auditSweeper = sweeper

			// Replace the stub with the real compliance view.
			a.complianceAPI = complianceview.NewAPI(archiver, sweeper, capCheck).WithWithheldCheck(withheldCheck)
			logging.L().Info("fleet.audit_archiver.wired",
				"data_dir", dataDir,
				"fleet_client_nil", flCl == nil,
			)
		} else {
			// Keep the nil-guard stub; compliance panel shows "not enabled".
			logging.L().Info("fleet.audit_archiver.skipped",
				"data_dir_empty", dataDir == "",
				"fleet_client_nil", flCl == nil,
				"fleet_client_nop", flCl != nil && flCl.IsNop(),
			)
		}
	}

	// Capability recipe reconciler (sites-mcp-server-01NSITE05 WP04;
	// generalized by connector-lifecycle-truth-01PMZ303 UNIT-12 from a
	// fleet-sites-only reconciler to any recipe declaring
	// RequiredCapability). Enables a recipe when its declared capability
	// appears and disables it when that capability disappears or goes
	// stale (24 h TTL). Wired here because core/rpc already owns the
	// CapabilityPoller and recipes.EnabledRecipes — this avoids
	// core/core.go importing fleet. The recipe source is the same
	// shipped+registry+user merge mergedRecipeCatalog produces, so a
	// user-authored recipe declaring required_capability is honoured
	// too, not just the shipped fleet-sites entry.
	if a.settingsImpl != nil && dataDir != "" {
		if poller := a.settingsImpl.CapabilityPoller(); poller != nil {
			enabled, err := recipes.LoadEnabled(dataDir)
			if err != nil {
				logging.L().Warn("rpc.sites_reconciler.load_enabled_failed", "err", err.Error())
				enabled = &recipes.EnabledRecipes{}
			}
			capabilityRecipeSource := func() []recipes.Recipe {
				return mergedRecipeCatalog(mcpUserRecipeSource(a.mcpUserStore)).List()
			}
			corefleet.NewSitesReconciler(poller, enabled, dataDir, capabilityRecipeSource).Start()
		}
	}

	a.bindings = NewBindings(a)
	if a.settingsImpl != nil {
		a.bindings.SetSettingsStore(a.settingsImpl.Store())
	}

	// Bash allowlist → Cedar migration bootstrap (WP10). Wired only
	// when both a real Core with a DataDir and a settings store are
	// available. The hook is best-effort: errors are logged at warn
	// inside Core.Start and never block boot.
	if c != nil && c.DataDir() != "" && a.settingsImpl != nil && a.settingsImpl.Store() != nil {
		snippetWriter := cedarpolicyview.NewAPIWithDataDir(nil, c.DataDir())
		store := a.settingsImpl.Store()
		pd := a.policyDefault
		c.SetBashMigrationBootstrap(func(ctx context.Context) error {
			// Launch spec L09: a fresh install on the starter policy asks
			// for every shell command, so the historical allowlist (which
			// includes interpreters and build tools) is not seeded. The
			// migration exists for installs that relied on that list.
			if pd.StarterActive() {
				if done, err := store.LoadBashAllowlistMigrated(); err == nil && !done {
					if err := store.SavePermissionsMigrationToastShown(true); err != nil {
						return err
					}
					return store.SaveBashAllowlistMigrated(true)
				}
			}
			return corebash.MigrateBashAllowlist(ctx, snippetWriter, store)
		})
	}

	// Harness-self MCP server (WP04/WP05). Build with real adapters so
	// the onboarding agent can call list_settings, list_providers, etc.
	// The server is held on a.harnessServer, wrapped with real audit
	// emission (AC-009(b)) and registered into a.dispatchPool's
	// in-process transport arm (harness-self-attach-01PMHS01 UNIT-5)
	// below — the ATTACH itself (UNIT-6): a session's tool discovery
	// and dispatch reach it exactly like any stdio/http/sse recipe.
	// Containment (UNIT-4, above — a.toolPermsResolver) is already live
	// by this point in New(), so this attach is not a security
	// regression; see the sequencing rule in plan.md.
	{
		var sessionMgr *session.Manager
		if c != nil {
			sessionMgr = c.SessionManager()
		}
		hManagers := buildHarnessManagers(
			a.llmAPI,
			a.settingsAPI,
			a.sessionsAPI,
			sessionMgr,
			mergedCat,
			a.projectsAPI,
			// model-authored-graphs-01PMGA01 UNIT-7: a.graphAPI is
			// assigned at "a.graphAPI = graphview.New(a.graphMgr)"
			// above (graph manager built early so the chat-migration
			// ChatRunner can share its kernel) — already non-nil by
			// this point in New(), well before this block.
			a.graphAPI,
			a.auditImpl,
			// model-scheduled-jobs-01PMSJ01 WP10: a.scheduledChatAPI is
			// assigned above (search "a.scheduledChatAPI = scheduledchatview.New"),
			// well before this block, so it is already non-nil here
			// whenever the scheduled-chat surface is wired at all.
			a.scheduledChatAPI,
		)
		srv := harnessmcp.RegisterAll(harnessmcp.NewServer(), hManagers)
		srv = harnessmcp.WithAudit(srv, &harnessSelfAuditBridge{impl: a.auditImpl})
		a.harnessServer = &harnessServer{srv: srv}
		logging.L().Info("harness.self.server.ready",
			"tools", len(a.harnessServer.srv.Tools()),
		)
		// The server name MUST stay harnessmcp.ServerName ("harness-self"):
		// the three embedded Cedar policies (UNIT-2) match on
		// context.server_name == "harness-self" (C-008) — a mismatch
		// makes every policy NotApplicable and silently ungates the
		// write tools. Using the constant on both sides (here and in
		// harnessmcp.NewServer, which sets it via toolserver.NewServer)
		// means this can't drift independently; TestHarnessSelfServerName
		// PinsAgainstCedarPolicyText pins it against the actual policy
		// file bytes too.
		if a.dispatchPool != nil {
			// a.harnessServer.Server() — not the srv field directly —
			// so this is genuinely harnessServer.Server()'s first
			// production caller (core/rpc/harness_wiring.go:290 was
			// zero-caller before this unit; model-authored-graphs-
			// 01PMGA01 UNIT-7 was blocked on exactly that).
			hTransport := harnessmcp.NewTransport(a.harnessServer.Server())
			if err := a.dispatchPool.RegisterInProcess(context.Background(), harnessmcp.ServerName, hTransport); err != nil {
				logging.L().Error("harness.self.server.attach_failed", "err", err.Error())
			}
		} else {
			logging.L().Error("harness.self.server.attach_failed", "err", "dispatchPool is nil")
		}
	}

	// Context-bootstrap engine (context-bootstrap-harness-integration).
	// Assembles the fleet-free engine with concrete adapters: the configured
	// LLM (over stack.reg), the MCP pool, the local Context Library, the fleet
	// bootstrap client, the Cedar gate, and the audit ring. When no model is
	// wired (stack.reg == nil) the constructor returns nil and the
	// ContextBootstrap() accessor serves a null impl — the RPC surface stays
	// non-nil and every method degrades gracefully.
	{
		var cbModel bootstrapModelCompleter
		if stack.reg != nil {
			capturedStore := personalForLLM
			cbModel = autotitlewiring.NewLLMCaller(stack.reg,
				autotitlewiring.WithProfileResolver(func(_ context.Context, profileID, modelOverride string) (string, string, bool) {
					if profileID != "" {
						return profileID, modelOverride, true
					}
					if capturedStore != nil {
						if profs, perr := capturedStore.List(); perr == nil && len(profs) > 0 {
							return profs[0].ID, profs[0].Model, true
						}
					}
					return "", "", false
				}),
			)
		}
		var cbFleetCl *corefleet.Client
		var cbCaps *corefleet.CapabilityPoller
		if a.settingsImpl != nil {
			cbFleetCl = a.settingsImpl.FleetClientForBootstrap()
			cbCaps = a.settingsImpl.CapabilityPoller()
		}
		var cbGate cedar.Gate
		if a.promptRegistry != nil {
			// Reuse the same shared Cedar gate every other site uses (WP05
			// hoist) — not a freshly-built one.
			if c != nil && c.DataDir() != "" {
				cbGate = a.cedarGate()
			}
		}
		if cbImpl := newContextBootstrapAPI(contextBootstrapDeps{
			lib:         a.contextsLib,
			pool:        a.stdioPool,
			model:       cbModel,
			broker:      a.broker,
			fleetClient: cbFleetCl,
			caps:        cbCaps,
			cedar:       cbGate,
			audit:       &bootstrapAuditBridge{impl: a.auditImpl},
		}); cbImpl != nil {
			a.contextBootstrapAPI = cbImpl
			fleetBacked := cbFleetCl != nil && !cbFleetCl.IsNop()
			logging.L().Info("rpc.context_bootstrap.wired", "fleet_backed", fleetBacked)
			// Warn when the Cedar gate is nil in a fleet-enabled build: without
			// the Cedar engine the ContextBootstrap_Start binding is default-allow
			// regardless of any policy file the operator may have installed. This
			// is expected in OSS / no-DataDir builds but surprising in fleet builds.
			if cbGate == nil && fleetBacked {
				logging.L().Warn("rpc.context_bootstrap.cedar_gate_nil",
					"reason", "no_cedar_data_dir_or_prompt_registry",
					"effect", "ActionContextBootstrapRun is default-allow",
				)
			}
		}
	}

	// Onboarding view (harness-self-mcp-onboarding-01KQ8TDU WP08).
	// Wired with real providers when a core is available; the zero-value
	// onboardingview.New(onboardingview.Config{}) stub handles the nil
	// chassis path gracefully.
	//
	// fleet-welcome-01NWEL01: wire the live fleet onboarding seams:
	//   - ProgressSyncer: PATCH /api/v1/me/onboarding on each milestone (WP07).
	//   - FleetStateReader: GET /api/v1/me/onboarding on Begin for Path A (WP04).
	// Both adapters are best-effort and graceful-on-disabled; a nil or nop
	// fleet client produces immediate no-ops (ErrFleetDisabled is swallowed).
	{
		firstRunDetector := onboardingFirstRunAdapter{llmAPI: a.llmAPI}
		var sessionStarter onboardingSessionStarterAdapter
		if c != nil {
			sessionStarter.sessionMgr = c.SessionManager()
			sessionStarter.dataDir = dataDir
			// FR-004/C-004: deliver through the attachments-aware sessions
			// view, not session.Manager directly. a.sessionsAPI is fully
			// constructed and wrapped (attachments, title-gen, broker, ...)
			// by this point in New() — see newSessionsAPI above.
			sessionStarter.systemPrompt = a.sessionsAPI
		}

		// Resolve fleet client for onboarding seams. May be nil (OSS build)
		// or a nop client (HARNESS_FLEET_DISABLED=1); both are handled gracefully
		// by the adapter implementations.
		var onboardingFleetCl *corefleet.Client
		if a.settingsImpl != nil {
			onboardingFleetCl = a.settingsImpl.FleetClientForBootstrap()
		}

		a.onboardingAPI = onboardingview.New(onboardingview.Config{
			FirstRun:             firstRunDetector,
			Completion:           onboardingCompletionAdapter{store: settingsStore},
			SessionStarter:       sessionStarter,
			SettingsDial:         onboardingSettingsDialAdapter{store: settingsStore},
			AccountStepAvailable: onboardingAccountStepAdapter{},
			// Signer bridges the account step to the fleet owned-login flow
			// (harness-onboarding-01NHON01 Blocker 3). When fleet is disabled
			// or the settings API is nil, the adapter returns a descriptive
			// error so the FSM surfaces "sign-in unavailable" to the user.
			// EventSkipAccount is unaffected — OSS-standalone invariant holds.
			Signer: onboardingAccountSignerAdapter{settingsAPI: a.settingsAPI},
			// Tester + ProviderStore close finding #107 (P0): before these
			// were wired, the FSM's connection test always used a nil
			// LLMTester (every key "succeeded") and a successfully-tested
			// key was never persisted anywhere. Both adapters delegate to
			// the same live llm view AddProviderForm.vue drives, so
			// onboarding and Settings share one code path.
			Tester:        onboardingLLMTesterAdapter{llmAPI: a.llmAPI},
			ProviderStore: onboardingProviderStoreAdapter{llmAPI: a.llmAPI},
			DataDir:       dataDir,
			// fleet-welcome-01NWEL01 seams (WP04/WP07):
			ProgressSyncer:   &onboardingProgressSyncerAdapter{client: onboardingFleetCl},
			FleetStateReader: &onboardingFleetStateReaderAdapter{client: onboardingFleetCl},
			// WP06 (context-bootstrap): let the onboarding bootstrap step kick a
			// run through the context-bootstrap orchestration API. ContextBootstrap()
			// always returns non-nil (null impl when no engine), so RunBootstrap
			// degrades gracefully on OSS builds.
			BootstrapRunner: onboardingBootstrapRunnerAdapter{api: a.ContextBootstrap()},
		})
		logging.L().Info("onboarding.api.ready",
			"fleet_seams_wired", onboardingFleetCl != nil && !onboardingFleetCl.IsNop(),
		)
	}

	// FR-008 (agent-loop-robustness-parity WP08): record the boot-phase
	// error strings so the frontend's BootHealthBanner can surface them.
	// Called once at the end of api.New when all subsystems have had a
	// chance to log their init errors. Async subsystems (MCP pool, skills
	// BootLoad) are not yet captured here; they update the store when their
	// goroutines complete (future follow-up). Fleet init is synchronous.
	// bootPermsErr (trust-surfaces-that-fire-01PMZ202 WP24 review finding)
	// is synchronous too — captured from stack.staticPermsLoadError above.
	SetBootErrors(bootMCPErr, bootSkillsErr, bootFleetErr, bootPermsErr)

	// Review F4: the config poller starts only now, after every bundle
	// consumer (Cedar engine, MCP catalog, skill refs, mandated workflows,
	// audit emitter, sync-kind registry) has been wired above — its first
	// apply used to race the skill/workflow wiring and read mandated items
	// as unwired.
	if a.settingsImpl != nil {
		a.settingsImpl.MarkConfigConsumersWired()
	}

	return a
}

// newSlashRegistry wires the slash-command registry against the
// session manager (used by /clear), the LLM connector view (used
// by /model), the memory store + embedder (used by /memorize,
// /recall, /forget), the branches API (used by /branch), and the
// workflows API (used by /wf).
// Returns nil when registry construction fails; the view degrades
// to a friendly error response on every Execute.
func newSlashRegistry(c *core.Core, llmAPI llm.LLMConnectorAPI, memStore corememory.Store, embedder corememory.Embedder, memForgets corememory.ForgetRecorder, branchesAPI branchesview.BranchesAPI, workflowsAPI workflowsview.WorkflowsAPI, exposureIdx *secrets.ExposureIndex) *coreslashcmd.Registry {
	deps := coreslashcmd.Deps{}
	if c != nil && c.SessionManager() != nil {
		deps.Sessions = &slashSessionAppender{mgr: c.SessionManager()}
	}
	if llmAPI != nil {
		deps.Providers = &slashProviderLister{inner: llmAPI}
	}
	if memStore != nil && embedder != nil {
		deps.Memory = &slashMemoryGateway{store: memStore, embedder: embedder, forgets: memForgets}
	}
	if branchesAPI != nil {
		deps.Branches = &slashBranchGateway{inner: branchesAPI}
	}
	if workflowsAPI != nil {
		deps.Workflows = &slashWorkflowsGateway{inner: workflowsAPI}
	}
	if exposureIdx != nil {
		deps.Secrets = &slashSecretExposer{idx: exposureIdx}
	}
	registry, err := coreslashcmd.NewRegistry(deps)
	if err != nil {
		logging.L().Warn("slashcmd.registry.construct_failed", "err", err.Error())
		return nil
	}
	return registry
}

// slashSessionAppender adapts session.Manager into the narrow
// SessionAppender contract /clear consumes. Maps the manager's
// AppendMessage shape onto the slashcmd-side AppendSystemMessage
// shape (always role=system, returns the persisted message id).
type slashSessionAppender struct {
	mgr *session.Manager
}

func (a *slashSessionAppender) AppendSystemMessage(ctx context.Context, sessionID, content string) (string, error) {
	if a == nil || a.mgr == nil {
		return "", errors.New("slashcmd: session manager not wired")
	}
	stored, err := a.mgr.AppendMessage(ctx, sessionID, session.Message{
		Role:    session.RoleSystem,
		Content: content,
	})
	if err != nil {
		return "", err
	}
	return stored.ID, nil
}

// slashProviderLister adapts the LLM connector view into the
// ProviderLister contract /model consumes. The translation projects
// the rich llm.Provider shape onto the smaller slashcmd.Provider so
// the slashcmd package never imports the rpc/views/llm package.
type slashProviderLister struct {
	inner llm.LLMConnectorAPI
}

func (a *slashProviderLister) ListProviders(ctx context.Context) ([]coreslashcmd.Provider, error) {
	if a == nil || a.inner == nil {
		return nil, nil
	}
	rows, err := a.inner.ListProviders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]coreslashcmd.Provider, 0, len(rows))
	for _, p := range rows {
		out = append(out, coreslashcmd.Provider{
			ID:           p.ID,
			Name:         p.Name,
			Kind:         p.Kind,
			DefaultModel: p.Model,
			Models:       append([]string(nil), p.Models...),
		})
	}
	return out, nil
}

// slashMemoryGateway adapts core/memory.Store + core/memory.Embedder
// onto the narrow MemoryGateway contract /memorize, /recall, /forget
// consume. The translation owns chunk-id allocation, the pin-after-add
// step (so /memorize chunks survive the prune sweep), and the
// "store reports not found" → ErrMemoryChunkNotFound mapping that
// /forget reads.
type slashMemoryGateway struct {
	store    corememory.Store
	embedder corememory.Embedder
	// forgets: /forget is a user-intent delete — it queues a Fleet memory
	// sync forget when Fleet may know the chunk (memory-sync-01MEMSY01).
	forgets corememory.ForgetRecorder
}

func (g *slashMemoryGateway) Memorize(ctx context.Context, sessionID, text string) (string, error) {
	if g == nil || g.store == nil {
		return "", errors.New("slashcmd: memory store unavailable")
	}
	if g.embedder == nil {
		return "", corememory.ErrEmbedderUnavailable
	}
	if _, ok := g.embedder.(corememory.NoopEmbedder); ok {
		return "", corememory.ErrEmbedderUnavailable
	}
	vecs, err := g.embedder.Embed(ctx, []string{text})
	if err != nil {
		return "", fmt.Errorf("slashcmd: embed: %w", err)
	}
	if len(vecs) == 0 {
		return "", errors.New("slashcmd: embedder returned no vectors")
	}
	id, err := newSlashChunkID()
	if err != nil {
		return "", err
	}
	chunk := corememory.Chunk{
		ID:          id,
		SessionID:   sessionID,
		ScopeKind:   corememory.ScopeKindSession,
		ScopeID:     sessionID,
		Content:     text,
		ContentHash: corememory.HashContent(text),
		Embedding:   vecs[0],
		CreatedAt:   time.Now().UTC(),
		Pinned:      true,
		Source:      "slash:/memorize",
	}
	if err := g.store.Add(ctx, chunk); err != nil {
		return "", err
	}
	// Belt-and-braces: if the store implements PruneCapable, set the
	// pin flag explicitly. The chunk-level Pinned field above already
	// covers the chromem store; this guards against future stores that
	// honor SetPinned but not the chunk field.
	if pruner, ok := g.store.(corememory.PruneCapable); ok {
		_ = pruner.SetPinned(ctx, id, true)
	}
	return id, nil
}

func (g *slashMemoryGateway) Recall(ctx context.Context, sessionID, query string, k int) ([]coreslashcmd.MemoryHit, error) {
	if g == nil || g.store == nil {
		return nil, errors.New("slashcmd: memory store unavailable")
	}
	if g.embedder == nil {
		return nil, corememory.ErrEmbedderUnavailable
	}
	if _, ok := g.embedder.(corememory.NoopEmbedder); ok {
		return nil, corememory.ErrEmbedderUnavailable
	}
	vecs, err := g.embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("slashcmd: embed: %w", err)
	}
	if len(vecs) == 0 {
		return nil, nil
	}
	scopes := []corememory.ScopeFilter{
		{Kind: corememory.ScopeKindGlobal},
	}
	if sessionID != "" {
		scopes = append(scopes, corememory.ScopeFilter{Kind: corememory.ScopeKindSession, ID: sessionID})
	}
	results, err := g.store.Query(ctx, vecs[0], k, scopes...)
	if err != nil {
		return nil, err
	}
	out := make([]coreslashcmd.MemoryHit, 0, len(results))
	for _, r := range results {
		out = append(out, coreslashcmd.MemoryHit{
			ID:      r.Chunk.ID,
			Content: r.Chunk.Content,
			Score:   r.Similarity,
		})
	}
	return out, nil
}

func (g *slashMemoryGateway) Forget(ctx context.Context, id string) error {
	if g == nil || g.store == nil {
		return errors.New("slashcmd: memory store unavailable")
	}
	if err := corememory.RemoveForSync(ctx, g.store, g.forgets, id); err != nil {
		// chromemStore returns a fmt.Errorf("memory: chunk %q not
		// found", id) — match on the substring since the underlying
		// error is not a typed sentinel.
		if strings.Contains(err.Error(), "not found") {
			return coreslashcmd.ErrMemoryChunkNotFound
		}
		return err
	}
	return nil
}

// newSlashChunkID returns a 16-byte hex-encoded random id with the
// "mem-" prefix the rest of the memory subsystem uses. crypto/rand so
// concurrent /memorize calls cannot collide.
func newSlashChunkID() (string, error) {
	b := make([]byte, 16)
	if _, err := cryptorand.Read(b); err != nil {
		return "", fmt.Errorf("slashcmd: random id: %w", err)
	}
	return "mem-" + hex.EncodeToString(b), nil
}

// slashBranchGateway adapts the BranchesAPI onto the narrow BranchGateway
// contract /branch consumes. CreateBranch translates a (sessionID,
// modelID) pair into a CreateBranchOptions with the "exact" preference;
// RecommendModels asks the BranchesAPI for the smaller / larger / same
// triple by calling RecommendModel three times.
type slashBranchGateway struct {
	inner branchesview.BranchesAPI
}

func (g *slashBranchGateway) CreateBranch(ctx context.Context, parentSessionID, modelID string) (coreslashcmd.BranchHandle, error) {
	if g == nil || g.inner == nil {
		return coreslashcmd.BranchHandle{}, errors.New("slashcmd: branches surface unavailable")
	}
	br, err := g.inner.CreateBranch(ctx, branchesview.CreateBranchOptions{
		ParentSessionID: parentSessionID,
		ModelPreference: "exact",
		ExactModelID:    modelID,
	})
	if err != nil {
		return coreslashcmd.BranchHandle{}, err
	}
	return coreslashcmd.BranchHandle{
		BranchID:       br.ID,
		ChildSessionID: br.ChildSessionID,
		ProviderID:     br.ProviderID,
		ModelID:        br.ModelID,
	}, nil
}

func (g *slashBranchGateway) RecommendModels(ctx context.Context, parentSessionID string) (coreslashcmd.BranchRecommendations, error) {
	if g == nil || g.inner == nil {
		return coreslashcmd.BranchRecommendations{}, errors.New("slashcmd: branches surface unavailable")
	}
	pick := func(pref string) coreslashcmd.BranchModel {
		rec, err := g.inner.RecommendModel(ctx, parentSessionID, "", pref)
		if err != nil {
			return coreslashcmd.BranchModel{}
		}
		return coreslashcmd.BranchModel{
			ProviderID: rec.ProviderID,
			ModelID:    rec.ModelID,
			Tier:       rec.Tier,
			Reason:     rec.Reason,
		}
	}
	return coreslashcmd.BranchRecommendations{
		Smaller: pick("smaller"),
		Same:    pick("same"),
		Larger:  pick("larger"),
	}, nil
}

// slashWorkflowsGateway adapts the WorkflowsAPI onto the narrow
// WorkflowsGateway contract /wf consumes. List, Get, and Run project
// the wire shapes down to the slashcmd-local types so the slashcmd
// package never imports the rpc/views/workflows package directly.
type slashWorkflowsGateway struct {
	inner workflowsview.WorkflowsAPI
}

func (g *slashWorkflowsGateway) List(ctx context.Context) ([]coreslashcmd.WorkflowSummary, error) {
	if g == nil || g.inner == nil {
		return nil, errors.New("slashcmd: workflows surface unavailable")
	}
	rows, err := g.inner.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]coreslashcmd.WorkflowSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, coreslashcmd.WorkflowSummary{
			ID:          r.ID,
			Name:        r.Name,
			Description: r.Description,
		})
	}
	return out, nil
}

func (g *slashWorkflowsGateway) Get(ctx context.Context, id string) (coreslashcmd.WorkflowDetail, error) {
	if g == nil || g.inner == nil {
		return coreslashcmd.WorkflowDetail{}, errors.New("slashcmd: workflows surface unavailable")
	}
	wf, err := g.inner.Get(ctx, id)
	if err != nil {
		return coreslashcmd.WorkflowDetail{}, err
	}
	inputs := make([]coreslashcmd.WorkflowInput, 0, len(wf.Inputs))
	for _, inp := range wf.Inputs {
		inputs = append(inputs, coreslashcmd.WorkflowInput{
			Name:     inp.Name,
			Required: inp.Required,
			Default:  inp.Default,
		})
	}
	return coreslashcmd.WorkflowDetail{
		ID:          wf.ID,
		Name:        wf.Name,
		Description: wf.Description,
		Inputs:      inputs,
	}, nil
}

func (g *slashWorkflowsGateway) Run(ctx context.Context, id string, inputs map[string]string, opts coreslashcmd.WorkflowRunOptions) (<-chan coreslashcmd.WorkflowProgressEvent, error) {
	if g == nil || g.inner == nil {
		return nil, errors.New("slashcmd: workflows surface unavailable")
	}
	res, err := g.inner.RunWithOptions(ctx, workflowsview.RunRequest{
		ID:        id,
		Inputs:    inputs,
		Inline:    opts.Inline,
		SessionID: opts.SessionID,
	})
	if err != nil {
		return nil, err
	}
	// Project the synchronous RunResult into a channel so the /wf handler
	// can drain it with the same ranging loop regardless of whether the
	// underlying engine ran synchronously or asynchronously.
	ch := make(chan coreslashcmd.WorkflowProgressEvent, len(res.Steps)+1)
	for _, s := range res.Steps {
		ch <- coreslashcmd.WorkflowProgressEvent{
			RunID:  res.RunID,
			Step:   s.Name,
			Status: s.Status,
			Output: s.Output,
			Err:    s.Err,
		}
	}
	close(ch)
	return ch, nil
}

// slashSecretExposer adapts *secrets.ExposureIndex onto the narrow
// SecretExposer contract /secret consumes.
// (model-secret-references-01KW7M5A WP11)
type slashSecretExposer struct {
	idx *secrets.ExposureIndex
}

func (s *slashSecretExposer) Expose(_ context.Context, locator, description, kind string, plaintext []byte) error {
	if s == nil || s.idx == nil {
		return errors.New("slashcmd: secrets subsystem not wired")
	}
	entry := secrets.ExposedEntry{
		Locator:     locator,
		Description: description,
		Scope:       secrets.ScopeSession,
		KindHint:    secrets.KindHint(kind),
	}
	s.idx.Add(entry, plaintext)
	// Zero the caller's buffer too.
	for i := range plaintext {
		plaintext[i] = 0
	}
	return nil
}

func (s *slashSecretExposer) ListLocators(_ context.Context) ([]string, error) {
	if s == nil || s.idx == nil {
		return nil, nil
	}
	entries := s.idx.List(context.Background(), "")
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Locator)
	}
	return out, nil
}

// newSessionsAPI returns the real Manager-backed SessionsAPI when c
// is non-nil; otherwise a noop stub for callers that pass New(nil)
// (see api_test.go's TestViewAccessorStability).
//
// When attMgr is non-nil the returned impl drives the attachments table
// for SetSystemPrompt, with the session.system_prompt column kept for
// the one-release compat buffer.
//
// artStore + media plumb the artifacts cascade extension (FR-014):
// session-delete reads the artifact list, drops the rows via the
// session FK CASCADE, then refcount-sweeps any orphaned CAS files.
// Both nil falls back to the pre-WP02 cascade (attachments + session
// row, no artifacts cleanup).
//
// mgr is the optional usage manager (token-cost-telemetry-01KQ8TD7).
// nil disables GetUsage — it returns a zeroed aggregate with
// CostSource="unknown" (the noopManager contract).
func newSessionsAPI(c *core.Core, attMgr *coreatt.Manager, artStore coreart.Store, media coreatt.MediaStore, mgr usage.Manager) sessions.SessionsAPI {
	if c == nil {
		return &stubSessions{}
	}
	var base sessions.SessionsAPI
	if attMgr == nil {
		base = sessions.NewManagerAPI(c.SessionManager())
	} else {
		base = sessions.NewManagerAPIWithAttachmentsAndArtifacts(c.SessionManager(), attMgr, artStore, media, c.DataDir())
	}
	return sessions.WithUsageManager(base, mgr)
}

// newProjectsAPI returns the real Manager-backed ProjectsAPI when c is
// non-nil; otherwise a noop stub.
func newProjectsAPI(c *core.Core) projectsview.ProjectsAPI {
	if c == nil {
		return &stubProjects{}
	}
	return projectsview.New(c.ProjectManager(), c.SessionManager())
}

// newMediaStore constructs the core/attachments.MediaStore that owns
// the on-disk CAS at <DataDir>/media/. Returns nil when c is nil or
// storage isn't available. The returned store has the multimodal-io
// AttachmentsRefcountSource pre-registered; the artifacts mission's
// ArtifactsRefcountSource is registered separately by the caller
// after the artifacts store has been constructed.
func newMediaStore(c *core.Core) coreatt.MediaStore {
	if c == nil {
		return nil
	}
	s := c.Storage()
	if s == nil {
		return nil
	}
	media := coreatt.NewSQLMediaStore(s, c.DataDir())
	media.RegisterRefcountSource(coreatt.AttachmentsRefcountSource{DB: s})
	return media
}

// newAttachmentsManager constructs the core/attachments.Manager
// against the supplied (already-constructed) MediaStore. Returns nil
// when either core or media is nil; the rpc surface treats nil as
// "attachments disabled" and the SessionsAPI / LLM stack fall back
// to legacy behaviour.
func newAttachmentsManager(c *core.Core, media coreatt.MediaStore) *coreatt.Manager {
	if c == nil || media == nil {
		return nil
	}
	s := c.Storage()
	if s == nil {
		return nil
	}
	return coreatt.NewManager(
		coreatt.NewSQLStore(s),
		coreatt.WithMediaStore(media),
	)
}

// newAttachmentsAPI returns the real Manager-backed AttachmentsAPI
// when both c and the attachments manager are wired; otherwise a noop
// stub keeps the chassis bootable.
func newAttachmentsAPI(c *core.Core, mgr *coreatt.Manager) attachmentsview.AttachmentsAPI {
	if c == nil || mgr == nil {
		return &stubAttachments{}
	}
	return attachmentsview.New(mgr, &sessionProjectReader{mgr: c.SessionManager()})
}

// newArtifactsStack constructs the artifacts Store + Manager and
// wires the ArtifactsRefcountSource onto the supplied MediaStore so
// the composite refcount sees both attachments AND artifacts before
// any on-disk file is reclaimed. Returns (nil, nil) when core or
// media is nil; the chassis treats that as "artifacts disabled" and
// the rpc surface falls back to the noop sink + stub view.
func newArtifactsStack(c *core.Core, media coreatt.MediaStore) (coreart.Store, *coreart.Manager) {
	if c == nil || media == nil {
		return nil, nil
	}
	s := c.Storage()
	if s == nil {
		return nil, nil
	}
	// artifacts-as-units-01DOGF0C WP04: artifacts live in the units
	// tables (kind='artifact') since migration units/1104 copied them out
	// of the legacy artifacts table (renamed artifacts_legacy by 1104,
	// dropped by units/1105 one release later). The store switch, the
	// refcount registration and the delete observers below are ONE change
	// (spec §2.4/§2.6): switching the store without re-pointing the media
	// refcount would let media GC see zero references and delete every
	// artifact's bytes.
	store := coreart.NewUnitsStore(s,
		coreart.WithSessionProjectReader(&artifactSessionProjectReader{mgr: c.SessionManager()}),
	)
	// Register the artifacts refcount source on the SHARED MediaStore
	// (the same instance the attachments manager already wired the
	// AttachmentsRefcountSource into): the on-disk file is only reclaimed
	// when no attachment AND no artifact unit (head row or version row)
	// references the hash.
	media.RegisterRefcountSource(coreart.ArtifactsRefcountSource{Store: store})
	// units.scope_id has no FK: session and project deletes reach
	// artifact units only through these observers (spec FR-6). Every
	// session delete path — the sessions view funnel, the branch-children
	// cascade — goes through session.Manager.Delete.
	if purger, ok := store.(coreart.ScopePurger); ok {
		if sm := c.SessionManager(); sm != nil {
			sm.AddDeleteObserver(func(ctx context.Context, sessionID string) error {
				purgeArtifactsAfterDelete(ctx, "session", sessionID, purger.PurgeSession, media)
				return nil
			})
		}
		if pm := c.ProjectManager(); pm != nil {
			pm.AddDeleteObserver(func(ctx context.Context, projectID string) error {
				purgeArtifactsAfterDelete(ctx, "project", projectID, purger.PurgeProject, media)
				return nil
			})
		}
	}
	mgr := coreart.NewManager(store, &mediaStorePutAdapter{inner: media},
		coreart.WithSessionReader(&artifactSessionProjectReader{mgr: c.SessionManager()}),
	)
	return store, mgr
}

// purgeArtifactsAfterDelete runs an artifacts ScopePurger after the session
// or project row is ALREADY gone, then releases the media the purged units
// pinned. A failure is logged, not returned (review F10, decision record
// D8): returning it would report "delete failed" for a session/project that
// no longer exists and that the user cannot delete again, and there is no
// retry path. The cost — orphaned artifact units whose scope id names a
// deleted session/project, and their bytes — is recorded in
// docs/unwired-ledger.md (2026-10-04, purge-retry) with an owner.
func purgeArtifactsAfterDelete(ctx context.Context, kind, id string, purge func(context.Context, string) ([]string, error), media coreatt.MediaStore) {
	hashes, err := purge(ctx, id)
	if err != nil {
		logging.L().Warn("rpc.artifacts.purge_failed", "scope", kind, "id", id, "err", err.Error())
		return
	}
	if _, err := coreatt.ReleaseUnreferenced(ctx, media, hashes); err != nil {
		logging.L().Warn("rpc.artifacts.media_release_failed", "scope", kind, "id", id, "err", err.Error())
	}
}

// newArtifactsAPI returns the real Store + Manager-backed
// ArtifactsAPI when wired; otherwise a noop stub keeps the chassis
// bootable.
func newArtifactsAPI(c *core.Core, store coreart.Store, mgr *coreart.Manager, media coreatt.MediaStore) artifactsview.ArtifactsAPI {
	if c == nil || store == nil || mgr == nil || media == nil {
		return &stubArtifacts{}
	}
	return artifactsview.New(artifactsview.Config{
		Store:    store,
		Manager:  mgr,
		Media:    media,
		Messages: &artifactMessageReader{mgr: c.SessionManager()},
		DataDir:  c.DataDir(),
	})
}

// artifactSessionProjectReader adapts session.Manager into the narrow
// SessionProjectReader the artifacts package expects. Empty-string
// projectID means "session has no project"; matches the artifacts
// package's "skip the promote" contract.
type artifactSessionProjectReader struct {
	mgr *session.Manager
}

func (r *artifactSessionProjectReader) SessionProject(ctx context.Context, sessionID string) (string, error) {
	if r == nil || r.mgr == nil {
		return "", nil
	}
	rec, err := r.mgr.Get(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if rec.ProjectID == nil {
		return "", nil
	}
	return *rec.ProjectID, nil
}

// mediaStorePutAdapter projects the wider MediaStore surface onto the
// narrow MediaStorer interface the artifacts manager consumes (Put
// only). Lets the artifacts manager stay decoupled from the on-disk
// + SQL details while sharing the same store instance.
type mediaStorePutAdapter struct {
	inner coreatt.MediaStore
}

func (a *mediaStorePutAdapter) Put(ctx context.Context, b []byte, mediaType, originalName string) (coreatt.MediaArtifact, error) {
	return a.inner.Put(ctx, b, mediaType, originalName)
}

// artifactMessageReader adapts session.Manager to the artifacts view's
// MessageReader. Used by SaveFromMessage to pull the message text by
// (session, message) id.
type artifactMessageReader struct {
	mgr *session.Manager
}

func (r *artifactMessageReader) GetMessage(ctx context.Context, sessionID, messageID string) (artifactsview.Message, error) {
	if r == nil || r.mgr == nil {
		return artifactsview.Message{}, errors.New("rpc: session manager not wired")
	}
	msgs, err := r.mgr.ListMessages(ctx, sessionID)
	if err != nil {
		return artifactsview.Message{}, err
	}
	for _, m := range msgs {
		if m.ID == messageID {
			return artifactsview.Message{
				ID:        m.ID,
				SessionID: m.SessionID,
				Role:      string(m.Role),
				Content:   m.Content,
			}, nil
		}
	}
	return artifactsview.Message{}, fmt.Errorf("rpc: message %q not found in session %q", messageID, sessionID)
}

// sessionProjectReader adapts session.Manager into the small
// SessionProjectReader the attachments view needs.
type sessionProjectReader struct {
	mgr *session.Manager
}

func (r *sessionProjectReader) ProjectID(ctx context.Context, sessionID string) (*string, error) {
	if r == nil || r.mgr == nil {
		return nil, nil
	}
	rec, err := r.mgr.Get(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if rec.ProjectID == nil {
		return nil, nil
	}
	v := *rec.ProjectID
	return &v, nil
}

// mcpUserRecipeSource returns a recipes.SourceFn that reloads store from
// disk on every call and then hands back its snapshot — the same
// per-snapshot freshness contract core/mcp/connectors/catalog.go's
// CatalogWithUserRecipes uses in served mode (C-004). nil store (no real
// DataDir — the rpc.New(nil) test harness path) yields a nil source,
// which recipes.MergedCatalog treats as "contributes zero recipes" and
// never panics on.
//
// This is the single choke point mcp-connector-lifecycle-01PMMC01 WP03
// threads through every mergedRecipeCatalog() consumer plus the chassis
// merged catalog (api.go's mergedCat) — see CLAUDE.md C-003: partial
// wiring across those sites would leave the Tools list, the import
// collision check, and the boot bootstrap disagreeing about what "the
// catalog" contains.
func mcpUserRecipeSource(store *recipes.UserStore) func() []recipes.Recipe {
	if store == nil {
		return nil
	}
	return func() []recipes.Recipe {
		if _, err := store.Load(); err != nil {
			logging.L().Warn("rpc.mcp_user_recipes.load_failed", "err", err.Error())
		}
		return store.Recipes()
	}
}

// importCatalogReader satisfies mcp.MergedCatalogReader by snapshotting
// the same shipped+registry+user merge mergedRecipeCatalog produces. The
// import RPC uses it to drive collision detection: an entry whose id
// already exists in the merged catalog is flagged `collision_warning`.
// userSource is mcpUserRecipeSource(a.mcpUserStore) — reloaded fresh on
// every call, so importing the same id twice in the same process sees
// the first import on the second dry-run (FR-005/AC-005).
type importCatalogReader struct {
	userSource func() []recipes.Recipe
}

func (r importCatalogReader) Recipes() []recipes.Recipe {
	cat := mergedRecipeCatalog(r.userSource)
	if cat == nil {
		return nil
	}
	return cat.List()
}

// mergedRecipeCatalog returns a snapshot *recipes.Catalog containing
// the shipped + curated-registry + user recipes merged in source-tagged
// order. userSource is mcpUserRecipeSource(a.mcpUserStore) in every
// production call site (nil in the rpc.New(nil) test harness path,
// where it contributes zero recipes exactly as before WP03).
//
// The merge happens through the WP05 *recipes.MergedCatalog so the
// id-keyed precedence rules (user > registry > shipped) stay
// centralised.
//
// Callers receive a fresh *recipes.Catalog whose Recipes slice they
// may mutate freely (copy-on-write semantics from MergedCatalog). Note
// that snapshotting into a *recipes.Catalog here is itself a one-shot
// read — callers that need per-request freshness (the Tools view; see
// mcpLiveCatalog below) must call mergedRecipeCatalog fresh on every
// request rather than caching its return value.
func mergedRecipeCatalog(userSource func() []recipes.Recipe) *recipes.Catalog {
	mc := recipes.NewMergedCatalog(
		func() []recipes.Recipe { return recipes.Shipped().List() },
		func() []recipes.Recipe { return recipes.Registry().List() },
		userSource,
	)
	return &recipes.Catalog{Version: 1, Recipes: mc.Recipes()}
}

// mcpLiveCatalog implements tools.CatalogReader by rebuilding the merged
// shipped + registry + user catalog (via mergedRecipeCatalog) on every
// List/Get call, rather than snapshotting once. This is what makes
// Tools_ListRecipes see a paste-config import written moments ago,
// without a process restart (FR-003/AC-003): tools.Config.Catalog is
// set once at newToolsAPI construction time, so if it held a plain
// *recipes.Catalog snapshot instead, no import performed after boot
// would ever become visible short of restarting the app.
type mcpLiveCatalog struct {
	userSource func() []recipes.Recipe
}

func (c mcpLiveCatalog) List() []recipes.Recipe {
	return mergedRecipeCatalog(c.userSource).List()
}

func (c mcpLiveCatalog) Get(id string) (recipes.Recipe, bool) {
	return mergedRecipeCatalog(c.userSource).Get(id)
}

// makeMCPRecipeBootstrap returns a closure suitable for
// Core.SetMCPRecipeBootstrap. The closure walks the persisted enabled-
// recipes list, gates credential access via the Cedar prompt registry
// (mission cedar-credential-policy-01KQ8TDE WP05), resolves env via
// the shared secrets backend, builds ServerSpec values via
// recipe.ToServerSpec, and Opens them onto the pool. Per-recipe
// failures (Cedar deny, missing required env, OS-keychain entry purged
// out-of-band, recipe id no longer in the catalog) log at warn and
// skip — the chat surface stays usable without that recipe's tools
// (FR-030).
//
// promptRegistry may be nil (default-allow; pre-boot posture). When
// wired, a recipe with env keys triggers an interactive credential
// prompt via the CredentialPermissionModal before resolution proceeds.
//
// cedarEngine may be nil. When non-nil, an AllowAlways decision writes
// a persistent .cedar snippet so the grant survives restarts
// (cedar-credential-policy follow-up: AllowAlways mcp_spawn).
func makeMCPRecipeBootstrap(c *core.Core, pool *stdio.Pool, secretsBackend *secrets.MemoryBackend, promptRegistry *cedar.Registry, cedarEngine *cedar.Engine, userSource func() []recipes.Recipe) func(context.Context) error {
	if c == nil || pool == nil || secretsBackend == nil {
		return nil
	}
	return func(ctx context.Context) error {
		dataDir := c.DataDir()
		if dataDir == "" {
			return nil
		}
		enabled, err := recipes.LoadEnabled(dataDir)
		if err != nil {
			return fmt.Errorf("rpc: load enabled recipes: %w", err)
		}
		// Bootstrap consults the merged catalog so a user who has
		// enabled e.g. the curated-registry "github" recipe, or a
		// custom/imported user recipe, finds the entry on boot.
		catalog := mergedRecipeCatalog(userSource)
		entries := enabled.List()
		specs := make([]coremcp.ServerSpec, 0, len(entries))
		for _, entry := range entries {
			recipe, ok := catalog.Get(entry.ID)
			if !ok {
				logging.L().Warn("rpc.mcp_bootstrap.unknown_recipe", "recipe_id", entry.ID)
				continue
			}
			// Allow-list gate (spec 091 FR-004): bootstrap is a load
			// path — a persisted-enabled recipe outside the active
			// allow-list is skipped, not spawned. No-op in host mode
			// with no fleet allow-list (nil filter = unrestricted).
			if !recipes.IsAllowed(entry.ID) {
				logging.L().Warn("rpc.mcp_bootstrap.blocked_by_allowlist", "recipe_id", entry.ID)
				continue
			}
			// Cedar credential gate (WP05): recipes with env keys trigger
			// the mcp_spawn gate. The gate fires best-effort here —
			// promptRegistry nil = default-allow (no engine wired at
			// boot). An explicit deny or user-deny skips the recipe.
			// cedarEngine + dataDir enable AllowAlways persistent grants
			// (cedar-credential-policy follow-up).
			if len(recipe.EnvKeys) > 0 {
				if gateErr := cedar.GateMCPSpawn(ctx, nil, promptRegistry, recipe.ID, dataDir, cedarEngine); gateErr != nil {
					logging.L().Warn("rpc.mcp_bootstrap.credential_gate_denied",
						"recipe_id", recipe.ID, "err", gateErr.Error())
					continue
				}
			}
			resolved, err := recipes.ResolveEnv(ctx, secretsBackend, recipe)
			if err != nil {
				// Most likely cause: the user uninstalled the OS
				// keychain entry out-of-band, so a required env
				// key fails to resolve. Skip + log; the user can
				// re-install the recipe from the Tools panel.
				logging.L().Warn("rpc.mcp_bootstrap.resolve_env_failed",
					"recipe_id", entry.ID, "err", err.Error())
				continue
			}
			specs = append(specs, recipe.ToServerSpec(resolved, entry.Config))
		}
		if len(specs) == 0 {
			return nil
		}
		if err := pool.Open(ctx, specs); err != nil {
			// Pool.Open aggregates per-spec failures; treat the
			// aggregate as non-fatal so a single bad recipe
			// doesn't prevent the others from coming up.
			logging.L().Warn("rpc.mcp_bootstrap.partial_open", "err", err.Error())
		}
		return nil
	}
}

// newToolsAPI constructs the view-scoped Tools surface. The view
// shares the same *stdio.Pool the toolloop dispatches against (so
// install/uninstall is visible to the chat surface immediately) and
// the same in-memory secrets backend the LLM stack uses (so newly-
// staged keychain entries are visible to the next ResolveEnv without
// an OS round-trip).
//
// Returns the stub when c is nil — the test harness path constructs
// rpc.New(nil) and we keep the chassis bootable without crashing on
// the catalog access.
//
// cedarGate is the process-shared Cedar gate (WP05 hoist,
// consent-surfaces-truth-01PMTR01) — a.cedarGate() at this function's
// only call site — rather than a freshly-built engine of this
// function's own, so a policy save + reload reaches recipe-spawn like
// every other gate.
func newToolsAPI(c *core.Core, pool tools.PoolController, secretsBackend *secrets.MemoryBackend, promptReg *cedar.Registry, cedarPolicyAPI cedarpolicyview.CedarPolicyAPI, connectorTokens tools.ConnectorTokenSource, userSource func() []recipes.Recipe, cedarGate cedar.Gate, auditEmitter tools.AuditEmitter) tools.ToolsAPI {
	if c == nil {
		return &stubTools{}
	}
	dataDir := c.DataDir()
	enabled, err := recipes.LoadEnabled(dataDir)
	if err != nil {
		logging.L().Warn("tools.load_enabled_failed", "data_dir", dataDir, "err", err.Error())
		enabled = &recipes.EnabledRecipes{}
	}
	cfg := tools.Config{
		// mcpLiveCatalog (not a bare mergedRecipeCatalog(userSource)
		// snapshot) — see its doc comment: Tools_ListRecipes must see an
		// import performed after this constructor ran, in the same
		// process (FR-003/AC-003).
		Catalog:        mcpLiveCatalog{userSource: userSource},
		Enabled:        enabled,
		Pool:           pool,
		Secrets:        secretsBackend,
		DataDir:        dataDir,
		WorkspaceDir:   c.WorkspaceDir(),
		Audit:          auditEmitter,
		Keychain:       &keychainWriter{backend: secretsBackend},
		Forgetter:      &keychainForgetter{backend: secretsBackend},
		PromptRegistry: promptReg,
		CedarPolicy:    cedarPolicyAPI,
		// Cedar gate for recipe spawn (WP10), read at
		// impl.go's CheckRecipeSpawn call. Omitting it left cfg.Gate
		// nil, which CheckRecipeSpawn short-circuits to allow — so the
		// shipped `mcp-no-npx.cedar` template, whose whole purpose is
		// to forbid spawning npx-based MCP servers, never ran. Found by
		// check-cedar-gate-arguments.sh while wiring the A1/A2 sites.
		// cedarGate is the process-shared engine (WP05 hoist) passed in
		// by the caller, not a private one built here.
		Gate: cedarGate,
		// Served mode only (spec 091 D8): broker-backed OAuth fallback.
		// nil on the desktop path — behaviour unchanged.
		ConnectorTokens: connectorTokens,
	}
	return tools.New(cfg)
}

// trimmerAdapter adapts tools.API.TrimAllowedDir to the
// permissions.RecipeConfigTrimmer interface. Defined here so api.go
// can wire the two packages without creating an import cycle.
type trimmerAdapter struct {
	inner interface {
		TrimAllowedDir(ctx context.Context, recipeID, path string)
	}
}

func (t trimmerAdapter) TrimAllowedDir(ctx context.Context, recipeID, path string) {
	if t.inner != nil {
		t.inner.TrimAllowedDir(ctx, recipeID, path)
	}
}

// keychainForgetter is the deletion counterpart to keychainWriter.
// It pops the locator out of the OS keychain (best-effort — Linux
// installs without libsecret return an error, which we swallow) and
// out of the in-memory secrets backend.
type keychainForgetter struct {
	backend *secrets.MemoryBackend
}

func (f *keychainForgetter) Forget(ctx context.Context, locator string) error {
	if f == nil {
		return nil
	}
	// OS-keychain: best-effort on the deletion path — a missing entry is
	// treated as success by keychainDelete, and other errors are WARN-logged
	// (FR-004) so a failing keychain delete is no longer fully silent.
	// Also clear any legacy-namespace entry so a forgotten secret doesn't
	// linger under the old service name.
	if err := keychainDelete(ctx, keyringService, locator); err != nil {
		slog.WarnContext(ctx, "secret delete: keychain delete failed; entry may persist",
			"locator", locator,
			"error", err.Error(),
		)
	}
	if err := keychainDelete(ctx, legacyKeyringService, locator); err != nil {
		// Legacy namespace: best-effort; log but don't accumulate the error.
		slog.WarnContext(ctx, "secret delete: legacy keychain delete failed",
			"locator", locator,
			"error", err.Error(),
		)
	}
	if f.backend != nil {
		f.backend.ClearEntry(secretsref.RefKeychain, locator)
	}
	return nil
}

// newLLMStack constructs the connector Registry + view-scoped API. It
// is split out of New so the Wails wiring stays declarative.
//
// When core is nil (test path: api_test.go's chassis tests construct
// API{nil}), we still build a working stack — the registry is
// process-local and does not depend on the harness data directory for
// anything other than the personal-providers escape hatch.
//
// The shared broker is supplied by New so all view bridges fan out to
// the same StreamBroker instance.
//
// confirmEachEnabled is read on every loop construction (effectively
// every newLLMStack invocation, which is once at boot). The flag is
// captured into the loop's Config rather than re-read per call — the
// rpc layer's settings binding mutates the FileStore directly, and a
// process restart picks up the new value. This keeps the loop's
// per-Run hot path free of settings-store I/O.
// llmStack bundles the artefacts newLLMStack constructs that the
// outer New func also needs to wire into other views (the tools view
// shares the same *stdio.Pool the toolloop dispatches against, and the
// shared secrets backend is what InstallRecipe writes credentials
// into so the resolver finds them on the next ResolveEnv).
type llmStack struct {
	// sharedCtx serves teammates' Fleet context to the model (the
	// read_context_file "shared" argument and the always-load block);
	// New() binds its units store and Curated syncer. nil on the
	// nil-core chassis.
	sharedCtx *sharedContextSource

	// loadTools is the shared on-demand tool-exposure core; nil on the
	// nil-core chassis. toolServers is its server directory and
	// toolsAudit its late-bound audit sink (see New()).
	loadTools   *loadtools.Service
	toolServers *toolServerDirectory
	toolsAudit  *toolsAuditEmitter

	api     llm.LLMConnectorAPI
	pool    *stdio.Pool
	secrets *secrets.MemoryBackend
	// reg is the LLM registry used by the auto-title generator and any
	// other post-stack consumers that need direct registry access. Held
	// here so New() can wire the TitleGenerator without refactoring
	// newLLMStack's signature.
	reg corellm.Registry
	// builtins is the registry of in-binary tools (websearch, bash)
	// the chassis fills in based on the Settings toggles. Holding it
	// on the stack so the chassis-level wiring path can register and
	// unregister tools as the user toggles them in Settings.
	builtins *toolloop.BuiltinRegistry
	// builtinFilter is the predicate-gated view of builtins the catalog
	// and dispatch read. See API.builtinFilter.
	builtinFilter *toolloop.EnabledFilter
	// bashAvail is where the builtin predicate reads kenaz__bash's on/off
	// from: Settings on desktop, the fleet Cedar policy once New() calls
	// useFleetPolicy (rpc.WithFleetGatedBash). nil on the stub path.
	bashAvail *bashAvailability
	// fsGate is the Cedar filesystem gate registerFSBuiltinTools built.
	// Held so tools registered after newLLMStack returns (the spec-092
	// knowledge-site builder) are bound by the same write policy as
	// kenaz__write_file instead of constructing a second gate.
	fsGate *corefs.Gate
	// starterNet wraps perms with the host starter policy's network leg
	// (L09); New() wires its SetActive to the policy default.
	starterNet *toolloop.StarterNetworkResolver
	// bashStore is the bash tool's per-process output cache. Held so
	// the agent-graph manager (which constructs its read_bash_output
	// adapter against the SAME instance) wires both halves of the
	// FR-057b loop without separate plumbing.
	bashStore *corebash.Store
	// compactionScheduler is the soft-archive sweep scheduler
	// (compaction-strategy-ui-01KQ8TDI WP05 + WP08). Started during
	// boot when HARNESS_COMPACTION != "off"; nil when compaction is
	// disabled at boot. The caller is responsible for invoking
	// Stop() on shutdown so the in-flight sweep returns cleanly.
	compactionScheduler *compaction.SweepScheduler
	// compactionLLM is the LLM-call adapter the compaction engine
	// dispatches summarization through. Held on the stack so the
	// rpc layer can expose its OverheadTotals on the per-session
	// cost surface (FR §2.11). nil when compaction is disabled.
	compactionLLM *compactionwiring.LLMCaller
	// compactionAudit is the in-memory audit ring buffer the rpc
	// layer queries when surfacing recent compaction events to the
	// frontend. nil when compaction is disabled.
	compactionAudit *compactionwiring.AuditEmitter
	// scheduledBudget runs a schedule's context budget through the chat
	// runner's compaction deps; nil when compaction is disabled.
	scheduledBudget *chat.ScheduledBudgetCompactor
	// autotitleLLM is the *autotitlewiring.LLMCaller the chat runner's
	// automatic post-run auto-title trigger uses (chatAutoTitleGen,
	// below). Held on the stack, mirroring compactionLLM immediately
	// above, so New() can copy it onto the API struct and
	// CompactionOverhead() can read its Overhead() tally
	// (model-settings-reach-the-model-01PMZ101 WP07). nil when reg ==
	// nil (no LLM registry wired).
	autotitleLLM *autotitlewiring.LLMCaller
	// chatRunner is the kernel-driven entry point that powers the
	// chat path. Held on the stack so the rpc.New caller can wire a
	// ResumeStarter onto the SessionsAPI
	// (long-turn-resilience-01KR3PRS WP03). nil when graphMgr was
	// unavailable at boot.
	chatRunner *chat.ChatRunner
	// historyAdapter is the shared *sessionHistoryReader constructed
	// inside newLLMStack. Exposed so the context-sync wiring block in
	// New() can attach the FR-003 sessionSyncAppendHook after the
	// fleet SessionSyncer is available (the sync block runs after
	// newLLMStack). Setting historyAdapter.syncHook wires the hook for
	// all llmHistoryWriter instances since they all share this reader.
	historyAdapter *sessionHistoryReader
	// wrappedPool is the BuiltinPool that merges in-binary tools with the
	// MCP pool. Held here so the workflow engine's ToolDispatcher can
	// dispatch tool calls through the same surface as the chat tool loop
	// (mission 01NWFT01, FR-003 — shared Cedar path).
	wrappedPool *toolloop.BuiltinPool
	// toolDiscoverer is the corellm.ToolDiscoverer constructed during
	// newLLMStack. Held so the workflow engine can wire the SAME catalog
	// and permission filter as chat (mission 01NWFT01, FR-002).
	toolDiscoverer corellm.ToolDiscoverer
	// confirmBus is the confirm-each pause registry constructed with a
	// broker publisher (confirm-each-enforcement-01PMAG05 WP02). Held on
	// the stack so api.New can hand the SAME instance to the confirm RPC
	// view — the adapter parks on it, the view resolves against it.
	confirmBus *toolloop.ConfirmBus
	// confirmSessionGrants is the "allow for this session" cache (WP03).
	confirmSessionGrants *toolloop.SessionGrantCache
	// dispatchPool is the transport-routing pool that wraps the stdio
	// pool (and the http/sse sub-pools). It implements both mcp.Pool
	// and tools.PoolController so the tools view and the core MCP seam
	// can route http/sse recipes to the right transport without knowing
	// the transport ahead of time.
	dispatchPool *dispatch.Pool
	// perms is the merged permission resolver (static arm + the
	// harness-self-attach-01PMHS01 UNIT-4 Cedar session-kind arm)
	// constructed during newLLMStack. Held so tests can exercise the
	// EXACT production wire directly (see
	// harness_session_kind_resolver_wiring_test.go) rather than
	// reconstructing an equivalent resolver by hand, which would prove
	// nothing about the actual wiring in New(). toolDiscoverer and
	// wfToolDiscovererAdapter both close over this same value — see
	// AC-006/AC-007's "one resolver reaches both consumers" note.
	perms toolloop.PermissionResolver
	// sessionArm is the session arm merged into perms. Held so New() can
	// bind the scheduled-run allowlist registry into it
	// (model-harness-toolset-01MHTS001 WP02) without widening
	// newLLMStack's signature. nil on the c == nil stub stack; its setter
	// is nil-safe.
	sessionArm *cedarSessionKindResolver
	// confirmDeps is the EXACT chat.ConfirmDeps value buildChatRunner
	// wires into the chat kernel tool adapter (Enabled, SessionGrants,
	// PersistGrants, Headless, HeadlessExplicit, Audit). Held here so
	// New() can hand slashToolDispatcherAdapter (automation-actually-
	// runs-01PMZ404 UNIT-4) the SAME confirm-each collaborators chat
	// uses, rather than reconstructing an equivalent bundle that could
	// quietly drift from the real one — owner ruling G-2 requires the
	// slash-command tool path to take the SAME confirm/Cedar path a
	// chat tool call takes.
	confirmDeps chat.ConfirmDeps
	// staticPermsLoadError is non-empty when <DataDir>/mcp_servers.json
	// existed but failed to parse at boot — the resolver degraded to
	// NewFailSafeStaticResolver (confirm_each for everything) rather
	// than the auto_allow a nil static arm would default to. Held here
	// so New() can fold it into BootHealthReport: the resolver-level
	// fail-safe keeps tool calls from being silently allowed, but the
	// user still needs a surface telling them their configured
	// allow/deny rules are not in force until the file is repaired
	// (trust-surfaces-that-fire-01PMZ202 WP24 review finding).
	staticPermsLoadError string
	// chatAdvisor is laya-advisors-01LAYA001's advisor seam — a
	// *labels.CaptureAdvisor wrapping *advice.HeuristicAdvisor (WP04-08),
	// threaded into buildChatRunner (chat.Config.Advisor) AND copied onto
	// the API struct (New(), below) so the Advice_Respond RPC method
	// (WP07) can drive Dismiss/RecordAction for a chip's accept/dismiss
	// click without re-deriving the same Advisor buildChatRunner already
	// has. nil when reg is nil (the nil-core test chassis).
	chatAdvisor advice.Advisor
	// adviceDeps mirrors chat.Config.AdviceDeps — copied onto the API
	// struct for the same reason as chatAdvisor immediately above:
	// Advice_Respond's "accept" action for branch_now needs the SAME
	// AutoActBranchNow executor fireAdvice's auto-act path uses, so a
	// manual chip-accept and an autonomous auto-act create a branch
	// through the exact same call, never a second implementation.
	adviceDeps *chat.AdviceDeps
	// sidecarMgr / sidecarProbe: laya-advisors-01LAYA001 WP13 — the
	// process's single *mlsidecar.Manager and its demand-driven advisor
	// probe (newSidecarStack). Copied onto the API struct in New().
	sidecarMgr   *mlsidecar.Manager
	sidecarProbe advice.SidecarProbe
	// labelPusher: laya-advisors-01LAYA001 WP14's push lane, held so the
	// sidecar status view can surface LaneStatus() ("label lane paused:
	// contract mismatch") instead of that state living only in a WARN
	// log line. nil when capture has no push source (nil-core chassis).
	labelPusher *mlsidecar.LabelPusher
}

func newLLMStack(
	c *core.Core,
	broker *StreamBroker,
	store personal.Store,
	hooksRunner llm.HookRunner,
	attMgr *coreatt.Manager,
	confirmEachEnabled func() bool,
	artifactSink llm.ArtifactSink,
	artifactSinkConcrete *artifactsview.Sink,
	settingsImpl *settings.API,
	bashStore *corebash.Store,
	artifactsMgr *coreart.Manager,
	graphMgr *graphview.Manager,
	promptRegistry *cedar.Registry,
	usageMgr usage.Manager,
	elicitAPI *elicitview.API,
	slashDispatch *coreslashcmd.Dispatch,
	exposureIdx *secrets.ExposureIndex,
	postureManager coreplanmode.SessionPostureManager,
	// contextsLib is the open Context Library used to register the
	// kenaz__read_context_file built-in. nil is safe; the tool is
	// simply not registered when no library is wired.
	contextsLib *corecontexts.Library,
	// hostProviders are control-plane-supplied provider profiles (the
	// served harness's env-derived profile — see rpc.WithHostProviders).
	// Empty on the desktop path, which is why desktop behaviour is
	// unchanged by construction.
	hostProviders []corellm.ProviderProfile,
	// confirmAudit receives one record per confirm-each decision on
	// every path (confirm-each-enforcement-01PMAG05 WP05 / FR-007). nil
	// silences the trail; the decision itself is unaffected.
	confirmAudit contextaudit.Emitter,
	// structuredAudit receives one record per structured-output call
	// (KindLLMStructuredResponse — structured-output-is-reachable-
	// 01PMZE14 WP06), regardless of validation outcome. nil silences the
	// trail; the call itself is unaffected — audit.MustEmit is nil-safe.
	// A separate parameter from confirmAudit because the two audit a
	// different Kind through a different bridge type (Category label);
	// both wrap the same a.auditImpl at the call site.
	structuredAudit contextaudit.Emitter,
	// cedarEngine is the process-shared Cedar engine (WP05 hoist,
	// consent-surfaces-truth-01PMTR01) — a.cedarEngine at this
	// function's production call site in New(). newLLMStack is the only
	// door to llmregistry.Options.Policy (the registry exposes no
	// setter) AND the source of bashCedarEngine for the builtin bash/fs
	// tool registrations below, so both consumers now read the SAME
	// instance every other gate site does, instead of each building its
	// own. nil is the documented degrade-to-AllowAll / degrade-to-
	// legacy-allowlist path (empty DataDir, the nil-core test chassis,
	// or a boot-time construction failure already logged by
	// buildCedarEngineOrNil).
	cedarEngine *cedar.Engine,
	// taskReg is the process's background-task registry
	// (subagent-control-and-background-tasks-01PMZB11 UNIT-3/UNIT-4),
	// constructed early in New() (before this function is called) so
	// RecoverOrphansWithPIDCheck can run before any new task registers.
	// nil on the nil-core test chassis, same degrade every other
	// optional dependency in this function follows.
	taskReg *coretasks.Registry,
	// mcpHTTPPoolOptions overrides the HTTP MCP sub-pool's construction
	// options (ping cadence, ticker factory). nil in production — see
	// options.mcpHTTPPoolOptions's doc comment (PR #336 review MUST
	// FIX 3 test seam).
	mcpHTTPPoolOptions *mcphttp.PoolOptions,
	// blockedSink and originResolve wire the fs gate's RecordingPrompter
	// (model-scheduled-jobs-01PMSJ01 WP06, FR-004): every PromptDeny the
	// gate resolves — interactive or an unattended scheduled run's
	// immediate deny — is persisted as a durable blocked_permission_
	// requests row + audit record instead of vanishing silently.
	// blockedSink nil-tolerant (RecordingPrompter itself degrades a nil
	// Sink to "record nothing"); originResolve nil resolves every
	// denial to origin="interactive" (ScheduledRunOriginRegistry.Resolve's
	// own fail-safe default).
	blockedSink corefs.BlockedRequestSink,
	originResolve corefs.OriginResolver,
	// mlProducer is a.mlProducer (ml-producer-01MLPRD01 WP03): its turn
	// observer joins chat.Config.TurnUsage and its bash env provider sets
	// the KENAZ_ACTOR / KENAZ_SESSION markers. nil-safe.
	mlProducer *mlProducerWiring,
) llmStack {
	// Share ONE secrets backend between the credref resolver (which
	// reads keys when streaming) and the keychain writer (which stages
	// keys when the user submits AddProvider). Without this sharing,
	// AddProvider would write into a backend the resolver can't see.
	secretsBackend := secrets.NewMemoryBackend()
	// Same storage.DB every other session-table writer in this file
	// uses (see the `db` derivation at api.go's New(), ~:1382); nil on
	// the nil-core test chassis. Threaded into llmregistry.Options.Cache
	// below (review finding B3) so capabilities.DefaultCache can select
	// the SQLite-backed provider_capabilities cache when
	// HARNESS_LLM_CAPABILITY_CACHE=sqlite is set.
	var db storage.DB
	if c != nil {
		db = c.Storage()
	}
	// Wire the Cedar LLM policy guard into the registry pipeline with
	// the real policy engine. The pipeline shape (profile →
	// CapabilityGate → PolicyGuard → CredentialResolver) is unchanged;
	// the guard is consulted by registry.go as step 3 on every
	// generation, and llmguard.Allow evaluates Action::"model_select".
	//
	// llmregistry.Options.Policy is the only door — the registry
	// exposes no policy setter — so this must be the real gate at
	// construction. cedarEngine degrades to AllowAll only when there is
	// no DataDir (nil-core test chassis) or construction failed — same
	// contract buildCedarGate always had, now sourced from the shared
	// instance instead of a private one (WP05 hoist).
	var cedarLLMGate cedar.Gate = cedar.AllowAll{}
	if cedarEngine != nil {
		cedarLLMGate = cedarEngine
	}
	cedarGuard := cedar.NewLLMPolicyGuard(cedarLLMGate)
	// Cost reducer (model-settings-reach-the-model-01PMZ101 WP05 / FR-004).
	// Without this, registry/audited_stream.go's `else if resp.Cost.Currency
	// == ""` guard falls to Indeterminate for every adapter except
	// OpenRouter (which populates Cost itself off its own wire), and the
	// `derived` arm of the usage hook below (api.go ~:5601) is unreachable.
	// A table-load failure is a reporting-quality concern, not a boot gate —
	// log and continue with Cost unset, matching the fallback precedent a
	// few lines below for registry construction itself.
	// Cost reducer (model-settings-reach-the-model-01PMZ101 WP05 / FR-004).
	// Without this, registry/audited_stream.go's `else if resp.Cost.Currency
	// == ""` guard falls to Indeterminate for every adapter except
	// OpenRouter (which populates Cost itself off its own wire), and the
	// `derived` arm of the usage hook below (api.go ~:5601) is unreachable.
	// A table-load failure is a reporting-quality concern, not a boot gate —
	// log and continue with Cost unset, matching the fallback precedent a
	// few lines below for registry construction itself.
	var costReducer llmregistry.CostReducer
	if tab, terr := cost.LoadDefault(); terr != nil {
		logging.L().Warn("llm.cost_table.load_failed",
			"err", terr.Error())
	} else {
		costReducer = cost.New(tab)
	}
	// Capability probe cache (model-settings-reach-the-model-01PMZ101
	// WP14 / FR-017, review finding B3). Without this, every production
	// registry.New call site passed no Cache:, so DefaultCache(nil) at
	// registry.go:98-104 could never select the SQLite path even with
	// HARNESS_LLM_CAPABILITY_CACHE=sqlite set. That structural blocker
	// was fixed here; a SEPARATE gap survived it (2026-08-25 unwired-
	// sweep finding, recorded in wp_pi_persistence_integrity_z101_
	// unit9_test.go): nothing in this repo ever SET
	// HARNESS_LLM_CAPABILITY_CACHE=sqlite, so DefaultCache's own default
	// (unset -> MemoryCache, unconditionally) still left the
	// provider_capabilities table (migration sessions/0329, shipped in
	// v0.63.0) permanently empty in every shipped binary regardless of
	// this call site passing a real `db`. CORRECTED (WP12 finding,
	// 2026-09-15): capabilities.DefaultCache's own default now prefers
	// SQLiteCache whenever db != nil — see that function's doc comment.
	// Passing `db` here (rather than leaving Cache unset) is still what
	// makes the persistent path reachable at all; the nil-core test
	// chassis passes db == nil and still gets a safe MemoryCache.
	// Audit: structured-output-is-reachable-01PMZE14 WP06. structuredAudit
	// is a Shape-1 bridge (acpAuditBridge, already used for
	// KindMCPHealthChanged and several other kinds — see this
	// function's parameter doc) constructed at the New() call site,
	// where a.auditImpl is in scope; newLLMStack itself is a free
	// function with no `a` receiver. It forwards
	// KindLLMStructuredResponse into a.auditImpl, which, as of
	// audit-that-tells-the-truth-01PMZA10 UNIT-4, write-throughs to a
	// real sqlite-backed event-log store whenever a real storage.DB is
	// available (see the auditOpts/WithStore block above newLLMStack's
	// other construction). This is a *different* audit path from the
	// toolloop AuditEmitter TODO a few hundred lines below (:5541) —
	// that one is about pre/post tool-use hooks and stays unwired; this
	// one is the LLM registry's own structured-output outcome audit and
	// has nothing to do with hooks.
	reg, err := llmregistry.New(llmregistry.Options{
		Resolver: credref.New(secretsBackend).WithFleetPrincipal(corefleet.CredentialPrincipal),
		Policy:   cedarGuard,
		Cost:     costReducer,
		Cache:    llmcap.DefaultCache(db),
		Audit:    structuredAudit,
	})
	if err != nil {
		// Fall back to the stub on a registry construction failure so
		// the chassis still boots. The error path is exercised only by
		// catalog-load failures, which should never happen in
		// production builds.
		return llmStack{api: &stubLLM{}, secrets: secretsBackend}
	}
	// Compile-time witness: *llmregistry.Registry satisfies the local
	// Registry interface used by the view impl.
	var _ corellm.Registry = (*llmregistry.Registry)(nil)

	credResolver := credref.New(secretsBackend).WithFleetPrincipal(corefleet.CredentialPrincipal)
	historyAdapter := newSessionHistoryReader(c)
	// WP02 — wire the global static resolver against
	// <DataDir>/mcp_servers.json. A missing file soft-fails to
	// auto_allow (the file is opt-in — "never configured" and "no
	// rules apply" are the same state). A malformed file is a
	// different case: SetStaticRule (this PR) is the first writer
	// that can ever put a real deny/confirm_each rule in this file,
	// so a corrupt read here now means "the user's configured policy
	// silently stopped applying," not "nothing was ever configured."
	// Leaving staticPerms nil would let NewMergedResolver's nil-static
	// normalization (an empty, always-auto_allow resolver) stand in
	// for it — see the review finding on trust-surfaces-that-fire-
	// 01PMZ202 WP24: a corrupted file made resolve(github, exec) go
	// from {deny, "shell exec disabled"} to {auto_allow, ""} with only
	// a log line. Fail-shut instead: degrade to confirm_each (asks the
	// user rather than silently allowing) and surface it on
	// staticPermsLoadErr so New() can populate BootHealthReport —
	// logging alone is not a surface the user ever sees.
	var staticPerms toolloop.PermissionResolver
	var staticPermsLoadErr string
	if c != nil && c.DataDir() != "" {
		sp, permErr := toolloop.NewStaticResolverFromDataDir(c.DataDir())
		if permErr != nil {
			logging.L().Warn("toolloop.permissions.static_load_failed",
				"data_dir", c.DataDir(), "err", permErr.Error())
			staticPermsLoadErr = permErr.Error()
			staticPerms = toolloop.NewFailSafeStaticResolver(
				"mcp_servers.json failed to load (" + permErr.Error() + "); tool calls require confirmation until it is repaired")
		} else {
			staticPerms = sp
		}
	}

	// harness-self-attach-01PMHS01 UNIT-4 — THE CONTAINMENT. Owner
	// ruling B-2 assigns per-run tool containment to this wire; B-3
	// removes the human review moment for model-created schedules,
	// making this the ONLY boundary between a model-chosen prompt
	// running unattended and the full tool catalogue (spec.md §6.1).
	// The register's bar: "must be correct, not merely present."
	//
	// The previous code built `perms` only inside
	// `if c != nil && c.DataDir() != ""` — an empty DataDir, or the
	// permErr branch just above, left `perms` nil. A nil perms is not
	// a restrictive resolver, it is NO resolver:
	// discoverer_adapter.go's `if d.perms != nil` guard lists
	// everything, and chatPermsAdapter.Resolve returns "auto_allow"
	// when its inner resolver is nil. Every existing and proposed
	// listing test passed in that state; AC-015 pins it shut.
	//
	// The session arm is built UNCONDITIONALLY, below, before either
	// branch above runs — it does not depend on DataDir, only on a
	// session store and the shared Cedar engine. A static-load failure
	// (the permErr branch above) now yields
	// NewMergedResolver(failSafeConfirmEach, sessionArm) — never a
	// bare nil perms, and never a bare nil static arm either (that nil
	// would itself normalize to auto_allow inside NewMergedResolver;
	// see NewFailSafeStaticResolver's doc comment in perms.go).
	var sessionMgr *session.Manager
	if c != nil {
		sessionMgr = c.SessionManager()
	}
	// newCedarSessionKindResolver never returns nil and never errors —
	// it degrades its OWN Resolve to deny-all (not auto_allow) when it
	// cannot actually evaluate anything (no session store, no Cedar
	// engine: buildCedarEngineOrNil returns nil for an empty DataDir or
	// a construction failure). That is rule 3 of this unit made
	// concrete: "if the session arm itself cannot be constructed... fail
	// the boot loudly or install a deny-all session arm. Never fall
	// back to the static resolver alone, and never to nil." An inert
	// (auto_allow, no-match) degrade here would let a nil/failed static
	// arm's own auto_allow default govern everything — reproducing the
	// exact "could not determine the allowlist" hole B-3 says must not
	// run, just one level down. See harness_session_kind_resolver.go's
	// Resolve for where this posture is implemented.
	sessionArm := newCedarSessionKindResolver(sessionMgr, cedarEngine)
	// harness-self-attach-01PMHS01 UNIT-7 completion (AC-008, finishing
	// pass 2026-09-12): IsHarnessSelfMCPDisabled was wired to
	// OnboardingAPI.State()'s read-only display field (the SettingsView.vue
	// banner) but nothing on the attach/dispatch/listing path ever
	// consulted it — flipping the persisted value changed the UI banner
	// and changed nothing else; a direct harness_read_get_status call
	// still succeeded and the tool still listed. Fold the check into the
	// resolver that already governs every harness-self tool's
	// reachability (C-004) and visibility (C-003), so the switch works
	// with no restart and gains no second enforcement point to drift out
	// of sync with the first. onboardingSettingsDialAdapter already reads
	// the real store live per call; reuse it rather than inventing a
	// second reader.
	if settingsImpl != nil {
		sessionArm.SetKillSwitch(onboardingSettingsDialAdapter{store: settingsImpl.Store()})
	}
	// Launch spec L09: the host starter policy's network leg. Inert until
	// New() installs the policy default (stack.starterNet.SetActive), and
	// never installed in served mode.
	perms := toolloop.NewMergedResolver(staticPerms, sessionArm)
	starterNet := toolloop.NewStarterNetworkResolver(perms)
	perms = starterNet
	// WP03 — pre/post-tool-use hooks and audit emission. core/hooks
	// only exposes pre_send / post_send for chat-pipeline events;
	// there is no pre_tool_use / post_tool_use surface there yet, so
	// the toolloop falls back to its built-in noopHookRunner. A real
	// runner lands when core/hooks grows the tool-use lifecycle (see
	// kitty-specs/mcp-tool-execution-01KQ3JCS/spec.md FR-003).
	//
	// TODO(audit): wire a real AuditEmitter once the rpc layer
	// materializes a process-wide event.Emitter (core/event.NewEmitter
	// + redact.Pipeline). Until then audit emission is silenced and
	// the privacy-CI guard is "no emitter, no leak".
	// confirmEachEnabled is Settings.ConfirmEachEnabled()'s reader. It
	// spent the whole v1-alpha line as `_ = confirmEachEnabled` under a
	// comment explaining that the confirm-each modal flow had been
	// retired — a settings toggle the user could flip that governed
	// nothing. confirm-each-enforcement-01PMAG05 WP02 gives it its Go
	// consumer: it rides into the chat runner on chat.ConfirmDeps.Enabled
	// and decides whether the prompt is offered at all (FR-006).
	// Threaded down to the confirm wiring below.
	// Stdio MCP pool — empty at boot. Persisted recipes are spawned
	// onto this pool from core.Core.Start (so they're up before the
	// chat surface accepts a turn), and the tools view's
	// InstallRecipe / UninstallRecipe paths use the same pool's
	// OpenOne / CloseOne for dynamic add/remove.
	dataDir := ""
	if c != nil {
		dataDir = c.DataDir()
	}
	mcpPool := stdio.NewPool(stdio.PoolOptions{
		Sampler: stdio.LLMSamplingHandler(reg, func() (string, string) {
			// v1: no active-provider selector wired yet — sampling
			// callbacks land on whichever profile resolves first via
			// the registry's Stream contract. The user-trust mission
			// owns the explicit selector knob.
			return "", ""
		}),
		Roots:  stdio.DefaultRoots(mcpRootsDir(c, dataDir), nil),
		Broker: &poolEventPublisher{broker: broker},
		Logger: nil, // defaults to slog.Default
		// AutoRestartEnabled (connector-lifecycle-truth-01PMZ303 UNIT-9):
		// read live from Settings on every ping-failure trip decision,
		// mirroring confirmEachEnabled's pattern a few lines above. Before
		// this, Settings.MCPAutoRestart had a full RPC round trip and no
		// reader anywhere under core/mcp/ — the toggle governed nothing.
		AutoRestartEnabled: func() bool {
			if settingsImpl == nil || settingsImpl.Store() == nil {
				return true
			}
			v, err := settingsImpl.Store().LoadMCPAutoRestart()
			if err != nil {
				return true
			}
			return v
		},
	})
	// Remote (http/sse) transport sub-pools. The DispatchPool wraps all
	// three so the tools view and the core MCP seam route recipes to the
	// correct transport based on ServerSpec.Transport without the caller
	// knowing which pool is active.
	httpPoolOptions := mcphttp.PoolOptions{
		Logger: nil, // defaults to slog.Default
	}
	if mcpHTTPPoolOptions != nil {
		// Test-only override (PR #336 review MUST FIX 3) — production
		// never passes a non-nil value here, so httpPoolOptions above
		// (and its 30s DefaultPingPeriod fallback) is what every real
		// chassis builds.
		httpPoolOptions = *mcpHTTPPoolOptions
	}
	httpPool := mcphttp.NewPool(httpPoolOptions)
	ssePool := mcpsse.NewPool(mcpsse.PoolOptions{
		Logger: nil, // defaults to slog.Default
	})
	dispatchPool := dispatch.New(dispatch.Options{
		Stdio: mcpPool,
		HTTP:  httpPool,
		SSE:   ssePool,
		// InProcess wires the fourth transport arm
		// (harness-self-attach-01PMHS01 UNIT-5). New() registers the
		// harness-self server into it once both this pool AND the
		// server exist (New's harnessServer construction block, which
		// runs after a.dispatchPool = stack.dispatchPool below).
		InProcess: dispatch.NewInProcessSubPool(),
	})
	// Built-in tools registry. The chassis registers websearch + bash
	// here when Settings toggles are ON. The BuiltinPool merges them
	// into the pool's tool catalog AND dispatches to them without
	// going through MCP. Gating is done via an EnabledFilter composed
	// from the Settings store so a toggle takes effect on the next
	// chat turn without a process restart.
	//
	// The wrapped pool is what the chat runner adapts onto the kernel's
	// ToolRegistry seam (chat-migration cutover); the kernel ToolNode
	// dispatches against the same surface the legacy toolloop did.
	builtinRegistry := toolloop.NewBuiltinRegistry()
	var settingsStore settings.SettingsStore
	if settingsImpl != nil {
		settingsStore = settingsImpl.Store()
	}
	// Cedar engine for the bash gate (WP03), now the process-shared
	// instance (WP05 hoist) rather than one built fresh per-stack — a
	// policy save + reload must reach the bash gate exactly like every
	// other one. The prompt registry is the process-singleton
	// constructed in api.New() (with a broker dispatcher) and threaded
	// in here so every gate emits on the same topics the permissions
	// view reads from. Both are nil-tolerant: when nil the bash tool
	// falls back to the legacy allowlist gate so the test harness path
	// (New(nil)) keeps working.
	bashCedarEngine := cedarEngine
	// A default resolution budget of DefaultBudget (50) per locator per session.
	// A nil exposureIdx safely skips list_secrets registration.
	var secretsBudget *credstoreRefs.Budget
	if exposureIdx != nil {
		secretsBudget = credstoreRefs.NewBudget(credstoreRefs.DefaultBudget)
	}
	// trust-surfaces-that-fire-01PMZ202 WP19: the same exposureIdx +
	// secretsBudget the kenaz__list_secrets registration above uses,
	// reshaped for chat.Config.SecretLookup/SecretBudget below. Both
	// guards assign only when non-nil so the interface fields stay a
	// TRUE nil — not a non-nil interface wrapping a nil
	// *secrets.ExposureIndex / *cedar.Engine — mirroring the
	// cedarLLMGate guard a few lines above in this same function.
	// secretsBudget is already a bare *refs.Budget (no interface, no
	// typed-nil trap) and is passed straight through.
	var secretLookup credstoreRefs.SecretLookup
	if exposureIdx != nil {
		secretLookup = exposureIdx
	}
	var secretGate cedar.Gate
	if bashCedarEngine != nil {
		secretGate = bashCedarEngine
	}
	registerBuiltinTools(c, builtinRegistry, bashStore, artifactsMgr, settingsStore, bashCedarEngine, promptRegistry, elicitAPI, slashDispatch, exposureIdx, secretsBudget, postureManager, taskReg, mlProducer)
	// builtin-filesystem-tools-01KR3N4P: register the read/write family of
	// in-process filesystem tools. Gated behind per-family settings dials
	// (FSReadEnabled / FSWriteEnabled) so the Tools panel toggles take effect
	// on the next chat turn. Uses the same Cedar engine as the bash tool.
	var fsWorkspaceDir func() string
	if c != nil {
		fsWorkspaceDir = c.WorkspaceDir
	}
	fsGate := registerFSBuiltinTools(builtinRegistry, bashCedarEngine, settingsStore, promptRegistry, dataDir, fsWorkspaceDir, blockedSink, originResolve)
	// unified-context-artifacts-01NCTXU01: register the read_context_file
	// built-in so the agent can read on-demand files from attached context
	// modules. Requires both the contexts library AND an attachment manager;
	// nil-safe: if either is absent the tool is simply not registered.
	// sharedCtx serves teammates' Fleet context on demand (the tool's
	// "shared" argument) and the always-load block (attachment resolvers
	// below). Its sources are bound later in New() (units store, Curated
	// syncer); sign-in is the settings view's FleetSignedIn.
	sharedCtx := &sharedContextSource{}
	if settingsImpl != nil {
		sharedCtx.signedIn = func(ctx context.Context) bool {
			ok, err := settingsImpl.FleetSignedIn(ctx)
			return err == nil && ok
		}
	}
	if attMgr != nil && contextsLib != nil {
		modSrc := &moduleSourceAdapter{
			mgr:    attMgr,
			reader: &sessionProjectReader{mgr: c.SessionManager()},
		}
		registerReadContextFileTool(builtinRegistry, contextsLib, modSrc, sharedCtx)
	}
	// bashAvail starts on the desktop source (Settings.BashEnabled); New()
	// switches it to fleet Cedar policy when rpc.WithFleetGatedBash is set
	// (the served/workbench entry points).
	bashAvail := &bashAvailability{}
	builtinFilter := toolloop.NewEnabledFilter(builtinRegistry, builtinEnabledPredicateFor(settingsImpl, bashAvail))
	// wrappedPool merges the dispatch pool (all transports) with the
	// builtin tool registry. The dispatch pool routes Call/Tools across
	// stdio, http, and sse sub-pools transparently.
	wrappedPool := toolloop.NewBuiltinPool(&mcpPoolAdapter{inner: dispatchPool}, builtinFilter)
	var attResolver llm.AttachmentsResolver
	if attMgr != nil {
		attResolver = &attachmentsResolverAdapter{
			mgr:    attMgr,
			reader: &sessionProjectReader{mgr: c.SessionManager()},
			shared: sharedCtx,
		}
	}
	// chatAttResolver is the same bridge, shaped for the chat package's
	// own AttachmentsResolver (first-run-onboarding-01PMOB01 WP02) —
	// core/rpc/views/agentgraph/chat does not import core/rpc/views/llm,
	// so it gets its own narrow adapter over the identical attMgr/reader
	// pair rather than reusing attResolver's type.
	var chatAttResolver chat.AttachmentsResolver
	if attMgr != nil {
		chatAttResolver = &chatAttachmentsResolverAdapter{
			mgr:    attMgr,
			reader: &sessionProjectReader{mgr: c.SessionManager()},
			shared: sharedCtx,
		}
	}
	// Tool discovery wiring — the discoverer projects the same MCP
	// pool the toolloop dispatches against onto each GenerationRequest's
	// Tools field, namespaced as "<server>__<tool>" so the toolloop can
	// split the response back into a (server, tool) pair at dispatch.
	// Without this, the model never sees any tools and the loop is
	// dead code from the user's perspective.
	//
	// The discoverer also threads the built-in tool registry through
	// (gated by the same Settings filter as the dispatch path), so the
	// model SEES kenaz__web_search / kenaz__bash in its tool catalog
	// when those Settings toggles are ON.
	toolDiscoverer := llm.NewMCPToolDiscovererWithBuiltins(dispatchPool, perms, builtinFilter)

	// On-demand tool exposure (tool-context-budget-01TCBUD01): one load
	// core shared by the chat runner's request builder (which sends hot,
	// pinned and activated tools in full and summarises the rest in
	// kenaz__load_tools' description), the kenaz__load_tools built-in,
	// Sessions_LoadTools and the exposure write guard. nil on the
	// nil-core chassis, which then sends the whole catalog.
	var projectMgr *projects.Manager
	if c != nil {
		projectMgr = c.ProjectManager()
	}
	toolsAudit := &toolsAuditEmitter{}
	loadToolsSvc, toolServers := buildLoadToolsService(settingsImpl, sessionMgr, projectMgr, toolDiscoverer, dispatchPool, toolsAudit)
	var chatExposure chat.ToolExposure
	if loadToolsSvc != nil {
		chatExposure = loadToolsSvc
		registerLoadToolsTool(builtinRegistry, loadToolsSvc)
	}

	// chat-migration cutover (this mission, WP-A): construct the kernel-
	// driven ChatRunner and hand it to the LLM impl via Config.ChatRunner.
	// When the runner is wired the LLM view's StartStream forwards every
	// chat turn into the kernel's chat_default graph; the legacy toolloop
	// pump path is unreachable in production once this lands. The
	// toolloop construction above stays intact only because tests still
	// reference it; WP-C deletes the loop wholesale.
	// Compaction wiring (mission compaction-strategy-ui-01KQ8TDI WP08).
	// Constructs the engine + sweep scheduler when:
	//   - HARNESS_COMPACTION != "off" (env-flag opt-out).
	//   - The session manager is wired (need session.Store for the
	//     MessageStore + SweepStore adapters).
	//
	// Failure paths degrade gracefully: a missing session store leaves
	// compactionDeps nil and the chat runner falls through without the
	// pre-send hook (the existing chat path stays intact). Engine
	// construction errors log at warn and produce nil too.
	compactionDeps, sweepScheduler, compactionLLM, compactionAudit := buildCompactionWiring(c, reg, settingsImpl)
	if sweepScheduler != nil {
		// Start the sweep loop in a background goroutine. Errors are
		// swallowed by the loop; the optional onSweep callback inside
		// the scheduler logs failures.
		sweepScheduler.Start(context.Background())
	}

	var sessionMgrForUsage *session.Manager
	if c != nil {
		sessionMgrForUsage = c.SessionManager()
	}

	// Build the autotitle generator for the chat runner's post-run trigger.
	// Uses the same registry + profile resolver pattern as the sessions API.
	var chatAutoTitleGen chat.AutoTitleGenerator
	// autotitleLLMCaller is the same *autotitlewiring.LLMCaller assigned
	// to chatAutoTitleGen below, hoisted out of the if-block (which is
	// its own scope) so it can be returned on llmStack and eventually
	// read by CompactionOverhead() (model-settings-reach-the-model-
	// 01PMZ101 WP07).
	var autotitleLLMCaller *autotitlewiring.LLMCaller
	if reg != nil {
		capturedStore := store
		llmCaller := autotitlewiring.NewLLMCaller(reg,
			autotitlewiring.WithProfileResolver(func(_ context.Context, profileID, modelOverride string) (string, string, bool) {
				if profileID != "" {
					return profileID, modelOverride, true
				}
				if capturedStore != nil {
					profs, perr := capturedStore.List()
					if perr == nil && len(profs) > 0 {
						return profs[0].ID, profs[0].Model, true
					}
				}
				return "", "", false
			}),
		)
		chatAutoTitleGen = autotitle.New(llmCaller)
		autotitleLLMCaller = llmCaller
	}

	// Build the risk-rating LLM caller for risk-rated-autonomy-01PMRA01.
	// Model selection now resolves through risk.ResolveRaterModel's
	// three-rung ladder (owner ruling 3, 2026-09-15) instead of the
	// profiles[0].Model shortcut this originally shipped with in WP05.
	// That shortcut was a real defect, not a stopgap detail: profiles[0]
	// is whatever the user configured as their CHAT model — commonly a
	// large reasoning model — not a small fast rating model, and the
	// benchmark of record (task #109, 234 calls / 9 models, vendored at
	// core/policy/risk/data/rater_benchmark.json) measured exactly that
	// class of model (the "aion-2.0" reasoning control) at a 7.6s
	// median latency and only 38.5% reliability inside the rater's 5s
	// timeout budget — i.e. it silently degraded most ratings into
	// timeouts. The new Settings.RiskRaterModel field lets an operator
	// pick explicitly (rung a: risk.RungExplicitSetting); absent that, a
	// per-provider small-model default is tried (rung b:
	// risk.RungProviderDefault — e.g. openrouter ->
	// qwen/qwen-2.5-7b-instruct); absent THAT, any available model on
	// any configured profile is the last resort (rung c:
	// risk.RungAnyAvailable, the historical fallback) so the rater
	// always constructs. ResolveRaterModel logs which rung decided with
	// distinct slog fields on every call — see its doc comment. nil reg
	// (no registry wired — the nil-core test chassis) leaves
	// chatRiskRater nil, which leaves rung 0's layer-3 branch at the
	// WP02/WP03 stub via kernelToolAdapter's own nil-rater guard.
	var chatRiskRater risk.RiskRater
	if reg != nil {
		capturedRaterStore := store
		chatRiskRater = risk.NewLLMRater(reg, func(_ context.Context) (string, string, bool) {
			if capturedRaterStore == nil {
				return "", "", false
			}
			profs, perr := capturedRaterStore.List()
			if perr != nil {
				profs = nil
			}
			// B11: the served host provider is a candidate too — a
			// workbench's personal store is empty by construction.
			if settingsImpl != nil {
				if hp := settingsImpl.SessionProvider(); hp != nil {
					profs = append(profs, *hp)
				}
			}
			if len(profs) == 0 {
				return "", "", false
			}
			var setting risk.RaterModelSetting
			if settingsImpl != nil {
				// Effective slot: org > settings > host > derived (B11).
				if e, ok := settingsImpl.ResolveModelSlot(harnessmodels.SlotRiskRater); ok {
					setting = risk.RaterModelSetting{ProviderID: e.ProviderID, ModelID: e.ModelID}
				}
			}
			profileID, model, _, ok := risk.ResolveRaterModel(setting, profs)
			return profileID, model, ok
		})
	}

	// Build the production Advisor for laya-advisors-01LAYA001. WP01-03
	// shipped the seam with ZERO advice kinds registered; WP04-06
	// (tasks.md's DESIGN-LOCKED REVISION) register the v1 trio —
	// branch_now, compact_now, escalate_model — each in its own
	// core/advice/kinds/* package, blank/named-imported above for their
	// init()-time advice.MustRegister call. Per owner ruling 2026-09-29
	// (spec §2e-0, "no LLMs"), the production backend is
	// advice.HeuristicAdvisor (heuristic.go) — pure Go arithmetic, zero
	// model calls — NOT an LLM-backed advisor (the dormant LLMAdvisor test
	// double was deleted in WP15 once SidecarAdvisor's fake covered its
	// AC-02 fault matrix). WP15 layers advice.SidecarAdvisor OVER that
	// HeuristicAdvisor below; the heuristic stays the always-available
	// fallback. chatAdvisor.Recommend
	// still has no call site anywhere in a live chat turn — WP07 wires
	// that; this WP only makes Recommend produce a real answer once
	// something calls it.
	//
	// What IS real today, and what Settings.AdvisorModel's
	// knobcoverage.Register citation (settings_knob_coverage.go) points
	// at: resolveAdvisorModelOnBoot below is a genuine, unconditionally-
	// executed call site (once per newLLMStack invocation, i.e. once per
	// process boot in every served/desktop build with reg != nil) that
	// reads the live Settings.AdvisorModel value and the live provider
	// profile list and feeds both into advice.ResolveAdvisorModel. This
	// ladder is NOT consulted by HeuristicAdvisor (rung R1 predates any
	// model resolution — see RungHeuristic's doc comment) but stays live
	// for a future laya/LLM backend (design §5.4 Phase B/C) and keeps
	// Settings.AdvisorModel's reader real independent of that. This is
	// deliberately NOT a decorative read: ResolveAdvisorModel's rung
	// switch is a real branch, and its outcome is a real, observable slog
	// line ("advice.model_resolve") distinct per rung.
	var chatAdvisor advice.Advisor
	// Hoisted out of the block below so the llmStack literal at the end of
	// newLLMStack can carry them (laya-advisors-01LAYA001 WP13).
	var stackSidecarMgr *mlsidecar.Manager
	var stackSidecarProbe advice.SidecarProbe
	var stackLabelPusher *mlsidecar.LabelPusher
	if reg != nil {
		capturedAdvisorStore := store
		// sidecarMgr / sidecarProbe: laya-advisors-01LAYA001 WP13 — the real
		// *mlsidecar.Manager (install root <DataDir>/ml, the ~/.kenaz
		// per-env family) and its DEMAND-DRIVEN probe. Nothing here spawns
		// or dials at construction: lazy start on first advisor demand stays
		// the law (a demand — sidecarProbe.Healthy() called by an advisor —
		// schedules one throttled background Manager.Ensure, and only when
		// an engine is installed). nil on the nil-core chassis (no data dir);
		// newSidecarStack returns a NIL interface then, never a typed nil.
		//
		// sidecarBootProbe is the same Manager as a CACHE-ONLY probe, for the
		// boot-time resolve below: app boot must never be a lazy-start
		// trigger, and Manager.Healthy() reads only the cached Status.
		var sidecarMgr *mlsidecar.Manager
		var sidecarProbe advice.SidecarProbe
		if c != nil {
			sidecarMgr, sidecarProbe = newSidecarStack(c.DataDir(), c.BuildVersion(), sidecarRetentionReader(mlProducer, settingsImpl))
		}
		var sidecarBootProbe advice.SidecarProbe
		if sidecarMgr != nil {
			sidecarBootProbe = sidecarMgr
		}
		stackSidecarMgr, stackSidecarProbe = sidecarMgr, sidecarProbe
		loadAdvisorProfiles := func() []corellm.ProviderProfile {
			var profs []corellm.ProviderProfile
			if capturedAdvisorStore != nil {
				if ps, perr := capturedAdvisorStore.List(); perr == nil {
					profs = ps
				}
			}
			// B11: include the served host provider.
			if settingsImpl != nil {
				if hp := settingsImpl.SessionProvider(); hp != nil {
					profs = append(profs, *hp)
				}
			}
			return profs
		}
		loadAdvisorSetting := func() advice.AdvisorModelSetting {
			var setting advice.AdvisorModelSetting
			if settingsImpl != nil {
				// Effective slot: org > settings > host > derived (B11).
				if e, ok := settingsImpl.ResolveModelSlot(harnessmodels.SlotAdvisor); ok {
					setting = advice.AdvisorModelSetting{ProviderID: e.ProviderID, ModelID: e.ModelID}
				}
			}
			return setting
		}

		heuristicAdvisor := advice.NewHeuristicAdvisor()
		heuristicAdvisor.RegisterHeuristic(advicebranchnow.KindID, advicebranchnow.Heuristic)
		heuristicAdvisor.RegisterHeuristic(advicecompactnow.KindID, advicecompactnow.Heuristic)
		heuristicAdvisor.RegisterHeuristic(adviceescalatemodel.KindID, adviceescalatemodel.Heuristic)

		// Per-kind independent disable (spec AC-02) — a REAL branch, not
		// a registry-level toggle: Settings.AdviceBranchNowDisabled /
		// AdviceCompactNowDisabled / AdviceEscalateModelDisabled each
		// gate exactly one kind's HeuristicAdvisor.Recommend, read fresh
		// on every call (mirrors every other *_knob_coverage.go citation
		// in this function's own closures: LoadAll() per call, never
		// cached at construction time, so a Settings change takes effect
		// on the very next Recommend with no restart).
		branchNowGate := advice.KindGate(func() bool {
			if settingsImpl == nil || settingsImpl.Store() == nil {
				return true
			}
			s, serr := settingsImpl.Store().LoadAll()
			if serr != nil {
				return true
			}
			return !s.AdviceBranchNowDisabled
		})
		compactNowGate := advice.KindGate(func() bool {
			if settingsImpl == nil || settingsImpl.Store() == nil {
				return true
			}
			s, serr := settingsImpl.Store().LoadAll()
			if serr != nil {
				return true
			}
			return !s.AdviceCompactNowDisabled
		})
		escalateModelGate := advice.KindGate(func() bool {
			if settingsImpl == nil || settingsImpl.Store() == nil {
				return true
			}
			s, serr := settingsImpl.Store().LoadAll()
			if serr != nil {
				return true
			}
			return !s.AdviceEscalateModelDisabled
		})
		heuristicAdvisor.SetKindGate(advicebranchnow.KindID, branchNowGate)
		heuristicAdvisor.SetKindGate(advicecompactnow.KindID, compactNowGate)
		heuristicAdvisor.SetKindGate(adviceescalatemodel.KindID, escalateModelGate)

		// laya-advisors-01LAYA001 WP15: SidecarAdvisor is the OUTER
		// production advisor — Sidecar -> (per-call fallback) ->
		// Heuristic, with CaptureAdvisor wrapped around the whole stack
		// below so engine-served and heuristic-served recommendations
		// alike land their honest Model/Rung in advice_labels (the
		// flip-back measurement depends on it). A kind routes to the local
		// ML engine only while the sidecar probe is healthy AND
		// /v1/contracts lists the kind as available; every other case — and
		// every engine fault, timeout, malformed answer, or typed
		// kind_not_served refusal — falls through to heuristicAdvisor for
		// that one call, never sticky. The same three per-kind Settings
		// gates guard this layer, so a kind the user disabled is never
		// sent to the engine either.
		//
		// (The 2026-09-30 "DATED NIL" that stood here is RESOLVED: WP13
		// landed — newSidecarStack above constructs the real
		// *mlsidecar.Manager + demand-driven probe when a data dir exists,
		// so this layer genuinely routes to the local engine once one is
		// installed and /v1/contracts serves the kind.)
		sidecarAdvisor := advice.NewSidecarAdvisor(
			mlsidecar.AdviceEngine{Client: sidecarDialClient(sidecarMgr)},
			sidecarProbe, heuristicAdvisor)
		sidecarAdvisor.SetKindGate(advicebranchnow.KindID, branchNowGate)
		sidecarAdvisor.SetKindGate(advicecompactnow.KindID, compactNowGate)
		sidecarAdvisor.SetKindGate(adviceescalatemodel.KindID, escalateModelGate)

		// laya-advisors-01LAYA001 WP08: wrap the production HeuristicAdvisor
		// in the label-capture bridge so every Recommend outcome (including
		// below-75 and decision=false rows the WP07 chip never shows) and
		// every user action (accept/dismiss/auto-act) lands an
		// advice_labels row. captureStore is nil when `db` has no
		// structural SQL() *sql.DB (nil-core test chassis, or a storage.DB
		// backend that isn't sqlite) — NewCaptureAdvisor degrades to
		// "capture never writes" in that case (its Recommend/Dismiss guard
		// on c.store == nil), matching every other optional collaborator
		// in this function.
		var captureStore advicelabels.Store
		if db != nil {
			type sqlHandle interface{ SQL() *sql.DB }
			if h, ok := db.(sqlHandle); ok {
				if rawDB := h.SQL(); rawDB != nil {
					captureStore = advicelabels.NewSQLStore(rawDB)
				}
			}
		}
		labelCaptureEnabled := func() bool {
			if settingsImpl == nil || settingsImpl.Store() == nil {
				return true
			}
			s, serr := settingsImpl.Store().LoadAll()
			if serr != nil {
				return true
			}
			return !s.AdviceLabelCaptureDisabled
		}

		// laya-advisors-01LAYA001 WP14: the label push lane. Every label
		// write (a captured Recommend row, a recorded accept/dismiss/auto-
		// act) nudges a coalesced background drain of advice_labels to the
		// sidecar's POST /v1/labels/{kind}, cursor-acked and resumable.
		// Loopback-only (sidecarDialClient — the per-env loopback lane
		// port recorded in engine.port, owner ruling A5.2 — re-checked
		// on every push) — same machine, not egress, so no consent gate;
		// gated on the SAME capture toggle as the capture itself (capture
		// off => zero store calls, zero HTTP calls) and on the sidecar
		// being healthy (the WP13 DemandProbe above — Healthy() reads the
		// Manager's cached state and never spawns from the push path). The
		// pusher's source is the same *sql.DB-backed store as capture;
		// nil (nil-core chassis) means there is nothing to push.
		var captureOpts []advicelabels.CaptureAdvisorOption
		if pushSource, ok := captureStore.(advicelabels.PushSource); ok {
			labelPusher := &mlsidecar.LabelPusher{
				Client:  sidecarDialClient(sidecarMgr),
				Source:  pushSource,
				Enabled: labelCaptureEnabled,
				Healthy: func() bool { return sidecarProbe != nil && sidecarProbe.Healthy() },
				// Rows captured under a superseded prompt_version (e.g.
				// escalate_model v1, before its catalog rewrite) are kept
				// locally but never pushed — the engine's contract only
				// describes the current feature vector.
				CurrentPromptVersion: func(kind string) (string, bool) {
					k, ok := advice.Get(kind)
					return k.PromptVersion, ok
				},
			}
			captureOpts = append(captureOpts, advicelabels.WithAfterWrite(labelPusher.Nudge))
			stackLabelPusher = labelPusher
		}
		chatAdvisor = advicelabels.NewCaptureAdvisor(sidecarAdvisor, captureStore, labelCaptureEnabled, captureOpts...)

		// Boot-time resolve-and-log: executes once per newLLMStack call
		// (every process boot with reg != nil), independent of whether any
		// LLM provider profile is configured (rung 2 no longer scans
		// profiles — WP12 amendment) and independent of which backend
		// serves the kinds (HeuristicAdvisor does not consult the ladder;
		// see RungHeuristic). This is what keeps Settings.AdvisorModel's
		// reader real today, ahead of the Phase-B laya backend.
		_, _, bootRung, bootUnbenchmarked, bootOK := advice.ResolveAdvisorModel(loadAdvisorSetting(), loadAdvisorProfiles(), sidecarBootProbe)
		logging.L().Info("advice.laya_ladder.boot_resolve",
			"rung", string(bootRung),
			"unbenchmarked", bootUnbenchmarked,
			"resolved", bootOK)

	}

	// system-prompt-layers WP03 / spec 089: the workspace line renders the
	// core's RESOLVED agent workspace — the granted /workspace mount in a
	// workbench, <DataDir>/agent-workspace otherwise — plus an honest note
	// saying which it is. Nil core (test chassis) yields an empty path and
	// the environment layer falls back to a generic sandboxed-workspace note.
	chatWorkspaceDir := ""
	chatWorkspaceNote := ""
	if c != nil && dataDir != "" {
		chatWorkspaceDir = c.WorkspaceDir()
		chatWorkspaceNote = c.Workspace().Note()
	}
	// ── confirm-each wiring (confirm-each-enforcement-01PMAG05) ──────
	//
	// The pause seam shipped in WP01 with a documented payload contract
	// and zero production call sites: nothing constructed a bus, so
	// every confirm_each verdict in a shipped build hit the "no
	// confirmation channel is attached" branch. This is where it gets a
	// channel.
	//
	// The publisher fans each parked call onto the broker's
	// "tool:confirm-pending" topic — the same broker the permission
	// modals and the elicitation dialog already ride, so the served
	// transport forwards it for free.
	//
	// The bus is held on the API so the confirm RPC view resolves
	// against the SAME registry the tool adapter parks on.
	confirmPublisher := func(req toolloop.ConfirmRequest) {
		if broker == nil {
			return
		}
		broker.Publish(toolloop.TopicToolConfirmPending, req)
	}
	confirmBus := toolloop.NewConfirmBus(confirmPublisher)
	confirmSessionGrants := toolloop.NewSessionGrantCache()
	confirmHeadless, headlessRecognised, headlessRaw := toolloop.HeadlessConfirmPolicyFromEnv()
	if !headlessRecognised {
		// Fell back to deny. Say so: an operator who typed "Allow " or
		// "true" deserves to learn that from a log line rather than from
		// a run that denies every tool.
		logging.L().Warn("toolloop.confirm.headless_policy_unrecognised",
			"env", toolloop.EnvConfirmEachHeadless,
			"value", headlessRaw,
			"applied", string(confirmHeadless))
	}
	var confirmPersist toolloop.PersistentGrantStore
	if dataDir != "" {
		confirmPersist = &cedarToolGrantStore{dataDir: dataDir, engine: bashCedarEngine}
	}
	// HeadlessExplicit: a recognised, non-empty env value is the
	// operator declaring the deployment headless. Without this leg the
	// headless policy is unreachable in every shipped binary — the bus
	// below always gets a broker publisher, so HasChannel() is always
	// true and a served deployment with no UI would park confirm_each
	// calls forever while HARNESS_CONFIRM_EACH_HEADLESS silently did
	// nothing (adversarial review 2026-08-13). An unrecognised value
	// (typo) deliberately does NOT count as a declaration: it keeps
	// prompt-first behaviour and is already warned about above.
	headlessExplicit := headlessRecognised && strings.TrimSpace(headlessRaw) != ""
	confirmDeps := chat.ConfirmDeps{
		Enabled:          confirmEachEnabled,
		SessionGrants:    confirmSessionGrants,
		PersistGrants:    confirmPersist,
		Headless:         confirmHeadless,
		HeadlessExplicit: headlessExplicit,
		Audit:            confirmAudit,
	}

	// autonomy-knobs-live-01PMAG02 WP01: resolve the three-layer autonomy
	// chain (global → project → session) per session so every knob the
	// chat path consumes (WP01 maxIterations, WP03 tokenCeilingPerTurn,
	// WP05 destructiveActionPosture, WP06 recapStyle) is actually fed by
	// autonomy.Resolve instead of reading the always-zero-value
	// ResolvedKnobs{} chat.Config.AutonomyKnobs defaulted to before this
	// closure existed (chat.Config.AutonomyKnobs was never assigned in
	// production).
	//
	// The global layer's MaxIterations override is seeded from the
	// legacy Settings.EffectiveMaxAgentTurns dial whenever the autonomy
	// panel hasn't set one explicitly, so a session with no
	// project/session override resolves to the identical cap a user saw
	// before this mission (spec FR-005) while an explicit global-panel
	// override — or a project/session override, which always wins per
	// autonomy.Resolve's downstream-first precedence — now actually
	// takes effect (spec §1.1 "the maxIterations collision").
	// fix F8: thread the caller's real ctx through every store read
	// instead of context.Background() — the provider is only ever
	// invoked once per StartStream now (see chat_runner.go's
	// resolvedKnobs), so its ctx is meaningful again: a caller
	// cancellation actually reaches these reads instead of being
	// silently ignored.
	autonomyKnobsProvider := func(ctx context.Context, sessionID string) autonomy.ResolvedKnobs {
		return computeAutonomyKnobs(ctx, sessionID, c, settingsImpl)
	}
	// laya-advisors-01LAYA001 WP07: build the AdviceDeps bundle
	// buildChatRunner threads onto chat.Config.AdviceDeps. adviceConvMgr
	// is a SEPARATE *coreconv.Manager instance from a.convMgr (New()'s own
	// field) — newConversationManager(c) is a stateless wrapper over the
	// shared storage.DB + session.Manager (branches_wiring.go), so a
	// second instance reads/writes the SAME branches table; there is no
	// state to duplicate or desync. Kept separate rather than threading
	// a.convMgr through newLLMStack's signature to avoid widening an
	// already-large parameter list for a value this cheap to reconstruct.
	adviceConvMgr := newConversationManager(c)
	var adviceDeps *chat.AdviceDeps
	if chatAdvisor != nil {
		adviceDeps = &chat.AdviceDeps{
			BranchCount: func(ctx context.Context, sessionID string) (int, error) {
				if adviceConvMgr == nil {
					return 0, nil
				}
				branches, err := adviceConvMgr.ListByParent(ctx, sessionID)
				if err != nil {
					return 0, err
				}
				return len(branches), nil
			},
			AutoActBranchNow: func(ctx context.Context, sessionID string) (string, error) {
				if adviceConvMgr == nil {
					return "", fmt.Errorf("advice: conversation manager unavailable")
				}
				_, child, err := adviceConvMgr.CreateBranch(ctx, coreconv.ForkOptions{
					ParentSessionID: sessionID,
					CreationPath:    "auto_act",
				})
				if err != nil {
					return "", err
				}
				return child.ID, nil
			},
			// AutoActAudit / ModelSwitchAudit reuse the SAME
			// contextaudit.Emitter as confirmAudit/autoTitleAudit above —
			// one audit sink, many producers (mirrors this function's own
			// established pattern for every other optional Emitter param).
			AutoActAudit:     confirmAudit,
			ModelSwitchAudit: confirmAudit,
			// OnShown feeds the Advice_Respond RPC method's lookup
			// registry (core/rpc/advice_respond.go) so a chip's later
			// accept/dismiss click can reconstruct the exact Features
			// value that produced it.
			OnShown: func(sessionID, kindID string, features advice.Features) {
				adviceShown.note(sessionID, kindID, features)
			},
		}
	}
	chatRunner := buildChatRunner(broker, reg, wrappedPool, perms, historyAdapter, settingsImpl, graphMgr, toolDiscoverer, chatExposure, chatAttResolver, artifactSinkConcrete, compactionDeps, usageMgr, sessionMgrForUsage, chatAutoTitleGen, chatRiskRater, chatWorkspaceDir, chatWorkspaceNote, confirmBus, confirmDeps, autonomyKnobsProvider, secretLookup, secretGate, secretsBudget, confirmAudit, hooksRunner, chatAdvisor, adviceDeps, mlProducer)
	var capCatalog llm.CapCatalog
	if cat, err := llmcap.LoadDefault(); err == nil {
		capCatalog = &capCatalogAdapter{cat: cat}
	}
	api := llm.New(llm.Config{
		Registry:      reg,
		Sink:          &streamSinkAdapter{broker: broker},
		Store:         store,
		Keychain:      &keychainWriter{backend: secretsBackend},
		Prober:        &registryProber{reg: reg, creds: credResolver},
		History:       historyAdapter,
		Hooks:         hooksRunner,
		Attachments:   attResolver,
		ChatRunner:    chatRunner,
		Tools:         toolDiscoverer,
		Artifacts:     &llmArtifactSinkAdapter{inner: artifactSink},
		CapCatalog:    capCatalog,
		Windows:       newModelWindows(reg, settingsImpl),
		HostProviders: hostProviders,
	})

	// Boot-time warm-up: kick a one-shot async ListModels refresh on every
	// adapter that exposes the AdapterRefresher capability. By the time
	// the user opens the first chat session, the per-adapter cache is
	// populated and ListProviders surfaces real context_window values
	// instead of the frontend's MODEL_CONTEXT_FALLBACK.
	//
	// This is best-effort and rate-limited inside each adapter, so a
	// down upstream API simply leaves the cache empty until the next
	// ListProviders call kicks another attempt.
	for _, kind := range []string{"anthropic", "openai", "openrouter", "bedrock"} {
		ad := reg.Adapter(kind)
		if ad == nil {
			continue
		}
		if rf, ok := ad.(interface{ RefreshModelsAsync() }); ok {
			logging.L().Info("llm.boot.warmup_models", "kind", kind)
			rf.RefreshModelsAsync()
		}
	}
	return llmStack{
		api:                 api,
		pool:                mcpPool,
		secrets:             secretsBackend,
		reg:                 reg,
		builtins:            builtinRegistry,
		sharedCtx:           sharedCtx,
		bashAvail:           bashAvail,
		builtinFilter:       builtinFilter,
		fsGate:              fsGate,
		starterNet:          starterNet,
		bashStore:           bashStore,
		compactionScheduler: sweepScheduler,
		compactionLLM:       compactionLLM,
		compactionAudit:     compactionAudit,
		scheduledBudget:     chat.NewScheduledBudgetCompactor(compactionDeps),
		autotitleLLM:        autotitleLLMCaller,
		chatRunner:          chatRunner,
		historyAdapter:      historyAdapter,
		wrappedPool:         wrappedPool,
		toolDiscoverer:      toolDiscoverer,
		loadTools:           loadToolsSvc,
		toolServers:         toolServers,
		toolsAudit:          toolsAudit,
		dispatchPool:        dispatchPool,
		perms:               perms,
		sessionArm:          sessionArm,

		confirmBus:           confirmBus,
		confirmSessionGrants: confirmSessionGrants,
		confirmDeps:          confirmDeps,

		staticPermsLoadError: staticPermsLoadErr,
		chatAdvisor:          chatAdvisor,
		adviceDeps:           adviceDeps,
		sidecarMgr:           stackSidecarMgr,
		labelPusher:          stackLabelPusher,
		sidecarProbe:         stackSidecarProbe,
	}
}

// sweepLastRunSidecarName is the on-disk filename for the compaction
// sweep scheduler's persisted last-run timestamp (CK-09, chat-turn-
// integrity-01PMZ606 WP13). A small dedicated JSON sidecar rather than
// a SettingsStore field — one scalar owned entirely by this scheduler
// does not need a new interface method implemented across every
// SettingsStore backend.
const sweepLastRunSidecarName = "compaction-sweep-last-run.json"

type sweepLastRunSidecar struct {
	LastRun time.Time `json:"last_run"`
}

// loadSweepLastRunSidecar reads the persisted sweep timestamp, or the
// zero time when dataDir is empty (test/degraded boot), the file does
// not exist yet (first-ever launch — SweepScheduler's own Start()
// catch-up logic treats zero exactly like "overdue", which is correct
// here too), or is unreadable/corrupt.
func loadSweepLastRunSidecar(dataDir string) time.Time {
	if dataDir == "" {
		return time.Time{}
	}
	b, err := os.ReadFile(filepath.Join(dataDir, sweepLastRunSidecarName))
	if err != nil {
		return time.Time{}
	}
	var v sweepLastRunSidecar
	if err := json.Unmarshal(b, &v); err != nil {
		return time.Time{}
	}
	return v.LastRun
}

// saveSweepLastRunSidecar persists t as the sweep scheduler's last-run
// timestamp. Best-effort: a write failure is logged, not propagated —
// losing this file only widens the catch-up window on the NEXT boot,
// it never blocks the sweep that just ran.
func saveSweepLastRunSidecar(dataDir string, t time.Time) {
	if dataDir == "" {
		return
	}
	b, err := json.Marshal(sweepLastRunSidecar{LastRun: t})
	if err != nil {
		return
	}
	if err := os.WriteFile(filepath.Join(dataDir, sweepLastRunSidecarName), b, 0o600); err != nil {
		logging.L().Warn("compaction.sweep.last_run_sidecar.write_failed", "err", err.Error())
	}
}

// buildCompactionWiring constructs the compaction engine, sweep
// scheduler, and the per-stream chat-runner deps bundle (mission
// compaction-strategy-ui-01KQ8TDI WP08). Returns nil values when
// compaction is disabled (env flag) or its dependencies are not yet
// wired (test harness boot path) — every nil is a graceful no-op
// downstream.
//
// The HARNESS_COMPACTION=off env check is read ONCE at boot for the
// scheduler (mid-day env changes don't toggle the scheduler);
// the chat-runner pre-send hook re-reads the env on every send so
// users can A/B test by setting it without restarting (see
// chat_runner.compactionDisabledByEnv).
func buildCompactionWiring(
	c *core.Core,
	reg corellm.Registry,
	settingsImpl *settings.API,
) (deps *chat.CompactionDeps, sched *compaction.SweepScheduler, llm *compactionwiring.LLMCaller, audit *compactionwiring.AuditEmitter) {
	if compactionEnvDisabled() {
		logging.L().Info("compaction.disabled", "reason", "HARNESS_COMPACTION=off")
		return nil, nil, nil, nil
	}
	if c == nil {
		return nil, nil, nil, nil
	}
	mgr := c.SessionManager()
	if mgr == nil {
		return nil, nil, nil, nil
	}
	sessionStore := mgr.Store()
	if sessionStore == nil {
		return nil, nil, nil, nil
	}

	messageStoreAdapter := compactionwiring.NewMessageStore(sessionStore)
	sweepStoreAdapter := compactionwiring.NewSweepStore(sessionStore)
	caps := compactionwiring.NewCapabilityLookup()
	auditAdapter := compactionwiring.NewAuditEmitter()
	llmAdapter := compactionwiring.NewLLMCaller(reg)

	// Recent-window resolver — closes over the settings store so a UI
	// change takes effect on the next send.
	recentWindow := func() int {
		if settingsImpl == nil || settingsImpl.Store() == nil {
			return settings.DefaultCompactionRecentWindow
		}
		s, err := settingsImpl.Store().LoadAll()
		if err != nil {
			return settings.DefaultCompactionRecentWindow
		}
		return s.EffectiveCompactionRecentWindow()
	}

	engine, err := compaction.NewSessionEngine(compaction.SessionEngineConfig{
		Store:        messageStoreAdapter,
		LLM:          llmAdapter,
		Capabilities: caps,
		Audit:        auditAdapter,
		RecentWindow: recentWindow,
	})
	if err != nil {
		logging.L().Warn("compaction.engine.construct_failed", "err", err.Error())
		return nil, nil, nil, nil
	}

	// Sweep scheduler — re-reads settings on every tick so the user-
	// tuned archive-days takes effect without a restart. The OFF tier
	// disables the sweep at the closure level (per WP08 acceptance).
	sweepRunner := func(ctx context.Context) (int, error) {
		if compactionEnvDisabled() {
			return 0, nil
		}
		if settingsImpl == nil || settingsImpl.Store() == nil {
			return 0, nil
		}
		s, err := settingsImpl.Store().LoadAll()
		if err != nil {
			return 0, err
		}
		if s.EffectiveCompactionAggressiveness() == compactionpolicy.AggressivenessOff {
			// User opted out: sweep is also disabled so a deliberate
			// "I want full transparency" install never deletes archived
			// rows out from under the user.
			return 0, nil
		}
		return compaction.RunSweep(ctx, sweepStoreAdapter, auditAdapter,
			s.EffectiveCompactionArchiveDays(), nil)
	}
	// CK-09 (chat-turn-integrity-01PMZ606 WP13): SeedLastRun's own doc
	// comment claims "WP08 uses this to feed the persisted last-sweep
	// time from disk", but nothing ever built that disk half — a
	// repo-wide grep found zero callers of SeedLastRun anywhere,
	// including tests. Without it, lastRun starts zero on every boot,
	// so Start's catch-up branch (lastRun.IsZero() || overdue) fires on
	// EVERY launch, not once per DefaultSchedulerInterval (24h) as the
	// package doc promises. sweepLastRunSidecar is a minimal on-disk
	// timestamp (NOT routed through SettingsStore — a single scalar
	// scoped to one subsystem does not need the shared-schema blast
	// radius of a new SettingsStore interface method) written after
	// every successful sweep and read back before Start.
	dataDir := c.DataDir()
	scheduler := compaction.NewSweepScheduler(sweepRunner,
		compaction.WithOnSweep(func(deleted int, err error) {
			if err != nil {
				logging.L().Warn("compaction.sweep.failed", "err", err.Error())
				return
			}
			if deleted > 0 {
				logging.L().Info("compaction.sweep.ok", "deleted", deleted)
			}
			saveSweepLastRunSidecar(dataDir, time.Now().UTC())
		}),
	)
	scheduler.SeedLastRun(loadSweepLastRunSidecar(dataDir))

	deps = &chat.CompactionDeps{
		Engine: engine,
		Aggressiveness: func() compactionpolicy.CompactionAggressiveness {
			if settingsImpl == nil || settingsImpl.Store() == nil {
				return compactionpolicy.AggressivenessBalanced
			}
			s, err := settingsImpl.Store().LoadAll()
			if err != nil {
				return compactionpolicy.AggressivenessBalanced
			}
			return s.EffectiveCompactionAggressiveness()
		},
		CompactionModel: func() (compaction.ProviderProfileRef, bool) {
			if settingsImpl == nil || settingsImpl.Store() == nil {
				return compaction.ProviderProfileRef{}, false
			}
			s, err := settingsImpl.Store().LoadAll()
			if err != nil {
				return compaction.ProviderProfileRef{}, false
			}
			if s.CompactionModel.IsZero() {
				// B11: served workbenches derive the slot (cheapest model of
				// the host provider) or take it from host/org; desktop
				// resolves nothing here and keeps the session-model fallback.
				if e, ok := settingsImpl.ResolveModelSlot(harnessmodels.SlotCompaction); ok {
					return compaction.ProviderProfileRef{ProviderID: e.ProviderID, ModelID: e.ModelID}, true
				}
				return compaction.ProviderProfileRef{}, false
			}
			return compaction.ProviderProfileRef{
				ProviderID: s.CompactionModel.ProviderID,
				ModelID:    s.CompactionModel.ModelID,
			}, true
		},
		RecentWindow: recentWindow,
		MaxContextTokens: func(model compaction.ProviderProfileRef) (int, bool) {
			return caps.MaxContextTokens(model)
		},
	}
	return deps, scheduler, llmAdapter, auditAdapter
}

// compactionEnvDisabled reports whether HARNESS_COMPACTION=off is
// set. Mirrors the chat-runner's compactionDisabledByEnv but lives in
// the rpc layer so the boot-time scheduler check stays self-contained.
func compactionEnvDisabled() bool {
	return osGetenv("HARNESS_COMPACTION") == "off"
}

// osGetenv is a thin wrapper so tests can stub the env without
// global mutation. Production reads through os.Getenv directly.
var osGetenv = func(key string) string {
	return os.Getenv(key)
}

// effectiveMaxAgentTurnsFromSettings reads the legacy Settings-driven
// iteration cap. Shared by buildChatRunner's MaxTurns resolver (the
// param-less fallback used when no AutonomyKnobsProvider is wired) and
// newLLMStack's autonomyKnobsProvider closure, which feeds this same
// value into the autonomy global layer's MaxIterations override
// (autonomy-knobs-live-01PMAG02 WP01 — see spec §1.1 "the maxIterations
// collision"). Keeping one implementation means both paths degrade to
// settings.DefaultMaxAgentTurns identically on a nil store or read
// error.
func effectiveMaxAgentTurnsFromSettings(settingsImpl *settings.API) int {
	if settingsImpl == nil || settingsImpl.Store() == nil {
		return settings.DefaultMaxAgentTurns
	}
	raw, err := settingsImpl.Store().LoadMaxAgentTurns()
	if err != nil {
		return settings.DefaultMaxAgentTurns
	}
	s := settings.Settings{MaxAgentTurns: raw}
	return s.EffectiveMaxAgentTurns()
}

// agenticTurnRoutingEnabledFromSettings resolves the agentic-turn-routing
// launch flag (agentgraph-total-convergence-01PMGX01 WP11b; design in
// agentic-turn-routing-01PMAG01 §3.6).
//
// Read at the point of CONSUMPTION by both call sites — the chat
// chassis's GraphLoader (per StartStream) and the Graphs view's Run
// button (per run) — rather than latched at construction. That is the
// pattern liveDialResolver established after the compaction boot-seed
// defect: a flag read once at boot leaves a user who flips it
// mid-session on the stale topology until they restart, and this flag's
// entire job is to be a revert lever.
//
// EVERY failure mode degrades to FALSE, i.e. the classic topology: no
// settings API, no store, or a read error. A storage fault must never
// silently rewrite the graph every chat turn runs, and this is the
// promise routing_gate.go's fail-closed fallback also keeps.
func agenticTurnRoutingEnabledFromSettings(settingsImpl *settings.API) bool {
	if settingsImpl == nil || settingsImpl.Store() == nil {
		return false
	}
	got, err := settingsImpl.Store().LoadAll()
	if err != nil {
		logging.L().Warn("chat.agentic_turn_routing.read_failed",
			"err", err.Error(), "detail", "defaulting to the classic chat topology")
		return false
	}
	return got.AgenticTurnRouting
}

// graphAuthoringEnabledFromSettings reads the FR-006 consent dial
// (model-authored-graphs-01PMGA01 UNIT-4) live from the settings store,
// consulted on every graph.author evaluation via
// graphview.WithAuthoringEnabled above. A nil settingsImpl/Store, or a
// LoadGraphAuthoringEnabled error, reads as false — the fail-closed
// direction FR-006 requires ("absent reads as off"): an unreadable
// settings file must not silently grant graph-authoring.
func graphAuthoringEnabledFromSettings(settingsImpl *settings.API) bool {
	if settingsImpl == nil || settingsImpl.Store() == nil {
		return false
	}
	enabled, err := settingsImpl.Store().LoadGraphAuthoringEnabled()
	if err != nil {
		logging.L().Warn("graph.authoring_enabled.read_failed",
			"err", err.Error(), "detail", "defaulting to disabled")
		return false
	}
	return enabled
}

// moveFidelityHistoryEnabledFromSettings reads the LIVE half of the
// model-visible move-fidelity gate (model-moves-transcript-01PMCH01
// WP03, spec §4).
//
// Same read-at-consumption contract as the routing gate above, and the
// same fail-closed direction — but note that "fail-closed" here means
// FALSE even though the dial's DEFAULT is true. That is not a
// contradiction: the default is what a healthy read of an unset setting
// returns (MoveFidelityHistoryEnabled inverts the zero value), whereas
// this fallback is what an UNREADABLE setting returns. Defaulting a
// storage fault to the provider-visible composition would change every
// subsequent request's message array because a file was briefly locked.
//
// Two callers share this one reader so the composition and the
// session-stamp cannot disagree about where the lever sits.
func moveFidelityHistoryEnabledFromSettings(settingsImpl *settings.API) bool {
	if settingsImpl == nil || settingsImpl.Store() == nil {
		return false
	}
	got, err := settingsImpl.Store().LoadAll()
	if err != nil {
		logging.L().Warn("chat.move_fidelity_history.read_failed",
			"err", err.Error(), "detail", "defaulting to the classic single-message composition")
		return false
	}
	return got.MoveFidelityHistoryEnabled()
}

// resolveAutonomyKnobsWithSettingsFallback folds the legacy
// Settings.EffectiveMaxAgentTurns dial into the global autonomy layer's
// MaxIterations override — but only when the global layer doesn't
// already carry an explicit override for that knob, so an edit made
// through the autonomy panel's global scope (a more specific control)
// wins over the legacy numeric Settings field.
//
// This is the reconciliation autonomy-knobs-live-01PMAG02 WP01 exists
// for (spec §1.1 "the maxIterations collision"): before this, the
// resolved autonomy.ResolvedKnobs.MaxIterations and
// Settings.EffectiveMaxAgentTurns were two parallel dials and only the
// latter bound. Feeding the settings value in as a global-layer
// override (rather than resolving independently) means:
//
//   - No project/session override anywhere → autonomy.Resolve's pass-1
//     override walk (session → project → global) resolves at the
//     global layer to legacyMaxTurns, identical to the pre-mission
//     value (FR-005).
//   - A project or session override for MaxIterations → wins per
//     autonomy.Resolve's downstream-first precedence, same as any
//     other knob.
//   - A global-layer override already present (set via the autonomy
//     panel, independent of the legacy numeric setting) → left
//     untouched; the more specific control wins.
//
// Pulled out of the autonomyKnobsProvider closure in newLLMStack so it
// can be unit-tested without a live core.Core / session.Manager /
// settings store.
func resolveAutonomyKnobsWithSettingsFallback(global, project, session autonomy.Layer, legacyMaxTurns int) autonomy.ResolvedKnobs {
	if _, ok := global.Overrides[autonomy.KnobMaxIterations]; !ok {
		if global.Overrides == nil {
			global.Overrides = map[autonomy.Knob]any{}
		}
		global.Overrides[autonomy.KnobMaxIterations] = legacyMaxTurns
	}
	return autonomy.Resolve(global, project, session)
}

// permissionModeRiskThreshold maps Settings.PermissionMode's three
// coarse presets ("strict" / "normal" / "permissive" — see that
// field's doc comment in core/rpc/views/settings/api.go) onto
// risk-rated-autonomy-01PMRA01's numeric autonomy.KnobRiskThreshold
// dial (0-100; higher = more permissive, per
// core/policy/cedar/risk_layer.go's ThreeLayerResolve: a layer-3
// rating strictly below the threshold auto-allows, at/above it
// confirms).
//
// The three values are deliberately identical to three rungs of the
// existing five-tier autonomy ladder (core/autonomy/presets.go) rather
// than new numbers, so PermissionMode reuses machinery that is already
// exercised, audited and gate-checked instead of inventing a second
// ladder:
//
//   - "strict"     -> 0  (autonomy.TierStrict's value). Every
//     layer-3 dispatch confirms and the rater is bypassed entirely
//     (FR-008) — matches the old doc comment's "every call prompts".
//   - "normal"     -> 40 (autonomy.TierDefault's value). Low-risk
//     layer-3 calls auto-allow; anything the rater scores at or above
//     40 (which includes every destructive/unknown-family call, per
//     the family floor below) still confirms.
//   - "permissive" -> 80 (autonomy.TierAutonomous's value — the
//     ceiling. NEVER raise this: scripts/ci/check-risk-gate-decides.sh
//     enforces that core/policy/risk/floor.go's familyFloorScore (81)
//     sits strictly above TierAutonomous's threshold so a floored
//     destructive/unknown-family score can never auto-allow at any
//     tier; a PermissionMode value above 80 would need that gate
//     extended in the same commit, which is why this function is the
//     one place in the codebase that turns a Settings string into a
//     RiskThreshold int).
//
// ok is false for "" and any unrecognised value (EffectivePermissionMode
// already normalises persisted garbage to "normal" before this
// function ever sees it, but the empty string still needs to mean "no
// preset chosen" here, not "apply normal's 40" — see
// foldPermissionModeIntoGlobal's doc comment for why that distinction
// matters).
func permissionModeRiskThreshold(mode string) (int, bool) {
	switch mode {
	case "strict":
		return 0, true
	case "normal":
		return 40, true
	case "permissive":
		return 80, true
	default:
		return 0, false
	}
}

// autonomyResolutionHasExplicitRiskThresholdChoice reports whether
// autonomy.Resolve's resolveKnob (core/autonomy/resolve.go:164-187)
// would already resolve KnobRiskThreshold from a real per-layer choice
// — before PermissionMode's fold ever gets a vote.
//
// resolveKnob's actual seven-slot precedence order (resolve.go:165-186)
// is NOT "one layer's Overrides, then that layer's Level" — it is two
// full passes across all three layers:
//
//	Pass 1 (resolve.go:165-174): session.Overrides[k], then
//	        project.Overrides[k], then global.Overrides[k].
//	Pass 2 (resolve.go:175-184): session.Level, then project.Level,
//	        then global.Level.
//	Pass 3 (resolve.go:185-186): the TierDefault fallback.
//
// foldPermissionModeIntoGlobal writes into the GLOBAL layer's
// Overrides map, which Pass 1 checks at resolve.go:172-174 — the LAST
// slot of Pass 1, but still strictly ahead of EVERY slot in Pass 2,
// including session.Level (resolve.go:176-178) and project.Level
// (resolve.go:179-181). So an unguarded global.Overrides write does
// not just outrank a global-layer Level choice (the case the first cut
// of this function guarded); it would ALSO silently outrank an
// explicit SESSION- or PROJECT-scoped tier pick made through
// AutonomyPanel.vue's primary interaction (setTier(), which persists a
// bare {Level: t, Overrides: {}} — Overrides deliberately empty). That
// is the exact bug a live scratch reproduction caught: a global
// Layer{Level: &TierAutonomous, Overrides: {}} with PermissionMode
// left at its default resolved to RiskThreshold=40 (PermissionMode's
// "normal") instead of 80 (the user's explicit Autonomous choice),
// because the old guard only ever inspected global.Overrides and
// global.Level never entered its check at all — and the same failure
// mode reaches session/project Level choices too, via the Pass-1/
// Pass-2 ordering above, once the fold is allowed to fire regardless
// of what's set elsewhere.
//
// The correct guard is therefore: PermissionMode may only write when
// NONE of the six higher-or-equal-precedence slots above the
// TierDefault fallback are already populated — i.e. no layer has an
// explicit RiskThreshold override AND no layer has a Level set at
// all. Any one of those six being present means resolveKnob would
// already resolve RiskThreshold from a real choice before ever
// reaching Pass 3, so PermissionMode (which is only meant to stand in
// for the TierDefault fallback with a user-facing coarse preset) must
// defer.
func autonomyResolutionHasExplicitRiskThresholdChoice(global, project, session autonomy.Layer) bool {
	if _, ok := session.Overrides[autonomy.KnobRiskThreshold]; ok {
		return true
	}
	if _, ok := project.Overrides[autonomy.KnobRiskThreshold]; ok {
		return true
	}
	if _, ok := global.Overrides[autonomy.KnobRiskThreshold]; ok {
		return true
	}
	if session.Level != nil {
		return true
	}
	if project.Level != nil {
		return true
	}
	if global.Level != nil {
		return true
	}
	return false
}

// foldPermissionModeIntoGlobal folds Settings.PermissionMode's derived
// RiskThreshold (permissionModeRiskThreshold) into the global autonomy
// layer's Overrides map — but ONLY when
// autonomyResolutionHasExplicitRiskThresholdChoice(global, project,
// session) is false, i.e. no layer (session, project, OR global) has
// an explicit RiskThreshold override or a Level set at all. See that
// function's doc comment for the full resolve.go-cited precedence
// analysis; the short version:
//
//   - Nothing set anywhere -> PermissionMode WRITES the global
//     override. This is the coarse, user-facing dial taking effect
//     with nothing more specific configured — functionally standing
//     in for the TierDefault fallback (resolve.go:185-186).
//   - Any explicit RiskThreshold override or Level at ANY layer
//     (session, project, or global) -> left untouched. The more
//     specific control wins, exactly as the MaxIterations fold-in
//     documents for its own knob.
//
// This is the explicit precedence documented at both sites per the
// owner's ruling: see autonomy.KnobRiskThreshold's doc comment
// (core/autonomy/knobs.go) and Settings.PermissionMode's doc comment
// (core/rpc/views/settings/api.go) for the other half.
//
// mode == "" or unrecognised is a no-op (permissionModeRiskThreshold's
// ok=false) so a fresh install with no PermissionMode ever persisted
// cannot silently downgrade a project/session RiskThreshold override
// or Level choice that predates this wiring.
//
// project and session must be the SAME layers computeAutonomyKnobs is
// about to resolve against — this function must run after they are
// loaded, not before, or the guard is checking stale (zero-value)
// layers and the whole point of this function is defeated.
func foldPermissionModeIntoGlobal(global, project, session autonomy.Layer, mode string) autonomy.Layer {
	threshold, ok := permissionModeRiskThreshold(mode)
	if !ok {
		return global
	}
	if autonomyResolutionHasExplicitRiskThresholdChoice(global, project, session) {
		return global
	}
	if global.Overrides == nil {
		global.Overrides = map[autonomy.Knob]any{}
	}
	global.Overrides[autonomy.KnobRiskThreshold] = threshold
	return global
}

// computeAutonomyKnobs resolves the three-layer autonomy chain
// (global from Settings, project + session from c's managers) for the
// given sessionID and folds in the legacy max-turns fallback. Pulled
// out of newLLMStack's autonomyKnobsProvider closure (chat-turn-
// integrity-01PMZ606 WP13, CHAT-11) so the session-scoping this
// provider's chat_runner.go doc comment now claims — global +
// per-project + per-session, not global-only — is independently
// testable, and so a future regression back to global-only resolution
// (which chat_runner.go's old "KNOWN GAP" comment said would be the
// only wireable shape without a signature change) reddens a test
// instead of only reverting a comment.
func computeAutonomyKnobs(ctx context.Context, sessionID string, c *core.Core, settingsImpl *settings.API) autonomy.ResolvedKnobs {
	var global, project, session autonomy.Layer
	if settingsImpl != nil {
		if g, gerr := settingsImpl.LoadAutonomyProfile(ctx); gerr == nil {
			global = g
		}
	}
	if c != nil && sessionID != "" {
		if sm := c.SessionManager(); sm != nil {
			if s, serr := sm.GetAutonomyProfile(ctx, sessionID); serr == nil {
				session = s
			}
			if pm := c.ProjectManager(); pm != nil {
				if rec, rerr := sm.Get(ctx, sessionID); rerr == nil &&
					rec.ProjectID != nil && *rec.ProjectID != "" {
					if p, perr := pm.GetAutonomyProfile(ctx, *rec.ProjectID); perr == nil {
						project = p
					}
				}
			}
		}
	}
	// permission-mode-wiring (owner ruling, 2026-09-16): fold
	// Settings.PermissionMode's coarse preset into the global autonomy
	// layer's RiskThreshold override — AFTER project and session are
	// loaded above, not before, so
	// autonomyResolutionHasExplicitRiskThresholdChoice sees the real
	// layers rather than their zero values. See
	// foldPermissionModeIntoGlobal's doc comment for the full
	// precedence rule (an explicit RiskThreshold override OR a Level
	// choice at ANY of the three layers wins over PermissionMode).
	if settingsImpl != nil {
		if store := settingsImpl.Store(); store != nil {
			if mode, merr := store.LoadPermissionMode(); merr == nil {
				global = foldPermissionModeIntoGlobal(global, project, session, mode)
			}
		}
	}
	return resolveAutonomyKnobsWithSettingsFallback(global, project, session, effectiveMaxAgentTurnsFromSettings(settingsImpl))
}

// registerManualCompactionStrategies installs the strategies the BASE
// compaction pipeline was missing so the manual-trigger RPC surface
// (core/rpc/views/compaction.API.TriggerManualCompaction — the "Compact
// now" button) stops failing with ErrUnknownStrategy.
// chat-turn-integrity-01PMZ606 WP07. A nil pipeline is a no-op — the
// same degraded-install shape newGraphManagerWithDeps already tolerates
// for drop_oldest/summary.
//
// session_rewrite: compaction.PresetForTier sets SiteManual's default
// Strategy to session_rewrite, and TriggerManualCompaction runs against
// THIS base pipeline, not the per-run Bind() clone chat_default.yaml's
// `compact` node uses (bindCompactor, in session_compaction.go).
// Without this registration, every manual trigger with no explicit
// strategy override resolved a strategy the base pipeline had never
// heard of and failed with "unknown strategy: session_rewrite"
// unconditionally — a plain wiring bug, not a policy choice.
// profileID/modelOverride are empty inside chat.NewSessionRewriteStrategy
// on purpose: this registration has no run identity to inherit them
// from, and Compact's pickModel() already prefers the settings-configured
// compaction model when one is wired.
//
// semantic_cluster: constructible with a nil Embedder — it degrades to
// an even stride-pick across the transcript rather than erroring
// (SemanticClusterStrategy.FallbackEnabled defaults true), the same
// shape as NewSummaryStrategy(nil)'s heuristic fallback. Registering it
// is what turns the panel's offered option from "always
// ErrUnknownStrategy" into "actually runs, degraded until an embedder
// is wired" — no embedder is wired on this path today.
//
// summary (WP08): re-registers "summary" with a real
// compactionSummaryLLM in place of newGraphManagerWithDeps' nil-LLM
// registration. RegisterStrategy is last-write-wins (Pipeline doc), the
// same mechanism session_rewrite above relies on, and it has to happen
// here rather than at the earlier site: newGraphManagerWithDeps runs
// before the LLM stack (reg) is constructed in New() (see that
// function's own "Constructed BEFORE the LLM stack" comment), so reg
// does not exist yet at that call. reg==nil (nil-chassis test/boot path)
// leaves the earlier nil-LLM registration in place unchanged —
// newCompactionSummaryLLM returns nil in that case and the strategy is
// simply not re-registered.
func registerManualCompactionStrategies(p *compaction.Pipeline, deps *chat.CompactionDeps, history chat.SessionMessageReader, reg corellm.Registry) {
	if p == nil {
		return
	}
	p.RegisterStrategy(chat.NewSessionRewriteStrategy(deps, history))
	p.RegisterStrategy(compaction.NewSemanticClusterStrategy(nil))
	var defaultModel func() (compaction.ProviderProfileRef, bool)
	if deps != nil {
		defaultModel = deps.CompactionModel
	}
	if llm := newCompactionSummaryLLM(reg, defaultModel); llm != nil {
		p.RegisterStrategy(compaction.NewSummaryStrategy(llm))
	}
}

// buildAutoTitleDeps wires the post-run auto-title trigger's deps, or
// nil when either dependency it cannot function without is missing.
// Pulled out of buildChatRunner (chat-turn-integrity-01PMZ606 WP13,
// CHAT-10) so the Audit wiring is independently testable: before this
// WP, Audit was always left zero-valued in the literal even though
// AutoTitleAudit's own doc comment claims "production binds this to
// the manager's own Audit sink" — a claim that was ALSO false
// (session.Manager's internal audit field is always session.noopAudit{}
// in production; core.Core.SessionManager never passes
// session.WithAudit). Left unwired, the two failure-path diagnostics
// autotitle.go emits on list_messages_failed and generate_failed (the
// specific error + duration_ms) had no emitter anywhere.
// autoTitleAuditEmitter forwards them onto the same rpc/views/audit
// ring buffer every other gated-RPC emitter in this file uses.
func buildAutoTitleDeps(
	sessionMgr *session.Manager,
	autoTitleGen chat.AutoTitleGenerator,
	settingsImpl *settings.API,
	broker *StreamBroker,
	autoTitleAudit contextaudit.Emitter,
) *chat.AutoTitleDeps {
	if sessionMgr == nil || autoTitleGen == nil {
		return nil
	}
	capturedSettings := settingsImpl
	capturedBroker := broker
	return &chat.AutoTitleDeps{
		Manager:   sessionMgr,
		Generator: autoTitleGen,
		EffectiveEnabled: func() bool {
			if capturedSettings == nil {
				return true
			}
			enabled, err := capturedSettings.GetAutoTitleEnabled(context.Background())
			if err != nil {
				return true // default on
			}
			return enabled
		},
		Broker: capturedBroker,
		Audit:  autoTitleAuditEmitter{emitter: autoTitleAudit},
	}
}

// usageCost classifies a response's cost the way token-cost-telemetry
// records it: a provider-reported total, else a price-table derivation,
// else unknown (nil).
func usageCost(resp corellm.Response) (*float64, string) {
	switch {
	case resp.Cost.Source == "provider" && resp.Cost.Total > 0:
		v := resp.Cost.Total
		return &v, "provider"
	case !resp.Cost.Indeterminate && resp.Cost.Total > 0:
		v := resp.Cost.Total
		return &v, "derived"
	}
	return nil, "unknown"
}

// usageTurnRecord is the usage row for a turn's billed calls. Prompt
// counts are the whole prompt under either provider convention
// (llm.PromptTokensTotal): Anthropic's input_tokens leaves out cache reads
// and writes, so once caching is on the raw value under-reports.
func usageTurnRecord(sessionID, messageID, providerKind, modelID string, billed corellm.Response) usage.UsageTurn {
	cost, source := usageCost(billed)
	return usage.UsageTurn{
		SessionID:        sessionID,
		MessageID:        messageID,
		ProviderKind:     providerKind,
		ModelID:          modelID,
		PromptTokens:     corellm.PromptTokensTotal(billed.Usage, providerKind),
		CompletionTokens: billed.Usage.OutputTokens,
		CachedTokens:     billed.Usage.CachedInputRead,
		CacheWriteTokens: billed.Usage.CachedInputWrite,
		CostUSD:          cost,
		CostSource:       source,
	}
}

// lastUsageSnapshot is the context-bar snapshot for a row's own call, its
// prompt count normalised the same way as usageTurnRecord's.
func lastUsageSnapshot(resp corellm.Response, providerKind string) session.LastUsage {
	cost, source := usageCost(resp)
	costVal := 0.0
	if cost != nil {
		costVal = *cost
	}
	prompt := corellm.PromptTokensTotal(resp.Usage, providerKind)
	return session.LastUsage{
		PromptTokens:     prompt,
		CompletionTokens: resp.Usage.OutputTokens,
		TotalTokens:      prompt + resp.Usage.OutputTokens,
		CostUSD:          costVal,
		CostSource:       source,
		Composition:      usageComposition(resp.Composition),
	}
}

// usageComposition maps a measured request composition onto the
// persisted last-usage snapshot; nil stays nil (the call was not
// measured).
func usageComposition(c *corellm.PromptComposition) *session.UsageComposition {
	if c == nil {
		return nil
	}
	return &session.UsageComposition{
		System:       c.System,
		Tools:        c.Tools,
		History:      c.History,
		Attachments:  c.Attachments,
		Memory:       c.Memory,
		Cached:       c.Cached,
		ToolsFull:    c.ToolsFull,
		ToolsSummary: c.ToolsSummary,

		SchemaBudget:       c.Budget,
		ToolsEvicted:       c.Evicted,
		PinnedOverBudgetBy: c.PinnedOverBudgetBy,
		HotOverBudgetBy:    c.HotOverBudgetBy,
	}
}

// buildChatRunner constructs the *chat.ChatRunner that replaces
// core/toolloop as the chassis chat path. Returns nil when the graph
// manager is unavailable (test path or boot failure) so the LLM view
// falls through to the legacy toolloop pump.
//
// The runner shares the graph manager's kernel + EnvDeps so a chat run
// uses the same executors / EventLog the graph view's runtime tab
// debugs against. The MaxTurns dial reads Settings.EffectiveMaxAgentTurns
// on every StartStream so the LoopNode max_iterations override picks up
// user-tuned caps without a restart.
func buildChatRunner(
	broker *StreamBroker,
	reg corellm.Registry,
	wrappedPool toolloop.MCPPool,
	perms toolloop.PermissionResolver,
	historyAdapter *sessionHistoryReader,
	settingsImpl *settings.API,
	graphMgr *graphview.Manager,
	tools corellm.ToolDiscoverer,
	// toolExposure picks each model call's tools from the discovered
	// catalog (tool-context-budget-01TCBUD01). nil sends the whole
	// catalog — the nil-core chassis.
	toolExposure chat.ToolExposure,
	// attachments resolves session-scoped system attachments onto every
	// LLMProviderAdapter (first-run-onboarding-01PMOB01 WP02) — the read
	// half of SetSystemPrompt's attachments-aware write. nil (attMgr
	// unavailable) disables the layer.
	attachments chat.AttachmentsResolver,
	artifactSinkConcrete *artifactsview.Sink,
	compactionDeps *chat.CompactionDeps,
	usageMgr usage.Manager,
	sessionMgr *session.Manager,
	autoTitleGen chat.AutoTitleGenerator,
	// riskRater is risk-rated-autonomy-01PMRA01 WP05's LLM implementation
	// of the layer-3 risk score, built in newLLMStack alongside
	// autoTitleGen (same registry + profile-resolver-with-store-fallback
	// pattern). nil leaves rung 0's layer-3 branch at the WP02/WP03 stub.
	riskRater risk.RiskRater,
	workspaceDir string,
	workspaceNote string,
	// confirmBus + confirmDeps are the confirm-each round trip
	// (confirm-each-enforcement-01PMAG05 WP02). A nil bus selects the
	// headless policy in confirmDeps rather than a silent allow.
	confirmBus *toolloop.ConfirmBus,
	confirmDeps chat.ConfirmDeps,
	// autonomyKnobsProvider resolves the session's three-layer autonomy
	// chain per StartStream (autonomy-knobs-live-01PMAG02 WP01). nil
	// disables every autonomy-knob consumer downstream (token ceiling,
	// recap style, destructive posture, and the maxIterations dial
	// below) — the runner falls back to v0.3.0 baseline behaviour, same
	// as before this knob set existed. Built in newLLMStack, which has
	// the *core.Core needed to reach the session + project managers.
	autonomyKnobsProvider chat.AutonomyKnobsProvider,
	// secretLookup / secretGate / secretBudget wire chat.Config's
	// SecretLookup / SecretGate / SecretBudget (trust-surfaces-that-fire-
	// 01PMZ202 WP19). All three are computed in newLLMStack from the
	// same exposureIdx / cedarEngine / secretsBudget the
	// kenaz__list_secrets builtin registration uses, with the same
	// nil-guards applied there (never a typed-nil interface). nil
	// secretLookup disables @secret: resolution entirely.
	secretLookup credstoreRefs.SecretLookup,
	secretGate cedar.Gate,
	secretBudget *credstoreRefs.Budget,
	// autoTitleAudit backs AutoTitleDeps.Audit (CHAT-10,
	// chat-turn-integrity-01PMZ606 WP13). The SAME contextaudit.Emitter
	// newLLMStack already threads through as confirmAudit — nil-safe,
	// silences the trail without affecting the auto-title write itself.
	autoTitleAudit contextaudit.Emitter,
	// hooksRunner is the same llm.HookRunner newLLMStack already holds
	// (constructed by newHooksStack) — used here to fire the core/hooks
	// `post_send` event from the real send path (ledger #46: post_send
	// had a complete adapter chain and zero callers, because its only
	// call site was `(a *API) buildMessages` in core/rpc/views/llm/
	// impl.go, a method with no production caller since the
	// agent-kernel-graph-chat-migration cutover). nil disables post_send
	// entirely, same degrade as every other optional collaborator here.
	hooksRunner llm.HookRunner,
	// advisor + adviceDeps are laya-advisors-01LAYA001 WP07's turn-path
	// threading params — see chat.Config.Advisor / chat.AdviceDeps'
	// own doc comments (core/rpc/views/agentgraph/chat/advice_hook.go).
	// nil advisor disables the entire post-turn advice hook
	// (StartStream's `if r.cfg.Advisor != nil` guard).
	advisor advice.Advisor,
	adviceDeps *chat.AdviceDeps,
	// mlProducer's turn observer joins Config.TurnUsage beside the fleet
	// usage observer (ml-producer-01MLPRD01 WP03). nil-safe.
	mlProducer *mlProducerWiring,
) *chat.ChatRunner {
	if graphMgr == nil || graphMgr.Kernel() == nil {
		logging.L().Warn("chat.runner.disabled", "reason", "graph manager unavailable")
		return nil
	}
	maxTurns := func() int {
		return effectiveMaxAgentTurnsFromSettings(settingsImpl)
	}
	// agentgraph-total-convergence-01PMGX01 WP11b: the agentic-turn-
	// routing launch gate, resolved on every StartStream (the
	// GraphLoader below calls this). Shares one reader with the Graphs
	// view's Run button so the two surfaces cannot disagree about the
	// lever's position — see agenticTurnRoutingEnabledFromSettings.
	agenticTurnRoutingEnabled := func() bool {
		return agenticTurnRoutingEnabledFromSettings(settingsImpl)
	}
	// wiring-integrity-01PMAG04 WP08: resolve the extended-thinking budget
	// on every StartStream so a Settings edit lands on the next turn. Reads
	// through LoadAll rather than a dedicated Load/Save pair — the field
	// rides the existing Settings JSON, so no store-interface change is
	// needed. A read error degrades to 0 (reasoning off), never to a
	// non-zero default: silently enabling reasoning on a storage fault
	// would charge the user for a feature they never turned on.
	reasoningBudget := func() int {
		if settingsImpl == nil || settingsImpl.Store() == nil {
			return 0
		}
		got, err := settingsImpl.Store().LoadAll()
		if err != nil {
			return 0
		}
		return got.EffectiveReasoningBudgetTokens()
	}
	// system-prompt-layers WP04: resolve the user's chat custom
	// instructions on every StartStream so a Settings edit takes effect on
	// the next turn without a restart. A read error degrades to no user
	// layer rather than failing the turn.
	customInstructions := func() string {
		if settingsImpl == nil || settingsImpl.Store() == nil {
			return ""
		}
		text, err := settingsImpl.Store().LoadChatCustomInstructions()
		if err != nil {
			return ""
		}
		return text
	}
	// model-moves-transcript-01PMCH01 WP03: the live half of the
	// move-fidelity gate. Passed as a CLOSURE, not a value, so the
	// composition reads the dial on every request — read-at-consumption,
	// per liveDialResolver. A read failure logs and returns false, which
	// lands on today's composition: silently switching a user INTO a
	// provider-visible request shape because storage hiccuped is the
	// wrong failure direction.
	moveFidelityHistory := func() bool {
		return moveFidelityHistoryEnabledFromSettings(settingsImpl)
	}
	historyReader := chatSessionMessageReader{
		inner:            historyAdapter,
		moveFidelityDial: moveFidelityHistory,
	}
	// The same reader stamps NEW sessions with the mode they were opened
	// under, so the durable half of the gate and the live half can never
	// disagree about where the lever sat. Installed here rather than at
	// manager construction because core.Core builds the manager lazily and
	// has no settings dependency.
	if historyAdapter != nil && historyAdapter.mgr != nil {
		historyAdapter.mgr.SetMoveFidelityDial(moveFidelityHistory)
	}
	historyWriter := &llmHistoryWriter{inner: historyAdapter}
	// model-moves-transcript-01PMCH01 WP02: the turn-span lookup for a
	// StartStream whose caller could not name the user row
	// (chat-single-writer-01DOGF0G: the row is always the caller's — the
	// runner never writes a user turn). nil manager leaves it nil, which
	// makes those turns write classic entries — see chat.TurnSpanReader.
	// historyWriter also announces each fresh user turn to fleet
	// context-sync (chat.UserTurnAnnouncer, FR-1d).
	var turnSpanReader chat.TurnSpanReader
	if historyAdapter != nil && historyAdapter.mgr != nil {
		turnSpanReader = chatTurnSpanReader{mgr: historyAdapter.mgr}
	}
	baseEnvDefaults := graphMgr.EnvDefaults()
	// Compose the manager's seam defaults with chat-migration WP-D
	// post-LLM hook wiring: pre-construct the kernel HookManager so we
	// can register the artifacts listener before kernel.Run lands its
	// own lazy default. The Memory store inside the HookManager is
	// applied by graphMgr.EnvDefaults via env.Memory, which fires
	// before this closure.
	envDefaults := func(env *coreag.Env) {
		if baseEnvDefaults != nil {
			baseEnvDefaults(env)
		}
		if env.Hooks == nil {
			env.Hooks = coreag.NewHookManager(env.Memory, env.SessionID, env.ProjectID)
			if env.JournalWriter != nil {
				env.Hooks.SetJournalWriter(env.JournalWriter)
			}
		}
		if artifactSinkConcrete != nil {
			env.Hooks.RegisterPostHook(coreag.HookPostLLM, func(ctx context.Context, sessionID, messageID, text string) {
				_ = artifactSinkConcrete.OnAssistantMessage(ctx, sessionID, messageID, text)
			})
			// Tool-output artifact capture: re-introduces the deleted
			// toolloop PostToolUseListener pipeline. ToolDispatchNode
			// fires this boundary per tool result; the sink runs the
			// code-block detector against the tool payload.
			env.Hooks.RegisterToolPostHook(artifactSinkConcrete.OnPostToolMessage)
		}
		// WP07 (agent-loop-robustness-parity FR-007): populate the two
		// dispatcher configuration fields that were defined but never wired
		// from the production path.
		//
		// ToolCallTimeout: 5 minutes covers the slowest realistic tool calls
		// (long bash scripts, large file writes) while preventing permanent
		// hangs from a stuck subprocess. Overridable in tests via the
		// runner's EnvDefaults callback.
		if env.ToolCallTimeout == 0 {
			env.ToolCallTimeout = 5 * time.Minute
		}
		// MutatingTools: the write-side builtin tools that must NOT run
		// concurrently with one another. Read-only tools (read_file,
		// list_dir, glob, grep, web_search, web_fetch, list_secrets,
		// ask_user_question, sleep, monitor, skill, subagent_dispatch)
		// stay parallel. MCP tools are not in-process, so they are
		// conservatively treated as read-only here; the MCP pool serialises
		// concurrent calls on its own. kenaz__bash is included because bash
		// commands can mutate shared state (filesystem, processes).
		if env.MutatingTools == nil {
			env.MutatingTools = map[string]bool{
				corebash.Name:                      true, // "kenaz__bash"
				"kenaz__write_file":                true,
				"kenaz__edit_file":                 true,
				"kenaz__save_artifact":             true,
				"kenaz__update_artifact":           true,
				"kenaz__todo_write":                true,
				"kenaz__request_filesystem_access": true,
				// Creates a session + branch row; serialised with the
				// other writers rather than racing them.
				"kenaz__fork_conversation": true,
			}
		}
	}
	// long-turn-resilience-01KR3PRS WP03: PartialPersister wires the
	// partial-output drop path to session.Manager. AppendMessage lands
	// the partial assistant row (so a fresh ListMessages refetch sees
	// it), then MarkStreamingFailure stamps the streaming_failed_at +
	// classification + recoverable columns onto the same row. The
	// runner's terminal goroutine fires this on every backend-error
	// close path where the StreamBridge accumulated text deltas.
	var partialPersister chat.PartialPersister
	if historyAdapter != nil && historyAdapter.mgr != nil {
		mgr := historyAdapter.mgr
		partialPersister = chat.PartialPersisterFunc(func(ctx context.Context, sessionID, partialText, kind string, recoverable bool) (string, error) {
			stored, err := mgr.AppendMessage(ctx, sessionID, session.Message{
				Role:    session.RoleAssistant,
				Content: partialText,
			})
			if err != nil {
				return "", err
			}
			if merr := mgr.MarkStreamingFailure(ctx, sessionID, stored.ID, kind, recoverable); merr != nil {
				logging.L().Warn("chat.partial_persist.mark_failed",
					"session_id", sessionID, "message_id", stored.ID, "err", merr.Error())
			}
			return stored.ID, nil
		})
	}

	// chat-turn-integrity-01PMZ606 WP03: StreamCheckpoints wires the
	// periodic-flush durability seam to session.Manager directly —
	// Manager.UpsertStreamCheckpoint/DeleteStreamCheckpoint satisfy
	// chat.StreamCheckpointStore's method set exactly, so no adapter
	// closure is needed here (unlike partialPersister above, which
	// combines two Manager calls into one). This replaced the P0: a
	// healthy multi-tick turn used to write up to six copies of its own
	// answer into session_messages via partialPersister above, each
	// flagged as a streaming failure (spec.md §1.1). The periodic flush
	// now upserts a stream_checkpoints row instead; driveRun deletes it
	// on both the clean-close and error-close terminal paths.
	var streamCheckpoints chat.StreamCheckpointStore
	if historyAdapter != nil && historyAdapter.mgr != nil {
		streamCheckpoints = historyAdapter.mgr
	}

	// agentgraph-settings-linkage-01DOGF0D WP03: the durable turn -> run
	// link (session_turn_runs, migration 0342). session.Manager's
	// RecordTurnRun matches chat.TurnRunRecorder exactly. Nil leaves
	// turns unlinkable — the transcript then shows the run affordance
	// disabled with a reason rather than a link.
	var turnRuns chat.TurnRunRecorder
	if historyAdapter != nil && historyAdapter.mgr != nil {
		turnRuns = historyAdapter.mgr
	}

	// Usage hook (token-cost-telemetry-01KQ8TD7 WP02 + backend-context-
	// window-length-01KQ8TD3 WP02 + WP03). The closure fires from
	// HookPostLLM (after session_write persists the assistant message, so
	// messageID is valid). It reads the provider cost and source from the
	// llm.Response that the LLMProviderAdapter stored in LastResponse(), then:
	//   1. records via usageMgr.Add (token-cost-telemetry).
	//   2. persists the per-session last_usage_json snapshot so the
	//      frontend context-window indicator can update in near-real-time
	//      (backend-context-window-length-01KQ8TD3 WP02).
	//   3. publishes session.usage.updated on the broker so the frontend
	//      updates the context-window indicator in near-real-time without
	//      polling (backend-context-window-length-01KQ8TD3 WP03).
	// post_send hook (ledger #46). Fires hooksRunner.RunPostSend — the
	// SAME hooksRunnerAdapter method that already existed, already
	// translated PostSendHookEvent -> hooks.PostSendEvent, and already
	// ran the memory.persist builtin end to end in tests — from the
	// real HookPostLLM boundary instead of the dead buildMessages
	// method. This is the whole fix: no new dispatch logic, just a
	// live call site.
	var postSendHookFn chat.PostSendHookFunc
	if hooksRunner != nil {
		capturedHooksRunner := hooksRunner
		postSendHookFn = func(ctx context.Context, sessionID, userTurn, assistantTurn, providerKind, modelID, finishReason string) {
			capturedHooksRunner.RunPostSend(ctx, llm.PostSendHookEvent{
				SessionID:     sessionID,
				UserTurn:      userTurn,
				AssistantTurn: assistantTurn,
				Model:         modelID,
				Kind:          providerKind,
				FinishReason:  finishReason,
			})
		}
	}

	fleetUsage := newFleetUsageObserver(settingsImpl)
	var usageHookFn chat.UsageHookFunc
	if usageMgr != nil || sessionMgr != nil || fleetUsage != nil {
		capturedUsageMgr := usageMgr
		capturedSessionMgr := sessionMgr
		capturedBroker := broker
		usageHookFn = func(ctx context.Context, sessionID, messageID, providerKind, modelID string, resp, billed corellm.Response) {
			// resp = this row's own (latest) call: drives the context bar.
			// billed = resp + any earlier tool-only calls of the turn that
			// had no row of their own: what the cumulative footer counts.
			billedCost, _ := usageCost(billed)
			if capturedUsageMgr != nil {
				turn := usageTurnRecord(sessionID, messageID, providerKind, modelID, billed)
				if err := capturedUsageMgr.Add(ctx, turn); err != nil {
					logging.L().Warn("usage.add.failed",
						"session_id", sessionID,
						"message_id", messageID,
						"err", err.Error())
				}
			}
			// Fleet usage lifecycle: token + cost totals for the session's
			// open conversation segment — a running total, so it takes the
			// billed figures (every call), not just the row's own call.
			// Numbers only — the model id, the message id and the response
			// text do not cross this call.
			billedVal := 0.0
			if billedCost != nil {
				billedVal = *billedCost
			}
			// tokenIn is the whole prompt (usageTurnRecord's
			// PromptTokens), so fleet totals agree with the local
			// readout under either provider convention.
			turnRecord := usageTurnRecord(sessionID, messageID, providerKind, modelID, billed)
			fleetUsage.LLMResponse(ctx, sessionID, turnRecord.PromptTokens, billed.Usage.OutputTokens, billedVal)
			snap := lastUsageSnapshot(resp, providerKind)
			// Persist the per-session last_usage_json snapshot so the frontend
			// context-window indicator refreshes without a full GetUsage RPC.
			if capturedSessionMgr != nil {
				if err := capturedSessionMgr.SetLastUsage(ctx, sessionID, snap); err != nil {
					logging.L().Warn("session.last_usage.set.failed",
						"session_id", sessionID,
						"err", err.Error())
				}
			}
			// Push session.usage.updated to the frontend so the context-window
			// indicator updates in near-real-time (WP03). The broker's
			// Publish method uses the stored Wails ctx and is safe to call
			// from any goroutine.
			if capturedBroker != nil {
				capturedBroker.Publish(TopicSessionUsageUpdated, SessionUsagePayload{
					SessionID:        sessionID,
					PromptTokens:     snap.PromptTokens,
					CompletionTokens: snap.CompletionTokens,
					TotalTokens:      snap.TotalTokens,
					CostUSD:          snap.CostUSD,
					CostSource:       snap.CostSource,
				})
			}
		}
	}
	// WP05 (p0-wiring-fixes): wire AutoTitle deps so the post-run trigger
	// actually gates on the user's toggle.
	autoTitleDeps := buildAutoTitleDeps(sessionMgr, autoTitleGen, settingsImpl, broker, autoTitleAudit)
	// The chat runner binds its per-run session-rewrite strategy onto
	// the very pipeline the kernel dispatches its automatic sites
	// through, so the `compact` node in chat_default.yaml and the
	// mid-run pre_call site share one cascading-config surface and one
	// event log (agentgraph-total-convergence-01PMGX01 WP08). A kernel
	// built without a compactor yields nil here, which makes the node a
	// documented passthrough.
	chatCompactionPipeline, _ := graphMgr.Kernel().Compactor().(*compaction.Pipeline)
	registerManualCompactionStrategies(chatCompactionPipeline, compactionDeps, historyReader, reg)

	runner, err := chat.New(chat.Config{
		Kernel:        graphMgr.Kernel(),
		Registry:      reg,
		Pool:          chatToolPoolAdapter{inner: wrappedPool},
		Perms:         chatPermsAdapter{inner: perms},
		Confirm:       confirmBus,
		ConfirmDeps:   confirmDeps,
		Broker:        chatBrokerAdapter{broker: broker},
		History:       historyReader,
		HistoryWriter: historyWriter,
		TurnSpan:      turnSpanReader,
		// agentgraph-total-convergence-01PMGX01 WP12: every chat turn
		// registers the resolved spec it runs, so Graph_MaterializeRun
		// can project the turn back into a graph. Without this the
		// materializer would fall back to the library file, which the
		// routing gate and the max-turns dial have already rewritten by
		// the time the run starts.
		RunSpecRecorder: graphMgr.TrackExternalRun,
		TurnRuns:        turnRuns,
		GraphLoader: func() (coreag.Graph, error) {
			g, err := graphMgr.LoadGraphSpec("chat_default")
			if err != nil {
				return g, err
			}
			// Seed the graph's base system prompt from the shared
			// constitution (base.md is the single source of truth —
			// chat_default.yaml never pastes the constitution into
			// YAML). Any chat-specific base text the YAML sets on
			// SystemPrompt is appended after the constitution. This is
			// graph-registration time — no request-time model is known
			// yet, so the per-family-message-shaping-01PMDL06 tmpl
			// param is nil (default renderer).
			g.SystemPrompt = prompts.Compose(nil, prompts.DefaultBaseConstitution(), g.SystemPrompt)
			// The agentic-turn-routing launch gate
			// (agentgraph-total-convergence-01PMGX01 WP11b; design in
			// agentic-turn-routing-01PMAG01 §3.6). chat_default.yaml is
			// authored WITH the routed turn; off — the default — strips
			// `route` and `exit_gate` back out so the graph traverses
			// exactly as it did before the rewrite.
			//
			// Read HERE, at graph-load time, which is per StartStream:
			// the read-at-consumption pattern liveDialResolver
			// established after the boot-seed defect. A flag latched at
			// construction would leave a user who flips it mid-session
			// on the old topology until they restart the app — and for
			// a revert lever, "restart to revert" is most of the value
			// gone.
			g = coreag.GateAgenticTurnRouting(g, agenticTurnRoutingEnabled())
			return g, nil
		},
		MaxTurns:        maxTurns,
		ReasoningBudget: reasoningBudget,
		// turn-context-runway-01PMAG03 WP02/WP03: the two turn-runway
		// dials. Both are resolved per StartStream, so whatever backs
		// them takes effect on the next turn without a restart.
		//
		// They read the package defaults today. That is deliberate and
		// not a wiring gap: the mission's plan.md leaves the *home* of
		// these knobs open — the watermark margin wants a measurement
		// pass on real transcripts (open question 1) and the recovery
		// budget is squarely an autonomy dial in character (open
		// question 3), so it belongs in the autonomy layer chain rather
		// than as a bare Settings field. Pointing either at a real
		// source is a change to these two closures alone.
		CompactionWatermark: func() coreag.CompactionWatermarkPolicy {
			return coreag.CompactionWatermarkPolicy{}
		},
		MaxOverflowRecoveries: func() int {
			return chat.DefaultMaxOverflowRecoveriesPerTurn
		},
		// system-prompt-layers WP03: surface the sandboxed agent-workspace
		// path in the environment-context layer of the system prompt. Empty
		// when DataDir is unset (test path) — the adapter then renders a
		// generic sandboxed-workspace note.
		WorkspaceDir: workspaceDir,
		// spec 089 FR-4: honest workspace description (granted mount vs
		// private sandbox vs fallback). Empty keeps the generic wording.
		WorkspaceNote: workspaceNote,
		// system-prompt-layers WP04: append the user's chat custom
		// instructions as the final system-prompt layer.
		CustomInstructions: customInstructions,
		EnvDefaults:        envDefaults,
		ToolDiscoverer:     chatToolDiscovererAdapter{inner: tools},
		ToolExposure:       toolExposure,
		ModelWindow:        newModelWindows(reg, settingsImpl).ContextWindow,
		Attachments:        attachments,
		// model-settings-reach-the-model-01PMZ101 UNIT-6 / WP10:
		// *session.Manager satisfies chat.KnobsDefaultResolver directly
		// (GetKnobsDefault(ctx, sessionID) (*llm.RequestKnobs, error)) —
		// the same manager already threaded through as sessionMgr above.
		KnobsDefault:       sessionMgr,
		Compaction:         compactionDeps,
		CompactionPipeline: chatCompactionPipeline,
		PartialPersister:   partialPersister,
		StreamCheckpoints:  streamCheckpoints,
		UsageHook:          usageHookFn,
		TurnUsage:          fanOutTurnUsage(turnUsageObserver(fleetUsage), mlProducer.turnObserver()),
		PostSendHook:       postSendHookFn,
		AutoTitle:          autoTitleDeps,
		// multimodal-io-extended-01KQ8TD2 WP02: wire the concrete artifact
		// sink as the generated-image capturer so StreamGeneratedImage
		// events land in the artifact store with Source=="model_output".
		GeneratedImageCapturer: artifactSinkConcrete,
		// autonomy-knobs-live-01PMAG02 WP01: without this, every
		// downstream autonomy-knob consumer (tokenCeiling, recapStyle,
		// destructiveActionPosture, and the maxIterations dial above)
		// reads r.cfg.AutonomyKnobs == nil and silently no-ops — the
		// gap this WP closes.
		AutonomyKnobs: autonomyKnobsProvider,
		// owner directive 2026-09-09, mission requirement 3: constructed
		// once here so core/rpc.NewSubagentRunSpawner's BudgetOverrides
		// can be wired to the SAME instance via
		// chatRunner.SubagentBudgets() — see the SetRunSpawner call site
		// in New(). nil would silently disable the profile-budget clamp
		// (Set/Get/Clear are all nil-receiver-safe), so this is the one
		// place that must not be left unset.
		SubagentBudgets: chat.NewSubagentBudgetRegistry(),
		// subagent-control-and-background-tasks-01PMZB11 UNIT-8: same
		// shape and same reasoning as SubagentBudgets immediately
		// above — constructed once here so core/rpc/views/branches's
		// PauseSubagent/ResumeSubagent (wired below, at the
		// branchesview.New call site) write into the SAME instance
		// StartStream reads via chatRunner.SubagentPause(). nil would
		// silently make Subagent_Pause a no-op (Pause/Resume/Wait are
		// all nil-receiver-safe), so this is the one place that must
		// not be left unset.
		SubagentPause: chat.NewSubagentPauseRegistry(),
		// trust-surfaces-that-fire-01PMZ202 WP19: without these three,
		// driveRun's `if r.cfg.SecretLookup != nil` guard never fires,
		// so refs.WithResolver / refs.WithTurnSanitizer are never
		// installed and core/tools/bash, core/tools/webfetch and
		// core/mcp/transport/stdio/server.go's existing
		// refs.ResolverFromContext(ctx) calls keep seeing nil — the
		// defect this WP exists to close. SecretAuditEmitter is
		// deliberately left unset (nil, no-op) — see chat.Config's doc
		// comment on that field.
		SecretLookup: secretLookup,
		SecretGate:   secretGate,
		SecretBudget: secretBudget,
		// risk-rated-autonomy-01PMRA01 WP05+WP06+WP07: STILL
		// DELIBERATELY NIL. Reviewer ruling 2026-09-14 (this exact PR,
		// same review round the offline-floor fix below landed in):
		// do NOT flip this to secretGate yet, even though WP05+WP06+WP07
		// are all implemented and green. Two things remain, both
		// required before the flip, and BOTH must be true — this is not
		// an either/or:
		//
		//   (a) DONE, this change: the offline-floor path
		//       (kernel_tool_adapter.go's resolveLayer3OfflineFloor,
		//       gated on errors.Is(err, risk.ErrUnreachable)) was
		//       missing — every rater error, including true
		//       unreachability (no network, no credentials, a dead
		//       profile), used to fall through to the ordinary prompt.
		//       Combined with rung 5's (correct, untouched) "unattended
		//       -> deny immediately", an offline rater would have turned
		//       into "deny every un-granted MCP tool for the whole
		//       run" the instant this flipped on — the exact inversion
		//       of the owner's stated autonomous-mode goal ("run an
		//       agent for hours doing work and not stop it"). Fixed:
		//       true unreachability now degrades to the SAME family
		//       floor WP06 already computes (a baseline score of 0
		//       through ApplyFamilyFloor), so a benign un-granted tool
		//       still proceeds and a destructive/unclassifiable one
		//       still surfaces — see resolveLayer3OfflineFloor's doc
		//       comment and spec.md FR-004's amendment (lines 271-274)
		//       for the full reasoning, and
		//       ToolConfirmPathLayer3OfflineFloor for how it is logged
		//       distinctly rather than folded into a reused
		//       rater-failed path.
		//
		//   (b) STILL OPEN, RE-MEASURED 2026-09-15 (WP05-WP10 finishing
		//       pass) — and it STAYS open: a rating-model setting exists
		//       (Settings.RiskRaterModel, core/policy/risk.
		//       ResolveRaterModel's three-rung ladder) and this pass ran
		//       the harness at /private/tmp/claude-501/.../scratchpad/
		//       rater-latency/main.go (a `go run` binary against the
		//       owner's real dev profile — never `go test`, per the
		//       keyring-seam constraint) fixed to route model selection
		//       through risk.ResolveRaterModel instead of its original
		//       profiles[0].Model shortcut (that shortcut is exactly the
		//       defect (b) used to describe: it measured "aion-labs/
		//       aion-2.0", the reasoning CHAT model, at a 3.9s median /
		//       47% failure rate — not the shipped rating default at
		//       all). Fixed and re-run TWICE against the real
		//       "openrouter-4-models" profile, 15 measured calls each
		//       (2 warmups excluded per run), rung=provider_default
		//       resolving to openrouter -> qwen/qwen-2.5-7b-instruct both
		//       times:
		//
		//         run 1: 15/15 succeeded, median 320.4ms, p90 381.4ms, max 629.6ms
		//         run 2: 15/15 succeeded, median 359.5ms, p90 410.1ms, max 800.4ms
		//
		//       Both medians are ABOVE the ~300ms escalation bound
		//       (mission brief's own instruction: "escalate above ~300ms
		//       median on a cache miss rather than shipping quietly").
		//       This is a REAL number against the shipped default model
		//       on a live profile, end to end through risk.LLMRater.Rate
		//       — not a benchmark-of-record proxy, not a fake registry.
		//       The verdict was: measured, and it did not clear the bar.
		//
		//   OWNER RULING, 2026-09-15 (same day, supersedes the ~300ms
		//   bound above rather than pretending it was always met): the
		//   320.4ms / 359.5ms measured medians are ACCEPTED. Rationale:
		//   the rater only ever fires on an un-granted MCP tool inside a
		//   long-running agentic task — that population is exactly the
		//   one where a few hundred extra milliseconds on an uncached,
		//   unmatched dispatch is immaterial next to the tool call and
		//   model turn it gates. RiskGate flips to `secretGate` in THIS
		//   change. The measurement history above is kept verbatim
		//   (not deleted) so a future reader can see the actual number
		//   that was accepted and why, rather than inferring "it must
		//   have been under 300ms" from a flipped gate with no trail.
		//   If a future measurement regresses materially past ~360ms
		//   (e.g. a provider-side slowdown, or the default model
		//   changing), re-open this decision rather than assuming the
		//   2026-09-15 ruling still applies at a different number.
		//
		// (a) is done (offline-floor path, above). (b) is measured,
		// reported, and the owner accepted the number — see the ruling
		// immediately above. Owner: risk-rated-autonomy-01PMRA01.
		RiskGate: secretGate,
		// risk-rated-autonomy-01PMRA01 WP05: the LLM rater, built in
		// newLLMStack alongside chatAutoTitleGen and threaded in as the
		// riskRater parameter above. Live now that RiskGate (above) is
		// non-nil — layer 3 (Cedar NotApplicable) will actually consult
		// this rater instead of always resolving to the WP02/WP03 stub.
		// See RiskGate's own comment for the 2026-09-15 owner ruling
		// that accepted the measured latency and enabled this path.
		RiskRater: riskRater,
		// laya-advisors-01LAYA001 WP07: the advisor seam's turn-path
		// threading point. advisor is nil when reg == nil (mirrors
		// chatAdvisor's own nil-core guard in newLLMStack) — StartStream's
		// `if r.cfg.Advisor != nil` skips the entire hook in that case.
		Advisor:    advisor,
		AdviceDeps: adviceDeps,
	})
	if err != nil {
		logging.L().Error("chat.runner.construct_failed", "err", err.Error())
		return nil
	}
	return runner
}

// continuationPromptPrefix is the system-injection wrapper used by the
// resume flow's continuation prompt. The model sees:
//
//	"Your previous reply was cut off by a network error. Continue from
//	 where you stopped. Your interrupted reply ended with: <last 200 chars>"
//
// The literal "Continue from where you stopped." string keeps the
// continuation deterministic across providers (DeepSeek, OpenAI,
// Anthropic). Tail truncation at 200 chars matches the spec
// (long-turn-resilience-01KR3PRS plan §Layer 3).
//
// long-turn-resilience-01KR3PRS WP03.
const continuationPromptPrefix = "Your previous reply was cut off by a network error. Continue from where you stopped. Your interrupted reply ended with: "

// continuationPromptTailLen is the number of trailing characters of the
// partial reply we surface back to the model.
const continuationPromptTailLen = 200

// buildContinuationPrompt builds the continuation prompt the resume
// RPC persists as a user turn and hands to chat.ChatRunner.StartStream
// (by reference — see buildResumeStarter).
func buildContinuationPrompt(partial string) string {
	tail := partial
	if len(tail) > continuationPromptTailLen {
		// Truncate from the back so the model sees the most-recent
		// context, not the prefix.
		tail = tail[len(tail)-continuationPromptTailLen:]
	}
	return continuationPromptPrefix + tail
}

// buildResumeStarter wires a sessions.ResumeStarter onto the supplied
// chat runner + session manager so Sessions_ResumeMessage can open a
// continuation chat-stream against a partial assistant row.
//
// The starter:
//
//  1. Loads the partial row to extract the tail text + the session's
//     last-known (profileID, modelOverride). Today the chat runner does
//     not store a per-session profile/model mapping, so the resume
//     reuses whatever profile/model the caller threads in (production
//     wiring uses the chassis-default profile id; the frontend can
//     override via a future RPC arg).
//  2. Synthesizes the continuation prompt via buildContinuationPrompt.
//  3. Persists the synthesized prompt as a user row (the starter is that
//     row's single writer — the chat runner never writes a user turn,
//     chat-single-writer-01DOGF0G) and calls runner.StartStream with a
//     reference to it, so HistoryReadNode reads it and the AskBus
//     pre-seed carries its text on the first kernel fire.
//
// long-turn-resilience-01KR3PRS WP03.
func buildResumeStarter(runner *chat.ChatRunner, mgr *session.Manager, defaultProfileID, defaultModel string) sessions.ResumeStarter {
	if runner == nil || mgr == nil {
		return nil
	}
	return sessions.ResumeStarterFunc(func(ctx context.Context, sessionID, originalMessageID, profileID, modelOverride string) (string, error) {
		partial, err := mgr.GetMessage(ctx, sessionID, originalMessageID)
		if err != nil {
			return "", fmt.Errorf("rpc: load partial for resume: %w", err)
		}
		prompt := buildContinuationPrompt(partial.Content)
		if profileID == "" {
			profileID = defaultProfileID
		}
		if modelOverride == "" {
			modelOverride = defaultModel
		}
		// The continuation prompt lands as a user turn. That's the wrong
		// shape for a resume — we want the continuation row to be
		// assistant-role and stamped with continuation_of. The chat
		// runner will need a dedicated resume entrypoint to land the
		// right shape; for now we emit a user-turn with the continuation
		// prompt, which produces a fresh assistant turn that the frontend
		// can wire into the partial bubble manually via the
		// OriginalMessageID returned by the resume RPC.
		//
		// TODO(long-turn-resilience-WP04): plumb a dedicated
		// runner.StartResume(originalMessageID, prompt) entrypoint so
		// the persisted assistant row carries continuation_of natively
		// (via session.Manager.AppendContinuation) instead of relying
		// on the frontend to stitch the bubbles.
		//
		// SINGLE WRITER (chat-single-writer-01DOGF0G): before that
		// mission the runner persisted this prompt from the string it was
		// handed. It no longer writes user turns at all, so this starter —
		// the only caller with no frontend append in front of it — writes
		// the row itself and passes the runner a reference. Announce:
		// true, because nothing else will report this turn to fleet sync.
		stored, aerr := mgr.AppendMessage(ctx, sessionID, session.Message{
			Role:    session.RoleUser,
			Content: prompt,
		})
		if aerr != nil {
			return "", fmt.Errorf("rpc: persist continuation prompt: %w", aerr)
		}
		return runner.StartStream(ctx, profileID, sessionID, modelOverride, chat.UserTurn{
			MessageID: stored.ID,
			Text:      prompt,
			Announce:  true,
		})
	})
}

// chatToolDiscovererAdapter bridges corellm.ToolDiscoverer onto the
// chat package's narrower ToolCatalogDiscoverer surface so the chat
// runner can populate the LLM provider adapter's tool catalog on each
// StartStream without importing the LLM view.
type chatToolDiscovererAdapter struct {
	inner corellm.ToolDiscoverer
}

func (a chatToolDiscovererAdapter) Tools(ctx context.Context, sessionID string) ([]corellm.ToolSpec, error) {
	if a.inner == nil {
		return nil, nil
	}
	return a.inner.Tools(ctx, sessionID)
}

// chatSessionMessageReader is the model-visible history seam: what it
// returns IS the message array the next request carries (the chat
// graph's `history_in` node feeds `assistant_turn` directly).
//
// model-moves-transcript-01PMCH01 WP03 moved the projection itself into
// composeModelHistory (core/rpc/model_history.go); this type is the
// binding that resolves the gate and hands the rows over. It reads the
// session manager directly rather than through sessionHistoryReader's
// llm.SessionMessage projection because that projection drops the move
// metadata and the model-layer tool args — the two things the
// composition exists to read.
type chatSessionMessageReader struct {
	inner *sessionHistoryReader

	// moveFidelityDial reports the CURRENT position of
	// Settings.MoveFidelityHistory.
	//
	// READ-AT-CONSUMPTION, and this field is why: it is a func, not a
	// bool, so the value cannot be latched when the chassis is built.
	// History() calls it on EVERY request, so a user who turns the dial
	// off gets the classic composition on their next message rather than
	// after a restart — the property liveDialResolver established after
	// the compaction boot-seed defect, and the property that makes this a
	// usable revert lever for a provider-visible change.
	//
	// nil means "no settings wired" and yields classic: fail-closed.
	moveFidelityDial func() bool
}

// History composes the model-visible message array for one request.
func (r chatSessionMessageReader) History(ctx context.Context, sessionID string, n int) ([]coreag.Message, error) {
	if r.inner == nil || r.inner.mgr == nil {
		return nil, nil
	}
	stored, err := r.inner.mgr.ListMessages(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return composeModelHistory(
		modelHistoryRowsFrom(stored),
		resolveMoveFidelity(r.moveFidelityHistoryEnabled(), r.sessionMoveMode(ctx, sessionID)),
		n,
	), nil
}

// moveFidelityHistoryEnabled reads the LIVE half of the gate, here, at
// the point of consumption. A nil dial or a read failure yields false —
// fail-closed onto today's composition, never onto the
// provider-visible one.
func (r chatSessionMessageReader) moveFidelityHistoryEnabled() bool {
	if r.moveFidelityDial == nil {
		return false
	}
	return r.moveFidelityDial()
}

// sessionMoveMode reads the DURABLE half of the gate: which mode this
// session was created under. A lookup failure returns "", which
// resolveMoveFidelity reads as classic — the same answer a
// pre-migration session gives, and the safe one.
func (r chatSessionMessageReader) sessionMoveMode(ctx context.Context, sessionID string) string {
	rec, err := r.inner.mgr.Get(ctx, sessionID)
	if err != nil {
		return ""
	}
	return rec.MoveHistoryMode
}

// chatTurnSpanReader is the production binding of chat.TurnSpanReader
// (model-moves-transcript-01PMCH01 WP02). It answers "which user
// message opened the turn currently in flight" by walking the session's
// messages backwards to the last one with role=user.
//
// It reads the manager directly rather than reusing
// sessionHistoryReader because that adapter projects onto
// llm.SessionMessage, which drops the row id — the one field this
// lookup exists to return.
type chatTurnSpanReader struct {
	mgr *session.Manager
}

func (r chatTurnSpanReader) LatestUserMessageID(ctx context.Context, sessionID string) (string, error) {
	if r.mgr == nil {
		return "", nil
	}
	msgs, err := r.mgr.ListMessages(ctx, sessionID)
	if err != nil {
		return "", err
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == session.RoleUser {
			return msgs[i].ID, nil
		}
	}
	return "", nil
}

// chatBrokerAdapter wraps *StreamBroker so the chat package's narrow
// Broker interface (Emit(topic, payload)) sees the same emitter the LLM
// view's StreamSink uses. Topic naming stays byte-equal to the legacy
// pump path so frontend useSession.ts is untouched.
type chatBrokerAdapter struct {
	broker *StreamBroker
}

func (b chatBrokerAdapter) Emit(topic string, payload any) {
	if b.broker == nil {
		return
	}
	b.broker.emitter.Emit(b.broker.EmitCtx(), topic, payload)
}

// chatToolPoolAdapter wraps the wrapped toolloop.MCPPool (built-in pool
// merged with the MCP stdio pool) onto the chat package's narrower
// ToolPool surface. Marshalling identical to toolloop.dispatchOne so a
// chat-driven dispatch fans through the same builtin / MCP stdio path
// the legacy pump used.
type chatToolPoolAdapter struct {
	inner toolloop.MCPPool
}

func (a chatToolPoolAdapter) Tools(ctx context.Context) ([]chat.ToolEntry, error) {
	if a.inner == nil {
		return nil, nil
	}
	raw, err := a.inner.Tools(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]chat.ToolEntry, 0, len(raw))
	for _, t := range raw {
		out = append(out, chat.ToolEntry{Server: t.Server, Name: t.Name})
	}
	return out, nil
}

func (a chatToolPoolAdapter) Call(ctx context.Context, server, tool string, args []byte) ([]byte, error) {
	if a.inner == nil {
		return nil, errors.New("chat: pool not wired")
	}
	out, err := a.inner.Call(ctx, server, tool, args)
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}

// chatPermsAdapter wraps toolloop.PermissionResolver onto the chat
// package's PermVerdict shape so the chat runner's kernel adapter can
// gate dispatches without a direct toolloop import.
type chatPermsAdapter struct {
	inner toolloop.PermissionResolver
}

func (p chatPermsAdapter) Resolve(ctx context.Context, sessionID, server, tool string) (chat.PermVerdict, error) {
	if p.inner == nil {
		return chat.PermVerdict{Server: server, Tool: tool, Policy: "auto_allow"}, nil
	}
	res, err := p.inner.Resolve(ctx, sessionID, server, tool)
	if err != nil {
		return chat.PermVerdict{}, err
	}
	return chat.PermVerdict{
		Server:           res.Server,
		Tool:             res.Tool,
		Policy:           string(res.Policy),
		Reason:           res.Reason,
		AskDespitePermit: res.AskDespitePermit,
	}, nil
}

// poolEventPublisher adapts the rpc.StreamBroker to the stdio
// pool's EventPublisher contract. Nil broker → no-op so embedding
// tests can leave the broker unset.
type poolEventPublisher struct {
	broker *StreamBroker
}

func (p *poolEventPublisher) Publish(topic string, payload any) {
	if p == nil || p.broker == nil {
		return
	}
	p.broker.emitter.Emit(p.broker.EmitCtx(), topic, payload)
}

// thresholdPublisher adapts the rpc.StreamBroker to the
// usage.Publisher contract used by the WP06 threshold scheduler.
// Identical-shape sibling of poolEventPublisher; lives separately so
// the usage package never imports rpc internals.
type thresholdPublisher struct {
	broker *StreamBroker
}

func (p *thresholdPublisher) Publish(topic string, payload any) {
	if p == nil || p.broker == nil {
		return
	}
	p.broker.emitter.Emit(p.broker.EmitCtx(), topic, payload)
}

// attachmentsResolverAdapter bridges core/attachments.Manager into the
// llm view's AttachmentsResolver shape so the LLM impl never imports
// core/attachments directly.
type attachmentsResolverAdapter struct {
	mgr    *coreatt.Manager
	reader coreatt.SessionProjectReader
	// shared supplies the framed always-load block of teammates' Fleet
	// context, prepended as the base system layer. nil = none.
	shared *sharedContextSource
}

func (a *attachmentsResolverAdapter) ListResolved(ctx context.Context, sessionID string) ([]llm.ResolvedAttachment, error) {
	if a == nil || a.mgr == nil {
		return nil, nil
	}
	rows, err := a.mgr.ListResolved(ctx, a.reader, sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]llm.ResolvedAttachment, 0, len(rows)+1)
	if block := sharedAlwaysBlock(ctx, a.shared, a.reader, sessionID); block != "" {
		out = append(out, llm.ResolvedAttachment{Content: block, Kind: "system"})
	}
	for _, r := range rows {
		out = append(out, llm.ResolvedAttachment{
			Content: r.Content,
			Kind:    r.Kind,
		})
	}
	return out, nil
}

// chatAttachmentsResolverAdapter bridges core/attachments.Manager into the
// chat package's AttachmentsResolver shape (first-run-onboarding-01PMOB01
// WP02) so core/rpc/views/agentgraph/chat never imports core/attachments
// directly. Structurally identical to attachmentsResolverAdapter above —
// kept as a separate type because the two packages declare distinct
// ResolvedAttachment types (chat does not import views/llm).
type chatAttachmentsResolverAdapter struct {
	mgr    *coreatt.Manager
	reader coreatt.SessionProjectReader
	// shared: see attachmentsResolverAdapter.shared.
	shared *sharedContextSource
}

func (a *chatAttachmentsResolverAdapter) ListResolved(ctx context.Context, sessionID string) ([]chat.ResolvedAttachment, error) {
	if a == nil || a.mgr == nil {
		return nil, nil
	}
	rows, err := a.mgr.ListResolved(ctx, a.reader, sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]chat.ResolvedAttachment, 0, len(rows)+1)
	if block := sharedAlwaysBlock(ctx, a.shared, a.reader, sessionID); block != "" {
		out = append(out, chat.ResolvedAttachment{Content: block, Kind: "system"})
	}
	for _, r := range rows {
		out = append(out, chat.ResolvedAttachment{
			Content: r.Content,
			Kind:    r.Kind,
		})
	}
	return out, nil
}

// newContextsAPI opens the Context Library rooted at <DataDir>/contexts/
// and wraps it behind the view-scoped surface. A nil core (test path)
// or any open failure soft-fails to a nil-library API — Contexts_List
// returns ErrLibraryUnavailable so the frontend's empty-state card is
// the user-visible behaviour instead of a hard chassis crash.
//
// Returns the wrapped API and the open library (or nil) so the caller
// can wire the fsnotify watcher → broker bridge.
func newContextsAPI(c *core.Core) (contextsview.ContextsAPI, *corecontexts.Library) {
	if c == nil || c.DataDir() == "" {
		return contextsview.New(nil), nil
	}
	lib, err := corecontexts.Open(filepath.Join(c.DataDir(), "contexts"))
	if err != nil {
		return contextsview.New(nil), nil
	}
	// SweepTrash is best-effort on boot — a stale trash directory
	// shouldn't keep the surface from coming up.
	_ = lib.SweepTrash()
	return contextsview.New(lib), lib
}

// moduleSourceAdapter bridges core/attachments.Manager into the
// readcontextfile.ModuleSource interface so the read_context_file tool
// can enumerate the currently attached module directories for a session.
// It queries the attachment manager for all resolved attachments whose
// ContentSource has the "module:" scheme.
type moduleSourceAdapter struct {
	mgr    *coreatt.Manager
	reader coreatt.SessionProjectReader
}

func (s *moduleSourceAdapter) AttachedModuleDirs(ctx context.Context, sessionID string) ([]string, error) {
	if s == nil || s.mgr == nil {
		return nil, nil
	}
	rows, err := s.mgr.ListResolved(ctx, s.reader, sessionID)
	if err != nil {
		return nil, err
	}
	const prefix = "module:"
	var dirs []string
	seen := make(map[string]bool)
	for _, r := range rows {
		if !strings.HasPrefix(r.ContentSource, prefix) {
			continue
		}
		dir := r.ContentSource[len(prefix):]
		if dir != "" && !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	return dirs, nil
}

// contextsAttachmentAdder bridges core/attachments.Manager into the
// contextsview.AttachmentAdder interface so AttachModule can persist a
// context_attachments row without the contexts view importing the core
// attachments package directly.
type contextsAttachmentAdder struct {
	mgr *coreatt.Manager
}

func (a *contextsAttachmentAdder) Add(ctx context.Context, in contextsview.AttachmentInput) (contextsview.ModuleAttachment, error) {
	stored, err := a.mgr.Add(ctx, coreatt.Attachment{
		ScopeKind:     in.ScopeKind,
		ScopeID:       in.ScopeID,
		ContentSource: in.ContentSource,
		Content:       in.Content,
		Kind:          in.Kind,
	})
	if err != nil {
		return contextsview.ModuleAttachment{}, err
	}
	out := contextsview.ModuleAttachment{
		ID:            stored.ID,
		ScopeKind:     stored.ScopeKind,
		ScopeID:       stored.ScopeID,
		ContentSource: stored.ContentSource,
		Content:       stored.Content,
		Kind:          stored.Kind,
		Position:      stored.Position,
		CreatedAt:     stored.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
	return out, nil
}

// startContextsWatcher wires the library's fsnotify-backed watcher into
// the StreamBroker's Wails event surface so the frontend's listener on
// "contexts:tree-changed" receives ticks for both in-process mutations
// and external writes (operator drops a file in via Finder). A failing
// StartWatching is soft — Library mutators still notify subscribers
// in-process, just not external writes.
func startContextsWatcher(lib *corecontexts.Library, broker *StreamBroker) {
	if lib == nil || broker == nil {
		return
	}
	if err := lib.StartWatching(); err != nil {
		// Sandboxed runners (some CI configurations) deny inotify;
		// the in-process notification path still works via
		// notifyOp on every Save / CreateFolder / Rename / Delete.
		logging.L().Warn("contexts.watcher.start_failed", "err", err.Error())
		return
	}
	w := lib.Subscribe()
	go func() {
		for range w.Events() {
			broker.emitter.Emit(broker.EmitCtx(), "contexts:tree-changed", struct{}{})
		}
	}()
}

// mcpPoolAdapter bridges the wider core/mcp.Pool surface (which knows
// about ServerSpec, Open, Close) to the toolloop's narrow MCPPool
// view. The toolloop only needs Tools + Call; this adapter projects
// the pool's coremcp.Tool slice into toolloop.Tool form.
type mcpPoolAdapter struct {
	inner coremcp.Pool
}

func (a *mcpPoolAdapter) Tools(ctx context.Context) ([]toolloop.Tool, error) {
	tools, err := a.inner.Tools(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]toolloop.Tool, 0, len(tools))
	for _, t := range tools {
		out = append(out, toolloop.Tool{Server: t.Server, Name: t.Name})
	}
	return out, nil
}

func (a *mcpPoolAdapter) Call(ctx context.Context, server, tool string, args json.RawMessage) (json.RawMessage, error) {
	return a.inner.Call(ctx, server, tool, args)
}

// memoryGateAdapter wraps a cedar.Gate onto the memory.MemoryWriteGate
// interface so the memory store can fire cedar.CheckMemoryWrite on
// every Add without importing the cedar package directly. The adapter
// keeps DIRECTIVE_001 intact: core/memory has no policy/cedar import.
type memoryGateAdapter struct {
	gate cedar.Gate
}

// CheckWrite delegates to cedar.CheckMemoryWrite. nil gate is treated
// as AllowAll (every check passes), which matches the boot-stage
// default the chassis ships with.
func (a *memoryGateAdapter) CheckWrite(ctx context.Context, scope string) error {
	if a == nil || a.gate == nil {
		return nil
	}
	return cedar.CheckMemoryWrite(ctx, a.gate, scope)
}

// openMemoryStore opens the long-term-memory vector DB at
// <DataDir>/memory.gob. A nil core or any IO failure soft-fails to nil
// so the chassis still boots — the rpc surface treats nil as "memory
// unavailable" and the toggle in settings becomes a no-op.
func openMemoryStore(c *core.Core) corememory.Store {
	if c == nil || c.DataDir() == "" {
		return nil
	}
	store, err := corememory.NewChromemStore(filepath.Join(c.DataDir(), "memory.gob"))
	if err != nil {
		return nil
	}
	return store
}

// openMemoryClock builds the per-install memory HLC (memory-sync-01MEMSY01
// WP02) keyed by the fleet node id — the same value the memory sync lane
// sends as device_id, so HLC node ids and recall G-counter keys agree — and
// installs it on the store so every local mutation is stamped. Returns nil
// (stamping off; the sync client stamps unstamped fields on first push)
// when there is no store/DataDir or the persisted clock state is corrupt;
// the latter is logged, never silently reset, because a reset clock could
// hand out HLCs that sort before ones this install already pushed.
func openMemoryClock(c *core.Core, store corememory.Store) *corememory.HLC {
	if c == nil || c.DataDir() == "" || store == nil {
		return nil
	}
	nodeID, err := corefleet.NodeID(c.DataDir())
	if err != nil {
		logging.L().Warn("memory.hlc.node_id_failed", "err", err.Error())
		return nil
	}
	statePath := corememory.HLCStatePath(c.DataDir())
	clock, err := corememory.NewHLC(nodeID, statePath)
	if err != nil {
		// Unreadable state (corrupt / empty): rebuild the floor from the
		// highest HLC this install ever stamped — every chunk field in
		// memory.gob plus every queued forget — instead of leaving sync
		// unavailable. The lane reports degraded until the first clean save.
		stamps := corememory.StampedHLCs(context.Background(), store)
		if ob, oerr := corememory.OpenForgetOutbox(corememory.ForgetOutboxPath(c.DataDir()), nil); oerr == nil {
			for _, op := range ob.Pending() {
				stamps = append(stamps, op.HLC)
			}
		}
		clock, err = corememory.RecoverHLC(nodeID, statePath, stamps)
		if err != nil {
			logging.L().Error("memory.hlc.open_failed", "err", err.Error())
			return nil
		}
		logging.L().Warn("memory.hlc.rebuilt_from_stamps", "stamps", len(stamps))
	}
	if cs, ok := store.(corememory.ClockSetter); ok {
		cs.SetClock(clock)
	}
	return clock
}

// openMemoryForgetOutbox opens the persisted forget outbox
// (memory-sync-01MEMSY01 WP04). nil when there is no store/DataDir; a
// corrupt outbox is logged and left nil (forgets are then not recorded)
// rather than reset — resetting would silently drop queued forgets and let
// the next pull resurrect memories the user deleted.
func openMemoryForgetOutbox(c *core.Core, store corememory.Store, clock *corememory.HLC) *corememory.ForgetOutbox {
	if c == nil || c.DataDir() == "" || store == nil {
		return nil
	}
	ob, err := corememory.OpenForgetOutbox(corememory.ForgetOutboxPath(c.DataDir()), clock)
	if err != nil {
		logging.L().Error("memory.sync.outbox_open_failed", "err", err.Error())
		return nil
	}
	return ob
}

// memForgetRecorder adapts the outbox to the view's ForgetRecorder seam
// without the typed-nil-interface trap (a nil *ForgetOutbox stored in an
// interface would compare non-nil).
func memForgetRecorder(ob *corememory.ForgetOutbox) corememory.ForgetRecorder {
	if ob == nil {
		return nil
	}
	return ob
}

// buildMemorySync constructs and starts the Fleet memory sync lane
// (memory-sync-01MEMSY01 WP07). Returns nil — and starts nothing — when
// the store is not a SyncStore or the clock / outbox could not be opened.
// A nil / nop fleet client still builds the lane: it reports itself off
// (fleet_disabled) on every cycle and makes no request.
func buildMemorySync(a *API, flCl *corefleet.Client, dataDir string) *corefleet.MemorySync {
	if a == nil || a.memClock == nil || a.memForgets == nil || dataDir == "" {
		return nil
	}
	store, ok := a.memStoreRef.(corememory.SyncStore)
	if !ok {
		return nil
	}
	settingsRef := a.settingsImpl
	home, _ := os.UserHomeDir()
	coreRef, personal := a.core, a.personalStore
	ms, err := corefleet.NewMemorySync(corefleet.MemorySyncConfig{
		Client:  flCl,
		Store:   store,
		Clock:   a.memClock,
		Outbox:  a.memForgets,
		DataDir: dataDir,
		Caps: func() *corefleet.Capabilities {
			if settingsRef == nil {
				return nil
			}
			p := settingsRef.CapabilityPoller()
			if p == nil {
				return nil
			}
			c := p.Current()
			return &c
		},
		Lanes: func() *corefleet.SyncLanes {
			if settingsRef == nil {
				return nil
			}
			return settingsRef.FleetSyncLanes()
		}(),
		// WP06: pulled chunks arrive without vectors; index them with the
		// embedder as configured NOW (re-resolved per drain so a provider
		// added after boot is picked up). NoopEmbedder ⇒ nothing drains.
		AfterPull: func(ctx context.Context) {
			emb := newEmbedder(coreRef, personal, settingsRef)
			if n, err := corememory.DrainEmbedPending(ctx, store, emb, 500); err != nil {
				logging.L().Warn("memory.sync.reembed_failed", "indexed", n, "err", err.Error())
			}
		},
		HomeDir: home,
	})
	if err != nil {
		logging.L().Error("memory.sync.open_failed", "err", err.Error())
		return nil
	}
	ms.Start(context.Background())
	return ms
}

// buildMemoryPruneScheduler constructs the automatic prune-sweep
// scheduler for the long-term memory store (finding #61 GAP-1: see
// the API.pruneScheduler field doc). Returns nil when there is no
// real on-disk store to sweep — the same condition openMemoryStore
// itself already returns nil for (nil-core test chassis, or a boot
// with no DataDir) — which is what keeps this scheduler's background
// goroutine out of the ordinary unit-test suite: any test that builds
// API without a real DataDir gets store == nil here and this function
// never touches prune.NewScheduler at all.
//
// Uses prune.DefaultRules() — the same ruleset the manual "Prune
// preview" / "Prune now" inspector RPCs fall back to when
// memoryview.Config.PruneRules is left zero (which is exactly what
// the memoryview.New call in New() does today: it does not set
// PruneRules), so the automatic sweep and a manual run apply
// identical thresholds.
func buildMemoryPruneScheduler(store corememory.Store) *prune.Scheduler {
	if store == nil {
		return nil
	}
	pruner := prune.New(store, prune.DefaultRules(), memoryPruneNow)
	return prune.NewScheduler(pruner)
}

// memoryPruneNow is the clock the automatic prune sweep ages chunks
// against. nil means the wall clock, which is what production always
// uses. Tests that boot a committed profile fixture pin it: the boot
// sweep fires on every launch, and a fixture with fixed timestamps
// otherwise crosses StaleAfter on the calendar and loses chunks (this
// broke TestMemorySync_UpgradedProfileBoot on main once the v0.91.0
// gob turned ~60 days old).
var memoryPruneNow func() time.Time

// newEmbedder picks an eligible OpenAI-API-compatible personal provider
// and wires its keychain credential as the embedder's key source.
//
// Eligible provider Kinds (Bug #2 fix — universal embedder):
//
//   - "openai"                   → https://api.openai.com/v1/embeddings
//   - "openrouter"               → https://openrouter.ai/api/v1/embeddings
//   - "custom_openai_compatible" → <profile.Endpoint>/embeddings
//     (any profile whose Endpoint is set and whose Kind signals
//     OpenAI-API compatibility; covers llama-server, LM Studio,
//     Ollama, and any self-hosted proxy)
//   - "azure"                    → only when profile.Defaults contains
//     "deployment_id", "api_version", and "resource_name"; skipped
//     otherwise.
//
// Non-eligible Kinds (explicit exclusions):
//
//   - "anthropic" — Anthropic's API has no /v1/embeddings endpoint.
//   - "bedrock"   — AWS Titan Embeddings uses a different wire shape;
//     deferred — needs a dedicated Titan embedder (separate mission).
//
// Selection order: if Settings.EmbedderProviderProfileID is non-empty,
// that profile is used (when eligible). Otherwise the first eligible
// profile in store order is chosen.
//
// The selected model is Settings.EmbedderModelOverride when non-empty;
// otherwise a per-Kind default applies.
func newEmbedder(_ *core.Core, store personal.Store, settingsImpl *settings.API) corememory.Embedder {
	if store == nil {
		return corememory.NoopEmbedder{}
	}
	profiles, err := store.List()
	if err != nil {
		return corememory.NoopEmbedder{}
	}
	// Read user preferences from settings.
	var profileIDOverride, modelOverride string
	if settingsImpl != nil && settingsImpl.Store() != nil {
		if all, lerr := settingsImpl.Store().LoadAll(); lerr == nil {
			profileIDOverride = all.EmbedderProviderProfileID
			modelOverride = all.EmbedderModelOverride
		}
	}
	return newEmbedderFromProfiles(profiles, profileIDOverride, modelOverride)
}

// newEmbedderFromProfiles is the testable core of newEmbedder. It picks
// the best eligible profile from profiles given the optional overrides
// for profile ID and model.
func newEmbedderFromProfiles(profiles []corellm.ProviderProfile, profileIDOverride, modelOverride string) corememory.Embedder {
	// Build a key resolver for a keychain-backed profile locator.
	makeKeychainResolver := func(locator string) corememory.KeyResolver {
		return func(_ context.Context) ([]byte, error) {
			val, err := keyringGetMigrating(locator)
			if err != nil {
				return nil, fmt.Errorf("memory: keychain get %q: %w", locator, err)
			}
			return []byte(val), nil
		}
	}

	// resolveKeyForProfile returns a KeyResolver for the supported cred
	// kinds; nil when the cred kind is not supported by the embedder.
	resolveKeyForProfile := func(p corellm.ProviderProfile) corememory.KeyResolver {
		switch p.Cred.Kind {
		case "keychain":
			if p.Cred.Locator == "" {
				return nil
			}
			return makeKeychainResolver(p.Cred.Locator)
		case "env":
			if p.Cred.Locator == "" {
				return nil
			}
			locator := p.Cred.Locator
			return func(_ context.Context) ([]byte, error) {
				val := os.Getenv(locator)
				if val == "" {
					return nil, fmt.Errorf("memory: env var %q is empty", locator)
				}
				return []byte(val), nil
			}
		default:
			// aws_profile, file, kms — not yet supported for embeddings.
			return nil
		}
	}

	// eligibleEmbedder constructs an OpenAIEmbedder for a known-eligible
	// profile. Returns nil when the profile is not eligible.
	eligibleEmbedder := func(p corellm.ProviderProfile, model string) corememory.Embedder {
		resolver := resolveKeyForProfile(p)
		if resolver == nil {
			return nil
		}
		const defaultModel = "text-embedding-3-small"
		switch p.Kind {
		case "openai":
			m := defaultModel
			if model != "" {
				m = model
			}
			return corememory.NewOpenAIEmbedder(resolver,
				corememory.WithOpenAIModel(m),
				corememory.WithOpenAISourceKind(p.Kind))

		case "openrouter":
			m := defaultModel
			if model != "" {
				m = model
			}
			return corememory.NewOpenAIEmbedder(resolver,
				corememory.WithOpenAIEndpoint("https://openrouter.ai/api/v1/embeddings"),
				corememory.WithOpenAIModel(m),
				corememory.WithOpenAISourceKind(p.Kind))

		case "custom_openai_compatible":
			// The profile's Endpoint is the base URL of the
			// OpenAI-compatible server.  We append "/embeddings" to
			// build the full path.  A missing or empty Endpoint is
			// treated as ineligible so we don't silently hit the default
			// OpenAI URL under an unrecognised profile.
			if p.Endpoint == "" {
				return nil
			}
			endpoint := strings.TrimRight(p.Endpoint, "/") + "/embeddings"
			m := defaultModel
			if model != "" {
				m = model
			} else if p.Model != "" {
				// For custom servers the profile's own model is the
				// most sensible default (the server may not serve
				// text-embedding-3-small at all).
				m = p.Model
			}
			return corememory.NewOpenAIEmbedder(resolver,
				corememory.WithOpenAIEndpoint(endpoint),
				corememory.WithOpenAIModel(m),
				corememory.WithOpenAISourceKind(p.Kind))

		case "azure":
			// Azure OpenAI embeddings require a deployment ID and API
			// version, which are stored in the profile's Defaults map.
			// Skip when either is missing rather than falling back to a
			// bad URL.
			defaults := p.Defaults
			deploymentID, _ := defaults["deployment_id"].(string)
			apiVersion, _ := defaults["api_version"].(string)
			resource, _ := defaults["resource_name"].(string)
			if deploymentID == "" || apiVersion == "" || resource == "" {
				return nil
			}
			endpoint := fmt.Sprintf(
				"https://%s.openai.azure.com/openai/deployments/%s/embeddings?api-version=%s",
				resource, deploymentID, apiVersion,
			)
			m := p.Model
			if model != "" {
				m = model
			}
			return corememory.NewOpenAIEmbedder(resolver,
				corememory.WithOpenAIEndpoint(endpoint),
				corememory.WithOpenAIModel(m),
				corememory.WithOpenAISourceKind(p.Kind))

		default:
			// anthropic, bedrock, and any unknown kind are not eligible.
			return nil
		}
	}

	// If a specific profile ID is requested, try it first.
	if profileIDOverride != "" {
		for _, p := range profiles {
			if p.ID == profileIDOverride {
				if emb := eligibleEmbedder(p, modelOverride); emb != nil {
					return emb
				}
				// Requested profile is ineligible — fall through to auto-pick.
				break
			}
		}
	}

	// Auto-pick: first eligible profile in store order.
	for _, p := range profiles {
		if emb := eligibleEmbedder(p, modelOverride); emb != nil {
			return emb
		}
	}
	return corememory.NoopEmbedder{}
}

// personalProfileLister adapts personal.Store to the memoryview.ProfileLister
// interface so the MemoryAPI can inspect configured provider profiles for the
// EmbedderEligibility surface without importing personal directly.
type personalProfileLister struct {
	store personal.Store
}

func (l *personalProfileLister) ListProfiles() []corememory.ProfileEligibilityInput {
	if l == nil || l.store == nil {
		return nil
	}
	profiles, err := l.store.List()
	if err != nil {
		return nil
	}
	out := make([]corememory.ProfileEligibilityInput, 0, len(profiles))
	for _, p := range profiles {
		defaults := p.Defaults
		deploymentID, _ := defaults["deployment_id"].(string)
		apiVersion, _ := defaults["api_version"].(string)
		resource, _ := defaults["resource_name"].(string)
		out = append(out, corememory.ProfileEligibilityInput{
			Kind:          p.Kind,
			Endpoint:      p.Endpoint,
			AzureComplete: deploymentID != "" && apiVersion != "" && resource != "",
		})
	}
	return out
}

// newCorpusManager wires the corpora subsystem against the chassis's
// storage + DataDir + the same embedder the memory retriever uses.
// Returns nil when c lacks a real storage handle (test path) so the
// rpc view surfaces ErrManagerUnavailable.
//
// The corpus.Embedder seam mirrors core/memory.Embedder shape so the
// adapter is trivial; embedding model parity matters because the
// vector index dimensions must align across the two subsystems if a
// future "memory pulls from corpora" path lands.
func newCorpusManager(c *core.Core, embedder corememory.Embedder) *corecorpus.Manager {
	if c == nil || c.DataDir() == "" {
		return nil
	}
	store := c.Storage()
	if store == nil {
		return nil
	}
	return corecorpus.NewManager(corecorpus.NewStorageDB(store), c.DataDir(), corpusEmbedderFor(embedder))
}

// corpusEmbedderFor adapts a corememory.Embedder onto the narrower
// corecorpus.Embedder seam, or returns nil for an unconfigured
// (Noop/nil) embedder — corecorpus.Manager treats a nil embedder as
// "reject ingest with ErrEmbedderUnavailable" rather than crashing on a
// Noop that would silently return zero-length vectors. Shared by
// newCorpusManager (boot) and RefreshEmbedder (AN-12, chat-turn-
// integrity-01PMZ606 WP13 — a provider picked after boot) so both paths
// apply the identical Noop check.
func corpusEmbedderFor(embedder corememory.Embedder) corecorpus.Embedder {
	if embedder == nil {
		return nil
	}
	if _, ok := embedder.(corememory.NoopEmbedder); ok {
		return nil
	}
	return &corpusEmbedderAdapter{inner: embedder}
}

// RefreshEmbedder recomputes the shared embedder from the personal
// provider profiles + Settings selection AS THEY STAND NOW, and pushes
// the result onto the live corpus.Manager (AN-12, chat-turn-integrity-
// 01PMZ606 WP13, ruling X-4). Wired as settings.API's embedder-change
// notifier (see New(), just after a.corpusMgr is constructed), so a
// profile the user selects after boot — the common path, since most
// installs have no eligible embedder profile at first launch — reaches
// corpus ingest/search without a restart. Mirrors the boot-time
// computation in New() (newEmbedder + embedderCaptureDecorator +
// corpusEmbedderFor) exactly, so a provider picked live behaves
// identically to one already configured at boot.
//
// Deliberately does not touch the memory retriever: its embedder is
// captured by value into corememory.NewRetriever at boot with no
// setter, so it stays frozen across a live embedder-config change
// today. That is a pre-existing, narrower gap outside AN-12's scope
// (which names corpus specifically, via exec_state.go's live kernel
// call site) — not something this WP silently expands to cover.
func (a *API) RefreshEmbedder() {
	if a == nil || a.corpusMgr == nil {
		return
	}
	embedder := newEmbedder(a.core, a.personalStore, a.settingsImpl)
	if _, isNoop := embedder.(corememory.NoopEmbedder); !isNoop {
		embedder = &embedderCaptureDecorator{inner: embedder}
	}
	a.corpusMgr.SetEmbedder(corpusEmbedderFor(embedder))
}

// newGraphManager constructs the agent-graph view's Manager. Nil core
// or empty DataDir falls back to a memory-only manager so tests + the
// nil-Core path keep working — the manager still surfaces the bundled
// library and runs in-memory graphs; user-graph persistence is the
// only feature lost when DataDir is empty.
func newGraphManager(c *core.Core) *graphview.Manager {
	mgr, _, _, _ := newGraphManagerWithDeps(c, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	return mgr
}

// compactionGlobalSeed derives the FR-041 global-layer CompactionConfig
// from the user's ACTUAL effective compaction aggressiveness dial
// (settings.Settings.EffectiveCompactionAggressiveness — the same
// resolver buildCompactionWiring's Aggressiveness closure reads for
// the pre-send path) rather than a hardcoded tier string. This closes
// the gap where compaction.ProductionDefaults() was wired
// unconditionally regardless of what the user actually dialed
// (including "off").
//
// Falls back to compaction.ProductionDefaults() — PresetForTier
// ("balanced"), the documented default tier — when settingsImpl is nil,
// its store is nil, or the load errors (nil-Core test-harness boot
// paths, and any store I/O failure at construction time). This
// preserves the exact pre-existing behaviour for every caller that
// doesn't have a settings store available, and for a user who has
// never touched the dial (empty persisted value resolves to
// "balanced" via EffectiveCompactionAggressiveness itself).
//
// This supplies the BOOT seed. Keeping the global layer in step with a
// dial the user changes afterwards is liveDialResolver's job — see
// below.
func compactionGlobalSeed(settingsImpl *settings.API) compaction.CompactionConfig {
	if settingsImpl == nil || settingsImpl.Store() == nil {
		return compaction.ProductionDefaults()
	}
	s, err := settingsImpl.Store().LoadAll()
	if err != nil {
		return compaction.ProductionDefaults()
	}
	return compaction.PresetForTier(string(s.EffectiveCompactionAggressiveness()))
}

// liveDialResolver keeps the FR-041 global layer in step with the
// compaction aggressiveness dial.
//
// THE BUG IT FIXES. compactionGlobalSeed reads the dial exactly once,
// when the pipeline is constructed. That was harmless while every dial
// tier resolved to the same per-site posture — the automatic sites were
// disabled everywhere, so a stale global layer could only mis-set
// numerics nothing evaluated. agentgraph-total-convergence-01PMGX01 WP08
// made the posture tier-dependent: SitePreCall is enabled at every tier
// except "off". A boot-time seed then means a user who moves the dial to
// "off" mid-session keeps getting automatic pre-call compaction until
// they restart the app, while the `compact` node — which reads the dial
// live on every turn — correctly stops. One control, two answers, and
// the one that ignores the user is the one that spends their tokens.
//
// WHY A RESOLVER WRAPPER AND NOT A SAVE HOOK. The dial reaches the store
// through more than one path: settings.API.Set (the Settings panel) and
// the fleet sync applier (core/rpc/sync_categories.go), which writes
// through SaveAll directly. A hook on one of them silently misses the
// other, and "we forgot a write path" is the same defect class in a new
// costume. Reading the dial where it is CONSUMED cannot be bypassed by
// adding a seventh way to write it.
//
// COST. The dial is re-read on each Resolve, and the underlying layer is
// rewritten only when the tier has actually changed — so the steady
// state is one settings load per compaction decision (a handful per
// turn; the chat path already loads settings per send) and zero writes.
//
// PRECEDENCE. Writing LayerGlobal means a tier change overwrites an
// FR-041 global config set through the compaction Settings view. That is
// last-writer-wins between two controls over one layer, which is what
// the two already were — the boot seed clobbered the same layer at every
// launch. The project/session/run/node layers are untouched and still
// win over both.
type liveDialResolver struct {
	// Embedded so Get / Set / Attribution pass straight through: this
	// type overrides exactly one method and must not become a place
	// where cascade semantics get re-implemented.
	compaction.Resolver

	// tier returns the dial's current effective value.
	tier func() string

	mu   sync.Mutex
	last string
}

// Resolve syncs the global layer to the live dial, then delegates.
func (r *liveDialResolver) Resolve(scope compaction.ScopeKey) compaction.CompactionConfig {
	r.syncTier()
	return r.Resolver.Resolve(scope)
}

// syncTier rewrites the global layer when — and only when — the dial has
// moved since the last observation.
//
// chat-turn-integrity-01PMZ606 WP06: the first call used to always
// write, on the theory that it made the resolver's state a function of
// the dial rather than of whatever the boot seed happened to catch. In
// practice that theory was the bug: newLiveDialResolver wraps a resolver
// that has ALREADY loaded the user's persisted compaction.yaml (which
// may hold hand-tuned fields the compaction Settings view wrote, not
// merely PresetForTier(tier) verbatim), and the first Resolve() call —
// triggered by the panel's own GetEffective, or by the first turn of the
// user's session — clobbered that just-loaded layer wholesale before the
// user ever saw it. newLiveDialResolver now seeds `last` from the dial's
// value at construction time, so this first call is a no-op unless the
// dial has genuinely moved since boot — exactly the same test this
// function already applies to every later call.
func (r *liveDialResolver) syncTier() {
	if r == nil || r.tier == nil {
		return
	}
	t := r.tier()
	if t == "" {
		// The dial could not be read. Leave the layer holding whatever
		// it already has rather than snapping to a tier the user did
		// not choose — PresetForTier("") resolves to "balanced", which
		// would silently re-enable automatic compaction for a user who
		// dialed it off. EffectiveCompactionAggressiveness never
		// returns empty, so this can only be the read-failure sentinel.
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if t == r.last {
		return
	}
	r.last = t
	r.Resolver.Set(compaction.LayerGlobal, "", compaction.PresetForTier(t))
}

// newLiveDialResolver wraps inner so the global layer tracks the dial.
// Returns inner unchanged when there is no settings store to read (the
// nil-Core test chassis), which leaves the boot seed in place — the
// pre-existing behaviour for callers with no dial to track.
//
// WP06: `last` is seeded from the dial's value read right here, at
// construction — the same read compactionGlobalSeed already made to
// compute inner's boot seed, and (barring a hand-edited settings file
// between the two reads) the same tier that produced whatever
// compaction.yaml's global section already holds by the time inner was
// built. Seeding it means syncTier's first call is a no-op unless the
// dial has moved since boot, instead of unconditionally overwriting the
// persisted layer the very first time anything resolves — see syncTier.
func newLiveDialResolver(inner compaction.Resolver, settingsImpl *settings.API) compaction.Resolver {
	if inner == nil || settingsImpl == nil || settingsImpl.Store() == nil {
		return inner
	}
	tier := func() string {
		s, err := settingsImpl.Store().LoadAll()
		if err != nil {
			// Empty is the read-failure sentinel; syncTier treats
			// it as "leave the layer alone".
			return ""
		}
		return string(s.EffectiveCompactionAggressiveness())
	}
	return &liveDialResolver{
		Resolver: inner,
		tier:     tier,
		// Seed with today's dial value, not the zero value, so the
		// first syncTier() call is a no-op unless the dial has
		// genuinely moved since this resolver was constructed. An
		// unreadable dial (tier() returning "") seeds `last` to ""
		// too, which is consistent: syncTier already treats "" as
		// "leave the layer alone" on every subsequent call.
		last: tier(),
	}
}

// newGraphManagerWithDeps wires production seams into the graph
// kernel's Env. Each non-nil dep is wrapped in the corresponding
// agentgraph adapter and threaded into every Run. Nil deps fall back
// to the agentgraph nil-stubs so the kernel keeps booting in test
// harnesses that don't care about the wiring.
//
// bashStore must be the SAME instance the bash built-in tool writes
// to so a downstream read_bash_output node sees transcripts written
// by a prior bash call. Pass nil to disable read_bash_output entirely.
//
// Returns the graph Manager, the FR-041 compaction pipeline it built the
// kernel with (so the caller can wire the same pipeline instance onto
// the RPC Settings surface — compactionview.API, one Pipeline reachable
// both from live kernel runs and from the Settings UI that edits its
// cascading config, see compaction-convergence-01PMDL05 WP01), and the
// *graphview.BranchSeamAdapter this call constructed as EnvDeps.Branch
// (nil when convMgr is nil) — subagent-control-and-background-tasks-
// 01PMZB11 UNIT-6's caller (New()) needs the concrete instance back so
// it can late-bind a RunSpawner onto it once the LLM stack exists, and
// so registerBuiltinTools can be given a real, spawner-capable seam.
// The fourth return is the *graphview.PolicyGateAdapter installed as
// EnvDeps.Policy (graph-fs-gate-01GFSG01 WP02): New() late-binds the
// fs builtin tools' *corefs.Gate onto it via SetFileGate once
// newLLMStack has built that gate — same late-bind shape as the
// branch seam above, for the same ordering reason.
func newGraphManagerWithDeps(
	c *core.Core,
	convMgr *coreconv.Manager,
	corpusMgr *corecorpus.Manager,
	memStore corememory.Store,
	embedder corememory.Embedder,
	bashStore *corebash.Store,
	settingsImpl *settings.API,
	// cedarEngine is the process-shared Cedar engine (WP05 hoist,
	// consent-surfaces-truth-01PMTR01) — a.cedarEngine at the
	// production call site in New(). nil degrades to AllowAll exactly
	// as buildCedarGate("") always did (empty DataDir, the nil-core
	// test chassis, or a logged boot-time construction failure).
	cedarEngine *cedar.Engine,
	// hookRunner is the process-singleton *hooks.Runner — a.hookRunner
	// at the production call site in New(), populated by newHooksStack
	// (WP06 / UNIT-5). nil degrades to no lifecycle hooks firing at the
	// tool-dispatch boundary, exactly as production behaved before WP09
	// / UNIT-8 (trust-surfaces-that-fire-01PMZ202): the seam existed and
	// was read from three call sites, but nothing ever constructed the
	// one implementation.
	hookRunner *hooks.Runner,
	// auditImpl is a.auditImpl — the Settings audit ring. Threaded here
	// so Graph_ResolveApproval's resolution lands in the same audit
	// surface every other gated RPC writes to
	// (approval-node-01PMZC12 UNIT-3). nil is a valid boot state (see
	// New()'s auditImpl construction failure path); wrapped nil-safely
	// below.
	auditImpl *audit.API,
	// mlProducer is a.mlProducer (ml-producer-01MLPRD01 WP03): its
	// recorder becomes EnvDeps.ToolCalls. nil-safe.
	mlProducer *mlProducerWiring,
) (*graphview.Manager, *compaction.Pipeline, *graphview.BranchSeamAdapter, *graphview.PolicyGateAdapter) {
	dataDir := ""
	if c != nil {
		dataDir = c.DataDir()
	}
	deps := graphview.EnvDeps{}
	if obs := newFleetUsageObserver(settingsImpl); obs != nil {
		// Usage telemetry for every kernel run (chat and library-graph
		// alike): one report per completed tool invocation. Inert until the
		// user consents and an account-attributed pipeline is active.
		deps.ToolUsage = obs
	}
	// ml-producer-01MLPRD01 WP03: every exit of every model-emitted tool
	// call, with its typed outcome, reaches the ML recorder (which writes
	// nothing unless the consent gate is open).
	if obs := mlProducer.toolCallObserver(); obs != nil {
		deps.ToolCalls = obs
	}
	if hookRunner != nil {
		// WP09 / UNIT-8: both production Env literals (chat_runner.go
		// and manager.go) inherit EnvDeps via applyTo, so this single
		// assignment reaches every kernel run — chat and library-graph
		// alike — with the real pre_tool_use / post_tool_use /
		// post_tool_use_failure fire path.
		deps.LifecycleHooks = &hooks.LifecycleRunnerAdapter{Runner: hookRunner}
	}
	var branchSeam *graphview.BranchSeamAdapter
	if convMgr != nil {
		branchSeam = graphview.NewBranchSeamAdapter(convMgr, sessionManagerOrNil(c))
		deps.Branch = branchSeam
		// engineer-truth-pass-01PMTP01 WP08 (finding B16): the merge-
		// suggestion heuristic is only meaningful once a real
		// BranchSeam is wired — without one, ActiveBranchForChildSession
		// never reports a live branch child, so there's nothing for the
		// suggester to evaluate. Gating it here (rather than
		// unconditionally) keeps that pairing explicit at the wiring
		// site instead of relying on the chat runner's nil-Branch guard
		// alone.
		deps.MergeSuggester = coreag.NewMergeSuggester()
	}
	if corpusMgr != nil {
		deps.Corpus = graphview.NewCorpusBackendAdapter(corpusMgr)
	}
	if memStore != nil {
		deps.Memory = graphview.NewMemoryStoreAdapter(memStore, embedder)
	}
	// Cedar policy gate: the process-shared engine (WP05 hoist) when one
	// was constructed, so user-supplied policies in <DataDir>/policy/*.cedar
	// take effect immediately AND a later SavePolicy + Reload reaches
	// this gate like every other one. The Engine ships an embedded
	// default policy bundle that permits the five gate categories with
	// logging — so an empty <DataDir>/policy/ still gives the harness's
	// "default-allow with audit" stance, not a fail-closed posture.
	//
	// graph-fs-gate-01GFSG01 WP01 (FR-3, owner ruling 2026-10-03:
	// "corrupt policy fails closed"): this used to fall back to AllowAll
	// whenever no engine existed, and — worse — a user .cedar file that
	// failed to parse never even reached that fallback: Engine.Reload
	// skips the bad file and keeps running on the embedded defaults,
	// which permit file_write/file_read for every resource, so the
	// user's forbid rules silently vanished. cedar.FailClosedOnLoadError
	// now denies graph file/exec/state-write actions while any user
	// policy source failed to load (re-checked on every call, so a fix +
	// ReloadPolicies lifts it), records the denial in the engine's
	// decision log, and names the failing file — the same per-file
	// parse_err the Policy view already lists via ListPolicies.
	//
	// "No policy configured" stays distinct from "policy failed to
	// load": buildCedarEngineOrNil returns nil ONLY for an empty
	// DataDir (the nil-Core test chassis — absence, AllowAll as before)
	// or a construction failure. So a nil engine WITH a DataDir is a
	// load failure and fails closed too.
	var graphBootErr error
	if cedarEngine == nil && dataDir != "" {
		graphBootErr = errors.New("cedar policy engine failed to load at boot (see log: cedar engine construction failed)")
	}
	graphCedarGate := cedar.FailClosedOnLoadError(cedarEngine, graphBootErr)
	policyAdapter := graphview.NewPolicyGateAdapter(graphCedarGate)
	deps.Policy = policyAdapter
	if bashStore != nil {
		deps.BashStore = bashStore
		deps.BashOutput = graphview.NewBashOutputStoreAdapter(bashStore)
		// turn-context-runway-01PMAG03 WP01: the same store backs the
		// truncated-tool-output archive, so the handle named in an
		// elision marker resolves through the existing read_bash_output
		// path instead of being a dead reference.
		deps.ToolOutputArchive = graphview.NewToolOutputArchiveAdapter(bashStore)
	}
	// Tier source: lets the Planner/Review/Reflect executors derive a
	// Verbosity / MaxIterations default from the active model's size
	// tier when a node leaves the attr unset (versioned-model-profile-
	// 01PMDL04 WP05). Loaded independently of the later capCatalog
	// (buildLLMSubsystem) since this constructor runs before that stack
	// exists — same pattern as recommenderCat above. A load failure
	// leaves deps.TierSource nil, so applyTo skips it and every node
	// keeps its pre-WP05 hardcoded default (ModelTierMedium fallback).
	if tierCat, err := llmcap.LoadDefault(); err == nil {
		adapter := &tierSourceAdapter{cat: tierCat}
		deps.TierSource = adapter
		// Same adapter satisfies ContextWindowSource: the compaction
		// pipeline needs the model's context window as the denominator
		// for its pre-call threshold, so automatic compaction fires as a
		// conversation nears the limit instead of on every turn.
		deps.ContextWindows = adapter
	}
	// Memory hook journal: bind the SQL writer (migration 0308) when
	// the storage layer exposes a stdlib *sql.DB. The HookManager's
	// in-memory ring buffer continues to work either way; the SQL
	// writer just adds durable persistence.
	if c != nil {
		if jw := buildJournalWriter(c); jw != nil {
			deps.JournalWriter = jw
		}
	}

	// Agent-graph event log: persist run events to SQLite (migration
	// 0309) when the storage layer exposes a *sql.DB. Without this
	// the manager defaults to NewMemoryEventLog and `agent_graph_events`
	// stays empty across runs — the frontend's run-trace replay
	// (RunView.vue, via Graph_GetRunTrace) would have nothing to show.
	// Best-effort: when the handle isn't available the manager falls
	// back to memory.
	//
	// Built here (rather than left to Manager's own internal default)
	// because the kernel we construct below also needs it: the kernel
	// and the Manager must share one EventLog instance so a compaction
	// pipeline's compaction_fired events land in the same trace the
	// frontend's run-trace replay reads.
	//
	// This is UNRELATED to cedar.Engine.RecentDecisions (the policy
	// audit ring) despite the similar wording an earlier revision of
	// this comment used — that ring is backed by the Cedar engine's own
	// DecisionStore (consent-surfaces-truth-01PMTR01 WP05's shared
	// a.cedarEngine), not by agent_graph_events, and its frontend
	// consumer is the WP06 denial panel over CedarPolicy_RecentDecisions,
	// not this run-trace surface. Corrected under WP06 (FR-009): the
	// prior wording conflated the two and implied RunView.vue reads
	// "RecentDecisions", which it does not.
	var agEventLog coreag.EventLog
	if c != nil {
		agEventLog = buildAgentGraphEventLog(c)
	}
	if agEventLog == nil {
		agEventLog = coreag.NewMemoryEventLog()
	}

	// FR-041 compaction pipeline. This is the ONE compaction pipeline:
	// the kernel's automatic pre_call site dispatches through it, and so
	// does the `compact` node chat_default.yaml places between
	// history_read and the agent loop — the node via a per-run binding
	// the chat runner adds (Pipeline.Bind), so both reach the same
	// cascading config and the same event log
	// (agentgraph-total-convergence-01PMGX01 WP08).
	//
	// The global layer is seeded from the user's actual effective
	// aggressiveness dial rather than a hardcoded "balanced", and it is
	// kept in step with that dial afterwards by liveDialResolver. Both
	// matter now that WP08 made the per-site posture tier-dependent:
	// before it, every tier disabled the automatic sites, so a wrong or
	// stale global layer could only mis-set numerics nothing read.
	//
	// A disk compaction.yaml (loaded by NewYAMLResolverWithDefaults
	// below) supplies the layers the dial does not: project, session,
	// run and node all still win over the global layer. The dial and the
	// compaction Settings view both write the global layer, and the last
	// writer wins — see liveDialResolver's precedence note.
	//
	// SafeDefaults (this package's own out-of-the-box config) is
	// deliberately still avoided: it enables post_tool, which would
	// spend an LLM call re-trimming tool results ToolResultCap has
	// already bounded at dispatch. See
	// core/agentgraph/compaction/presets.go for the per-site rationale.
	compactionResolver, err := compaction.NewYAMLResolverWithDefaults(dataDir, compactionGlobalSeed(settingsImpl))
	if err != nil {
		slog.Warn("agentgraph: compaction resolver load error; using in-process defaults",
			"data_dir", dataDir,
			"error", err.Error(),
		)
	}
	compactionPipeline := compaction.NewPipeline(
		// Wrapped so the global layer tracks the aggressiveness dial
		// instead of freezing whatever it was at boot — see
		// liveDialResolver. WP08 made the per-site posture
		// tier-dependent, which turned a stale global layer from a
		// harmless mis-numbering into automatic compaction that ignores
		// a user who dialed it off.
		compaction.WithResolver(newLiveDialResolver(compactionResolver, settingsImpl)),
		compaction.WithEmitter(compaction.EventLogEmitter(agEventLog)),
	)
	compactionPipeline.RegisterStrategy(compaction.NewDropOldestStrategy())
	// nil LLM here: this construction runs before the LLM stack (reg)
	// exists in New() (see this function's own doc comment), so there is
	// no registry to wire yet. registerManualCompactionStrategies
	// (chat-turn-integrity-01PMZ606 WP08) re-registers "summary" with a
	// real compactionSummaryLLM once reg is available — RegisterStrategy
	// is last-write-wins, so this nil-LLM registration is the transient
	// boot-time state, not the steady state. It remains the permanent
	// state only on a nil-registry chassis (tests / degraded boot),
	// where the strategy still runs via its heuristic fallback rather
	// than erroring.
	compactionPipeline.RegisterStrategy(compaction.NewSummaryStrategy(nil))

	kernel := coreag.NewKernel(
		coreag.WithEventLog(agEventLog),
		coreag.WithCompactor(compactionPipeline),
	)

	mgrOpts := []graphview.ManagerOption{
		graphview.WithDataDir(dataDir),
		graphview.WithEnvDeps(deps),
		// The Graphs view's Run button loads chat_default like any
		// other library graph, so it needs the same launch gate the
		// chat chassis applies (review finding N5). Same live read: a
		// closure, consulted per run.
		graphview.WithAgenticTurnRouting(func() bool {
			return agenticTurnRoutingEnabledFromSettings(settingsImpl)
		}),
		graphview.WithKernel(kernel),
		graphview.WithEventLog(agEventLog),
		// model-authored-graphs-01PMGA01 UNIT-4: the same engine
		// deps.Policy already uses above (graphCedarGate — the
		// fail-closed wrapper over the shared engine; graph.author /
		// graph.run are not in cedar.FailClosedActions, so they delegate
		// to the engine unchanged), so graph.author/graph.run evaluations reach a
		// SavePolicy + Reload-reachable engine like every other gate in
		// this constructor. check-cedar-gate-arguments.sh clause 4
		// (UNIT-8(b)) is the CI gate that keeps this argument from
		// silently going missing — the agentgraph Manager has no
		// Config struct for clause 3 to discover (C-010).
		graphview.WithGraphCedarGate(graphCedarGate),
		// FR-006's consent dial: read live from the settings store on
		// every graph.author evaluation so a toggle in Settings takes
		// effect on the next draft attempt without an app restart. A
		// nil/errored store reads as off (LoadGraphAuthoringEnabled's
		// documented safe default).
		graphview.WithAuthoringEnabled(func() bool {
			return graphAuthoringEnabledFromSettings(settingsImpl)
		}),
		graphview.WithAuditEmitter(approvalAuditEmitter{impl: auditImpl}),
	}

	mgr, err := graphview.NewManager(mgrOpts...)
	if err != nil {
		// Construction is best-effort; surface returns
		// ErrManagerUnavailable when nil.
		return nil, nil, nil, nil
	}
	return mgr, compactionPipeline, branchSeam, policyAdapter
}

// newNodesStack constructs the manifest-catalog view (mission
// agent-kernel-graph-node-catalog WP07). LoadCatalog is best-effort:
// shipped manifests load from the embedded YAML set, user overrides
// at <DataDir>/agent_graph/nodes/*.yaml deep-merge in. A load error
// is logged at warn but does not abort wiring — the API surface still
// lists whatever loaded cleanly so the frontend's empty-state path
// stays tolerant of a single malformed override file.
func newNodesStack(c *core.Core) (*nodesview.Manager, nodesview.NodesAPI) {
	userDir := ""
	hotReload := false
	if c != nil && c.DataDir() != "" {
		userDir = filepath.Join(c.DataDir(), "agent_graph", "nodes")
	}
	if c != nil {
		hotReload = c.HotReloadEnabled()
	}
	cat, err := corenodes.LoadCatalog(corenodes.LoadOptions{UserDir: userDir})
	if err != nil {
		logging.L().Warn("nodes.load_warn", "err", err.Error(), "user_dir", userDir)
	}
	mgr := nodesview.NewManager(nodesview.ManagerConfig{
		Catalog:          cat,
		UserDir:          userDir,
		HotReloadEnabled: hotReload,
	})
	return mgr, nodesview.New(mgr)
}

// startNodesWatcher launches the dev-flag-gated polling watcher on
// <DataDir>/agent_graph/nodes/. The watcher swaps the manager's
// catalog atomically when *.yaml content changes are detected. nil
// returns are tolerated by the caller; the chassis still boots.
func startNodesWatcher(c *core.Core, mgr *nodesview.Manager) *corenodes.Watcher {
	if c == nil || mgr == nil {
		return nil
	}
	userDir := mgr.UserDir()
	if userDir == "" {
		return nil
	}
	w := corenodes.NewWatcher(corenodes.WatcherConfig{
		UserDir: userDir,
		OnReload: func(cat *corenodes.Catalog) {
			res := mgr.SwapCatalog(cat)
			logging.L().Info("nodes.hot_reload",
				"added", res.Added,
				"removed", res.Removed,
				"modified", res.Modified)
		},
		OnError: func(err error) {
			logging.L().Warn("nodes.hot_reload_err", "err", err.Error())
		},
	})
	w.Start(context.Background())
	logging.L().Info("nodes.hot_reload.started", "user_dir", userDir)
	return w
}

// embedderCaptureDecorator wraps the single embedder constructed in New
// so every Embed() call — from whichever consumer triggers it — records
// its latency and any error into corememory.GlobalCaptureTracker(), the
// package-level singleton core/memory/store.go already calls from the
// write half (controls-and-readouts-that-tell-the-truth-01PMZ808 WP10,
// FR-014). Implements all three methods of corememory.Embedder (Kind,
// Dimensions, Embed) — corpusEmbedderAdapter below is the nearest
// precedent but only implements two, so it is a pattern, not a
// drop-in.
//
// Only ever wraps a REAL embedder — see the isNoop check at the
// construction site in New. Three downstream consumers
// (slashMemoryGateway, newCorpusManager) type-assert their held
// corememory.Embedder against corememory.NoopEmbedder to short-circuit
// before calling Embed; wrapping a Noop would change the CONCRETE type
// and break those checks (newCorpusManager specifically branches on the
// result to decide whether to pass a non-nil corpusEmb at all). Since
// this decorator only ever holds a real embedder, none of those
// assertions' outcomes change — they already evaluated false against a
// real embedder before this decorator existed.
//
// Known residue (spec §1.6): only two threading edges (the boot-time
// retriever + hooks-stack assignment here, and Memory_TestEmbedder's
// direct a.embedder field) were verified end to end. If a consumer
// elsewhere constructs its OWN embedder rather than receiving this one,
// that path stays uninstrumented — not found or fixed in this WP.
type embedderCaptureDecorator struct {
	inner corememory.Embedder
}

func (d *embedderCaptureDecorator) Kind() string {
	if d == nil || d.inner == nil {
		return ""
	}
	return d.inner.Kind()
}

func (d *embedderCaptureDecorator) Dimensions() int {
	if d == nil || d.inner == nil {
		return 0
	}
	return d.inner.Dimensions()
}

func (d *embedderCaptureDecorator) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if d == nil || d.inner == nil {
		return nil, corememory.ErrEmbedderUnavailable
	}
	start := time.Now()
	vecs, err := d.inner.Embed(ctx, texts)
	corememory.GlobalCaptureTracker().RecordEmbedCall(time.Since(start))
	if err != nil {
		corememory.GlobalCaptureTracker().RecordEmbedError(time.Now())
	}
	return vecs, err
}

// corpusEmbedderAdapter bridges core/memory.Embedder onto the narrower
// corpus.Embedder seam. The two interfaces share the Embed signature;
// keeping them disjoint avoids a corpus -> memory import edge.
type corpusEmbedderAdapter struct {
	inner corememory.Embedder
}

func (a *corpusEmbedderAdapter) Dimensions() int {
	if a == nil || a.inner == nil {
		return 0
	}
	return a.inner.Dimensions()
}

func (a *corpusEmbedderAdapter) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if a == nil || a.inner == nil {
		return nil, corecorpus.ErrEmbedderUnavailable
	}
	vecs, err := a.inner.Embed(ctx, texts)
	if err != nil {
		if errors.Is(err, corememory.ErrEmbedderUnavailable) {
			return nil, corecorpus.ErrEmbedderUnavailable
		}
		return nil, err
	}
	return vecs, nil
}

// newHooksStack constructs a hooks.Runner with the memory builtins
// preregistered and returns the runner alongside the registry +
// builtins so the hooksview surface can list / mutate hooks against
// the same instances the runner dispatches on. Returns (nil, nil, nil)
// when memStore is nil — the LLM impl falls back to "no hooks
// configured" and the hooksview surface renders an empty list.
//
// Starter memory hooks are NOT auto-installed on boot; the settings
// "long-term memory" toggle owns that lifecycle so a fresh install
// stays quiet until the user opts in.
// newHooksStack also returns the concrete *hooks.Runner (fourth value) so
// that hooks.LifecycleRunnerAdapter, hooks.PermissionRunnerAdapter and
// hooks.SessionRunnerAdapter — all of which require a *hooks.Runner, not the
// llm.HookRunner interface — can be constructed by callers. Before this,
// the *hooks.Runner was trapped inside the unexported hooksRunnerAdapter.r
// field and unreachable anywhere else in the binary (WP06 / UNIT-5, R-07).
//
// mcpInvoker (finding #71) wires kind=mcp lifecycle hooks onto the live
// MCP dispatch pool. It is passed in — rather than constructed here —
// because newHooksStack runs before the pool exists (newLLMStack builds
// it afterward); the caller backfills the adapter's pool once
// newLLMStack returns (see hooks_mcp_invoker.go's mcpHookInvokerAdapter
// doc). A nil mcpInvoker (e.g. the WP06 reachability test's direct call
// with memStore==nil) leaves hooks.Config.MCP nil, same as before this
// fix — kind=mcp hooks fail loudly with "not configured" rather than
// panicking.
func newHooksStack(
	c *core.Core,
	retriever *corememory.Retriever,
	memStore corememory.Store,
	embedder corememory.Embedder,
	mcpInvoker hooks.MCPInvoker,
) (llm.HookRunner, *hooks.Registry, *hooks.BuiltinRegistry, *hooks.Runner) {
	if memStore == nil {
		return nil, nil, nil, nil
	}
	dataDir := ""
	if c != nil {
		dataDir = c.DataDir()
	}
	registry, err := hooks.NewRegistry(dataDir)
	if err != nil {
		return nil, nil, nil, nil
	}
	builtins := hooks.NewBuiltinRegistry()
	hooks.RegisterMemoryBuiltins(builtins, hooks.MemoryDeps{
		Retriever: &retrieverAdapter{r: retriever},
		Store:     memStore,
		Embedder:  embedder,
	})
	runner := hooks.NewRunner(hooks.Config{
		Registry: registry,
		Builtins: builtins,
		MCP:      mcpInvoker,
	})
	return &hooksRunnerAdapter{r: runner}, registry, builtins, runner
}

// hooksBuiltinDescriber adapts *hooks.BuiltinRegistry to the
// hooksview.BuiltinDescriber interface (Builtins()) by forwarding to
// the underlying Describe() method.
type hooksBuiltinDescriber struct {
	r *hooks.BuiltinRegistry
}

func (a *hooksBuiltinDescriber) Builtins() []hooks.BuiltinDescriptor {
	if a == nil || a.r == nil {
		return nil
	}
	return a.r.Describe()
}

// retrieverAdapter satisfies hooks.MemoryRetriever (which uses
// memory.Snippet) by delegating to core/memory.Retriever.
type retrieverAdapter struct {
	r *corememory.Retriever
}

func (a *retrieverAdapter) Retrieve(ctx context.Context, query string, k int) ([]corememory.Snippet, error) {
	if a == nil || a.r == nil {
		return nil, nil
	}
	return a.r.Retrieve(ctx, query, k)
}

func (a *retrieverAdapter) RetrieveScoped(ctx context.Context, query, sessionID, projectID string, k int) ([]corememory.Snippet, error) {
	if a == nil || a.r == nil {
		return nil, nil
	}
	// controls-and-readouts-that-tell-the-truth-01PMZ808 WP11 (FR-015):
	// sessionID was already threaded into the SCOPE filter (buildScopeUnion
	// inside RetrieveScoped) but never into r.sessionID, the field
	// WithSessionID sets and retrieve()'s history-push guard
	// (`if r.sessionID != ""`) reads. Calling the base *Retriever's
	// RetrieveScoped directly meant that guard never fired on this path,
	// so GlobalRetrievalHistory stayed empty and
	// core/rpc/views/memory/impl.go's Memory_LastRetrieval always
	// returned an empty report. WithSessionID returns a shallow copy
	// (retriever.go), so this allocates one small struct per call rather
	// than mutating shared state.
	return a.r.WithSessionID(sessionID).RetrieveScoped(ctx, query, sessionID, projectID, k)
}

// hooksRunnerAdapter bridges hooks.Runner to llm.HookRunner. The
// translation between event payload shapes is mechanical — both sides
// carry the same fields under different package types.
type hooksRunnerAdapter struct {
	r *hooks.Runner
}

func (a *hooksRunnerAdapter) RunPreSend(ctx context.Context, ev llm.PreSendHookEvent) (llm.PreSendHookEvent, error) {
	if a == nil || a.r == nil {
		return ev, nil
	}
	in := hooks.PreSendEvent{
		SessionID: ev.SessionID,
		Messages:  hookMessagesFromLLM(ev.Messages),
		Model:     ev.Model,
		Kind:      ev.Kind,
		UserText:  ev.UserText,
	}
	out, err := a.r.RunPreSend(ctx, in)
	if err != nil {
		return ev, err
	}
	ev.Messages = hookMessagesToLLM(out.Messages)
	return ev, nil
}

func (a *hooksRunnerAdapter) RunPostSend(ctx context.Context, ev llm.PostSendHookEvent) {
	if a == nil || a.r == nil {
		return
	}
	a.r.RunPostSend(ctx, hooks.PostSendEvent{
		SessionID:     ev.SessionID,
		UserTurn:      ev.UserTurn,
		AssistantTurn: ev.AssistantTurn,
		Model:         ev.Model,
		Kind:          ev.Kind,
		FinishReason:  ev.FinishReason,
	})
}

func hookMessagesFromLLM(in []llm.HookMessage) []hooks.HookMessage {
	out := make([]hooks.HookMessage, len(in))
	for i, m := range in {
		out[i] = hooks.HookMessage{Role: m.Role, Content: m.Content}
	}
	return out
}

func hookMessagesToLLM(in []hooks.HookMessage) []llm.HookMessage {
	out := make([]llm.HookMessage, len(in))
	for i, m := range in {
		out[i] = llm.HookMessage{Role: m.Role, Content: m.Content}
	}
	return out
}

// newMemoryMessageReader adapts the session manager to the
// MessageReader shape the memory view uses to look up a message by id
// before embedding its content.
func newMemoryMessageReader(c *core.Core) memoryview.MessageReader {
	if c == nil {
		return nil
	}
	mgr := c.SessionManager()
	if mgr == nil {
		return nil
	}
	return &memoryMessageReader{mgr: mgr}
}

type memoryMessageReader struct {
	mgr *session.Manager
}

func (r *memoryMessageReader) ListMessages(ctx context.Context, sessionID string) ([]memoryview.Message, error) {
	stored, err := r.mgr.ListMessages(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]memoryview.Message, 0, len(stored))
	for _, m := range stored {
		out = append(out, memoryview.Message{
			ID:      m.ID,
			Role:    string(m.Role),
			Content: m.Content,
		})
	}
	return out, nil
}

// newSessionHistoryReader wires the LLM impl to the session manager
// so buildMessages can thread the user's actual conversation into the
// upstream provider call. Without this, the connector falls back to a
// hardcoded demo prompt — the symptom is "my messages aren't reaching
// the LLM" no matter what the user types.
//
// The returned value satisfies BOTH SessionMessageReader and
// SessionMessageWriter so the LLM impl can also persist the
// assistant turn at stream completion.
func newSessionHistoryReader(c *core.Core) *sessionHistoryReader {
	if c == nil {
		return nil
	}
	mgr := c.SessionManager()
	if mgr == nil {
		return nil
	}
	return &sessionHistoryReader{mgr: mgr}
}

type sessionHistoryReader struct {
	mgr *session.Manager
	// syncHook is set once at boot by the context-sync wiring block in
	// New(). It fires after each successful AppendMessage to stream new
	// events to the fleet session-sync stream (FR-003).
	// Privacy invariant: the hook must never log message content.
	syncHook sessionSyncAppendHook
}

func (r *sessionHistoryReader) ListMessages(ctx context.Context, sessionID string) ([]llm.SessionMessage, error) {
	if r == nil || r.mgr == nil {
		return nil, nil
	}
	stored, err := r.mgr.ListMessages(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]llm.SessionMessage, 0, len(stored))
	for _, m := range stored {
		out = append(out, llm.SessionMessage{
			ID:            m.ID,
			TurnSpanID:    m.TurnSpanID(),
			Role:          string(m.Role),
			Content:       m.Content,
			ContentBlocks: m.ContentBlocks,
		})
	}
	return out, nil
}

// RunTurnSpans implements llm.TurnRunSpanReader: the turn spans some
// chat run was already dispatched for (session_turn_runs), so a Retry of
// an undelivered turn is not re-announced to fleet context-sync.
func (r *sessionHistoryReader) RunTurnSpans(ctx context.Context, sessionID string) (map[string]llm.TurnRunState, error) {
	if r == nil || r.mgr == nil {
		return nil, nil
	}
	runs, err := r.mgr.ListTurnRuns(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	// ListTurnRuns is oldest first, so the last write per span wins: the
	// map holds each span's NEWEST run.
	out := make(map[string]llm.TurnRunState, len(runs))
	for _, tr := range runs {
		if tr.TurnSpanID != "" {
			out[tr.TurnSpanID] = llm.TurnRunState{Outcome: tr.Outcome.Outcome, Delivered: tr.Outcome.Delivered}
		}
	}
	return out, nil
}

// sessionSyncAppendHook is the callback fired by llmHistoryWriter after each
// successful AppendEntry call. It is set once at boot by the context-sync
// wiring block in New() before any chat session starts; no concurrent-write
// hazard exists. The hook marshals the message to JSON and ships it to fleet
// via SessionSyncer.AppendEvent (no-op when sync is not enabled for the
// session). Privacy invariant: the hook must never log message content.
type sessionSyncAppendHook func(ctx context.Context, sessionID string, seq uint64, payload []byte)

// llmHistoryWriter is the production binding of the agentgraph
// HistoryWriter seam — the ONE writer through which every chat
// transcript entry reaches the session store
// (model-moves-transcript-01PMCH01 WP01, spec §4). It wraps
// sessionHistoryReader and returns the persisted message id alongside
// the error so the post-finalize hooks (artifacts code-block detector)
// can anchor SourceRef.MessageID to the freshly persisted row.
//
// FR-003 (fleet-context-sync-01NDFSEX15): the fleet streaming hook is
// stored on inner (sessionHistoryReader.syncHook) so the hook survives
// independently of who holds the writer.
type llmHistoryWriter struct {
	inner *sessionHistoryReader
}

func (w *llmHistoryWriter) ListMessages(ctx context.Context, sessionID string) ([]llm.SessionMessage, error) {
	if w == nil || w.inner == nil {
		return nil, nil
	}
	return w.inner.ListMessages(ctx, sessionID)
}

func (w *llmHistoryWriter) SystemPromptFor(ctx context.Context, sessionID string) (string, string, error) {
	if w == nil || w.inner == nil {
		return "", "", nil
	}
	return w.inner.SystemPromptFor(ctx, sessionID)
}

// AppendEntry satisfies agentgraph.HistoryWriter. It hands the whole
// entry — classic or move — to session.Manager.AppendTranscriptEntry,
// the only function in the repository that can stamp move metadata onto
// a durable row. There is deliberately no second method here: a
// classic-only AppendMessage alongside this one would be a path that
// silently drops move fields.
func (w *llmHistoryWriter) AppendEntry(ctx context.Context, sessionID string,
	entry coreag.HistoryEntry) (string, error) {
	if w == nil || w.inner == nil || w.inner.mgr == nil {
		return "", nil
	}
	stored, err := w.inner.mgr.AppendTranscriptEntry(ctx, sessionID, session.TranscriptEntry{
		Role:       session.Role(entry.Role),
		Content:    entry.Content,
		Kind:       session.MoveKind(entry.MoveKind),
		MoveIndex:  entry.MoveIndex,
		TurnSpanID: entry.TurnSpanID,
		ToolCalls:  moveToolCalls(entry.ToolCalls),
		// MODEL-LAYER ARGUMENTS (WP03). Forwarded verbatim into the
		// model_tool_args column — a different field, a different column
		// and a different audience from ToolCalls above, which
		// moveToolCalls deliberately strips of arguments.
		ModelToolArgs: entry.ModelToolArgs,
	})
	if err != nil {
		return "", err
	}
	// FR-003: stream event to fleet when session sync is enabled.
	w.emitSync(ctx, sessionID, stored.ID, entry.Role)
	return stored.ID, nil
}

// AnnounceUserTurn satisfies chat.UserTurnAnnouncer: it reports an
// EXISTING user row to fleet context-sync without writing anything
// (chat-single-writer-01DOGF0G FR-1d).
//
// Why it exists: the chat runner used to re-append every user turn
// through AppendEntry above, and that second write was the ONLY path by
// which a user turn reached SessionSyncer.AppendEvent — the frontend's
// Sessions_AppendMessage never touches syncHook. The runner no longer
// writes the user turn (it was the duplicate behind dogfood F12), so it
// announces the frontend's row here instead: same hook, same payload,
// once per fresh turn.
func (w *llmHistoryWriter) AnnounceUserTurn(ctx context.Context, sessionID, messageID string) {
	if w == nil || w.inner == nil || messageID == "" {
		return
	}
	w.emitSync(ctx, sessionID, messageID, string(session.RoleUser))
}

// emitSync fires the fleet session-sync hook for one persisted row. The
// hook is stored on inner (sessionHistoryReader) so it survives
// independently of who holds the writer. Only opaque ids cross this
// boundary — never content (privacy invariant on syncHook).
func (w *llmHistoryWriter) emitSync(ctx context.Context, sessionID, messageID, role string) {
	hook := w.inner.syncHook
	if hook == nil {
		return
	}
	payload, merr := json.Marshal(map[string]string{
		"id":   messageID,
		"role": role,
	})
	if merr == nil {
		hook(ctx, sessionID, 0, payload)
	}
}

// moveToolCalls projects the seam's tool payload onto the store's
// session.ToolCall shape (model-moves-transcript-01PMCH01 WP02).
//
// DISPLAY-LAYER REDACTION (spec §4). session.ToolCall.Arguments is
// deliberately left nil: the raw argument map is exactly what a
// tool_call entry must not carry into the display layer. The entry's
// Content already holds the args SUMMARY the chat runner built
// (displayArgsSummary). The model-visible layer that legitimately needs
// raw arguments is WP03's and it composes them from the provider
// history — do not "fix" this by filling Arguments in here.
func moveToolCalls(calls []coreag.ToolCallRequest) []session.ToolCall {
	if len(calls) == 0 {
		return nil
	}
	out := make([]session.ToolCall, 0, len(calls))
	for _, c := range calls {
		out = append(out, session.ToolCall{ID: c.ID, Name: c.Name, IsError: c.IsError})
	}
	return out
}

// SystemPromptFor implements llm.SessionContextReader by reading the
// session's persisted starting context. A nil receiver is the test
// fallback path; return zero values so buildMessages skips the prepend.
func (r *sessionHistoryReader) SystemPromptFor(ctx context.Context, sessionID string) (string, string, error) {
	if r == nil || r.mgr == nil {
		return "", "", nil
	}
	rec, err := r.mgr.Get(ctx, sessionID)
	if err != nil {
		return "", "", err
	}
	return rec.SystemPrompt, rec.ContextKind, nil
}

// registryProber satisfies llm.ProviderProber by routing through the
// adapter's ModelLister capability when one is registered. A successful
// /models call proves the credential resolves and the provider API
// answers. Adapters that have no ModelLister (or kinds with no adapter
// registered) report a "not yet supported" message instead of a
// confusing "no provider prober configured" — the chassis still reports
// success=false but the row no longer looks broken.
type registryProber struct {
	reg   *llmregistry.Registry
	creds *credref.Resolver
}

func (p *registryProber) Probe(ctx context.Context, profile corellm.ProviderProfile) llm.ProberResult {
	if p == nil || p.reg == nil {
		return llm.ProberResult{Message: "prober unavailable"}
	}
	adapter := p.reg.Adapter(profile.Kind)
	if adapter == nil {
		return llm.ProberResult{
			Message: fmt.Sprintf("no adapter for kind %q yet", profile.Kind),
		}
	}
	lister, ok := adapter.(corellm.ModelLister)
	if !ok {
		return llm.ProberResult{
			Message: fmt.Sprintf("%s adapter has no probe endpoint", profile.Kind),
		}
	}
	cred, err := p.creds.Resolve(ctx, profile.ID, profile.Cred)
	if err != nil {
		return llm.ProberResult{Message: fmt.Sprintf("credential: %v", err)}
	}
	defer cred.Destroy()
	var models []corellm.ModelInfo
	probeErr := cred.Use(func(buf []byte) error {
		out, err := lister.ListModels(ctx, buf)
		if err != nil {
			return err
		}
		models = out
		return nil
	})
	if probeErr != nil {
		return llm.ProberResult{Message: probeErr.Error()}
	}
	return llm.ProberResult{
		Success: true,
		Message: fmt.Sprintf("ok — %d model(s) available", len(models)),
	}
}

// keychainWriter implements llm.KeychainWriter by storing the
// plaintext in the OS keychain (via core/keyring, the single seam onto
// macOS Keychain, Windows Credential Manager, or libsecret on Linux) AND
// in the shared in-memory backend so the credref resolver can read
// it without an OS-keychain round-trip mid-session.
//
// Persistence: the OS-keychain copy survives Wails restarts, which
// is what users expect from the "API key" flow. The in-memory copy
// is a hot cache — Resolve checks it after the keychain miss path.
type keychainWriter struct {
	backend *secrets.MemoryBackend
}

// keyringService matches secrets.MemoryBackend's namespace so reads
// via Resolve(RefKeychain) find the entry written here.
const keyringService = "kenaz-harness"

// legacyKeyringService is the previous (misspelled) namespace. Reads fall
// back to it and migrate forward so credentials stored before the
// kaneaz->kenaz rename survive. New writes only use keyringService.
const legacyKeyringService = "kaneaz-harness"

// keyringGetMigrating reads locator from the current namespace, falling
// back to the legacy namespace on not-found and migrating the value
// forward (best-effort).
func keyringGetMigrating(locator string) (string, error) {
	v, err := keyring.Get(keyringService, locator)
	if err == nil {
		return v, nil
	}
	if errors.Is(err, keyring.ErrNotFound) {
		if lv, lerr := keyring.Get(legacyKeyringService, locator); lerr == nil {
			_ = keyring.Set(keyringService, locator, lv)
			return lv, nil
		}
	}
	return "", err
}

// Write stores plaintext in the OS keychain under the harness's
// service namespace, mirrors it to the in-memory backend, and zeroes
// the supplied buffer.
//
// (FR-004) On keychain-set failure the error is WARN-logged so
// operators can diagnose API-key persistence failures instead of
// silently losing keys across restarts.  We still fall through to the
// in-memory backend so the user can chat in the current session even
// when the OS keychain is unavailable (CI / sandbox / Linux without
// libsecret).  The returned error is non-nil on keychain failure so
// RPC callers (e.g. Settings_SaveAPIKey) can surface the warning.
func (w *keychainWriter) Write(ctx context.Context, locator string, plaintext []byte) error {
	if w == nil {
		return nil
	}
	var keychainErr error
	if err := keychainSet(ctx, keyringService, locator, string(plaintext)); err != nil {
		// Log is already emitted by keychainSet — record for return.
		slog.WarnContext(ctx, "API key written to in-memory cache only; keychain unavailable",
			"locator", locator,
		)
		keychainErr = err
	}
	if w.backend != nil {
		w.backend.SetEntry(secretsref.RefKeychain, locator, plaintext)
	}
	for i := range plaintext {
		plaintext[i] = 0
	}
	// Return the keychain error so the RPC layer can surface it.
	// The in-memory backend is always updated, so the current session
	// is unaffected even when this returns non-nil.
	return keychainErr
}

// newPersonalStore constructs the personal-providers FileStore. It
// prefers c.DataDir()/providers.json when core is wired so test
// harnesses with an explicit DataDir stay isolated; otherwise it falls
// back to personal.DefaultPath() ($USER_CONFIG_DIR/kenaz-harness).
// A construction failure returns nil; the rpc impl treats a nil store
// as "personal store unavailable" and the chassis still boots.
func newPersonalStore(c *core.Core) personal.Store {
	var path string
	if c != nil && c.DataDir() != "" {
		path = filepath.Join(c.DataDir(), "providers.json")
	} else {
		p, err := personal.DefaultPath()
		if err != nil {
			return nil
		}
		path = p
	}
	store, err := personal.NewFileStore(path)
	if err != nil {
		return nil
	}
	return store
}

// llmArtifactSinkAdapter bridges the artifacts view's ArtifactSink
// shape onto the llm view's structurally-identical interface. The
// indirection keeps the import direction one-way: the llm view does
// not import the artifacts view, and a nil inner sink is treated as
// "no artifacts wired" (chat path stays clean).
type llmArtifactSinkAdapter struct {
	inner artifactsview.ArtifactSink
}

func (a *llmArtifactSinkAdapter) OnAssistantMessage(ctx context.Context, sessionID, messageID, text string) error {
	if a == nil || a.inner == nil {
		return nil
	}
	return a.inner.OnAssistantMessage(ctx, sessionID, messageID, text)
}

// streamSinkAdapter wraps a *StreamBroker so the view package never
// imports the rpc package directly (keeps the import graph acyclic).
//
// The adapter calls broker.emitter.Emit under the hood. Privacy CI
// invariant #1 still holds: runtime.EventsEmit lives only in
// emitter.go and stream_broker.go.
type streamSinkAdapter struct {
	broker *StreamBroker
}

// Emit forwards topic+payload to the broker's underlying emitter
// using the Wails-supplied context — context.Background() crashes
// runtime.EventsEmit with "invalid context was passed".
func (s *streamSinkAdapter) Emit(topic string, payload any) {
	if s == nil || s.broker == nil {
		return
	}
	s.broker.emitter.Emit(s.broker.EmitCtx(), topic, payload)
}

// AuditObserver returns a function suitable for passing to
// event.WithObserver — every successful Append fans into the audit
// API's ring buffer + active subscribers. Wiring lives at the call
// site (main.go) so core/rpc stays decoupled from the emitter
// constructor (DIRECTIVE_001).
//
// When the fleet audit archiver is wired (auditTailBuf non-nil),
// the observer also appends a TailEvent to the buffer so the
// archiver can stream events to the fleet immudb backend.
func (a *API) AuditObserver() func(event.Event) {
	if a.auditImpl == nil {
		return func(event.Event) {}
	}
	if a.auditTailBuf == nil {
		return a.auditImpl.ObserveEvent
	}
	tailBuf := a.auditTailBuf
	return func(ev event.Event) {
		a.auditImpl.ObserveEvent(ev)
		// Convert event.Event → contextaudit.TailEvent for the archiver.
		sid := ""
		if ev.SessionID != nil {
			sid = ev.SessionID.String()
		}
		tailBuf.Append(contextaudit.TailEvent{
			ID:          ev.EventID.String(),
			Kind:        ev.Kind.String(),
			EmittedAt:   ev.EmittedAt,
			Payload:     []byte(ev.Payload),
			PayloadHash: ev.PayloadHash,
			PrevHash:    ev.PrevHash,
			SessionID:   sid,
		})
	}
}

// ShellStatus returns a default shell status. Real values are filled by
// downstream missions; for now the chassis renders a quiet baseline.
func (a *API) ShellStatus(_ context.Context) (ShellStatus, error) {
	build := buildLabel(a.core)
	return ShellStatus{
		ActiveProvider: "—",
		TrustTier:      "Local",
		HarnessBuild:   build,
		Connection:     "ready",
		EventRate:      0,
		PolicyApplied:  true,
		RedactionOn:    true,
		LocalFirstOn:   true,
	}, nil
}

// buildLabel returns the harness build version stamped via
// `wails build -ldflags "-X main.Version=vX.Y.Z"` and threaded through
// core.Options.BuildVersion. Local untagged builds show "dev".
func buildLabel(c *core.Core) string {
	if c == nil {
		return "dev"
	}
	if v := c.BuildVersion(); v != "" {
		return v
	}
	return "dev"
}

// AppInfo returns build metadata. Build comes from main.Version via
// core.BuildVersion(); GoVersion and Platform come from runtime.
func (a *API) AppInfo(ctx context.Context) (AppInfo, error) {
	policyEditorEnabled := true
	keychainRotationEnabled := true
	customOpenAIEnabled := true
	if a != nil {
		policyEditorEnabled = a.policyEditorEnabled
		keychainRotationEnabled = a.keychainRotationEnabled
		customOpenAIEnabled = a.customOpenAIEnabled
	}
	info := AppInfo{
		Build:                   buildLabel(a.core),
		Commit:                  "unknown",
		BuildTime:               "",
		GoVersion:               runtime.Version(),
		Platform:                runtime.GOOS + "/" + runtime.GOARCH,
		WindowSize:              WindowSize{Width: 1280, Height: 800},
		PolicyEditorEnabled:     policyEditorEnabled,
		KeychainRotationEnabled: keychainRotationEnabled,
		CustomOpenAIEnabled:     customOpenAIEnabled,
	}
	// Attach fleet capability state when the Settings view has a poller wired.
	// This avoids a separate frontend RPC call on first load.
	if a != nil {
		if capView, err := a.settingsAPI.FleetCapabilities(ctx); err == nil && capView.Source != "default-deny" {
			info.Capabilities = capView.Enabled
			info.Tier = capView.Tier
		}
	}
	return info, nil
}

// CompactionOverheadInfo is the wire shape for the compaction-overhead
// readout on the SessionsView header row (chat-turn-integrity-01PMZ606
// WP12, owner ruling X-7 / CK-08 — docs/escalation-register-2026-08-19.md
// :331-346, "ONE FINDING. WIRE IT.").
//
// Process-wide, not per-session: compactionwiring.LLMCaller.Overhead()
// (core/agentgraph/compaction/wiring/llm.go) is a single running counter
// for the whole process's lifetime, not keyed by session id. A future WP
// that wants a true per-session breakdown would need to thread the
// session id through CallForSummary and key the tally by it — out of
// scope here; this WP's job was reading storage that already existed,
// not redesigning it (both compactionLLM and compactionAudit were
// already constructed and held on the rpc stack before this WP; nothing
// after newLLMStack returned ever called them).
//
// AutoTitle* fields (model-settings-reach-the-model-01PMZ101 WP07) carry
// the SAME kind of running tally for the auto-title LLM caller
// (core/sessions/autotitle/wiring/llm.go's OverheadTotals), reusing this
// struct/RPC rather than adding a parallel binding: both readouts feed
// the same SessionsView cost panel, and WP07's own task description
// already coupled "auto-title and compaction overhead reach the cost
// panel" as one unit. Before this WP, autotitlewiring.LLMCaller.Overhead()
// had zero non-test callers — recordOverhead ran on every auto-title
// call and the tally was accumulated, then discarded.
type CompactionOverheadInfo struct {
	// Total / Currency / Calls / IndeterminateCalls / InputTokens /
	// OutputTokens mirror compactionwiring.OverheadTotals field-for-field
	// — the running tally of every compaction-driven LLM call this
	// process has issued since boot.
	Total              float64 `json:"total"`
	Currency           string  `json:"currency,omitempty"`
	Calls              int     `json:"calls"`
	IndeterminateCalls int     `json:"indeterminateCalls"`
	InputTokens        int     `json:"inputTokens"`
	OutputTokens       int     `json:"outputTokens"`
	// RecentTiers is the aggressiveness tier of up to the last 5
	// successful compactions, oldest first, decoded from
	// compactionAudit.Recent() — AuditEmitter.Recent's first non-test
	// caller (the other half of CK-08's "registered, never consumed"
	// finding: the 256-entry ring accumulated for nobody).
	RecentTiers []string `json:"recentTiers,omitempty"`
	// AutoTitleTotal / AutoTitleCurrency / AutoTitleCalls /
	// AutoTitleIndeterminateCalls / AutoTitleInputTokens /
	// AutoTitleOutputTokens mirror autotitlewiring.OverheadTotals
	// field-for-field — the running tally of every auto-title-driven LLM
	// call this process has issued since boot, from the chat runner's
	// automatic post-run trigger specifically (see autotitleLLM's doc
	// comment on the API struct for the scoping decision).
	AutoTitleTotal              float64 `json:"autoTitleTotal"`
	AutoTitleCurrency           string  `json:"autoTitleCurrency,omitempty"`
	AutoTitleCalls              int     `json:"autoTitleCalls"`
	AutoTitleIndeterminateCalls int     `json:"autoTitleIndeterminateCalls"`
	AutoTitleInputTokens        int     `json:"autoTitleInputTokens"`
	AutoTitleOutputTokens       int     `json:"autoTitleOutputTokens"`
}

// ErrToolExposureNotConfigured is returned by ToolSchemaCosts when the
// chassis wired no tool-exposure core.
var ErrToolExposureNotConfigured = errors.New("rpc: tool exposure not configured")

// ToolSchemaCosts implements HarnessAPI.
func (a *API) ToolSchemaCosts(ctx context.Context, sessionID, projectID string) ([]loadtools.ServerCost, error) {
	if a.toolExposure == nil {
		return nil, ErrToolExposureNotConfigured
	}
	return a.toolExposure.SchemaCosts(ctx, sessionID, projectID)
}

// CompactionOverhead implements HarnessAPI. Returns the zero value (not
// an error) when both compaction and auto-title were disabled at boot —
// matching buildCompactionWiring's own degrade contract, not a fault
// condition this RPC should surface as one. The compaction half and the
// auto-title half (model-settings-reach-the-model-01PMZ101 WP07) are
// populated independently — one being disabled must not suppress the
// other's totals.
func (a *API) CompactionOverhead(_ context.Context) (CompactionOverheadInfo, error) {
	var out CompactionOverheadInfo
	if a == nil {
		return out, nil
	}
	if a.compactionLLM != nil {
		totals := a.compactionLLM.Overhead()
		out.Total = totals.Total
		out.Currency = totals.Currency
		out.Calls = totals.Calls
		out.IndeterminateCalls = totals.IndeterminateCalls
		out.InputTokens = totals.InputTokens
		out.OutputTokens = totals.OutputTokens
		if a.compactionAudit != nil {
			for _, ev := range a.compactionAudit.Recent(5) {
				if ev.Kind != contextaudit.KindSessionCompacted {
					continue
				}
				var payload contextaudit.SessionCompactedPayload
				if err := json.Unmarshal(ev.Payload, &payload); err != nil {
					continue
				}
				out.RecentTiers = append(out.RecentTiers, payload.AggressivenessTier)
			}
		}
	}
	if a.autotitleLLM != nil {
		at := a.autotitleLLM.Overhead()
		out.AutoTitleTotal = at.Total
		out.AutoTitleCurrency = at.Currency
		out.AutoTitleCalls = at.Calls
		out.AutoTitleIndeterminateCalls = at.IndeterminateCalls
		out.AutoTitleInputTokens = at.InputTokens
		out.AutoTitleOutputTokens = at.OutputTokens
	}
	return out, nil
}

// brokerPublisher adapts *StreamBroker to the workflowsview.ProgressPublisher
// interface so the workflows engine can fan progress events onto the
// `workflows:run-progress` topic without importing rpc.
type brokerPublisher struct{ broker *StreamBroker }

func (b brokerPublisher) Publish(topic string, payload any) {
	if b.broker == nil || b.broker.emitter == nil {
		return
	}
	b.broker.emitter.Emit(b.broker.EmitCtx(), topic, payload)
}

// View accessors return the stable instance constructed in New.
func (a *API) LLMConnector() llm.LLMConnectorAPI { return a.llmAPI }
func (a *API) MCP() mcp.MCPAPI                   { return a.mcpAPI }
func (a *API) MCPImport() *mcp.ImportAPI         { return a.mcpImportAPI }
func (a *API) A2A() a2a.A2AAPI                   { return a.a2aAPI }
func (a *API) Workflow() workflow.WorkflowAPI    { return a.workflowAPI }

// Workflows returns the agentic workflows view surface (mission
// workflows-01KQ8TDG, v0.3.0 beta). When the chassis hasn't wired a
// real engine (test-harness rpc.New(nil) path), the fallback returns
// an empty-catalog API whose Run / Get surface ErrEngineUnavailable.
func (a *API) Workflows() workflowsview.WorkflowsAPI {
	if a == nil || a.workflowsAPI == nil {
		return workflowsview.New(workflowsview.Config{})
	}
	return a.workflowsAPI
}
func (a *API) Sessions() sessions.SessionsAPI { return a.sessionsAPI }
func (a *API) Trust() trust.TrustAPI          { return a.trustAPI }
func (a *API) TrustAnchors() trustanchor.TrustAnchorAPI {
	if a == nil || a.trustAnchorAPI == nil {
		return trustanchor.New(nil)
	}
	return a.trustAnchorAPI
}
func (a *API) Context() contextview.ContextAPI { return a.contextAPI }
func (a *API) Contexts() contextsview.ContextsAPI {
	if a.contextsAPI == nil {
		return contextsview.New(nil)
	}
	return a.contextsAPI
}
func (a *API) Bundle() bundle.BundleAPI { return a.bundleAPI }
func (a *API) Policy() policy.PolicyAPI { return a.policyAPI }

// CedarPolicy returns the policy-panel + snippet writer/revoker view
// (mission cedar-credential-policy-01KQ8TDE, WP02 + WP09). The
// nil-engine fallback returns a view that serves empty slices for
// reads and rejects WritePolicySnippet / RevokePolicySnippet with a
// typed error when no DataDir is wired (test-harness path).
func (a *API) CedarPolicy() cedarpolicyview.CedarPolicyAPI {
	if a == nil || a.cedarPolicyAPI == nil {
		return cedarpolicyview.NewAPIWithDataDir(nil, "")
	}
	return a.cedarPolicyAPI
}

// Onboarding returns the first-run onboarding view surface (mission
// harness-self-mcp-onboarding-01KQ8TDU WP08). Always non-nil; the
// zero-config stub returns safe defaults when the chassis has no core.
func (a *API) Onboarding() onboardingview.OnboardingAPI {
	if a.onboardingAPI == nil {
		return onboardingview.New(onboardingview.Config{})
	}
	return a.onboardingAPI
}

// ContextBootstrap returns the context-bootstrap orchestration surface.
// Always non-nil: when the engine could not be constructed (no model
// configured / test chassis) a null impl is returned so callers degrade
// gracefully. (context-bootstrap-harness-integration)
func (a *API) ContextBootstrap() ContextBootstrapAPI {
	if a.contextBootstrapAPI == nil {
		return nullContextBootstrapAPI{}
	}
	return a.contextBootstrapAPI
}

// Elicit returns the ask-user-question RPC surface. If elicitAPI has not
// been wired (test harness path with New(nil)) a zero-config stub is
// returned that surfaces ErrUnknownRequest on SubmitAnswer and empty
// slices on ListPending.
func (a *API) Elicit() elicitview.ElicitAPI {
	if a.elicitAPI == nil {
		return elicitview.New(elicitview.Config{})
	}
	return a.elicitAPI
}

// Confirm implements HarnessAPI. Returns a bus-less surface when the
// chat stack was not wired: mutating methods answer ErrBusUnavailable
// and ListPending answers empty, so the frontend renders "nothing
// pending" rather than crashing on a nil accessor.
func (a *API) Confirm() confirmview.ConfirmAPI {
	if a == nil || a.confirmAPI == nil {
		return confirmview.New(confirmview.Config{})
	}
	return a.confirmAPI
}

// ScheduledChat implements HarnessAPI. Returns a graceful-empty surface
// (ErrStoreUnavailable on mutating methods) when the DB is not wired.
func (a *API) ScheduledChat() scheduledchatview.ScheduledChatAPI {
	if a.scheduledChatAPI == nil {
		return scheduledchatview.New(scheduledchatview.Config{})
	}
	return a.scheduledChatAPI
}

// BlockedRequests implements HarnessAPI. Returns a graceful-empty
// surface (ListPending returns nil, Grant/Dismiss return
// ErrStoreUnavailable) when the DB is not wired.
func (a *API) BlockedRequests() blockedrequestsview.BlockedRequestsAPI {
	if a.blockedRequestsAPI == nil {
		return blockedrequestsview.New(blockedrequestsview.Config{})
	}
	return a.blockedRequestsAPI
}

// Secrets returns the model-accessible secrets RPC surface (mission
// model-secret-references-01KW7M5A WP10). When not yet wired, returns
// a stub backed by an empty ExposureIndex.
func (a *API) Secrets() secretsview.SecretsAPI {
	if a.secretsAPI == nil {
		return secretsview.NewAPI(secrets.NewExposureIndex())
	}
	return a.secretsAPI
}

// Planmode_Approve clears plan_mode and approves the pending plan.
// (plan-mode-posture-01KZNP3F WP05)
func (a *API) Planmode_Approve(ctx context.Context, req planmodeview.ApproveRequest) (planmodeview.ApproveResponse, error) {
	if a.planmodeAPI == nil {
		return planmodeview.ApproveResponse{}, fmt.Errorf("planmode: not configured")
	}
	return a.planmodeAPI.Approve(ctx, req)
}

// Planmode_Discard clears plan_mode and discards the pending plan.
// (plan-mode-posture-01KZNP3F WP05)
func (a *API) Planmode_Discard(ctx context.Context, req planmodeview.DiscardRequest) (planmodeview.DiscardResponse, error) {
	if a.planmodeAPI == nil {
		return planmodeview.DiscardResponse{}, fmt.Errorf("planmode: not configured")
	}
	return a.planmodeAPI.Discard(ctx, req)
}

// Planmode_Edit updates the plan artifact with edited content and approves.
// (plan-mode-posture-01KZNP3F WP05)
func (a *API) Planmode_Edit(ctx context.Context, req planmodeview.EditRequest) (planmodeview.EditResponse, error) {
	if a.planmodeAPI == nil {
		return planmodeview.EditResponse{}, fmt.Errorf("planmode: not configured")
	}
	return a.planmodeAPI.Edit(ctx, req)
}

// Permissions returns the universal interactive-permission view surface
// (mission cedar-credential-policy-01KQ8TDE, WP02). When the chassis
// has not wired a registry (test harness path with New(nil)), a stub
// view is returned that surfaces ErrRegistryUnavailable on Resolve and
// empty slices on List* operations.
func (a *API) Permissions() permissionsview.PermissionsAPI {
	if a.permissionsAPI == nil {
		return permissionsview.New(permissionsview.Config{})
	}
	return a.permissionsAPI
}
func (a *API) Audit() audit.AuditAPI { return a.auditAPI }

// Logs returns the in-app runtime log surface (mission 01NLOGS01 WP04).
func (a *API) Logs() logsview.LogsAPI         { return a.logsAPI }
func (a *API) Settings() settings.SettingsAPI { return a.settingsAPI }
func (a *API) Memory() memoryview.MemoryAPI {
	if a.memoryAPI == nil {
		return &stubMemory{}
	}
	return a.memoryAPI
}
func (a *API) Hooks() hooksview.HooksAPI {
	if a.hooksAPI == nil {
		return &stubHooks{}
	}
	return a.hooksAPI
}

// Documents is the Documents_* surface (contracts/documents-rpc.md).
func (a *API) Documents() documentsview.DocumentsAPI {
	if a.documentsAPI == nil {
		return documentsview.Unavailable()
	}
	return a.documentsAPI
}
func (a *API) Projects() projectsview.ProjectsAPI {
	if a.projectsAPI == nil {
		return &stubProjects{}
	}
	return a.projectsAPI
}
func (a *API) Attachments() attachmentsview.AttachmentsAPI {
	if a.attachmentsAPI == nil {
		return &stubAttachments{}
	}
	return a.attachmentsAPI
}
func (a *API) Artifacts() artifactsview.ArtifactsAPI {
	if a.artifactsAPI == nil {
		return &stubArtifacts{}
	}
	return a.artifactsAPI
}

// Units returns the fleet-free unified Unit store manager, or nil when the
// chassis has no backing storage.DB (the test chassis). The in-VM Phase-G read
// service consults it for the units.list / artifacts.list read RPCs; callers
// must nil-check the result.
func (a *API) Units() *units.Manager { return a.unitsMgr }
func (a *API) Tools() tools.ToolsAPI {
	if a.toolsAPI == nil {
		return &stubTools{}
	}
	return a.toolsAPI
}
func (a *API) Shell() shell.ShellAPI {
	if a.shellAPI == nil {
		return &stubShell{}
	}
	return a.shellAPI
}
func (a *API) Slash() slashview.SlashAPI {
	if a.slashAPI == nil {
		// nil-registry surface — Execute returns the friendly
		// "not wired" result; List returns empty.
		return slashview.New(nil)
	}
	return a.slashAPI
}
func (a *API) Corpus() corpusview.CorpusAPI {
	if a.corpusAPI == nil {
		// nil-manager surface — methods return ErrManagerUnavailable
		// so the frontend renders the empty state.
		return corpusview.New(nil)
	}
	return a.corpusAPI
}
func (a *API) Branches() branchesview.BranchesAPI {
	if a.branchesAPI == nil {
		// nil-manager surface — methods return ErrManagerUnavailable
		// so the frontend renders the empty state. Mirrors Corpus().
		return branchesview.New(branchesview.Config{})
	}
	return a.branchesAPI
}

// Graph returns the view-scoped accessor for the agent-graph subsystem
// (mission agent-kernel-graph; Bundle A WP06). The accessor lets the
// frontend list the graph library, edit specs, run graphs, and tail the
// EventLog. nil-manager fallback returns the ErrManagerUnavailable
// empty-state surface.
func (a *API) Graph() graphview.API {
	if a.graphAPI == nil {
		return graphview.New(nil)
	}
	return a.graphAPI
}

// Nodes returns the view-scoped accessor for the manifest-driven
// node catalog (mission agent-kernel-graph-node-catalog; WP07). The
// accessor lets the frontend list every callable kind + archetype with
// provenance so WP06's palette and attribute editor can render
// inheritance metadata. nil-manager fallback returns the
// ErrManagerUnavailable empty-state surface.
func (a *API) Nodes() nodesview.NodesAPI {
	if a == nil || a.nodesAPI == nil {
		return nodesview.New(nil)
	}
	return a.nodesAPI
}

// Compaction returns the configurable-compaction view (mission
// agent-kernel-graph; Bundle D WP12/WP13). The defensive nil-pipeline
// branch keeps parallel-agent edits safe: callers may construct an
// API value before the kernel wires the pipeline in.
func (a *API) Compaction() compactionview.CompactionAPI {
	if a.compactionAPI == nil {
		return compactionview.New(nil)
	}
	return a.compactionAPI
}

// SetCompactionAPI wires the compaction view onto the API. Production
// chassis calls this once the kernel constructs its pipeline; tests
// pass a fake.
func (a *API) SetCompactionAPI(c compactionview.CompactionAPI) {
	a.compactionAPI = c
}

// Search returns the full-text search view (cross-session-search
// mission + unified-search-01KX5R8C WP03). Uses the raw *sql.DB handle
// from the storage backend to query the messages_fts FTS5 virtual table
// and wires per-corpus adapters for the unified fan-out.
func (a *API) Search() searchview.SearchAPI {
	if a.searchAPI != nil {
		return a.searchAPI
	}
	// Wire lazily on first call using the structural SQL() interface.
	if a.core != nil {
		store := a.core.Storage()
		if store != nil {
			type sqlHandle interface{ SQL() *sql.DB }
			if h, ok := store.(sqlHandle); ok {
				if rawDB := h.SQL(); rawDB != nil {
					cfg := searchview.Config{}
					// Artifacts + corpus name adapters share the raw DB.
					cfg.ArtifactsDB = rawDB
					cfg.CorpusDB = rawDB
					// Memory adapter — nil when HARNESS_MEMORY is off.
					if a.memStoreRef != nil {
						cfg.MemoryStore = &memoryStoreListAdapter{store: a.memStoreRef}
					}
					// Audit adapter — always available when the ring buffer is live.
					if a.auditImpl != nil {
						cfg.AuditLister = &auditRingAdapter{api: a.auditImpl}
					}
					// Enable dial (A3) — live-read closure over the Settings
					// store, not a boot snapshot: workflowCedarModeFn (:7160)
					// is the in-repo pattern for "a toggle read once at boot
					// is the same defect one layer down." Fail-open per the
					// consumer's own contract (impl.go:286) — a settings-read
					// failure must not silently disable search.
					cfg.Enabled = func() bool {
						if a.settingsAPI == nil {
							return true
						}
						s, err := a.settingsAPI.Get(context.Background())
						if err != nil {
							return true
						}
						return s.SearchEnabled()
					}
					// Audit emitter (A3) — bridges the search view's narrow
					// AuditEmitter seam to the process audit ring via
					// searchAuditEmitter (:7008-ish, modelled on
					// acpAuditBridge). No process-wide emitter existed before
					// this WP — see the tools view's Audit: nil TODO (:3494).
					// Fail-silent when the ring isn't wired, matching the
					// consumer's own contract (impl.go:303).
					if a.auditImpl != nil {
						cfg.Audit = &searchAuditEmitter{impl: a.auditImpl}
					}
					a.searchAPI = searchview.NewManagerAPIWithConfig(rawDB, cfg)
					return a.searchAPI
				}
			}
		}
	}
	// Fallback: return a nil-safe stub that returns empty results.
	return &stubSearch{}
}

// memoryStoreListAdapter adapts corememory.Store to searchview.MemoryLister.
type memoryStoreListAdapter struct {
	store corememory.Store
}

func (m *memoryStoreListAdapter) List(ctx context.Context) ([]searchview.MemoryChunk, error) {
	chunks, err := m.store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]searchview.MemoryChunk, len(chunks))
	for i, c := range chunks {
		out[i] = searchview.MemoryChunk{
			ID:        c.ID,
			SessionID: c.SessionID,
			ProjectID: c.ProjectID,
			Content:   c.Content,
			CreatedAt: c.CreatedAt,
		}
	}
	return out, nil
}

// cedarToolGrantStore is the chassis's toolloop.PersistentGrantStore:
// the durable half of the confirm-each modal's two "remember this"
// controls (confirm-each-enforcement-01PMAG05 WP03).
//
// It writes a Cedar permit snippet under <DataDir>/policy/ rather than
// inventing a fourth permission store, because the permissions view
// ALREADY enumerates `<family>_allow_*.cedar` as user-revocable grants
// and already knows the "tool" family. A grant written here appears in
// Settings → Permissions the moment it lands, and PermissionsAPI.
// RevokeGrant deletes it. File existence is the lookup, so revocation is
// immediate and total — no cache to invalidate, no restart.
//
// The engine may be nil (test chassis): the file still lands, which is
// what makes the grant durable; only the in-process Cedar reload is
// skipped, and the confirm path does not read through the engine anyway.
type cedarToolGrantStore struct {
	dataDir string
	engine  *cedar.Engine
}

// HasGrant implements toolloop.PersistentGrantStore.
func (s *cedarToolGrantStore) HasGrant(server, tool string) bool {
	if s == nil {
		return false
	}
	return cedar.HasToolAllowGrant(s.dataDir, server, tool)
}

// WriteGrant implements toolloop.PersistentGrantStore.
func (s *cedarToolGrantStore) WriteGrant(server, tool string) error {
	if s == nil {
		return errors.New("rpc: no persistent tool-grant store")
	}
	_, err := cedar.WriteToolAllowGrant(context.Background(), s.dataDir, s.engine, server, tool)
	return err
}

// GrantID reports the revocation handle for a (server, tool) grant — the
// .cedar filename the Settings grants list round-trips to RevokeGrant.
// Consumed opportunistically by the chat adapter's audit record so an
// operator reading the trail can revoke without guessing the filename.
func (s *cedarToolGrantStore) GrantID(server, tool string) string {
	if s == nil {
		return ""
	}
	name, err := cedar.ToolAllowGrantFilename(server, tool)
	if err != nil {
		return ""
	}
	return name
}

// confirmAuditEmitter implements contextaudit.Emitter for the
// confirm-each decision trail (confirm-each-enforcement-01PMAG05 WP05 /
// FR-007), forwarding into the rpc/views/audit ring buffer.
//
// Privacy: the payload bytes are NOT copied into the ring entry as raw
// JSON. The entry carries the kind and a byte count for every OTHER
// confirm-decision kind, matching lockdownAuditEmitter.
//
// risk-rated-autonomy-01PMRA01 WP10 widens exactly ONE kind,
// KindToolConfirmDecision: the audit view's stated acceptance criterion
// ("shows the deciding layer, and for layer 3 the model + prompt_version
// + cache hit") cannot be met from a byte count. This is safe to widen
// because contextaudit.ToolConfirmDecisionPayload's own doc comment
// already guarantees the payload carries "no argument values, no args
// summary, no tool output" — decoding it here does not reintroduce
// anything the source type did not already promise was absent. Every
// other kind this emitter sees is UNCHANGED (still byte-count-only).
type confirmAuditEmitter struct {
	impl *audit.API
}

func (e confirmAuditEmitter) Emit(_ context.Context, ev contextaudit.Event) error {
	if e.impl == nil {
		return nil
	}
	entry := audit.Entry{
		ID:        fmt.Sprintf("tool-confirm-%d", ev.TS.UnixNano()),
		Timestamp: ev.TS.UTC().Format(time.RFC3339Nano),
		Category:  "PERMISSION",
		Subject:   string(ev.Kind),
		Trailing:  fmt.Sprintf("payload_bytes=%d", len(ev.Payload)),
	}
	if ev.Kind == contextaudit.KindToolConfirmDecision {
		var p contextaudit.ToolConfirmDecisionPayload
		if err := json.Unmarshal(ev.Payload, &p); err == nil {
			entry.ToolConfirmDecision = &audit.ToolConfirmDecisionDetail{
				Server:        p.Server,
				Tool:          p.Tool,
				Family:        p.Family,
				Path:          string(p.Path),
				Layer:         p.Layer,
				Threshold:     p.Threshold,
				Approved:      p.Approved,
				Reason:        p.Reason,
				Score:         p.Score,
				Tier:          p.Tier,
				Model:         p.Model,
				PromptVersion: p.PromptVersion,
				CacheHit:      p.CacheHit,
			}
		}
	}
	e.impl.Push(entry)
	return nil
}

// autoTitleAuditEmitter implements chat.AutoTitleAudit
// (Emit(ctx, kind string, payload map[string]any)) by marshalling the
// payload and forwarding onto a contextaudit.Emitter — production wires
// this to the SAME confirmAudit instance newLLMStack threads to
// confirmAuditEmitter above (CHAT-10, chat-turn-integrity-01PMZ606
// WP13). A nil inner emitter or a marshal failure silently drops the
// event rather than aborting the auto-title write it decorates.
type autoTitleAuditEmitter struct {
	emitter contextaudit.Emitter
}

func (e autoTitleAuditEmitter) Emit(ctx context.Context, kind string, payload map[string]any) {
	if e.emitter == nil {
		return
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_ = e.emitter.Emit(ctx, contextaudit.Event{
		Kind:    contextaudit.Kind(kind),
		TS:      time.Now().UTC(),
		Payload: raw,
	})
}

// approvalAuditEmitter implements contextaudit.Emitter for
// KindApprovalResolved (approval-node-01PMZC12 UNIT-3/UNIT-4),
// forwarding into the rpc/views/audit ring buffer like every other
// gated-RPC emitter in this file.
//
// Unlike confirmAuditEmitter's byte-count-only Trailing, the payload
// here (run id, node id, approved, auto, approver, reason) is already
// the redaction-safe summary a graph author sees in the run trace, so
// it is decoded and rendered directly rather than reduced to a size.
type approvalAuditEmitter struct {
	impl *audit.API
}

func (e approvalAuditEmitter) Emit(_ context.Context, ev contextaudit.Event) error {
	if e.impl == nil {
		return nil
	}
	trailing := fmt.Sprintf("payload_bytes=%d", len(ev.Payload))
	var p contextaudit.ApprovalResolvedPayload
	if err := json.Unmarshal(ev.Payload, &p); err == nil {
		trailing = fmt.Sprintf("run=%s node=%s approved=%t auto=%t approver=%q reason=%q",
			p.RunID, p.NodeID, p.Approved, p.Auto, p.Approver, p.Reason)
	}
	e.impl.Push(audit.Entry{
		ID:        fmt.Sprintf("approval-resolved-%d", ev.TS.UnixNano()),
		Timestamp: ev.TS.UTC().Format(time.RFC3339Nano),
		Category:  "PERMISSION",
		Subject:   string(ev.Kind),
		Trailing:  trailing,
	})
	return nil
}

// lockdownAuditEmitter implements contextaudit.Emitter by forwarding to
// the rpc/views/audit.API ring buffer via Push. Used exclusively by
// fleet.AuditLockdownBypass so the bypass event reaches the in-process
// audit ring without a separate goroutine or wiring path.
// (fleet-emergency-lockdown-01NDFSEX12 WP03)
type lockdownAuditEmitter struct {
	impl *audit.API
}

func (e lockdownAuditEmitter) Emit(_ context.Context, ev contextaudit.Event) error {
	if e.impl == nil {
		return nil
	}
	e.impl.Push(audit.Entry{
		ID:        fmt.Sprintf("fleet-lockdown-%d", ev.TS.UnixNano()),
		Timestamp: ev.TS.UTC().Format(time.RFC3339Nano),
		Category:  "FLEET",
		Subject:   string(ev.Kind),
		Trailing:  fmt.Sprintf("payload_bytes=%d", len(ev.Payload)),
	})
	return nil
}

// fleetAuditEmitter bridges the catalog/cedar/sync views' auditEmitter interface
// (which requires EmitFleetEvent) to the rpc/views/audit.API ring buffer via Push.
// Implements the subset of contextaudit.Emitter needed by the SaS surfaces.
// (fleet-share-and-sync-01NDFSEX14)
type fleetAuditEmitter struct {
	impl *audit.API
}

func (e *fleetAuditEmitter) EmitFleetEvent(_ context.Context, kind contextaudit.Kind, payload any) error {
	if e.impl == nil {
		return nil
	}
	e.impl.Push(audit.Entry{
		ID:        fmt.Sprintf("fleet-sas-%d", time.Now().UnixNano()),
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Category:  "FLEET",
		Subject:   string(kind),
		Trailing:  fmt.Sprintf("payload_type=%T", payload),
	})
	return nil
}

// acpAuditBridge implements contextaudit.Emitter by forwarding to the
// rpc/views/audit.API ring buffer via Push. Used exclusively by the ACP
// view to route KindACPEnvelope events to the in-process audit ring.
// (acp-orchestration-integration-01NDFSEX06)
type acpAuditBridge struct {
	impl *audit.API
}

func (e *acpAuditBridge) Emit(_ context.Context, ev contextaudit.Event) error {
	if e.impl == nil {
		return nil
	}
	e.impl.Push(audit.Entry{
		ID:        fmt.Sprintf("acp-%d", ev.TS.UnixNano()),
		Timestamp: ev.TS.UTC().Format(time.RFC3339Nano),
		Category:  "ACP",
		Subject:   string(ev.Kind),
		Trailing:  fmt.Sprintf("payload_bytes=%d", len(ev.Payload)),
	})
	return nil
}

// searchAuditEmitter implements searchview.AuditEmitter (A3) by
// forwarding to the rpc/views/audit.API ring buffer via Push — the
// process-wide audit emitter the search view's Config.Audit seam was
// wired for but never received (consent-surfaces-truth-01PMTR01 WP01).
// Modelled on acpAuditBridge above.
//
// Entry has no map-valued field, so attrs is rendered into Trailing as
// a deterministic (sorted-key) "k=v k=v" string — mirroring the
// payload_type=%T convention the other bridges in this file use for
// carrying structured metadata through the flat Entry shape. The search
// view's own privacy contract (impl.go:22-27) guarantees the raw query
// string is never a key in attrs, so it can never end up in Trailing
// either — this bridge does not re-implement that contract, only
// forwards whatever the caller already redacted.
type searchAuditEmitter struct {
	impl *audit.API
}

func (e *searchAuditEmitter) Emit(_ context.Context, kind string, attrs map[string]any) {
	if e == nil || e.impl == nil {
		return
	}
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%s=%v", k, attrs[k])
	}
	e.impl.Push(audit.Entry{
		ID:        fmt.Sprintf("search-%d", time.Now().UnixNano()),
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Category:  "SEARCH",
		Subject:   kind,
		Trailing:  b.String(),
	})
}

// harnessSelfAuditBridge implements harness.AuditSink
// (core/mcp/builtin/harness/audit.go) for the harness-self MCP server
// (harness-self-attach-01PMHS01 UNIT-6, AC-009(b)). Routes every
// harness_read_*/harness_write_* dispatch — emitted by
// harnessmcp.WithAudit as KindHarnessSelfToolCalled — to the real
// audit ring instead of the noopAudit default WithAudit falls back to
// when its sink argument is nil.
//
// Category "MCP": harness-self tools ARE MCP tool calls (dispatched
// through the in-process transport arm exactly like a stdio/http/sse
// recipe's tools/call), and impl.go's categoryForKind already buckets
// "mcp."-prefixed event kinds there — reusing it here means the
// AuditView's existing MCP filter surfaces these rows for free instead
// of introducing a category nothing in the frontend renders yet.
//
// Modelled on searchAuditEmitter above: Entry has no map-valued field,
// so payload (tool_name, success, duration_ms — never raw arguments;
// WithAudit already redacts those before this bridge ever sees them)
// is rendered into Trailing as a deterministic (sorted-key) "k=v k=v"
// string.
type harnessSelfAuditBridge struct {
	impl *audit.API
}

func (b *harnessSelfAuditBridge) Emit(_ context.Context, k string, payload map[string]any) {
	if b == nil || b.impl == nil {
		return
	}
	keys := make([]string, 0, len(payload))
	for pk := range payload {
		keys = append(keys, pk)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for i, pk := range keys {
		if i > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%s=%v", pk, payload[pk])
	}
	b.impl.Push(audit.Entry{
		ID:        fmt.Sprintf("harness-self-%d", time.Now().UnixNano()),
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
		Category:  "MCP",
		Subject:   k,
		Trailing:  sb.String(),
	})
}

// contextSyncAuditBridge implements contextaudit.Emitter for the
// fleet-context-sync surfaces (SessionSyncer, ProjectSyncer, HandoffHandler).
// Routes fleet.*_sync and fleet.session_shared_* events to the in-process
// audit ring. Privacy: only opaque IDs appear in the Subject; payload_type
// is used for Trailing so no content bytes reach the ring.
// (fleet-context-sync-01NDFSEX15 WP06)
type contextSyncAuditBridge struct {
	impl *audit.API
}

func (e *contextSyncAuditBridge) Emit(_ context.Context, ev contextaudit.Event) error {
	if e.impl == nil {
		return nil
	}
	e.impl.Push(audit.Entry{
		ID:        fmt.Sprintf("ctx-sync-%d", ev.TS.UnixNano()),
		Timestamp: ev.TS.UTC().Format(time.RFC3339Nano),
		Category:  "FLEET",
		Subject:   string(ev.Kind),
		Trailing:  fmt.Sprintf("payload_type=%T", ev.Payload),
	})
	return nil
}

// bundleAuditBridge implements contextaudit.Emitter for the bundle
// install path (bundle-download-and-verify-01PMZ909 UNIT-7). Routes
// bundle.fetched / bundle.signature_verified / bundle.signature_rejected
// events to the in-process audit ring. Privacy: only ids, versions,
// channel kinds, and typed rejection reason STRINGS appear in
// Trailing — never artifact bytes, signature bytes, or a resolved
// credential (audit.go's BundleFetchedPayload / BundleSignature*Payload
// doc comments record this invariant at the payload-type source).
// Modelled on contextSyncAuditBridge above.
type bundleAuditBridge struct {
	impl *audit.API
}

func (e *bundleAuditBridge) Emit(_ context.Context, ev contextaudit.Event) error {
	if e.impl == nil {
		return nil
	}
	e.impl.Push(audit.Entry{
		ID:        fmt.Sprintf("bundle-%d", ev.TS.UnixNano()),
		Timestamp: ev.TS.UTC().Format(time.RFC3339Nano),
		Category:  "BUNDLE",
		Subject:   string(ev.Kind),
		Trailing:  fmt.Sprintf("payload_type=%T", ev.Payload),
	})
	return nil
}

// auditRingAdapter adapts audit.API to searchview.AuditLister.
type auditRingAdapter struct {
	api *audit.API
}

func (ar *auditRingAdapter) ListEntriesForSearch(ctx context.Context, limit int) ([]searchview.AuditEntry, error) {
	filter := audit.Filter{Limit: limit}
	entries, err := ar.api.ListEntries(ctx, filter)
	if err != nil {
		return nil, err
	}
	out := make([]searchview.AuditEntry, len(entries))
	for i, e := range entries {
		out[i] = searchview.AuditEntry{
			ID:        e.ID,
			Timestamp: e.Timestamp,
			Category:  e.Category,
			Subject:   e.Subject,
			Trailing:  e.Trailing,
		}
	}
	return out, nil
}

// Update returns the auto-update view (mission auto-update, v0.4.0 WP03).
// When the chassis booted without a real core/update.Service (test
// path / empty DataDir / empty BuildVersion), the fallback returns a
// graceful-empty surface that surfaces ErrServiceUnavailable on every
// state-mutating method.
func (a *API) Update() updateview.UpdateAPI {
	if a == nil || a.updateAPI == nil {
		return updateview.New(updateview.Config{})
	}
	return a.updateAPI
}

// Storage returns the storage-health view accessor (v0.5.1 migration-doctor).
// Always non-nil; returns ErrStorageUnavailable on every method when the
// chassis has no real storage.DB (e.g. rpc.New(nil) test path).
func (a *API) Storage() storageview.StorageAPI {
	if a == nil || a.storageAPI == nil {
		return storageview.NewAPI(nil, "")
	}
	return a.storageAPI
}

// stubSearch is a safe no-op SearchAPI for use before storage is wired.
type stubSearch struct{}

func (s *stubSearch) Search(_ context.Context, _ string, _ searchview.SearchFilters) ([]searchview.SearchHit, error) {
	return nil, nil
}

func (s *stubSearch) UnifiedSearch(_ context.Context, _ string, _ searchview.SearchFilters) ([]searchview.SearchHit, error) {
	return nil, nil
}

// Bindings returns the slice of Wails-bound objects. The Bindings struct
// (bindings.go) is the flat-method surface Wails reflects. Stable for the
// lifetime of API.
func (a *API) Bindings() []any { return []any{a.bindings} }

// StreamBroker returns the lazily-constructed broker. Future view
// bridges (sessions, audit, …) reuse this instance so the privacy CI
// invariant #1 — only emitter.go / stream_broker.go call
// runtime.EventsEmit — keeps holding.
func (a *API) StreamBroker() *StreamBroker { return a.broker }

// EventBus returns the in-process event bus that mirrors every event the
// StreamBroker publishes.  Served-mode WebSocket handlers subscribe here
// to receive real-time push notifications without the Wails runtime
// context.  The desktop Wails path is unaffected.
func (a *API) EventBus() *EventBus { return a.eventBus }

// ConfirmBus returns the confirm-each pause registry Confirm()'s
// ConfirmAPI reads from — the SAME registry the tool adapter parks a
// confirm_each verdict on. Test-support only, mirroring EventBus()
// above: ConfirmAPI's own interface (Resolve/ResolveAlways/ApproveBatch/
// CancelBatch/ListPending) has no way to PARK a call, only to answer
// one, so a test proving core/serve's WS reconnect snapshot reaches the
// real, session-scoped Confirm().ListPending (served-mode-is-a-real-
// mode-01PMZ707 WP01, AC-704) needs a way to register a real pending
// entry against the exact bus that view reads from — the production
// call site (core/rpc/api.go's confirmPublisher wiring) is a private
// constructor-local closure, not reachable otherwise.
func (a *API) ConfirmBus() *toolloop.ConfirmBus { return a.confirmBus }

// cedarGate returns a.cedarEngine as a cedar.Gate, falling back to
// cedar.AllowAll{} when no engine was constructed (empty DataDir, the
// nil-core test chassis, or a construction failure logged at boot).
// This is the nil-safe read side of the WP05 hoist (see the
// cedarEngine field's doc comment on API): every gate site that used
// to call buildCedarGate(dataDir) directly now calls a.cedarGate()
// instead, so they all consult the SAME instance a policy-editor
// SavePolicy + ReloadPolicies mutates. The fail-open contract is
// unchanged from buildCedarGate's — this function does not alter
// DefaultDeny or any allow/deny semantics, only which object answers.
func (a *API) cedarGate() cedar.Gate {
	if a == nil || a.cedarEngine == nil {
		return cedar.AllowAll{}
	}
	return a.cedarEngine
}

// CedarGate exposes the process-singleton Cedar gate so an out-of-band
// execution surface can consult the SAME engine every in-process gate
// site consults, rather than standing up a second one.
// cmd/harness-vm's newLLMExecutor is the caller (mission
// vm-execution-surface-truth-01PMZD14, HV-03/UNIT-1): the workbench's
// model-call path previously left registry.Options.Policy unset, which
// silently substitutes llm.AllowAllGuard{} — strictly weaker than the
// trusted host's cedarGuard-backed path at this file's LLMConnector
// construction site. This accessor closes that gap without a second
// engine.
//
// Inherits cedarGate()'s nil-safety: cedar.AllowAll{} when no engine was
// constructed.
func (a *API) CedarGate() cedar.Gate {
	return a.cedarGate()
}

// buildCedarDecisionStore constructs the production durable backing
// for the Cedar engine's audit-decision log
// (finding-58-cedar-decision-persistence). Returns nil when there is no
// real storage.DB to back it (nil Core, test chassis, or a storage.DB
// implementation that doesn't expose a stdlib *sql.DB) — callers must
// then leave Options.Decisions unset so Engine falls back to its
// documented in-memory default (NewMemoryDecisionStore(0)), never boot
// with a broken store.
//
// Mirrors buildJournalWriter's structural type-assertion bridge (same
// file, same pattern): it asks storage.DB whether it satisfies the
// SQL-handle shape without storage.DB growing a public method.
func buildCedarDecisionStore(c *core.Core) *cedar.SQLDecisionStore {
	if c == nil {
		return nil
	}
	store := c.Storage()
	if store == nil {
		return nil
	}
	type sqlHandle interface{ SQL() *sql.DB }
	h, ok := store.(sqlHandle)
	if !ok {
		return nil
	}
	rawDB := h.SQL()
	if rawDB == nil {
		return nil
	}
	s, err := cedar.NewSQLDecisionStore(rawDB)
	if err != nil {
		slog.Warn("cedar decision store construction failed; consumer falls back to its safe-default behaviour",
			"err", err)
		return nil
	}
	return s
}

// buildCedarEngineOrNil constructs a *cedar.Engine. In production it
// has exactly ONE caller — the WP05 hoist site in New(), which stores
// the result on a.cedarEngine — enforced by
// check-cedar-engine-singleton.sh (I15). Tests call it directly to
// exercise its own fail-open contract in isolation, and the two
// remaining free-function call sites that cannot see `a` (newLLMStack,
// newGraphManagerWithDeps — see their doc comments) receive the
// already-built engine as a parameter rather than calling this again.
//
// Returns nil when dataDir is empty so callers can degrade gracefully
// rather than booting a disk-walk engine with nowhere to walk. Mirrors
// buildCedarGate's options but returns *Engine instead of the Gate
// interface.
//
// decisions is the audit-decision persistence seam
// (finding-58-cedar-decision-persistence) — nil is a legitimate value
// (Engine's documented in-memory fallback); callers pass nil directly
// rather than a nil-valued concrete pointer boxed into the interface
// (see New()'s cedarDecisionsOpt construction for why that distinction
// matters).
func buildCedarEngineOrNil(dataDir string, decisions cedar.DecisionStore) *cedar.Engine {
	if dataDir == "" {
		return nil
	}
	engine, err := cedar.NewEngine(cedar.Options{
		DataDir:         dataDir,
		LoadFromDisk:    true,
		IncludeEmbedded: true,
		DefaultDeny:     false,
		Decisions:       decisions,
	})
	if err != nil {
		slog.Warn("cedar engine construction failed; consumer falls back to its safe-default behaviour",
			"err", err, "data_dir", dataDir)
		return nil
	}
	return engine
}

// workflowCedarModeFn returns the live resolver for the `mode` context
// attribute the Workflow-family Cedar bundle branches on.
//
// This is the producer that bundle's strict arm was missing: the arm is
// embedded in every engine and forbids saving a shell-bearing workflow,
// but nothing outside tests ever set the attribute, so it could not
// fire. Reading the dial per call (rather than snapshotting it at
// construction) means flipping it applies on the next run/save.
//
// A nil settings API yields a nil func, which workflowsview treats as
// "fall back to Config.CedarMode" — i.e. the permissive default.
func workflowCedarModeFn(settingsImpl *settings.API) func() string {
	if settingsImpl == nil {
		return nil
	}
	return func() string {
		store := settingsImpl.Store()
		if store == nil {
			return "permissive"
		}
		strict, err := store.LoadCedarStrictWorkflowMode()
		if err != nil || !strict {
			// Fail permissive: an unreadable settings file must not
			// silently fail workflows closed. The Load* implementations
			// already return the safe default alongside the error.
			return "permissive"
		}
		return "strict"
	}
}

// coreDataDir is the nil-safe DataDir accessor the Cedar gate builders
// take. A nil Core is the test-chassis path (rpc.New(nil)); it has no
// DataDir, so buildCedarGate degrades to AllowAll and every gate hook
// short-circuits to allow — the documented test posture.
func coreDataDir(c *core.Core) string {
	if c == nil {
		return ""
	}
	return c.DataDir()
}

// buildCedarGate constructs the production Cedar policy gate. It loads
// any user-supplied policies from <DataDir>/policy/*.cedar in addition
// to the Engine's embedded default bundle (which permits the five gate
// categories with logging — the harness's documented default-allow
// stance, not fail-closed).
//
// Failure modes:
//   - empty dataDir: returns AllowAll (no policy loading possible)
//   - DataDir/policy/ doesn't exist: Engine.Reload creates an empty
//     PolicySet on top of the default bundle; that's still default-allow
//   - policy file fails to parse: Engine.Reload reports per-file errors
//     in ListPolicies(); the audit panel surfaces them. The Engine
//     keeps its prior PolicySet active (or the embedded default if
//     this is the first load) so the chassis never boots in an
//     unexpected fail-closed posture due to a typo.
//   - construction itself errors: log a warning + fall back to
//     AllowAll so the chassis boots
//
// decisions is the audit-decision persistence seam
// (finding-58-cedar-decision-persistence); nil is the documented
// in-memory fallback. This builder has zero non-test production
// callers today (check-cedar-engine-singleton.sh I15 — the singleton
// call is buildCedarEngineOrNil via New()), but is wired identically
// for consistency and because tests exercise it directly.
func buildCedarGate(dataDir string, decisions cedar.DecisionStore) cedar.Gate {
	if dataDir == "" {
		return cedar.AllowAll{}
	}
	engine, err := cedar.NewEngine(cedar.Options{
		DataDir:         dataDir,
		LoadFromDisk:    true,
		IncludeEmbedded: true,
		// DefaultDeny=false — preserve the documented default-allow
		// stance. Users opt into fail-closed by setting DefaultDeny=true
		// once the policy engine settles down (a future settings toggle
		// will surface this).
		DefaultDeny: false,
		Decisions:   decisions,
	})
	if err != nil {
		slog.Warn("cedar engine construction failed; falling back to AllowAll",
			"err", err, "data_dir", dataDir)
		return cedar.AllowAll{}
	}
	return engine
}

// buildJournalWriter constructs the SQL-backed memory hook journal
// writer (migration 0308). Returns nil when the storage layer doesn't
// expose a stdlib *sql.DB (in which case the HookManager falls back
// to its in-memory ring buffer; persistence is just not available).
//
// The structural type assertion below is the wiring bridge: it asks
// the storage.DB whether it satisfies the SQL-handle shape without
// requiring storage.DB to grow a public method. The sqlite-backed
// concreteDB does satisfy it.
func buildJournalWriter(c *core.Core) coreag.JournalWriter {
	if c == nil {
		return nil
	}
	store := c.Storage()
	if store == nil {
		return nil
	}
	type sqlHandle interface{ SQL() *sql.DB }
	h, ok := store.(sqlHandle)
	if !ok {
		return nil
	}
	rawDB := h.SQL()
	if rawDB == nil {
		return nil
	}
	return coreag.NewSQLJournalWriter(rawDB)
}

// FlatPermissionRequest mirrors frontend `PermissionRequest` (see
// frontend/src/lib/types.ts). Built per-emit so the modal binds
// directly without walking the typed surface.
//
// Exported (consent-surfaces-truth-01PMTR01 WP03) so both transports
// that answer *_ListPending — the Wails-bound
// Bindings.Permissions_ListPending and core/serve's
// "Permissions_ListPending" dispatch case — return the exact same wire
// shape the live `<family>:permission-pending` topic already carries.
// FR-005 forbids a second projection: this is the only one, in either
// direction (live push AND rehydration pull).
type FlatPermissionRequest struct {
	RequestID       string              `json:"request_id"`
	SessionID       string              `json:"session_id,omitempty"`
	Family          string              `json:"family"`
	ResourceDisplay string              `json:"resource_display"`
	ResourceUID     string              `json:"resource_uid,omitempty"`
	Reason          string              `json:"reason,omitempty"`
	DangerousTier   bool                `json:"dangerous_tier,omitempty"`
	DangerCopy      string              `json:"danger_copy,omitempty"`
	Op              string              `json:"op,omitempty"`
	Surface         cedar.PromptSurface `json:"surface"`
	IssuedAt        string              `json:"issued_at"`
	DeadlineAt      string              `json:"deadline_at"`
	// RemainingMs is how long the prompt has left, measured on this
	// process's clock at projection time. Clients count down from it
	// on their OWN clock and never compare deadline_at with it: in a
	// workbench the harness runs on the VM's clock and the webview on
	// the Mac's, and a few seconds of skew must not deny a prompt the
	// moment it appears. deadline_at stays for display and old clients.
	RemainingMs int64 `json:"remaining_ms"`
}

// FlattenPendingRequest projects cedar.PendingRequest into the flat
// shape the frontend permission modals bind to. Each family fills
// resource_display from its surface fields:
//   - bash: full argv joined (e.g. "aws --version") — what the user
//     needs to see to make a decision, NOT just the derived pattern.
//   - fs: canonical path + op (e.g. "read /Users/alice/code/main.go").
//   - cred: provider_id + purpose (e.g. "openai · stream").
//   - tool: server_name__tool_name (e.g. "filesystem__read_file").
func FlattenPendingRequest(p cedar.PendingRequest) FlatPermissionRequest {
	return flattenPendingRequestAt(p, time.Now())
}

// flattenPendingRequestAt is FlattenPendingRequest with the clock
// passed in, so tests can pin RemainingMs.
func flattenPendingRequestAt(p cedar.PendingRequest, now time.Time) FlatPermissionRequest {
	// Project through cedar.PendingRequest.Project() — the SINGLE
	// projection function. The :7881 approval bridge
	// (cmd/harness-vm/approvals.go) calls the same one, so the served
	// modal and the host-brokered wire can never drift in what they
	// call the same approval_id.
	proj := p.Project()
	return FlatPermissionRequest{
		RequestID:       p.RequestID,
		SessionID:       p.Surface.SessionID,
		Family:          string(p.Family),
		Surface:         p.Surface,
		IssuedAt:        p.IssuedAt.UTC().Format("2006-01-02T15:04:05.000Z07:00"),
		DeadlineAt:      p.DeadlineAt.UTC().Format("2006-01-02T15:04:05.000Z07:00"),
		RemainingMs:     remainingMs(p.DeadlineAt, now),
		ResourceDisplay: proj.ResourceDisplay,
		ResourceUID:     proj.ResourceUID,
		Op:              proj.Op,
		DangerousTier:   proj.Dangerous,
	}
}

// PromptRegistry exposes the process-singleton cedar prompt registry so
// an out-of-band decision surface can attach to the EXISTING gate rather
// than standing up a second one. cmd/harness-vm's :7881 approval bridge
// is the caller (spec 074 ADR-approval-broker §Decision-4: one gate, one
// timer, one serializer, N listeners).
//
// May be nil when the API was constructed without a chassis.
func (a *API) PromptRegistry() *cedar.Registry {
	if a == nil {
		return nil
	}
	return a.promptRegistry
}

// buildAgentGraphEventLog wires the agentgraph kernel's EventLog to the
// SQLite-backed implementation when the storage layer exposes a stdlib
// *sql.DB. Same structural-interface dance as buildJournalWriter so
// storage.DB doesn't need to grow a public method. Returns nil when
// the handle is unavailable; the manager falls back to NewMemoryEventLog.
func buildAgentGraphEventLog(c *core.Core) coreag.EventLog {
	if c == nil {
		return nil
	}
	store := c.Storage()
	if store == nil {
		return nil
	}
	type sqlHandle interface{ SQL() *sql.DB }
	h, ok := store.(sqlHandle)
	if !ok {
		return nil
	}
	rawDB := h.SQL()
	if rawDB == nil {
		return nil
	}
	return coreag.NewSQLEventLog(rawDB)
}

// capCatalogAdapter wraps *llmcap.Catalog to satisfy the llm.CapCatalog
// interface, translating the capabilities-package AttachmentDescriptor
// return type to the view-layer AttachmentLimitsResult.
// (multimodal-io-01KQ8TDF WP04)
type capCatalogAdapter struct {
	cat *llmcap.Catalog
}

func (a *capCatalogAdapter) ContextWindow(provider, model string) int {
	return a.cat.ContextWindow(provider, model)
}

func (a *capCatalogAdapter) MaxOutputTokens(provider, model string) int {
	return a.cat.MaxOutputTokens(provider, model)
}

func (a *capCatalogAdapter) AttachmentLimits(provider, model string) llm.AttachmentLimitsResult {
	d := a.cat.AttachmentLimits(provider, model)
	return llm.AttachmentLimitsResult{
		ImageInput:              d.ImageInput,
		DocumentInput:           d.DocumentInput,
		MaxImageBytes:           d.MaxImageBytes,
		MaxDocumentBytes:        d.MaxDocumentBytes,
		MaxImageCountPerMessage: d.MaxImageCountPerMessage,
		MaxImagePixels:          d.MaxImagePixels,
		MaxDocumentPages:        d.MaxDocumentPages,
		ImageInputMimeTypes:     d.ImageInputMimeTypes,
		DocumentInputMimeTypes:  d.DocumentInputMimeTypes,
	}
}

// ── Sub-agent profile registry RPCs (branch-subagent-interactive-01KZNP3B WP01) ──

// Agents returns the sub-agent profile registry RPC surface. When not yet
// wired (test harness path with New(nil)), returns an empty-DataDir API.
func (a *API) Agents() *agentsview.API {
	if a.agentsAPI == nil {
		return agentsview.New("")
	}
	return a.agentsAPI
}

// Agents_ListProfiles returns summary entries for all known profiles
// (bundled + user-authored). Wails-bound.
func (a *API) Agents_ListProfiles(ctx context.Context) ([]agentsview.ProfileSummaryWire, error) {
	return a.Agents().ListProfiles(ctx)
}

// Agents_LoadProfile returns the full profile for the given id. Wails-bound.
func (a *API) Agents_LoadProfile(ctx context.Context, id string) (agentsview.ProfileWire, error) {
	return a.Agents().LoadProfile(ctx, id)
}

// Agents_SaveProfile creates or updates a user-authored profile. Wails-bound.
func (a *API) Agents_SaveProfile(ctx context.Context, profile agentsview.ProfileWire) error {
	return a.Agents().SaveProfile(ctx, profile)
}

// Agents_DeleteProfile removes a user-authored profile by id. Wails-bound.
func (a *API) Agents_DeleteProfile(ctx context.Context, id string) error {
	return a.Agents().DeleteProfile(ctx, id)
}

// Sentry implements HarnessAPI. Returns the crash-reporting RPC surface.
// (sentry-error-monitoring-01KX5R8G WP05)
func (a *API) Sentry() sentryview.SentryAPI { return a.sentryAPI }

// Sidecar implements HarnessAPI. Returns the local ML engine RPC surface.
// (laya-advisors-01LAYA001 WP13)
func (a *API) Sidecar() sidecarview.SidecarAPI { return a.sidecarAPI }

// Fleet implements HarnessAPI. Returns the fleet telemetry consent RPC surface.
// (fleet-otel-archival-01NDFSEX11 WP07)
func (a *API) Fleet() fleetview.FleetAPI { return a.fleetAPI }

// Catalog implements HarnessAPI. Returns the fleet catalog publish/list/install surface.
// (fleet-share-and-sync-01NDFSEX14 WP02)
func (a *API) Catalog() catalogview.CatalogAPI { return a.catalogAPI }

// catalogPubKey is the catalog signing key the install framework's single
// verifier reads per call (empty today — register C-2).
func (a *API) catalogPubKey() string {
	if cv, ok := a.catalogAPI.(*catalogview.API); ok {
		return cv.PubKey()
	}
	return ""
}

// Capabilities implements HarnessAPI (install-framework-01DOGF0B). Never
// nil: a chassis that never constructed the framework gets a surface whose
// calls report capabilitiesview.ErrUnavailable.
func (a *API) Capabilities() *capabilitiesview.API {
	if a.capabilitiesAPI == nil {
		return capabilitiesview.New(nil)
	}
	return a.capabilitiesAPI
}

// Sync implements HarnessAPI. Returns the per-category settings sync surface.
// (fleet-share-and-sync-01NDFSEX14 WP05)
func (a *API) Sync() syncview.SyncAPI { return a.syncAPI }

// CedarPublish implements HarnessAPI. Returns the team Cedar policy publish surface.
// (fleet-share-and-sync-01NDFSEX14 WP07)
func (a *API) CedarPublish() cedarview.CedarAPI { return a.cedarPublishAPI }

// Sites implements HarnessAPI. Returns the fleet-hosted sites RPC surface.
// (sites-ui-01NSITE06)
func (a *API) Sites() sitesview.SitesAPI { return a.sitesAPI }

// Tasks implements HarnessAPI. Returns the background-task registry RPC surface.
// (background-task-monitor-01KZNP3C WP05 / FR-003)
func (a *API) Tasks() tasksview.TasksAPI { return a.tasksAPI }

// ACP implements HarnessAPI. Returns the ACP peer management + envelope
// dispatch surface (acp-orchestration-integration-01NDFSEX06).
func (a *API) ACP() acpview.ACPAPI { return a.acpAPI }

// ContextSync implements HarnessAPI. Returns the E2E-encrypted context
// continuity surface (fleet-context-sync-01NDFSEX15 WP06).
func (a *API) ContextSync() contextsyncview.ContextSyncAPI { return a.contextSyncAPI }

func (a *API) Compliance() complianceview.ComplianceAPI { return a.complianceAPI }

// brokerPlanEmitter adapts a *StreamBroker to the planmodeview.EventEmitter
// interface. The broker's Publish method broadcasts to all subscribers
// on the given topic; the planmode events are published as-is on the
// event name so the frontend's usePlanMode composable receives them via
// the Wails runtime.EventsOn subscription.
//
// The topic is the event name directly (e.g. "plan_mode_changed") rather
// than a session-namespaced topic, because the frontend subscribes by
// the bare event name and filters on payload.session_id. This is
// consistent with how elicit/ask events are published.
type brokerPlanEmitter struct {
	broker *StreamBroker
}

// Emit publishes the payload on the event name. sessionID is embedded in
// the payload by the planmodeview.API.emitChanged helper; this adapter
// does not re-embed it.
func (e *brokerPlanEmitter) Emit(_ context.Context, _ string, event string, payload map[string]any) error {
	if e.broker == nil {
		return nil
	}
	e.broker.Publish(event, payload)
	return nil
}

// Broker returns the StreamBroker so main.go can wire it into the native
// menu controller (os-menu-bar-01NDFSEX16 WP03). The broker is always
// non-nil on the production chassis; tests that call rpc.New(nil) may
// receive a broker without a Wails context (safe to call Publish on).
func (a *API) Broker() *StreamBroker {
	if a == nil {
		return nil
	}
	return a.broker
}

// SettingsStore returns the underlying settings persistence store so the
// native menu can read the current theme at startup without going through
// the Wails-bound Settings_Get RPC (which needs a Wails context that is
// not yet available at menu construction time).
// (os-menu-bar-01NDFSEX16 WP03)
func (a *API) SettingsStore() settings.SettingsStore {
	if a == nil || a.settingsImpl == nil {
		return nil
	}
	return a.settingsImpl.Store()
}

// UpdateStartCheck triggers an immediate update check via the Manager if wired.
// Used by the native menu "Check for Updates" handler (os-menu-bar-01NDFSEX16 WP03).
// Safe to call with a nil updateAPI.
func (a *API) UpdateStartCheck(ctx context.Context) {
	if a == nil || a.updateAPI == nil {
		return
	}
	if err := a.updateAPI.StartCheck(ctx); err != nil {
		logging.L().Warn("menu.update.check_failed", "err", err.Error())
	}
}

// UpdateStartDownload begins (or retries) the staged-artifact download via
// the Manager if wired. Used by the native Help → "Install Update" /
// "Retry Update" menu handlers (self-update-repair-01PMUP01 WP05) — the
// menu dispatches this fire-and-forget the same way the Settings panel's
// installLatest does its first step; the resulting UpdateDownloading /
// UpdateStaged / UpdateFailed menu state comes from the WP03 broker
// subscriber, not from this call's return value. Safe to call with a nil
// updateAPI.
func (a *API) UpdateStartDownload(ctx context.Context) {
	if a == nil || a.updateAPI == nil {
		return
	}
	if err := a.updateAPI.StartDownload(ctx); err != nil {
		logging.L().Warn("menu.update.start_download_failed", "err", err.Error())
	}
}

// UpdateApply installs the most recently staged download via the Manager
// if wired. Used by the native Help → "Install & Restart" menu handler.
// Safe to call with a nil updateAPI.
func (a *API) UpdateApply(ctx context.Context) {
	if a == nil || a.updateAPI == nil {
		return
	}
	if err := a.updateAPI.Apply(ctx); err != nil {
		logging.L().Warn("menu.update.apply_failed", "err", err.Error())
	}
}

// ── fleet-audit-archival-01NDFSEX13 boot helpers ─────────────────────────────

// auditTailBuffer is a thread-safe TailReader that receives TailEvent values
// from the AuditObserver pipeline and exposes them to the AuditArchiver via
// the TailReader interface. It is constructed only when the archiver is wired
// (fleet client non-nop, dataDir set) and fed by AuditObserver().
//
// Since/HighWater perform a linear scan; the buffer is bounded in practice
// because the archiver drains it regularly (every archival flush interval).
type auditTailBuffer struct {
	mu     sync.Mutex
	events []contextaudit.TailEvent
}

func newAuditTailBuffer() *auditTailBuffer {
	return &auditTailBuffer{}
}

// Append adds an event to the tail buffer. Called from the AuditObserver
// goroutine — must be safe for concurrent calls.
func (b *auditTailBuffer) Append(e contextaudit.TailEvent) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, e)
}

// Since implements contextaudit.TailReader.
func (b *auditTailBuffer) Since(_ context.Context, afterID string, limit int) ([]contextaudit.TailEvent, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []contextaudit.TailEvent
	for _, e := range b.events {
		if afterID != "" && e.ID <= afterID {
			continue
		}
		out = append(out, e)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// HighWater implements contextaudit.TailReader.
func (b *auditTailBuffer) HighWater(_ context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.events) == 0 {
		return "", nil
	}
	return b.events[len(b.events)-1].ID, nil
}

// auditArchiverEmitter implements contextaudit.Emitter by forwarding events
// to the rpc/views/audit.API ring buffer via Push. Used by the AuditArchiver
// and AuditRetentionSweeper to surface fleet archive/sweep events in the
// in-process audit ring so they appear in the compliance panel.
// (fleet-audit-archival-01NDFSEX13 WP05)
type auditArchiverEmitter struct {
	impl *audit.API
}

func (e *auditArchiverEmitter) Emit(_ context.Context, ev contextaudit.Event) error {
	if e.impl == nil {
		return nil
	}
	e.impl.Push(audit.Entry{
		ID:        fmt.Sprintf("fleet-archive-%d", ev.TS.UnixNano()),
		Timestamp: ev.TS.UTC().Format(time.RFC3339Nano),
		Category:  "FLEET",
		Subject:   string(ev.Kind),
		Trailing:  fmt.Sprintf("payload_bytes=%d", len(ev.Payload)),
	})
	return nil
}

// mandatedWorkflowsAdapter adapts the workflows view to
// fleet.MandatedWorkflows (core/fleet must not import the view).
type mandatedWorkflowsAdapter struct{ wf *workflowsview.API }

func (m mandatedWorkflowsAdapter) InstallMandatedWorkflow(ctx context.Context, catalogID, version string, payload []byte) (string, json.RawMessage, error) {
	return m.wf.InstallMandatedDocument(ctx, payload, catalogID, version)
}

func (m mandatedWorkflowsAdapter) RemoveMandatedWorkflow(ctx context.Context, workflowID, catalogID string, prior json.RawMessage, legacyRestore bool) (corefleet.MandatedWorkflowRemoval, error) {
	out, err := m.wf.RemoveMandatedDocument(ctx, workflowID, catalogID, prior, legacyRestore)
	return corefleet.MandatedWorkflowRemoval{Restored: out.Restored, RestoreRefused: out.RestoreRefused}, err
}

// revocationWorkflowsAdapter adapts the workflows view to
// fleet.RevocationWorkflows (skill-library-01SKLIB01 WP03).
type revocationWorkflowsAdapter struct{ wf *workflowsview.API }

func (r revocationWorkflowsAdapter) CatalogInstalledWorkflows(ctx context.Context) ([]corefleet.RevocationTarget, error) {
	ins, err := r.wf.CatalogInstalls(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]corefleet.RevocationTarget, 0, len(ins))
	for _, in := range ins {
		out = append(out, corefleet.RevocationTarget{
			Kind: corefleet.CatalogKindWorkflow, CatalogID: in.CatalogID, Version: in.Version, LocalID: in.WorkflowID,
		})
	}
	return out, nil
}

func (r revocationWorkflowsAdapter) RemoveRevokedWorkflow(ctx context.Context, workflowID, catalogID string) (bool, error) {
	return r.wf.RemoveRevokedCatalogDocument(ctx, workflowID, catalogID)
}

// ModelSlots returns the effective harness model slots and their source
// (fleet-workbench-next-plan-2026-11-10 B11) — served Settings_ModelSlots.
func (a *API) ModelSlots(ctx context.Context) (settings.ModelSlotsView, error) {
	if a == nil || a.settingsImpl == nil {
		return settings.ModelSlotsView{Slots: []harnessmodels.Effective{}}, nil
	}
	return a.settingsImpl.EffectiveModelSlots(ctx)
}

// remainingMs is the time from now to deadline in whole milliseconds,
// floored at zero. A zero deadline (not set) reports zero, which
// clients read as "no server budget" and fall back on their own.
func remainingMs(deadline, now time.Time) int64 {
	if deadline.IsZero() {
		return 0
	}
	d := deadline.Sub(now).Milliseconds()
	if d < 0 {
		return 0
	}
	return d
}
