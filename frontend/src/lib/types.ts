/**
 * Hand-curated TS mirror of the Go-side payloads exposed via Wails. The
 * canonical shapes live in core/rpc/{api.go, views/*}; these mirrors keep
 * the frontend strict-typed without leaking wailsjs/go/models into
 * components (FR-019, NFR-007).
 *
 * NO `any` here — privacy CI invariant + ESLint enforce.
 */

export interface Session {
  id: string;
  name: string;
  createdAt: string;
  updatedAt: string;
  /**
   * Most recent activity timestamp. Optional because the projects-view
   * Session subset omits the field on older payloads; the rail renders
   * a fallback dash when missing.
   */
  lastActiveAt?: string;
  /** Optional starting context attached to the session (Mission A). */
  systemPrompt?: string;
  /**
   * 'system' (invisible, prepended on every send) or 'user_seed'
   * (visible — the seed lives as the first user turn in the message
   * history). Optional for sessions persisted before the feature
   * landed; the backend defaults to 'system' on read.
   */
  contextKind?: 'system' | 'user_seed';
  /**
   * Project membership. Empty / undefined means "loose" — the session
   * is not attached to any project. Mirrors the Go-side
   * session.Record.ProjectID nullable column.
   */
  projectId?: string;
  /**
   * True when the auto-titling engine has written a generated title for
   * this session (session-auto-titling-01KQ8TDS WP05). The rail renders
   * the title in italic + muted style when this is true. Flips to false
   * when the user renames the session or calls clearTitle.
   * Mirrors session.Record.AutoTitled (Go-side).
   */
  autoTitled?: boolean;

  /**
   * Branch linkage fields (branching-ux-polish-01KQ8TD7 WP02/WP03).
   * Populated only for branch sessions; absent / undefined for root sessions.
   * Projected server-side from the branches table via JOIN.
   */

  /** ID of the parent session this session branched from. */
  parentSessionId?: string;
  /** Message anchor in the parent the branch forked at. */
  parentMessageId?: string;
  /** Display-name override for the branch. */
  branchTitle?: string;
  /** Nesting depth; 0 for root sessions; pre-computed server-side. */
  branchDepth?: number;

  /**
   * Per-turn token/cost snapshot most recently persisted for this session
   * (chat-turn-integrity-01PMZ606 WP11, task #37). Mirrors
   * core/rpc/views/sessions.LastUsage, read from session.Manager
   * .GetLastUsage via the sessions.last_usage_json column. Undefined when
   * no turn has completed yet — distinct from a genuine zero-cost turn,
   * which round-trips as a defined object with zero fields. useSession.ts's
   * load() copies this into its own `lastUsage` ref so the composer footer
   * and context-window meter (SessionsView.vue) show the real number on a
   * session reopen instead of resetting to 0 tok · $0.0000 until the next
   * live `session.usage.updated` event.
   */
  lastUsage?: {
    promptTokens: number;
    completionTokens: number;
    totalTokens: number;
    costUsd: number;
    costSource: string;
  };
}

/**
 * SessionUsage — per-session cumulative token + cost aggregate.
 * Mirrors core/rpc/views/sessions.SessionUsage (token-cost-telemetry WP03).
 */
/**
 * One chat turn -> agent-graph run link (agentgraph-settings-linkage-
 * 01DOGF0D WP03, `Sessions_TurnRuns`). The transcript keys a turn by
 * `turnSpanId` (the same id every move of the turn carries) and links to
 * `/agentgraph/run/:runId/graph` and `/agentgraph/run/:runId`. A turn with
 * no TurnRun predates the mapping and must not be linked.
 */
export interface TurnRun {
  runId: string;
  turnSpanId: string;
  graphId: string;
  /** Which version of `graphId` ran ("sha256:<hex>"). */
  specDigest: string;
  /** RFC3339Nano. */
  createdAt: string;
  /**
   * How the run ended (undelivered-message-retry, migration
   * sessions/0344): "completed" | "failed" | "stopped", or "" while in
   * flight / for a run recorded before the column existed. Optional so
   * older fakes and backends type-check; absent reads as "".
   */
  outcome?: string;
  /** Whether the model accepted the request. Meaningful only with an outcome. */
  delivered?: boolean;
  /** llm.FailureClass: "user_actionable" | "transient" | "unknown". */
  failureClass?: string;
  /** Stable failure code ("payment_required", "rate_limited", …). */
  failureCode?: string;
  /** Provider HTTP status, when it sent one. */
  failureStatus?: number;
  /** Provider adapter kind ("openrouter"). */
  failureProvider?: string;
  /** One-line copy ("Out of credits with OpenRouter"). */
  failureSummary?: string;
  /** Provider's own message, sanitized server-side. */
  failureMessage?: string;
}

/**
 * UsageComposition — one model call's prompt by part, in tokens.
 * Mirrors core/rpc/views/sessions.UsageComposition. Every part but
 * `cached` is the harness estimate (tool definitions at 2.5 bytes per token, text at ~4 characters per token); `cached` is the
 * provider-reported prompt-cache read.
 */
export interface UsageComposition {
  system: number;
  tools: number;
  history: number;
  attachments: number;
  memory: number;
  cached: number;
  /** Number of tool definitions the call carried. */
  toolsFull: number;
  /**
   * Number of tools listed only by summary. Optional so older backends
   * and fakes type-check; absent reads as 0.
   */
  toolsSummary?: number;
  /** Tool-schema budget the call was fitted to; absent when none applied. */
  schemaBudget?: number;
  /** Loaded tools left out of the call to fit the schema budget. */
  toolsEvicted?: number;
  /**
   * Tokens of the overage pinned tools account for; > 0 is
   * the composer's "Pinned tools exceed the schema budget by N tokens"
   * warning. Absent reads as 0.
   */
  pinnedOverBudgetBy?: number;
  /**
   * Tokens by which the always-sent core tools alone exceed the schema
   * budget; > 0 means this model's window is too small for the core
   * tools. Absent reads as 0.
   */
  hotOverBudgetBy?: number;
}

/**
 * One stored model provider call (llm-call-telemetry-01LLMTEL01 WP02):
 * the wire shape of Go modelcalls.CallView, read through
 * Sessions_ModelCalls. Every string is a bounded allowlist value (ids,
 * model ids, provider tokens, enums) — never content. Pointer fields are
 * null when the provider did not report them; provider* / native* fields
 * come from the OpenRouter generation-stats pull and stay null until it
 * lands (statsState 'fetched').
 */
export interface ModelCall {
  spanId: string;
  startedAtMs: number;
  durationMs: number;
  status: 'ok' | 'error';
  provider: string;
  requestModel: string;
  responseModel: string;
  responseId: string;
  upstream: string;
  finishReasons: string[];
  errorType: string;
  attempt: number;
  fallback: boolean;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens: number;
  reasoningTokens: number;
  ttftMs: number;
  costUsd: number | null;
  statsState: '' | 'fetched' | 'gave_up';
  providerLatencyMs: number | null;
  providerGenerationTimeMs: number | null;
  providerCostUsd: number | null;
  nativeInputTokens: number | null;
  nativeOutputTokens: number | null;
  nativeReasoningTokens: number | null;
  nativeCachedTokens: number | null;
  nativeFinishReason: string;
}

/**
 * The three model-call telemetry settings (Go
 * settings.ModelCallTelemetrySettings).
 */
export interface ModelCallTelemetrySettings {
  /** "Fetch OpenRouter generation stats" — default true. */
  statsPullEnabled: boolean;
  /** Retention as stored; 0 = the 30-day default. */
  retentionDays: number;
  /** Read-only: the window the pruner applies. Ignored on write. */
  effectiveRetentionDays: number;
  /** "Share model-call telemetry with Fleet" — default false. */
  shareWithFleet: boolean;
  /**
   * Read-only. The org sets telemetry, including model-call sharing (owner
   * rule 2026-12-08): the member switch decides nothing and is hidden;
   * `orgShares` is what applies and `orgMessage` is Fleet's text, verbatim.
   */
  orgControlled?: boolean;
  orgShares?: boolean;
  orgMessage?: string;
}

/**
 * Settings › Account › Device name (Go settings.FleetDeviceNameSettings,
 * Fleet ER-43): the name your organization's Fleet admins see for this
 * device.
 */
export interface FleetDeviceNameSettings {
  /** "Share this device's name with your organization" — default true. */
  share: boolean;
  /**
   * Explicit choice of this computer's own name. Neither this nor
   * useNeutralName = the default, which is also the computer's name (the
   * neutral name when it is unavailable).
   */
  useComputerName: boolean;
  /** Explicit choice of the neutral "<OS> device <4 hex>" name. */
  useNeutralName: boolean;
  /** When non-empty, sent instead (sanitised, at most maxLength). */
  customName: string;
  /** Read-only: this computer's name as it would be sent. */
  computerName: string;
  /** Read-only: the neutral "<OS> device <4 hex>" name ('' before sign-in). */
  defaultName: string;
  /** Read-only: what the next enroll sends ('' = nothing). */
  effectiveName: string;
  /** Read-only: Fleet's limit, in characters. */
  maxLength: number;
}

/**
 * The local ML activity store (ml-producer-01MLPRD01 WP11): what Kenaz keeps
 * on this device to power local suggestions (rpc.MLLocalActivityView).
 */
export interface MLLocalActivity {
  /** False when the store could not be opened; the counts are then 0. */
  available: boolean;
  events: number;
  tasks: number;
  /** The database file plus its write-ahead log. */
  sizeBytes: number;
  /** Retention as stored; 0 = the 90-day default. */
  retentionDays: number;
  /** Read-only: the window the pruner applies. */
  effectiveRetentionDays: number;
  /** New activity is also being copied to Fleet right now. */
  sharingWithFleet: boolean;
  /**
   * The retention setting has kept failing to read (3 prune passes in a
   * row, or over 24 h since the last good read). Pruning continues to the
   * last saved retention (lastGoodRetentionDays), or deletes nothing when
   * there is none.
   */
  retentionBlocked: boolean;
  /** With retentionBlocked: the last saved effective days still applied; 0 = none. */
  lastGoodRetentionDays: number;
}

export interface SessionUsage {
  /** Sum of all input tokens for the session. */
  promptTokens: number;
  /** Sum of all output tokens. */
  completionTokens: number;
  /** promptTokens + completionTokens. */
  totalTokens: number;
  /** Summed cost in USD. 0 when no cost data. */
  costUsd: number;
  /**
   * How the cost was determined:
   *   'provider'  — directly reported by the upstream provider (exact).
   *   'derived'   — estimated from the curated pricing table (~).
   *   'mixed'     — some turns provider, some derived.
   *   'unknown'   — no cost data at all; render tokens only.
   */
  costSource: 'provider' | 'derived' | 'mixed' | 'unknown';
  /** Number of assistant turns that contributed usage data. */
  messageCount: number;
  /** Last-updated date of the pricing table used ("YYYY-MM-DD"). */
  pricingDataDate: string;
  /**
   * Sum of provider-reported prompt-cache reads across the session.
   * Optional so older backends and fakes type-check; absent reads as 0.
   */
  cachedTokens?: number;
  /**
   * The most recent model call's prompt by part. Absent until a measured
   * call has completed (and on sessions whose last call predates it).
   */
  composition?: UsageComposition;
  /**
   * True when the auto-titling engine wrote the session name. Mirrors
   * session.Record.AutoTitled. The rail renders auto-titled sessions
   * with a subtle italic+muted hint so the user can distinguish
   * engine-chosen titles from names they set themselves.
   */
  autoTitled?: boolean;
}

/**
 * Project — a top-level grouping of sessions. Mirrors core/projects.Project.
 */
export interface Project {
  id: string;
  name: string;
  description: string;
  createdAt: string;
  updatedAt: string;
}

// ── documents + local knowledge sites (contracts/documents-rpc.md) ─────

export type DocumentScope = 'session' | 'global';

/** A Documents_List row. Timestamps are RFC3339Nano UTC. */
export interface DocumentSummary {
  id: string;
  title: string;
  scope: DocumentScope;
  version: number;
  contentSha256: string;
  byteSize: number;
  createdAt: string;
  updatedAt: string;
}

/** A full document. `body` is the sanitized HTML the store holds. */
export interface DocumentRecord extends DocumentSummary {
  body: string;
}

/** Documents_Preview: exactly what Create/Update would store. */
export interface DocumentPreview {
  html: string;
  sanitized: boolean;
  byteSize: number;
}

export interface KnowledgeSiteWarnings {
  documentId: string;
  warnings: string[];
}

/**
 * Documents_BuildSite. Paths are absolute on the machine running the
 * harness (inside a workbench, under /workspace). `published` is always
 * false: nothing in this family uploads.
 */
export interface KnowledgeSiteBuild {
  siteDir: string;
  publicDir: string;
  bundle: string;
  bundleSha256: string;
  documents: number;
  warnings: KnowledgeSiteWarnings[];
  published: boolean;
}

export interface Provider {
  id: string;
  name: string;
  tier: string;
  kind?: ProviderKind;
  model: string;
  /**
   * Authorised model set. Empty => single-model row; chat surface
   * falls back to [model]. The model-switcher pill in SessionsView
   * reads this list (filtered to the active session's family).
   */
  models?: string[];
  /**
   * Capability metadata for each entry in `models`, parallel by
   * position. The context-window meter reads contextWindow from here;
   * 0 / missing means unknown — the meter renders an explicit unknown
   * state rather than a misleading fallback denominator.
   */
  modelInfos?: ModelInfo[];
  region?: string;
  cred?: CredentialReference;
  /**
   * "bundle" | "host" | "personal" — surfaced so the UI can show where a
   * provider came from: a signed bundle, the surrounding host control
   * plane (Kenaz delivered it to this workbench), or the user's own
   * providers.json.
   */
  source?: ProviderSource;
  /**
   * Most-recent TestProvider outcome for the row's status pill. Reset
   * to false on AddProvider.
   */
  validated?: boolean;
}

/**
 * Where a Provider came from. "host" means the surrounding control plane
 * (Kenaz) configured it and it is READ-ONLY from inside this process —
 * mirrors llm.SourceHost in core/rpc/views/llm.
 */
export type ProviderSource = 'bundle' | 'host' | 'personal';

/**
 * Reference-only credential pointer. NEVER carries a plaintext value;
 * the `kind: "keychain"` shape is what AddProvider persists. The lint
 * rule in WP14 flags additions of `value` / `secret` / `password` /
 * `apiKey` / `token` to this shape.
 */
export interface CredentialReference {
  kind: 'keychain' | 'env' | 'file' | 'aws_profile' | 'kms';
  locator: string;
  /**
   * Who owns the key (provider-credentials-client-01PCCLI01 B1). Absent
   * means 'local' — a key entered on this device.
   */
  source?: CredentialSource;
  /** Fleet credential id for a Fleet source. An identifier, not key material. */
  credentialId?: string;
}

/** Ownership of a provider key. Mirrors Go llm.CredentialSource. */
export type CredentialSource = 'local' | 'user_sync' | 'org' | 'team';

/**
 * One key a provider profile can use, as LLM_ListCredentialKeys lists it
 * (§7a H2: several per provider, labelled by scope). Display metadata only:
 * no key material and no keychain locator. Mirrors Go
 * core/rpc/views/llm.CredentialKey.
 */
export interface CredentialKey {
  /** Fleet credential id, or "local:<profileId>" for a key entered here. */
  id: string;
  provider: string;
  source: CredentialSource;
  /** Org or team display name for an org/team key, when known. */
  scopeName?: string;
  profileIds: string[];
  orgDefault?: boolean;
  teamDefault?: boolean;
  /** The provider's default key, in contract order (team → org → own key). */
  preselected?: boolean;
  userSelectable: boolean;
}

export type ProviderKind =
  | 'anthropic'
  | 'openai'
  | 'openrouter'
  | 'bedrock'
  | 'ollama'
  | 'azure-openai'
  | 'gemini'
  /** Custom OpenAI-compatible endpoint (custom-openai-compatible-endpoint-01KQ8VN0) */
  | 'custom-openai';

/**
 * GeminiEndpointKind selects which Google endpoint to target.
 * - 'ai_studio': Google AI Studio (API-key auth) — the default.
 * - 'vertex': Google Cloud Vertex AI (service-account or ADC auth).
 */
export type GeminiEndpointKind = 'ai_studio' | 'vertex';

/**
 * GeminiAuthStatus carries the auth token status for a Gemini Vertex row.
 * Returned by LLM_AuthStatus(profileID).
 */
export interface GeminiAuthStatus {
  mode: 'api_key' | 'service_account' | 'adc';
  /** ISO-8601 expiry for OAuth modes; empty for API-key mode. */
  expiresAt?: string;
  source: string;
}

/** Auth scheme for custom-openai endpoints. */
export type CustomAuthScheme = 'bearer' | 'api-key-header' | 'custom' | 'none';

/** Summary of a custom endpoint template from the template registry (WP01). */
export interface CustomTemplateSummary {
  id: string;
  name: string;
  base_url: string;
  auth_scheme: CustomAuthScheme;
}

/** Probed capability matrix for a custom endpoint. */
export interface CustomCapabilityMatrix {
  endpoint: string;
  probed_at: number;
  streaming: 'true' | 'false' | 'unknown';
  tool_calling: 'true' | 'false' | 'unknown';
  streaming_usage: 'true' | 'false' | 'unknown';
}

/** Input for the ProbeCustomEndpoint RPC. */
export interface CustomProbeRequest {
  base_url: string;
  model: string;
  auth_scheme: CustomAuthScheme;
  auth_header?: string;
  plaintext_api_key?: string;
}

/** Result of the ProbeCustomEndpoint RPC. */
export interface CustomProbeResult {
  matrix: CustomCapabilityMatrix;
  error?: string;
}

export interface AddProviderInput {
  id: string;
  name: string;
  kind: ProviderKind;
  model: string;
  /**
   * Authorised model set; first entry is the default. Empty for
   * legacy single-model adds; the backend treats Models=[Model] then.
   */
  models?: string[];
  region?: string;
  cred: CredentialReference;
  /**
   * Plaintext API key the bindings layer writes to the OS keychain
   * before zeroing. Never stored in providers.json.
   */
  plaintextApiKey?: string;
  /**
   * Gemini-specific: which endpoint variant to target.
   * 'ai_studio' (default) or 'vertex'.
   * Only set when kind === 'gemini'.
   */
  geminiEndpointKind?: GeminiEndpointKind;
  /**
   * Google Cloud project ID for Vertex AI endpoints.
   * Only set when geminiEndpointKind === 'vertex'.
   */
  project?: string;
}

export interface TestResult {
  success: boolean;
  latency_ms: number;
  message: string;
}

/**
 * ModelInfo — one entry in the dropdown the AddProvider drawer
 * populates after the user pastes their API key. Comes from the
 * provider's /models endpoint via LLMConnectorAPI.ListModels.
 */
export interface ModelInfo {
  id: string;
  displayName: string;
  description?: string;
  /** Max context length in tokens; 0 / undefined = unknown. */
  contextWindow?: number;
  /**
   * True when requests for this model carry prompt-cache markers
   * (tool-context-budget-01TCBUD01 WP05). Go views/llm.ModelInfo derives
   * it from the adapter's llm.ModelInfo flag, falling back to the curated
   * llm.SupportsPromptCache table (Anthropic direct); omitted when false.
   */
  supportsPromptCache?: boolean;
  /**
   * Provider's hard cap on output tokens per turn.
   * 0 / undefined = unknown — the UI should not render an explicit cap.
   * Sourced from the backend capability catalog
   * (backend-context-window-length-01KQ8TD3 WP01).
   */
  maxOutputTokens?: number;
}

export interface MCPServer {
  id: string;
  name: string;
  state: string;
  version: string;
  transport?: string;
  capabilities?: string[];
}

// ── Static tool permission rules (trust-surfaces-that-fire-01PMZ202
// WP24, finding CHAT-05) ────────────────────────────────────────────
//
// Wire shape for `MCP_SetToolPolicy` / `MCP_ListToolPolicies`. Mirrors
// toolloop.StaticRule's JSON tags verbatim. `server`/`tool` may be "*"
// for a wildcard rule; `tool: "*"` is the whole-server policy the Tools
// view sets. The static resolver behind this is read once at chassis
// boot, so a write here takes effect on the next restart, not the
// running session.
export type MCPToolPolicy = 'auto_allow' | 'confirm_each' | 'deny';

export interface MCPToolPolicyRule {
  server: string;
  tool: string;
  policy: MCPToolPolicy;
  reason?: string;
}

// ── MCP Test Connection (mission mcp-server-install-01KQ8TDP, WP07) ────
//
// Wire shape for `MCP_TestRecipe`. Field names follow Go JSON tags
// (snake_case) verbatim. `ok` is the primary discriminant; `error`
// is populated on failure. Capability counts are -1 when the server
// did not advertise the capability (not 0, which means "advertised
// but empty").

export interface MCPTestResult {
  ok: boolean;
  protocol_version?: string;
  server_info: { name: string; version: string };
  capabilities: {
    tools?: { listChanged?: boolean };
    resources?: { subscribe?: boolean; listChanged?: boolean };
    prompts?: { listChanged?: boolean };
    logging?: Record<string, never>;
  };
  /** -1 when tools capability not advertised. */
  tool_count: number;
  /** -1 when resources capability not advertised. */
  resource_count: number;
  /** -1 when prompts capability not advertised. */
  prompt_count: number;
  /** Last 4 KiB of stderr from a stdio server on failure. */
  stderr_tail?: string;
  duration_ms: number;
  error?: string;
}

// ── MCP clipboard import (mission mcp-server-install-01KQ8TDP, WP08) ───
//
// Wire shapes for `MCP_ImportClaudeDesktopConfig`. Field names follow
// the Go JSON tags (snake_case) verbatim because the binding does not
// adapt these structs frontend-side — the modal (WP09) reads the
// wire fields directly. The translator is read-only on `dry_run=true`;
// `dry_run=false` writes <DataDir>/mcp/recipes/_imports/<id>.{yaml,json}
// for every kept-or-warning entry the caller did not exclude via
// `keep_ids`.

/**
 * MCPImportStatus mirrors the Go-side ImportEntry.Status enum.
 *
 * - `kept` — translated cleanly; safe to save.
 * - `unsupported` — parses but harness can't adopt it (HTTP/SSE
 *   transport, oauth2, unknown auth scheme); Reason is populated
 *   with a one-line explanation.
 * - `malformed` — entry's JSON is structurally invalid (missing
 *   required field, wrong type); Reason carries the parser-level
 *   error.
 * - `collision_warning` — translated cleanly but id collides with an
 *   existing recipe; kept-with-warning. Reason carries the colliding
 *   id. Saving will shadow the existing recipe per MergedCatalog
 *   precedence (user > registry > shipped).
 */
export type MCPImportStatus =
  | 'kept'
  | 'unsupported'
  | 'malformed'
  | 'collision_warning';

/**
 * MCPImportEntry is one translated row from the pasted mcpServers map.
 * The `recipe` field is the zero value (id="") for non-kept entries —
 * the modal MUST gate Save on `status === 'kept' || status ===
 * 'collision_warning'`.
 *
 * `original_json` preserves the exact JSON snippet for this entry so
 * the modal can render a "show original" disclosure.
 */
export interface MCPImportEntry {
  id: string;
  original_name: string;
  status: MCPImportStatus;
  reason?: string;
  recipe: Recipe;
  original_json?: string;
}

export interface MCPTranslationReport {
  entries: MCPImportEntry[];
  kept_count: number;
  unsupported_count: number;
  malformed_count: number;
  collision_count: number;
}

/**
 * MCPImportRequest is the single argument to MCP_ImportClaudeDesktopConfig.
 *
 * - `raw_json`: the clipboard payload verbatim (max 64 KiB; oversize
 *   surfaces as a typed error from the binding).
 * - `dry_run`: `true` → no disk writes, just translation preview;
 *   `false` → commit kept-or-warning entries to disk.
 * - `keep_ids`: optional per-entry filter for the `dry_run=false`
 *   path. Empty/missing means "save every kept-or-warning entry".
 */
export interface MCPImportRequest {
  raw_json: string;
  dry_run: boolean;
  keep_ids?: string[];
}

export interface MCPImportWrotePath {
  id: string;
  yaml_path: string;
  json_path: string;
}

// ── MCP custom-recipe authoring (mission mcp-connector-lifecycle-01PMMC01,
// WP06) ──────────────────────────────────────────────────────────────
//
// Wire shape for `MCP_SaveCustomRecipe`. Field names follow the Go JSON
// tags (snake_case) verbatim — mirrors mcp.SaveCustomRecipeRequest.
// Deliberately NOT a reuse of `Recipe` (the Tools-list wire shape): that
// type has no command/url/transport fields, since the Tools list never
// needed to round-trip them.

export interface MCPSaveCustomRecipeRequest {
  id: string;
  display_name: string;
  description?: string;
  /** "stdio" | "http" | "sse". Empty/omitted defaults to "stdio". */
  transport?: string;
  /** Full argv for a stdio recipe (binary + args). */
  command?: string[];
  url?: string;
  headers_template?: Record<string, string>;
  post_url?: string;
}

export interface MCPImportResponse {
  report: MCPTranslationReport;
  wrote_paths?: MCPImportWrotePath[];
}

export interface A2ACard {
  id: string;
  issuer: string;
  subject: string;
  issuedAt: string;
}

export interface Job {
  id: string;
  name: string;
  state: string;
  startedAt?: string;
}

/**
 * Reference-only secret metadata. Compile-time guard: NO `value` /
 * `secret` / `password` / `apiKey` / `token` field — the WP14 lint rule
 * flags any addition. FR-020 / C-004 / privacy CI invariant.
 */
export interface SecretReference {
  id: string;
  label: string;
  source: string;
  createdAt: string;
}

/**
 * ModelSecretRow — one entry in the model-accessible secrets panel.
 * Mirrors core/rpc/views/secrets.SecretRow. No plaintext is included
 * (FR-005a). The ref field is the @secret:<locator> token the model
 * writes in tool arguments.
 *
 * IMPORTANT: DO NOT add a `value`, `secret`, `password`, `apiKey`,
 * or `token` field — the privacy-CI lint rule flags them.
 * (model-secret-references-01KW7M5A WP10)
 */
export interface ModelSecretRow {
  ref: string;
  locator: string;
  description: string;
  kind: string;
  scope: string;
  exposedAt: string;
  /** Hosts web_fetch may send this secret to; empty = not bound (refused). */
  allowedHosts: string[] | null;
}

/**
 * ModelSecretExposeRequest — wire shape for Secrets_Expose.
 * The plaintext field is zeroed server-side immediately after being
 * handed to the ExposureIndex. It never enters the conversation context.
 */
export interface ModelSecretExposeRequest {
  locator: string;
  description: string;
  kind: string;
  plaintext: string;
  /**
   * Hosts the secret may be sent to: "api.example.com" or "*.example.com".
   * web_fetch refuses the secret for any other host (HARNESSBE-003).
   */
  allowedHosts: string[];
}

export interface ContextEntry {
  id: string;
  kind: string;
  label: string;
}

/**
 * AttachmentScopeKind — three scope tiers used by context attachments.
 * Mirrors core/attachments.ScopeKind*. "global" applies to every session;
 * "project" applies to every session under a given project; "session"
 * applies to one specific session. Resolution order in
 * Attachments_ListResolved is global → project → session.
 */
export type AttachmentScopeKind = 'global' | 'project' | 'session';

/**
 * Attachment — wire shape of one stored context attachment. Mirrors
 * core/rpc/views/attachments.Attachment.
 *
 * `contentSource` is either `inline:<sha256>` (snapshot uploaded/pasted
 * by the user) or `library:<root-rel>` (snapshot pulled from the Context
 * Library at the relative path; Refresh re-reads the source). The
 * snapshot lives in `content` either way — deletion of the underlying
 * library file does NOT affect already-attached sessions (FR-202).
 *
 * `kind` is `'system'` (invisible, prepended on every send) or `'user'`
 * (visible — surfaced as a user turn). Position is the 0-based ordering
 * within (scopeKind, scopeId).
 */
export interface Attachment {
  id: string;
  scopeKind: AttachmentScopeKind;
  scopeId?: string;
  contentSource: string;
  content: string;
  kind: 'system' | 'user';
  position: number;
  createdAt: string;
}

/**
 * ModuleAttachment — result of attaching a whole context module directory
 * (one with a root context.md / agents.md). Same shape as Attachment;
 * `contentSource` carries the `module:<dir>` scheme and `content` is the
 * resolved root + `always:` files. Mirrors contexts.ModuleAttachment.
 */
export interface ModuleAttachment {
  id: string;
  scopeKind: string;
  scopeId?: string;
  contentSource: string;
  content: string;
  kind: string;
  position: number;
  createdAt: string;
}

/**
 * AttachmentAddInput — wire shape Attachments.add accepts. Mirrors
 * core/rpc/views/attachments.AddInput. The server fills in id +
 * createdAt when omitted.
 */
export interface AttachmentAddInput {
  scopeKind: AttachmentScopeKind;
  scopeId?: string;
  contentSource: string;
  content: string;
  kind?: 'system' | 'user';
  position?: number;
}

/**
 * Context Library tree node. Path is slash-separated and relative to
 * the library root — the frontend never sees an absolute path. Children
 * is non-empty only on folder kinds; the wire shape omits the field for
 * leaves so the JSON payload stays small for big libraries.
 */
export type ContextNodeKind = 'folder' | 'file';

export interface ContextNode {
  name: string;
  path: string;
  kind: ContextNodeKind;
  size?: number;
  modified?: string;
  children?: ContextNode[];
  /**
   * A pulled team/org entry's audience as Fleet serves it (spec 018 FR-6):
   * "team" or "org". Absent for local files.
   */
  audience?: string;
  /** True only for admin-governed org content. */
  governed?: boolean;
}

// ── Fleet context-graph sync types (fleet-context-graph-sync-01NDFSEX17) ──────

export interface ContextPublishRequest {
  node_id: string;
  layer: 'team' | 'org';
  kind: string;
  title: string;
  body: string;
  team_id?: string;
  version: number;
}

export interface ContextPushConflict {
  node_id: string;
  server_version: number;
  client_version: number;
}

/**
 * ContextShareStateView — where this device last shared a context entry
 * (kenaz-fleet spec 018 H-1). Mirrors core/rpc/views/contexts.ContextShareStateView.
 */
export interface ContextShareStateView {
  /** The LOCAL id, as published. */
  node_id: string;
  layer: 'team' | 'org';
  /** The team a "team" share went to. */
  team_id?: string;
  /** An org-wide share of this entry still waiting for an admin's review. */
  pending_merge_request_id?: string;
}

/** Fleet's per-item push outcome (spec 018 H-3). */
export type ContextPushStatus = 'published' | 'pending_review' | 'refused';

export interface ContextPublishResult {
  accepted_nodes: number;
  accepted_edges: number;
  conflicts: ContextPushConflict[];
  /**
   * The layer the entry actually published to — "team" or "org". A "team"
   * request with no team is refused, never widened (see
   * core/rpc/views/contexts/impl.go).
   */
  effective_layer: 'team' | 'org';
  /** The explicit audience sent: "team", or "org" (the whole organisation). */
  audience?: 'team' | 'org' | '';
  /** Fleet's per-item outcome. Absent from an older backend: derive it. */
  status?: ContextPushStatus;
  /** The merge request a pending_review opened (or kept). */
  merge_request_id?: string;
  /** The earlier request Fleet superseded because the content changed. */
  superseded_merge_request_id?: string;
  /** Refusal code as served, and the same in plain words. */
  reason?: string;
  reason_text?: string;
}

export interface ContextPromoteResult {
  updated_node_id: string;
  new_classification: 'org_shared';
  status?: 'published';
}

export interface ContextSyncStatusView {
  cursor: string;
  last_pull_at?: string;
  last_pull_err: string;
  last_push_err: string;
  pull_count: number;
  team_cap_enabled: boolean;
  /** Pulled nodes skipped because their kind is not a Curated kind (WP03). */
  skipped_unknown_kinds?: number;
  /** "_unit" metadata keys stripped before push (review F13). */
  stripped_unit_keys?: number;
}

/** One search result from `contexts.search` (Contexts_ContextSearch). */
export interface ContextSearchHitView {
  node_id: string;
  title: string;
  classification: 'team_shared' | 'org_shared';
  snippet: string;
  rank: number;
}

/**
 * Result of `contexts.export` (Contexts_ContextExport): the base64-encoded
 * export stream plus the server's content type. Empty `data_base64` when
 * fleet is disabled / unentitled — the caller must distinguish that from
 * an empty graph using `byte_len === 0`.
 */
export interface ContextExportView {
  content_type: string;
  data_base64: string;
  byte_len: number;
}

export interface Bundle {
  id: string;
  name: string;
  version: string;
  tier: string;
  source?: string;
  signature?: string;
  artifactCount: number;
  artifacts?: BundleArtifact[];
}

export interface BundleArtifact {
  name: string;
  kind: string;
  contentHash: string;
}

// Trust anchor management (bundle-download-and-verify-01PMZ909 UNIT-3)
// — the writer for core/trust's persisted AnchorStore. Distinct from
// SecretReference (core/rpc/views/trust's unrelated "secrets"
// surface), which happened to claim the name "trust" first.

export interface TrustAnchorPublicKey {
  algorithm: string;
  keyB64: string;
  fingerprint: string;
}

export interface TrustAnchor {
  anchorId: string;
  /** "raw_public_key" | "org_identifier" | "pinned_peer" */
  kind: string;
  peerId?: string;
  orgId?: string;
  algorithm: string;
  publicKey: TrustAnchorPublicKey;
  installedAt: string;
  removed: boolean;
}

export interface InstallTrustAnchorRequest {
  anchorId: string;
  /** "raw_public_key" | "pinned_peer"; defaults to raw_public_key. */
  kind?: string;
  peerId?: string;
  /** defaults to "ed25519" */
  algorithm?: string;
  keyB64: string;
}

export interface Denial {
  policyId: string;
  clauseId: string;
  violatingInput: string;
  remediation: string;
}

export interface AuditEntry {
  id: string;
  timestamp: string;
  category: string;
  subject: string;
  trailing?: string;
  /**
   * risk-rated-autonomy-01PMRA01 WP10: populated ONLY when subject is
   * "tool.confirm_decision" — every other kind leaves this undefined,
   * unchanged from the pre-WP10 "kind + category + trailing only"
   * projection every other audit kind still gets.
   */
  tool_confirm_decision?: ToolConfirmDecisionDetail;
}

/** ToolConfirmDecisionDetail — mirrors core/rpc/views/audit.ToolConfirmDecisionDetail 1:1. */
export interface ToolConfirmDecisionDetail {
  server?: string;
  tool?: string;
  family?: string;
  path?: string;
  layer?: number;
  threshold?: number;
  approved: boolean;
  reason?: string;
  score?: number;
  tier?: string;
  model?: string;
  prompt_version?: string;
  cache_hit?: boolean;
}

export interface AuditFilter {
  categories?: string[];
  since?: string;
  until?: string;
  limit?: number;
}

/** VerifyChainResult — wire shape from Audit_VerifyChain RPC. */
export interface VerifyChainResult {
  verified: boolean;
  rows_checked: number;
  broken_at_id?: string;
}

/**
 * AuditFilterQuery — rich structured filter for audit log queries.
 * Mirrors core/event/log.FilterQuery.
 */
export interface AuditFilterQuery {
  since?: string;
  until?: string;
  actor_ids?: string[];
  kinds?: string[];
  resources?: string[];
  outcomes?: string[];
  free_text?: string;
  verbose?: boolean;
  limit?: number;
  offset?: number;
}

/**
 * SavedAuditQuery — a persisted named audit filter query.
 * Mirrors core/event/log.SavedQuery.
 */
export interface SavedAuditQuery {
  id: string;
  name: string;
  query: AuditFilterQuery;
  created_at: string;
  user_id?: string;
}

/**
 * AuditSettings — wire shape for Settings_GetAuditSettings / SetAuditSettings.
 * Mirrors core/rpc/views/settings.AuditSettings.
 */
export interface AuditSettings {
  /** "keep_forever" | "delete_after_window" | "archive_after_window" */
  strategy: string;
  /** Retention window in days. Only used for non-keep_forever strategies. */
  window_days: number;
  /**
   * Whether something actually deletes rows per `strategy` — as opposed
   * to `strategy` being a setting nobody reads. False until
   * audit-that-tells-the-truth-01PMZA10 UNIT-8 lands a real sweep.
   * AuditSettingsPanel.vue renders its retention copy from this field,
   * never from a hardcoded string (spec D-8) — UNIT-8 flips the
   * underlying fact server-side with zero further edit here.
   */
  retention_enforced: boolean;
}

/**
 * AuditExportOptions — wire shape for Audit_Export.
 * Mirrors core/event/log.ExportOptions.
 */
export interface AuditExportOptions {
  /** Root data directory; harness fills this in server-side. */
  data_dir?: string;
  filter: AuditFilterQuery;
  /** "csv" | "jsonl" | "pdf" */
  format: string;
  harness_version?: string;
  git_sha?: string;
  chain_status?: string;
}

export interface ShellStatus {
  activeProvider: string;
  trustTier: string;
  harnessBuild: string;
  connection: ConnectionState;
  eventRate: number;
  policyApplied: boolean;
  redactionOn: boolean;
  localFirstOn: boolean;
}

export interface AppInfo {
  build: string;
  commit: string;
  buildTime: string;
  goVersion: string;
  platform: string;
  windowSize: WindowSize;
  /**
   * policyEditorEnabled is true when HARNESS_POLICY_EDITOR_UI != "0".
   * Controls whether the /policy route registers and write-path RPCs are
   * available (cedar-policy-editor-ui-01KQ8TD6 WP01).
   */
  policyEditorEnabled?: boolean;
  /**
   * keychainRotationEnabled is true when HARNESS_KEYCHAIN_ROTATION is not
   * set to "off", "0", or "false". The frontend uses this to hide the
   * "Auto-resume after rotating an API key" Settings toggle and the
   * AuthFailureToast rotate button when the feature is disabled.
   * (provider-keychain-rotation-01KQ8TD9 WP07)
   */
  keychainRotationEnabled?: boolean;
  /**
   * customOpenAIEnabled is true when HARNESS_CUSTOM_OPENAI is not "0".
   * The frontend uses this to hide the "Custom OpenAI-compatible" kind in
   * the provider-add form when the feature is disabled.
   * (custom-openai-compatible-endpoint-01KQ8VN0 WP08)
   */
  customOpenAIEnabled?: boolean;
  /**
   * capabilities is the fleet capability gate state keyed by the snake_case
   * wire key (e.g. "launcher_updates"). Undefined or empty when the user is
   * signed out or fleet is disabled.
   * (fleet-capability-surface-01NDFSEX09 WP11)
   */
  capabilities?: Record<string, boolean>;
  /**
   * tier is the user's current fleet subscription tier.
   * One of "pro" | "team" | "enterprise" | "". Empty when signed out.
   * (fleet-capability-surface-01NDFSEX09 WP11)
   */
  tier?: 'pro' | 'team' | 'enterprise' | '';
}

export interface WindowSize {
  width: number;
  height: number;
}

/**
 * CompactionOverheadInfo — the running compaction-driven LLM cost tally
 * the SessionsView header row renders (chat-turn-integrity-01PMZ606 WP12,
 * owner ruling X-7 / CK-08). Mirrors core/rpc.CompactionOverheadInfo.
 *
 * Process-wide, not per-session: the backend running counter
 * (compactionwiring.LLMCaller.Overhead()) accumulates for the whole
 * process's lifetime, not per session — see the Go-side doc comment for
 * why. `calls === 0` means "no compaction has run since this process
 * started," not "this session never compacted."
 *
 * The autoTitle* fields (model-settings-reach-the-model-01PMZ101 WP07)
 * carry the SAME kind of running tally for the auto-title LLM caller,
 * reusing this type/RPC rather than adding a parallel binding — both
 * readouts feed the same cost panel.
 */
export interface CompactionOverheadInfo {
  total: number;
  currency?: string;
  calls: number;
  indeterminateCalls: number;
  inputTokens: number;
  outputTokens: number;
  /** Aggressiveness tier of up to the last 5 successful compactions, oldest first. */
  recentTiers?: string[];
  // Optional (rather than mirroring the compaction fields' required-ness)
  // so the many pre-existing compactionOverhead() test fixtures that
  // predate WP07 keep type-checking without every one of them being
  // touched; SessionsView.vue treats a missing value as 0/absent.
  autoTitleTotal?: number;
  autoTitleCurrency?: string;
  autoTitleCalls?: number;
  autoTitleIndeterminateCalls?: number;
  autoTitleInputTokens?: number;
  autoTitleOutputTokens?: number;
}

export interface Settings {
  schemaVersion: number;
  lastRoute: string;
  theme: Theme;
  accent: string;
  windowSize: WindowSize;
  /**
   * Long-term-memory opt-in (privacy default: false). When true, the
   * harness embeds pinned messages into the local vector DB and may
   * inject retrieved snippets into future conversations across all
   * sessions.
   */
  memoryEnabled?: boolean;
  /**
   * WP05 confirm-each modal flag. The persisted form is the inverted
   * `confirmEachDisabled` bit so a fresh install (zero value) gets the
   * spec's default-ON behaviour. Frontend should treat both fields as
   * read-mostly — write via Settings_SetConfirmEach so the inversion
   * happens on the backend.
   */
  confirmEachDisabled?: boolean;
  /**
   * Model-visible move fidelity (model-moves-transcript-01PMCH01 WP03).
   * The persisted form is the inverted `moveFidelityHistoryDisabled` bit
   * so a fresh install (zero value) gets the spec's default-ON behaviour.
   *
   * When on, each request carries the model's own reasoning chain — its
   * intermediate outputs, the tools it called and what they returned — in
   * the provider's native shape, instead of one flattened message per
   * turn. This is a provider-visible change, so it applies to sessions
   * created while it was on; existing conversations keep the shape they
   * were written with. Turning it OFF reverts every session on the next
   * message (the backend reads it at request-composition time).
   */
  moveFidelityHistoryDisabled?: boolean;
  /**
   * Chat-graph LoopNode iteration cap (agent-kernel-graph-chat-migration
   * mission). Zero on the wire means "use the spec default"
   * (DefaultMaxAgentTurns = 25). Frontend renders the placeholder
   * accordingly; the chassis reads the effective value on every chat
   * run start so a settings change takes effect on the next user turn.
   */
  maxAgentTurns?: number;

  /**
   * User chat custom instructions appended as the FINAL layer of the
   * chat system prompt, after the graph base, node role, and dynamic
   * environment context (system-prompt-layers WP04). Empty (default)
   * appends no user layer. The chat runner reads this on every send so
   * an edit takes effect on the next turn without a restart.
   */
  chatCustomInstructions?: string;

  /**
   * Compaction aggressiveness tier (mission
   * compaction-strategy-ui-01KQ8TDI §2.9). Empty == "balanced" (the
   * documented default). The Settings panel's five-stop slider emits
   * one of the five locked enum strings; the chat runner reads through
   * the EffectiveCompactionAggressiveness accessor on every send.
   */
  compactionAggressiveness?: CompactionAggressiveness;

  /**
   * Provider+model used for the summarisation call. Empty == "use the
   * session's active model" (the chained default the chat runner falls
   * back to when this is unset).
   */
  compactionModel?: ProviderProfileRef;

  /**
   * Soft-archive retention window in days. Default 90, range [7, 365].
   * Save validation rejects out-of-range values; defensive Effective
   * accessors clamp at read time as belt-and-braces.
   */
  compactionArchiveDays?: number;

  /**
   * Count of most-recent user-assistant pairs that compaction will
   * never touch. Default 4. Negative is rejected at save.
   */
  compactionRecentWindow?: number;

  // ── WP08 — Universal permission dials ────────────────────────────

  /**
   * Global permission posture for all four resource families.
   * "strict" — every call prompts. "normal" (default) — Cedar gates.
   * "permissive" — non-dangerous ops skip prompts.
   * Empty/missing == "normal".
   */
  permissionMode?: PermissionMode;

  /**
   * When true, "Allow always" is offered for dangerous-tier resources
   * (rm, sudo, system paths, etc). Default false — dangerous ops
   * re-prompt every time. Requires confirm dialog to enable.
   */
  permissionCacheDangerousOps?: boolean;

  /**
   * Marker set by WP10's first-boot migration after it writes
   * bash_allow_*.cedar files for the historical allowlist. The UI reads
   * this to suppress the one-time migration toast after it fires.
   */
  bashAllowlistMigrated?: boolean;

  /**
   * Marker set after the one-time migration toast is shown. Once true
   * the toast never displays again.
   */
  permissionsMigrationToastShown?: boolean;

  /**
   * Markdown rendering extensions dial (markdown-rendering-polish-01KQ8TDT).
   * Controls which heavy renderers (KaTeX, Mermaid) are active.
   * Empty / undefined == 'all' (default). Set to 'basic' to disable
   * both KaTeX and Mermaid on slow machines.
   */
  markdownExtensions?: MarkdownExtensions;
  // ── Branch Advisor dials (branch-as-subagent-recommendation WP08) ──

  /**
   * Master on/off for the branch advisor (FR-010). When false the banner
   * never mounts, regardless of confidence. Default false.
   */
  branchAdvisorEnabled?: boolean;

  /**
   * Heuristic confidence threshold. Default 0.85. Range [0, 1].
   * Banner only mounts when the detector returns confidence ≥ this value.
   */
  branchAdvisorMinConfidence?: number;

  /**
   * Reserved: enables the LLM-backed detector (FR-013). Default false.
   */
  branchAdvisorUseLLM?: boolean;

  /**
   * Reserved: enables auto-branching above a higher threshold (FR-014).
   * Default false.
   */
  branchAutoMode?: boolean;

  /**
   * Token budget for the reintegration summarization call (FR-008a).
   * Default 2000, min 500, max 16000.
   */
  branchReintegrationMaxTokens?: number;

  /**
   * Provider+model intended for newly spawned subagent branches.
   *
   * NARROWED 2026-08-20 (controls-and-readouts-that-tell-the-truth-
   * 01PMZ808 WP05): not yet consumed anywhere — no reader, no writer,
   * no UI. See core/rpc/views/settings/api.go's field doc and
   * docs/unwired-ledger.md for why it is not wired.
   */
  branchAdvisorDefaultModel?: ProviderProfileRef;

  /**
   * Explicit (provider, model) choice for risk-rated-autonomy-01PMRA01's
   * layer-3 rating call. Empty == no explicit choice: the backend's
   * three-rung ladder (core/policy/risk.ResolveRaterModel) falls back to
   * a per-provider default, then to any available model, so the rater
   * always constructs (owner ruling 3, 2026-09-15). See
   * RiskRaterBenchmark for the per-model data the picker renders.
   */
  riskRaterModel?: ProviderProfileRef;
  /**
   * User-overridden keyboard shortcut bindings. Map of shortcut id
   * (e.g. 'chat.send') → canonical binding string (e.g. 'Cmd+Shift+Enter').
   * Empty or missing map means all shortcuts use their registry defaults.
   * Backend validates: ≤200 entries, ≤64 chars/value, no control chars.
   * (keyboard-shortcuts-settings-01KQ8TDR plan §2.7)
   */
  keyboardShortcuts?: Record<string, string>;

  /**
   * Reserved for a future keyboard-shortcut preset gallery (v1 ships
   * with only the hardcoded defaults). Empty string = bundled defaults.
   * (keyboard-shortcuts-settings-01KQ8TDR plan Q1=C)
   */
  keyboardShortcutsPreset?: string;

  /**
   * Per-month spend notification threshold in USD
   * (token-cost-telemetry-01KQ8TD7 WP06). Zero (the default) disables
   * the scheduler; any positive value up to $10,000 enables the
   * 50/80/100/150/200% escalating notifications. The dial takes effect
   * on the next chat turn — the threshold checker reads it fresh on
   * every Manager.Add tail. FR-007c: visibility only — hard caps live
   * in the user's provider dashboard.
   */
  monthlyCostNotifyUsd?: number;

  /**
   * cross-session-search WP07 — inverted persisted bit for the Cmd+F
   * search modal. Default false (= search enabled). When true, the
   * SearchAPI short-circuits and returns no hits regardless of what
   * is in the FTS5 index. The on-disk index itself is unaffected;
   * toggling back resumes search immediately.
   */
  searchDisabled?: boolean;

  /**
   * auto-update v0.4.0 WP05 — inverted persisted bit for the
   * "Automatically check for updates" toggle. Default false (= checker
   * enabled). When true, the auto-update scheduler is suspended.
   */
  autoCheckUpdatesDisabled?: boolean;

  /**
   * auto-update v0.4.0 WP05 — release channel the checker subscribes
   * to. Empty == "stable". Valid: "stable" | "prerelease".
   */
  updateChannel?: 'stable' | 'prerelease';

  /**
   * auto-update v0.4.0 WP05 — poll interval in seconds. Spec values:
   * 3600 (1h), 21600 (6h, default), 86400 (24h). Zero == default.
   */
  updateCheckIntervalSec?: number;

  /**
   * auto-update v0.4.0 WP05 — versions the user clicked "Skip this
   * version" on. The checker filters these out so the user is not
   * re-prompted; the Settings panel offers a per-row "Unskip" link.
   */
  skippedUpdateVersions?: string[];

  /**
   * Per-provider-kind context-window override map
   * (backend-context-window-length-01KQ8TD3 WP05). Keys are provider
   * kind strings ("anthropic", "openai", "bedrock", "openrouter").
   * When a key is present, the context-window meter uses its value as
   * the denominator instead of the backend-curated catalog value.
   * Zero or absent means "use catalog values."
   */
  contextWindowOverrides?: Record<string, number>;

  /**
   * per-message-token-meter-01KR3PQR — when true, each assistant bubble
   * shows a small token-cost chip (prompt → completion = total · $cost).
   * Default false (OFF) — hides the chip to keep the chat uncluttered.
   * Toggle via Settings → Display → "Show per-message token meter".
   */
  showPerMessageTokenMeter?: boolean;

  /**
   * Branching UX dials — branching-ux-polish-01KQ8TD7 WP06.
   *
   * autoCollapseBranchesInSidebar: when true (default), every parent
   * session that has branch children starts collapsed in the left rail
   * so the sidebar doesn't sprawl on first load. Users can expand
   * individually; their choices persist in localStorage. Consumed by
   * LeftRail.vue's onMounted seed (controls-and-readouts-that-tell-the-
   * truth-01PMZ808 WP03).
   */
  autoCollapseBranchesInSidebar?: boolean;

  /**
   * deleteBranchesWithParent: when true, deleting a parent session
   * recursively removes all descendant branch sessions before the
   * branch row is cascaded. Default false (safe / orphan behaviour).
   */
  deleteBranchesWithParent?: boolean;

  /**
   * maxVisibleBranchDepth: clamps sidebar indentation to this many
   * levels — deeper branch rows stop indenting further but still
   * render (LeftRail.vue → SessionTreeRow's indentPx). Default 5.
   *
   * NARROWED 2026-08-20 (controls-and-readouts-that-tell-the-truth-
   * 01PMZ808 WP02): this dial does not hide rows past the cap and does
   * not render a depth-overflow expand affordance — no such affordance
   * exists anywhere in the app. See docs/unwired-ledger.md.
   */
  maxVisibleBranchDepth?: number;

  // ── Long-session nudge dials (v0.5.6 memory-trust-signals) ──────────

  /**
   * longSessionNudgeTurns — number of HUMAN TURNS after which the
   * inline long-session nudge banner appears. Default 30. Zero == use
   * default.
   *
   * One turn is one user message, however many model moves and tool
   * entries answering it produced. It used to be described as "half the
   * message count", which held only while a turn was always two rows;
   * a move-bearing turn persists ~13 (model-moves-transcript-01PMCH01).
   */
  longSessionNudgeTurns?: number;

  /**
   * longSessionNudgeTokens — conversation-history token threshold (the
   * history part of the last request's composition, not the whole
   * prompt) after which the nudge banner appears regardless of turn
   * count.
   * Default 50000. Zero == use default.
   */
  longSessionNudgeTokens?: number;

  // ── Multimodal output capture dials (multimodal-io-extended-01KQ8TD2 WP02) ──

  /**
   * autoCaptureGeneratedImagesDisabled — inverted persisted bit for the
   * auto-capture toggle. Default false (= auto-capture enabled).
   * Frontend reads the effective state via
   * `Settings_GetAutoCaptureGeneratedImages`; never reads this directly.
   * Mirrors core/rpc/views/settings.Settings.AutoCaptureGeneratedImagesDisabled.
   */
  autoCaptureGeneratedImagesDisabled?: boolean;

  /**
   * maxGeneratedImageBytes — per-image byte cap for the auto-capture
   * pipeline in bytes. Zero (the default) means "use the server default"
   * (20 MiB). The Settings panel's number input persists in bytes; the
   * display helper divides by 1 MiB for the label.
   * Mirrors core/rpc/views/settings.Settings.MaxGeneratedImageBytes.
   */
  maxGeneratedImageBytes?: number;

  // ── Crash reporting dials (sentry-error-monitoring-01KX5R8G) ───────────
  /**
   * crashReportingTier: "off" | "anonymous" | "identified".
   * Default "off" (zero value). Controls whether and how crash reports are
   * sent to the configured Sentry DSN.
   */
  crashReportingTier?: string;
  /**
   * sentryDsn: The Sentry Data Source Name. When empty, crash reporting
   * is inoperative even if crashReportingTier is non-"off".
   */
  sentryDsn?: string;
  /**
   * hasSeenCrashReportingOnboarding: set to true after the user dismisses
   * the first-launch onboarding modal. Controls whether the modal mounts.
   */
  hasSeenCrashReportingOnboarding?: boolean;
  /**
   * hasSeenFleetTelemetryOnboarding: set to true after the user dismisses
   * the first-launch fleet-telemetry onboarding modal. Controls whether
   * the modal mounts on post-sign-in first paint.
   * (fleet-otel-archival-01NDFSEX11 WP06)
   */
  hasSeenFleetTelemetryOnboarding?: boolean;
  /**
   * Signature-verification policy for `bundle install`
   * (bundle-download-and-verify-01PMZ909 UNIT-4, spec D-2). One of
   * "optional" (default, empty==optional), "required", "forbidden".
   */
  bundleSigningPolicy?: string;

  /**
   * Explicit (provider, model) choice for laya-advisors-01LAYA001's
   * advisor seam (branch_now / compact_now / escalate_model, WP04-06).
   * Empty == no explicit choice: the backend's laya ladder
   * (core/advice.ResolveAdvisorModel) falls back to a detected local
   * laya model, then to disabled. Mirrors riskRaterModel /
   * compactionModel exactly; no dedicated picker ships in WP01-03 — the
   * field rides the generic settings get/save round-trip.
   */
  advisorModel?: ProviderProfileRef;

  /**
   * GraphAuthoringEnabled — the model-authored-agent-graphs consent
   * dial (model-authored-graphs-01PMGA01 UNIT-4/UNIT-6, FR-006).
   * Default false: a fresh install, and any install upgraded from a
   * build that predates this field, denies `graph.author` until the
   * user opts in here. Read live on every graph.author evaluation, so
   * flipping it takes effect on the next draft attempt without an app
   * restart. Round-trips through the generic Settings_Get/Settings_Set
   * surface like autoCollapseBranchesInSidebar above — there is no
   * dedicated Settings_Get/SetGraphAuthoringEnabled binding.
   * Deliberately NOT exposed to a model through
   * harness.SettingsAllowlist (a model that can flip its own authoring
   * permission has no permission gate at all — see manager.go's
   * WithGraphCedarGate wiring comment).
   */
  graphAuthoringEnabled?: boolean;
}

/**
 * CostThresholdCrossedPayload — the event the WP06 scheduler publishes
 * on the `cost.threshold.crossed` broker topic when a per-month spend
 * tier (50/80/100/150/200 % of monthlyCostNotifyUsd) is newly crossed.
 * Mirrors core/usage.ThresholdCrossedPayload exactly.
 */
export interface CostThresholdCrossedPayload {
  /** Tier just crossed: 50 / 80 / 100 / 150 / 200. */
  pct: number;
  /** Calendar-month total spend in USD as of the triggering turn. */
  monthTotalUsd: number;
  /**
   * The monthlyCostNotifyUsd setting value at the moment of firing.
   * Surfaced so the toast can render "you've used 80% of your $25/mo
   * budget" without re-reading Settings.
   */
  thresholdUsd: number;
  /** Local-time YYYY-MM key the row was written under. */
  yearMonth: string;
  /** RFC-3339 timestamp string the firing was recorded at. */
  firedAt: string;
}

/**
 * MigrationDriftDetectedPayload — the event published on the
 * `storage.migration.drift-detected` broker topic when the boot-time
 * migration drift check finds severity:"error" (id_mismatch) drift
 * (upgrade-path-coverage-01PMUG01 WP04, FR-3c). Mirrors
 * core/rpc.MigrationDriftDetectedPayload exactly. Only ever published
 * when hasError is true — code_only / ledger_only-only drift never
 * reaches this topic — but the field travels with the payload so a
 * handler's own guard reads the same source of truth rather than
 * trusting "this topic fired" alone.
 */
export interface MigrationDriftDetectedPayload {
  driftCount: number;
  versions: number[];
  hasError: boolean;
}

/**
 * ScheduledChatBannerPayload — the event published on the
 * `scheduled-chat:banner` broker topic when a scheduled chat run with
 * `outputSink: "banner"` (the schema default) finishes
 * (model-scheduled-jobs-01PMSJ01 WP07, FR-007). Mirrors
 * core/rpc.ScheduledChatBannerPayload exactly.
 */
export interface ScheduledChatBannerPayload {
  chatRunId: string;
  name: string;
  sessionId: string;
  status: 'completed' | 'failed';
  outputSnippet?: string;
  error?: string;
}

/**
 * MarkdownExtensions — controls which rendering features are active in
 * MarkdownBlock. Matches the four-stop dial in SettingsView.
 *   'basic'    — GFM only; KaTeX and Mermaid disabled.
 *   'math'     — GFM + KaTeX; Mermaid disabled.
 *   'diagrams' — GFM + Mermaid; KaTeX disabled.
 *   'all'      — all renderers active (default).
 */
export type MarkdownExtensions = 'basic' | 'math' | 'diagrams' | 'all';

/**
 * ToolConfirmPending — one parked tool call, received on the
 * `tool:confirm-pending` broker topic when a `confirm_each` verdict
 * pauses dispatch. Mirrors core/toolloop.ConfirmRequest 1:1.
 *
 * Batching (confirm-each-enforcement-01PMAG05 WP02, owner decision 3):
 * every call the model emitted in ONE turn shares a `batch_id`, so N
 * events render as ONE dialog with N rows rather than a modal storm.
 * Rows resolve independently.
 *
 * Redaction contract: `args_summary` is a STRUCTURAL description only —
 * argument count, names, and JSON kinds ("2 arguments: content (string),
 * path (string)"). `args` carries the values being approved
 * (HARNESSUI-004), already redacted server-side by the event-log rule
 * (core/toolloop.DisplayArgs → core/event/redact) and capped. Render
 * `args`; fall back to `args_summary` only when `args` is absent.
 *
 * This replaces the pre-mission ConfirmToolRequest, which described a
 * `llm:tool-confirm-request` topic that nothing published and a
 * `LLM_ResolveConfirm` binding that resolved nothing.
 */
/** One argument of a parked tool call. Mirrors core/toolloop.ConfirmArg. */
export interface ToolConfirmArg {
  name: string;
  /** JSON kind: string, number, boolean, null, array, object. */
  kind: string;
  /** Redacted value; JSON (indented) for non-strings. */
  value: string;
  /** Value was cut at the server-side cap (64 KiB). */
  truncated?: boolean;
  /** Part of this value was replaced by a redaction placeholder. */
  redacted?: boolean;
  /**
   * Set only on the "N more not shown" marker (kind "omitted") the server
   * appends when a call has more arguments than the dialog carries. Such
   * a call can't be approved: the server turns an approval into a denial.
   */
  omitted?: number;
}

export interface ToolConfirmPending {
  /** Which session is parked. */
  session_id: string;
  /** Unique per parked call; round-tripped back on resolve. */
  call_id: string;
  /** Shared by every call parked from the same turn. */
  batch_id: string;
  /** Bare MCP server name. */
  server: string;
  /** Bare tool name. */
  tool: string;
  /** Structural args description. NEVER argument values. */
  args_summary: string;
  /**
   * The argument values being approved, redacted and capped server-side
   * (core/toolloop.ConfirmArg). Absent for a call with no arguments.
   */
  args?: ToolConfirmArg[];
  /** The permission resolver's reason for the confirm_each verdict. */
  reason?: string;

  /**
   * risk-rated-autonomy-01PMRA01 WP10: true only when this prompt came
   * from layer 3 (a Cedar-unmatched action a risk rating evaluated) AND
   * a score was actually produced. Gate rendering on this flag, not on
   * `risk_score !== 0` — 0 is itself a valid (very low) score.
   */
  has_risk_rating?: boolean;
  /** The floored score compared against risk_threshold. */
  risk_score?: number;
  /** Named band (risk.BandFor): "low" | "moderate" | "elevated" | "high" | "critical". */
  risk_tier?: string;
  /** The resolved autonomy RiskThreshold this score was compared against. */
  risk_threshold?: number;
  /** The rater's own short justification, or the offline-floor's reason. */
  risk_rationale?: string;
}

export type Theme = 'light' | 'dark' | 'system';

export type ConnectionState = 'connecting' | 'ready' | 'degraded' | 'lost';

/**
 * EventStreamEntry — the typed shape rendered by EventStreamRow. The
 * `category` is constrained to the registry in lib/categories.ts.
 */
export interface EventStreamEntry {
  id: string;
  timestamp: string;
  category: string;
  subject: string;
  trailing?: string;
  size?: number;
}

/**
 * Chat-message domain types. Mirrors the Go-side `core/session` package
 * (added by the parallel session-manager mission). Until that mission
 * lands these shapes are the source of truth on the frontend.
 *
 * NEVER add a `secret` / `apiKey` / `token` / `password` / `value` field
 * here — privacy CI invariant + the WP14 lint rule reject it.
 */
export type MessageRole = 'user' | 'assistant' | 'system' | 'tool';

export interface ToolCall {
  id: string;
  name: string;
  /** Arguments rendered as a single-line monospace summary. NEVER raw JSON
   * dumped untrimmed — the redactor server-side already strips it. */
  argsSummary: string;
  /** Optional latency display, e.g. `"412ms"`. */
  latency?: string;
  /**
   * True when the dispatch resolved at least one @secret: reference token
   * in the tool arguments. Never carries plaintext — provenance only
   * (model-secret-references-01KW7M5A WP14). Drives the lock icon in the
   * chat UI.
   */
  usedSecrets?: boolean;
  /**
   * Set on the `tool_result` move whose call failed — either the tool
   * returned an error result or the dispatch itself did
   * (model-moves-transcript-01PMCH01 WP04). It is the durable half of
   * the inline tool chip's running→ok/error transition; the live half is
   * `is_error` on the stream's move boundary. Absent on every classic
   * row and on every `tool_call`.
   */
  isError?: boolean;
}

export interface Message {
  id: string;
  sessionId: string;
  role: MessageRole;
  /** Markdown-flavoured plain text. The renderer is intentionally not a
   * full markdown HTML pipeline — see MessageBubble for the safe subset. */
  content: string;
  createdAt: string;
  /** Streaming flag — true while the assistant is still emitting tokens. */
  streaming?: boolean;
  /**
   * Stream failure marker (long-turn-resilience WP00). When the SSE stream
   * closes with a non-completed reason or an error event fires mid-flight,
   * the partial assistant content is still committed to messages with this
   * field stamped to the failure reason ("error", "cancelled", "transient",
   * "closed-without-finish", etc.). Empty / undefined for healthy streams.
   * Serialised omitempty.
   */
  streamingError?: string;
  toolCalls?: readonly ToolCall[];
  /**
   * Polymorphic content blocks for multimodal messages
   * (multimodal-io WP02/WP04). Empty / undefined for legacy text-only
   * messages — MessageBubble falls back to the `content` field in that
   * case. The wire shape mirrors core/llm.ContentBlock; field names use
   * snake_case to match the Wails serializer's verbatim JSON-tag pass.
   */
  contentBlocks?: readonly ContentBlock[];
  /**
   * Compaction bookkeeping (compaction-strategy-ui WP07). Populated by
   * the WP01 schema migration once a session has compacted history.
   *
   *   - compactedIntoId : id of the synthetic summary row that folded
   *                       this message in. Empty / undefined on rows the
   *                       compaction engine never touched. Frontend uses
   *                       this to wire the "archived → summary" jump
   *                       chip on archived rows.
   *   - compactedAt     : RFC3339Nano UTC moment the engine wrote the
   *                       summary row that replaces this message. On the
   *                       synthetic summary row itself, compactedAt is
   *                       set and compactedIntoId is empty — that's how
   *                       the frontend identifies "this row IS a summary".
   *   - archivedAt      : RFC3339Nano UTC moment this row was flagged
   *                       archived. Empty / undefined on live rows;
   *                       non-empty rows are excluded from
   *                       sessions.listMessagesActive.
   */
  compactedIntoId?: string;
  compactedAt?: string;
  archivedAt?: string;
  /**
   * Long-turn-resilience-01KR3PRS WP03 — partial-output drop metadata.
   * Populated by migration 0317 on assistant rows the chat runner
   * persisted after a stream drop:
   *
   *   - streamingFailedAt    : RFC3339Nano UTC moment the runner
   *                            decided the stream was lost. Empty on
   *                            healthy rows.
   *   - streamingFailureKind : "transient" | "auth" | "unknown".
   *                            Selects the failure copy.
   *   - streamingRecoverable : true when no tool_use ran before the
   *                            drop, so the Resume button is safe.
   *   - continuationOf       : id of the partial row this row
   *                            continues. Set only on continuation
   *                            rows written by Sessions_ResumeMessage;
   *                            empty on every original assistant row.
   */
  streamingFailedAt?: string;
  streamingFailureKind?: 'transient' | 'auth' | 'unknown' | string;
  streamingRecoverable?: boolean;
  continuationOf?: string;
  /**
   * Per-message token usage (per-message-token-meter-01KR3PQR). Present
   * only on assistant rows for which the token-cost-telemetry pipeline
   * captured usage data. Absent on user / system / tool rows and on rows
   * that pre-date the telemetry migration.
   */
  promptTokens?: number;
  completionTokens?: number;
  costUsd?: number;
  /**
   * Part of promptTokens the provider served from its prompt cache
   * (session_messages.cached_tokens). promptTokens is the whole prompt for
   * every provider, so this is a share of it. Absent on rows without usage.
   */
  cachedTokens?: number;
  /** "provider" | "derived" | "mixed" | "unknown". Empty when absent. */
  messageCostSource?: string;

  /**
   * model-fallback-routing-01NDFSEX04 WP04. When the fallback runner
   * rerouted this turn to a different provider, these fields carry the
   * actual (provider, model) used. Empty / undefined when the primary
   * provider was used (no fallback occurred). In-memory only — not
   * persisted to SQL.
   */
  actualProvider?: string;
  actualModel?: string;

  /**
   * Move metadata (model-moves-transcript-01PMCH01 WP01). A single human
   * turn can drive many model iterations; each iteration's text, each
   * tool call and each tool result persists as its own transcript entry
   * tagged with these three fields.
   *
   *   - kind       : which sort of move this entry is. Absent on every
   *                  classic (pre-moves) entry and on every message
   *                  written before the mission — treat an entry with no
   *                  `kind` exactly as the UI treated it before, i.e. one
   *                  assistant bubble per turn.
   *   - moveIndex  : 0-based, dense position of the entry inside its
   *                  human turn. Present iff `kind` is.
   *   - turnSpanId : id of the user message that opened the turn. Every
   *                  move in one turn shares it, so grouping by it
   *                  reconstructs the turn's trajectory — that is what
   *                  the collapse affordance groups on.
   *
   * Consumed by the live move-bubble view (WP04) and the collapse UX
   * (WP05); WP01 lands the wire shape and the single writer seam only.
   */
  kind?: MoveKind;
  moveIndex?: number;
  turnSpanId?: string;

  /**
   * Live extended-thinking content (model-settings-reach-the-model-
   * 01PMZ101 WP16). Populated only while streaming, from
   * `llm:stream-chunk` frames of kind "reasoning" — mirrors
   * core/llm.StreamEvent.Reasoning.Content, itself sourced from the
   * provider's own reasoning/thinking deltas (Anthropic
   * thinking_delta, Bedrock reasoningContent, Gemini thought parts).
   * Deliberately **not persisted**: no SQL column carries it and no
   * server round-trip returns it on reload — a reopened session shows
   * the answer but not the reasoning that produced it. Empty /
   * undefined for every non-streaming render and for any turn where
   * the model did not emit reasoning.
   */
  reasoning?: string;
}

/**
 * MoveKind — the transcript-entry classification mirrored from
 * session.MoveKinds() (core/session/moves.go). Extend both together.
 *
 * A `Message` with no `kind` is a classic entry, not a fifth kind: the
 * Go wire type omits the field entirely (`omitempty`) so pre-moves
 * sessions and pre-moves clients keep the shape they already have.
 */
export type MoveKind = 'assistant_move' | 'tool_call' | 'tool_result' | 'final';

/**
 * ListMessagesResult — wire shape for sessions.listMessagesActive /
 * sessions.listMessagesAll (compaction-strategy-ui WP07). Carries the
 * message list plus a SweptCount counting rows that were once archived
 * but have since been hard-deleted by the soft-archive sweep.
 *
 * SweptCount is currently always 0 from the backend (the sweep deletes
 * rows without leaving a tombstone, so a precise count requires a
 * per-session counter that lands in WP09). The frontend renders the
 * "N earlier turns no longer available" placeholder only when
 * sweptCount > 0, so this is a feature-gated stub today.
 */
export interface ListMessagesResult {
  messages: Message[];
  sweptCount: number;
}

/**
 * ResumeMessageResult — wire shape returned by sessions.resumeMessage
 * (long-turn-resilience-01KR3PRS WP03). subscriptionId matches the LLM
 * stream-subscription contract so the caller drains the same
 * llm:stream-chunk + llm:stream-closed topics it uses for fresh turns.
 * originalMessageId echoes the partial bubble id the resume continues —
 * the caller uses it to grey out the original bubble when the
 * continuation lands.
 */
export interface ResumeMessageResult {
  subscriptionId: string;
  originalMessageId: string;
}

/**
 * ExportResult — wire shape returned by Sessions_Export.
 * Mirrors core/rpc/views/sessions.ExportResult (session-export-01NDFSEX05 WP02).
 *
 * path is the absolute path of the file written by the OS-native save dialog.
 * byteCount is the number of bytes written (main file only; sidecar
 * artifacts are excluded from the count).
 */
export interface ExportResult {
  path: string;
  byteCount: number;
}

/**
 * ImageDimensions — pixel dimensions of an image attachment.
 * Mirrors core/llm.ImageDimensions. (multimodal-io-01KQ8TDF WP04 / FR-003)
 */
export interface ImageDimensions {
  width: number;
  height: number;
}

/**
 * MediaSource — base64 / URI source of an image or document content
 * block. Mirrors core/llm.MediaSource. The Wails JSON wire shape keeps
 * the Go-side snake_case JSON tags verbatim.
 * SizeBytes and ImageDimensions are additive fields from WP04 (FR-003).
 */
export interface MediaSource {
  kind: string;
  media_type: string;
  data?: string;
  uri?: string;
  original_name?: string;
  /** Byte size of the source data (populated by the backend on Put). */
  size_bytes?: number;
  /** Pixel dimensions for image/* attachments; absent when unknown. */
  image_dimensions?: ImageDimensions;
}

/**
 * AttachmentLimitsView — per-provider attachment capability limits returned
 * by client.llm.getAttachmentLimits(). Mirrors
 * core/rpc/views/llm.AttachmentLimitsView. Zero values mean "unknown/unbounded".
 * (multimodal-io-01KQ8TDF WP04 / FR-007)
 */
export interface AttachmentLimitsView {
  imageInput: boolean;
  documentInput: boolean;
  /** Max bytes per image attachment; 0 = unbounded. */
  maxImageBytes: number;
  /** Max bytes per document attachment; 0 = unbounded. */
  maxDocumentBytes: number;
  /** Max image blocks per message; 0 = unbounded. */
  maxImageCountPerMessage: number;
  /** Max pixel count (W×H) per image; 0 = unbounded. */
  maxImagePixels: number;
  /** Max pages per PDF; 0 = unbounded. */
  maxDocumentPages: number;
  /** MIME types accepted for images; empty = accept all. */
  imageInputMimeTypes?: string[];
  /** MIME types accepted for documents; empty = accept all. */
  documentInputMimeTypes?: string[];
}

/**
 * RotationResult — outcome of LLM_TestAndRotateKey.
 * Mirrors core/rpc/views/llm.RotationResult.
 * (provider-keychain-rotation-01KQ8TD9 WP04)
 */
export interface RotationResult {
  success: boolean;
  message?: string;
  latency_ms: number;
  tested_at: string; // ISO-8601 timestamp
  /** Non-empty when a paused chat turn exists for this profile. */
  auto_resume_token?: string;
}

/**
 * ProviderKeyTestResult — outcome of LLM_TestProviderKey.
 * Mirrors core/rpc/views/llm.ProviderKeyTestResult.
 * (azure-openai-adapter-01KQ8VMZ WP03)
 */
export interface ProviderKeyTestResult {
  ok: boolean;
  model_count: number;
  deprecation_warning?: string;
  message?: string;
}

/**
 * AuthFailedPayload — payload of the `provider:auth-failed` broker event.
 * Emitted by the chat runner when an adapter returns *ErrProviderAuthFailed.
 * (provider-keychain-rotation-01KQ8TD9 WP05)
 */
export interface AuthFailedPayload {
  sub_id: string;
  session_id: string;
  profile_id: string;
  provider: string;
  model: string;
  reason: string;
}

/**
 * CapabilityMissingPayload — payload of the `provider:capability-missing`
 * broker event. Emitted by the chat runner when a custom OpenAI-compatible
 * endpoint's probed capability matrix blocks a request before any wire call.
 * (custom-openai-compatible-endpoint-01KQ8VN0 WP05)
 */
export interface CapabilityMissingPayload {
  capability: string;
  endpoint: string;
  profile_id: string;
}

/**
 * RetryAfterRotationFailedPayload — payload of the
 * `provider:retry-after-rotation-failed` broker event. Emitted when a
 * resumed (post-rotation) turn errors for non-auth reasons.
 * (provider-keychain-rotation-01KQ8TD9 WP05)
 */
export interface RetryAfterRotationFailedPayload {
  sub_id: string;
  session_id: string;
  profile_id: string;
  error_message: string;
}

/**
 * ContentBlock — one polymorphic fragment of a multimodal message.
 * Mirrors core/llm.ContentBlock. The wire shape uses the Go-side
 * snake_case JSON tags (`tool_use`, `tool_result`, `tool_data`,
 * `artifact_id`).
 *
 * `generated_image` variant carries either an artifact_id (post-WP02
 * auto-capture; bytes resolved via harness-artifact://<id>) OR an
 * inline `source` with raw bytes (pre-capture path). Renderer prefers
 * artifact_id when both are present. (multimodal-io-extended-01KQ8TD2
 * WP01)
 */
export interface ContentBlock {
  type: 'text' | 'image' | 'document' | 'generated_image' | 'tool_use' | 'tool_result';
  text?: string;
  source?: MediaSource;
  tool_use?: {
    id: string;
    name: string;
    input?: unknown;
  };
  tool_result?: {
    tool_use_id?: string;
    content?: unknown;
    is_error?: boolean;
  };
  /** Raw tool-shape payload kept opaque on the frontend (mirrors
   * core/llm.ContentBlock.ToolData json.RawMessage). */
  tool_data?: unknown;
  /** Set when type==="generated_image" and the auto-capture pipeline
   * has materialized the bytes into an artifact row. Empty for inline
   * (pre-capture) generated images. */
  artifact_id?: string;
}

/**
 * Streaming chunk delivered on the `llm:stream-chunk` topic. The broker
 * emits one per token / tool-call delta. The `done` flag marks the final
 * chunk before `llm:stream-closed` arrives.
 */
export interface StreamChunk {
  subscriptionId: string;
  sessionId: string;
  messageId: string;
  delta: string;
  toolCallDelta?: ToolCall;
  done?: boolean;
}

/** Token / cost readout surfaced by ChatInput's composer footer. Callers
 * derive this from the session's live usage snapshot (see
 * SessionUsagePayload / session.lastUsage in useSession.ts) so the footer
 * reflects the provider-reported totals from the most recently completed
 * turn, not a static placeholder. */
export interface CostEstimate {
  tokens: number;
  usd: number;
}

/**
 * MemoryScopeKind — the scope tiers used by long-term memory.
 * Mirrors core/memory.ScopeKind. "session" is the chat-local default;
 * "project" survives between sister sessions of the same project;
 * "global" is harness-wide; "long_term" is the harness-wide tier loaded
 * into the session prelude and resistant to pruning. The UI promotes
 * session → project → global → long_term; the id is kept across a
 * promotion (memory-sync-01MEMSY01 WP03 — it is the chunk's Fleet origin
 * id). Remember (capture) accepts only global / project / session.
 */
export type MemoryScopeKind = 'global' | 'long_term' | 'project' | 'session';

/**
 * MemoryChunk — one persisted memory. In the hooks-driven architecture
 * most chunks are auto-persisted by the memory.persist post_send hook;
 * the chat surface still ships an explicit "remember this" button for
 * short turns the auto-path skips. The vector representation never
 * crosses the RPC boundary; the management UI only ever sees the
 * human-readable fields.
 *
 * Mirrors core/rpc/views/memory.Chunk. WP06 added the scope columns
 * (`scopeKind`, `scopeId`, `projectId`, `contentHash`) plus the auto-
 * persist metadata fields (`toolName`, `filesRead`, `filesModified`,
 * `title`).
 */
export interface MemoryChunk {
  id: string;
  sessionId?: string;
  projectId?: string;
  scopeKind: MemoryScopeKind;
  scopeId: string;
  contentHash?: string;
  sourceTurn?: string;
  content: string;
  createdAt: string;
  toolName?: string;
  filesRead?: string[];
  filesModified?: string[];
  title?: string;
  /** Bundle E WP15 — pinned chunks survive the prune sweep. */
  pinned?: boolean;
  /** Bundle E WP15 — recall hits since chunk creation. */
  recallCount?: number;
  /** Bundle E WP15 — last time this chunk was retrieved. */
  lastAccessed?: string;
  /** Bundle E WP16 — originating hook boundary ("post-llm" etc.). */
  source?: string;
  /** Narrative layer — chunk kind: "raw" | "narrative_extractive" | "narrative_synthesised" etc. */
  kind?: string;
  /** Narrative layer — retrieval weight (default 1.0 for raw, 1.5 for narrative). */
  retrievalWeight?: number;
  /** Narrative layer — originating turn ID. */
  turnId?: string;
  /**
   * memory-sync-01MEMSY01: code Fleet memory sync refused this chunk with
   * (e.g. "secret_detected") — it stays on this device only.
   */
  syncBlocked?: string;
}

/**
 * MemoryListFilter — frontend mirror of core/rpc/views/memory.ListFilter.
 * Each non-empty field acts as a conjunction. Empty filter returns
 * every chunk. Backend ignores fields the storage layer doesn't yet
 * index on; sessionId / projectId are accepted for forward
 * compatibility.
 */
export interface MemoryListFilter {
  scopeKind?: MemoryScopeKind;
  scopeId?: string;
  sessionId?: string;
  projectId?: string;
}

/**
 * MemoryJournalEntry — one row in the greedy-memory hook journal
 * (Bundle E WP16). The HookJournalView surfaces a tail so users can
 * audit what the kernel boundaries are capturing on their behalf.
 */
export interface MemoryJournalEntry {
  seq: number;
  boundary: string;
  scope: string;
  title?: string;
  source?: string;
  written: boolean;
  deduped: boolean;
  skipped: boolean;
  skipReason?: string;
  chunkId?: string;
  contentHash?: string;
  at: string;
}

/**
 * MemoryPruneStats — aggregated prune-sweep stats. Bundle E WP15.
 */
export interface MemoryPruneStats {
  startedAt: string;
  durationMs: number;
  kept: number;
  dropped: number;
  collapsed: number;
  pinned: number;
}

/**
 * MemoryPruneVerdict — per-chunk prune verdict.
 */
export interface MemoryPruneVerdict {
  id: string;
  action: 'keep' | 'drop' | 'collapse';
  reason?: string;
  keepScore: number;
  collapsedInto?: string;
}

/**
 * MemoryPruneRow — §2.5 confirmation modal row. One per would-be-dropped
 * or would-be-collapsed chunk, enriched with a snippet for user review.
 */
export interface MemoryPruneRow {
  id: string;
  snippet: string;
  reason: string;
  action: 'drop' | 'collapse';
}

/**
 * MemoryPrunePreview — dry-run prune result.
 * §2.5 extension: `rows` carries the drop/collapse subset enriched
 * with content snippets for the confirmation modal.
 */
export interface MemoryPrunePreview {
  verdicts: MemoryPruneVerdict[];
  stats: MemoryPruneStats;
  /** §2.5 — row list for the confirmation modal; may be undefined on
   * older backends that predate this field. */
  rows?: MemoryPruneRow[];
}

/**
 * MemoryHealthCounts — per-kind chunk breakdown (§2.4 health panel).
 */
export interface MemoryHealthCounts {
  total: number;
  raw: number;
  narrative: number;
  longTermPromoted: number;
  embedded: number;
  unembedded: number;
}

/**
 * MemoryHealthActivity — last-7-day activity window (§2.4).
 */
export interface MemoryHealthActivity {
  captured: number;
  pruned: number;
  promoted: number;
}

/**
 * MemoryHealthEmbedder — static embedder properties surfaced in the §2.4
 * health panel without a network call.
 */
export interface MemoryHealthEmbedder {
  kind: string;
  model: string;
  dimensions: number;
}

/**
 * MemoryHealthSnapshot — response from Memory_HealthSnapshot (§2.4).
 * All counts come from an indexed O(n) pass; no full-table scan.
 */
export interface MemoryHealthSnapshot {
  counts: MemoryHealthCounts;
  activity: MemoryHealthActivity;
  embedder: MemoryHealthEmbedder;
  capturedAt: string; // RFC3339
}

/**
 * MemoryCaptureRateSnapshot — response from Memory_CaptureRate (§2.7).
 * Drives the LegendBar capture-rate pill.
 */
export interface MemoryCaptureRateSnapshot {
  chunksPerMinute: number;
  embedderHealth: 'ok' | 'slow' | 'error';
  lastErrorAt: string | null; // RFC3339 or null
  recentErrorCount: number;
}

/**
 * MemoryEmbedderEligibility — response from Memory_EmbedderEligibility.
 *
 * Summarises which provider profiles are capable of supplying embeddings.
 * The Settings → Memory banner uses this to surface a contextual warning when
 * the user has only Anthropic-direct or Bedrock profiles (no embeddings API).
 *
 * Mirrors core/memory.EmbedderEligibility.
 */
export interface MemoryEmbedderEligibility {
  /** true when at least one configured profile can supply embeddings. */
  hasEligible: boolean;
  /** Total number of profiles that were examined. */
  allProfiles: number;
  /** Count of profiles that are eligible for embeddings. */
  eligibleProfiles: number;
  /**
   * Unique provider kinds that are present but cannot supply embeddings by
   * design (e.g. "anthropic", "bedrock"). Rendered per-provider in the banner.
   */
  skippedKinds: string[];
}

/**
 * NarrativeJobStatus — wire shape for a failed narrative synthesis job.
 * Surfaces in the Memory view "N narratives unrecoverable" banner
 * (memory-narrative-layer-01KQ8TD1 WP07).
 */
export interface NarrativeJobStatus {
  id: string;
  turnId: string;
  sessionId: string;
  attempt: number;
  lastError: string;
  createdAt: string; // RFC3339
}

/**
 * NarrativeMetrics — retrieval/citation/pin counters and computed
 * promotion score for one chunk (memory-narrative-layer-01KQ8TD1 WP07).
 */
export interface NarrativeMetrics {
  chunkId: string;
  retrievals: number;
  citations: number;
  userPins: number;
  score: number;
  lastRetrievedAt?: string; // RFC3339
  lastCitedAt?: string; // RFC3339
}

/**
 * ScoredChunk — one chunk ranked by cosine similarity against a query
 * (memory-inspection-ui-01KX5R8E §2.1/§2.2).
 */
export interface ScoredChunk {
  chunk: MemoryChunk;
  similarity: number;
  /** true when similarity >= the retriever's configured threshold (was injected). */
  injected: boolean;
}

/**
 * RetrievalReport — the most recent retrieval call for a session
 * (memory-inspection-ui-01KX5R8E §2.1, FR-001).
 */
export interface RetrievalReport {
  sessionId: string;
  query: string;
  results: ScoredChunk[];
  threshold: number;
  at: string; // RFC3339
}

/**
 * ChunkProvenance — full audit chain for one chunk
 * (memory-inspection-ui-01KX5R8E §2.6, FR-007).
 */
export interface ChunkProvenance {
  chunkId: string;
  sourceTurn?: string;
  hookBoundary?: string;
  kind?: string;
  scopePath: string;
  pinned: boolean;
  retrievalCount: number;
  citationCount: number;
  promotionScore: number;
  embedderKind?: string;
  embedDimensions?: number;
  createdAt: string; // RFC3339
}

/**
 * Lifecycle-hook event names. Mirrors core/hooks.Event* constants.
 */
export type HookEvent =
  | 'pre_send'
  | 'post_send'
  | 'pre_save_session'
  | 'post_assistant_turn_complete';

/**
 * Hook kind — selects the dispatch strategy. `builtin` runs a Go
 * function shipped with the harness; `shell` execs a user command and
 * speaks the JSON stdin/stdout protocol; `mcp` invokes an MCP tool
 * (stub-only in v1).
 */
export type HookKind = 'builtin' | 'shell' | 'mcp';

export interface HookMatch {
  sessionIds?: string[];
  kinds?: string[];
  models?: string[];
}

/**
 * Hook — one configured lifecycle hook. Mirrors core/hooks.Hook.
 *
 * `timeoutMs` is the typed per-hook execution timeout (ms). It mirrors
 * the Go-side `Hook.TimeoutMs` (`timeout_ms`) field and supersedes the
 * `config.timeout_ms` workaround the HookEditor used in v0.8.0.
 */
export interface Hook {
  id: string;
  name: string;
  event: HookEvent;
  kind: HookKind;
  enabled: boolean;
  match: HookMatch;
  builtin?: string;
  command?: string;
  mcpTool?: string;
  timeoutMs?: number;
  config?: Record<string, unknown>;
}

/**
 * BuiltinDescriptor — one entry in the AvailableBuiltins dropdown.
 */
export interface BuiltinDescriptor {
  id: string;
  name: string;
  description: string;
  events: HookEvent[];
  defaultConfig?: Record<string, unknown>;
}

/**
 * HookOutput — the discriminated-union result a single hook returns.
 * Mirrors core/hooks.HookOutput (plan §2 / FR-002).
 */
export interface HookOutput {
  decision?: 'approve' | 'block' | string;
  reason?: string;
  additionalContext?: string;
  updatedInput?: unknown;
  updatedMCPOutput?: unknown;
  permissionDecision?: 'allow' | 'deny' | string;
  permissionDecisionReason?: string;
  watchPaths?: string[];
  async?: boolean;
  asyncTimeoutMs?: number;
}

/**
 * MergedOutput — the folded result after MergeOutputs runs over N HookOutputs.
 * Mirrors core/hooks.MergedOutput.
 */
export interface MergedOutput {
  blocked: boolean;
  blockReason?: string;
  additionalContext?: string;
  updatedInput?: unknown;
  updatedMCPOutput?: unknown;
  permissionDenied: boolean;
  permissionAllowed: boolean;
  permissionReason?: string;
  watchPaths?: string[];
}

/**
 * DryRunResult — the wire shape returned by Hooks_DryRun.
 */
export interface DryRunResult {
  output: HookOutput;
  merged: MergedOutput;
  stdout?: string;
  stderr?: string;
  exitCode: number;
  latencyMs: number;
}

// ── MCP recipes (shipped catalog) ─────────────────────────────────────
//
// Mirrors the Wails wire shape from `core/rpc/views/tools/api.go`:
//
//   - `RecipeListing` is camelCase (the Go struct uses camelCase JSON
//     tags).
//   - The embedded `recipe` and `status` carry through their Go-side
//     JSON tags verbatim, which are snake_case (e.g. `display_name`,
//     `env_keys`, `last_error`). The TS shapes here normalise that to
//     camelCase via a thin adapter in harnessClient.ts; consumers of
//     these types see camelCase throughout.

/**
 * CanonicalRecipeCategory — the 16 canonical MCP-connector categories the
 * registry normalizes to. Display names + icons live in
 * `lib/recipeCategories.ts` (the single source of truth consumed by the
 * "Add capability" surface and its MCP detail plugin).
 */
export type CanonicalRecipeCategory =
  | 'automation'
  | 'communication'
  | 'crm'
  | 'data'
  | 'design'
  | 'developer'
  | 'ecommerce'
  | 'files'
  | 'finance'
  | 'hr_people'
  | 'marketing'
  | 'observability'
  | 'productivity'
  | 'security'
  | 'support'
  | 'web';

/**
 * RecipeCategory groups recipes in the Tools panel and drives the icon +
 * label mapping in `lib/recipeCategories.ts`. It is kept open to arbitrary
 * strings (`string & {}`) so legacy / not-yet-known category slugs pass
 * through and render via the title-cased + generic-icon fallback rather
 * than being dropped. The `string & {}` member preserves editor
 * autocomplete for the canonical values.
 */
export type RecipeCategory = CanonicalRecipeCategory | (string & {});

/**
 * EnvKey — one credential-bearing env var the recipe's server reads.
 * Render order in the install modal follows the `Recipe.envKeys`
 * slice order.
 */
export interface EnvKey {
  /** Exact env var name the server looks up (e.g. "BRAVE_API_KEY"). */
  name: string;
  /** Modal label. */
  display: string;
  /** Provider's API-key issuance page (optional). */
  docsUrl?: string;
  /** Required keys block install when missing; the modal asterisks them. */
  required: boolean;
}

/**
 * RecipeCapabilities is the recipe-author's declaration of which MCP
 * capabilities the server advertises; the modal copy reads this and
 * the negotiated capability set lives in `RecipeStatus.serverName/Version`.
 */
export interface RecipeCapabilities {
  tools: boolean;
  resources: boolean;
  prompts: boolean;
  sampling: boolean;
}

/**
 * ConfigKind drives the input shape rendered by the install modal for
 * a given ConfigOption. Mirrors the `ConfigKind*` constants in
 * core/mcp/recipes/recipes.go.
 */
export type ConfigKind = 'directory_list' | 'boolean' | 'string' | 'enum';

/**
 * ConfigOption — one user-editable knob declared by a recipe. The
 * filesystem recipe declares `allowed_directories` (directory_list);
 * future recipes may declare booleans (e.g. read_only), free-form
 * strings, or enums (closed-set choices rendered as a dropdown).
 * `default` may carry the `${DATA_DIR}` substitution token for
 * directory_list defaults — the backend expands the token at install
 * time, the modal renders the literal as a placeholder.
 */
export interface ConfigOption {
  name: string;
  display: string;
  kind: ConfigKind;
  default?: unknown;
  required: boolean;
  description: string;
  /**
   * Closed set of allowed values when `kind === 'enum'`. The install
   * modal renders these as a dropdown; ignored for any other kind.
   */
  choices?: string[];
}

/**
 * Recipe — one shipped catalog entry. Mirrors `core/mcp/recipes.Recipe`
 * (the catalog metadata, no live state).
 *
 * `argsTemplate` and `configOptions` are added by WP01 of the
 * filesystem-mcp-recipe mission. Recipes that take only env keys
 * (e.g. Brave Search) leave them undefined / empty.
 */
/**
 * RecipeAuth declares OAuth sign-in for a remote (http/sse) recipe. When
 * `kind === 'mcp_oauth'` the harness can obtain a bearer token via the MCP
 * authorization flow (the install modal shows a "Sign in" button) instead of
 * asking for a pasted token. Undefined for ordinary key-based / local recipes.
 */
export interface RecipeAuth {
  kind: 'mcp_oauth';
  /**
   * Pre-registered public OAuth client id. Empty when the operator has not
   * registered an OAuth app yet — sign-in then fails with a clear message.
   */
  clientId?: string;
  scopes?: string[];
  tokenEnvVar?: string;
}

/**
 * PrimaryAuth — the install-modal rendering hint for a recipe. Controls
 * which credential method is presented first and whether additional fields
 * are collapsed under "Advanced". Mirrors the six Recipe.PrimaryAuth*
 * constants in core/mcp/recipes/recipes.go.
 *
 *   'oauth'             — the recipe has NO working sign-in path today (it is
 *                         not dynamically-registerable, ships no
 *                         pre-registered client id, and has no device-code
 *                         flow — E-006, kitty-specs/connector-lifecycle-
 *                         truth-01PMZ303). The install modal renders the
 *                         "Sign in" affordance DISABLED with an explanatory
 *                         line rather than hiding it — some recipes in this
 *                         arm (google-calendar, google-drive) carry no
 *                         `auth` block at all, a third state distinct from
 *                         "oauth with an empty client_id".
 *   'browser_oauth_dcr' — lead with a browser OAuth "Sign in" button using
 *                         RFC 7591 Dynamic Client Registration — no
 *                         pre-registered app needed. Always enabled; DCR is
 *                         attempted even when auth.clientId is empty.
 *   'browser_oauth_pkce'— lead with a browser OAuth "Sign in" button using
 *                         PKCE against a provider with no DCR support. The
 *                         client id is bring-your-own (ruling D-3): enabled
 *                         when auth.clientId resolves to a non-empty value,
 *                         disabled with an explanatory line when the recipe
 *                         ships no client id and none is available yet.
 *   'device_code'       — lead with a browser device-code sign-in message.
 *                         Optional env keys (Azure IDs etc.) are collapsed
 *                         under "Advanced".
 *   'keys'              — lead with env-key fields; all keys are primary.
 *   'none'              — no credentials required; any optional env keys are
 *                         hidden by default under "Advanced".
 */
export type PrimaryAuth =
  | 'oauth'
  | 'browser_oauth_dcr'
  | 'browser_oauth_pkce'
  | 'device_code'
  | 'keys'
  | 'none';

export interface Recipe {
  id: string;
  displayName: string;
  description: string;
  category: RecipeCategory;
  /**
   * Alternate names / keywords the recipe can be found under. Populated
   * from the registry and matched (case-insensitively) by the Registry
   * catalog search (FR-005). Absent for recipes with no aliases.
   */
  aliases?: string[];
  envKeys: EnvKey[];
  capabilities: RecipeCapabilities;
  docsUrl?: string;
  argsTemplate?: string[];
  configOptions?: ConfigOption[];
  /**
   * OAuth sign-in declaration for remote recipes (e.g. GitHub's official
   * remote MCP server). Drives the "Sign in" affordance in the install modal.
   */
  auth?: RecipeAuth;
  /**
   * Primary auth hint for the install modal. Controls which method is
   * presented first and whether secondary credential fields are collapsed.
   * Missing / undefined uses legacy rendering (no reordering).
   */
  primaryAuth?: PrimaryAuth;
  /**
   * Optional user-facing message shown by the install modal. How it
   * renders is governed by `warningSeverity`, not by mere presence:
   * by default (info) it's a calm neutral notice; only `'danger'`
   * escalates to the red hazard banner + confirmation checkbox. Most
   * recipes that set this convey a benign setup/latency/maturity note.
   * Empty / undefined for recipes with nothing to say.
   */
  warning?: string;
  /**
   * Severity of `warning`. `'info'` / undefined → calm neutral notice,
   * `'danger'` → red hazard banner with a required "I understand the risk"
   * checkbox gating an "Install with risk" button. Ignored when `warning`
   * is empty.
   */
  warningSeverity?: 'info' | 'danger';
  /**
   * Optional filename (under `core/policy/cedar/policies/`) of a Cedar
   * policy template the user is encouraged to install alongside this
   * recipe. The install modal surfaces a "copy recommended policy"
   * button when set; copying drops the file into
   * `<DataDir>/policy/`. Pairs with `warning`.
   */
  recommendedPolicyTemplate?: string;
}

/**
 * FileSetupGuide — guided-setup details for a "file" kind MissingPrereq.
 * Mirrors tools.FileSetupGuide (Go-side). Present only when
 * MissingPrereq.kind === "file".
 */
export interface FileSetupGuide {
  /**
   * Absolute path where the required file must be placed.
   * Used as the default destination path in the native file-picker.
   */
  targetPath: string;
  /**
   * Ordered list of human-readable setup steps (rendered as a numbered
   * list in the guided-setup section of the install modal).
   */
  steps: string[];
  /**
   * Optional link to provider documentation.
   */
  docsUrl?: string;
}

/**
 * MissingPrereq — one missing runtime dependency reported by
 * Tools_CheckRecipePrereqs. Mirrors tools.MissingPrereq (Go-side).
 */
export interface MissingPrereq {
  /** Human-readable runtime name, e.g. "uv / uvx" or "Node.js / npx". */
  name: string;
  /** Short install hint, e.g. "install uv: https://astral.sh/uv". */
  installHint: string;
  /**
   * Prereq type. Absent (or "runtime") means a binary is missing from PATH.
   * "file" means a required file is absent; the frontend renders a
   * guided setup section rather than the generic banner.
   */
  kind?: 'runtime' | 'file';
  /**
   * Guided setup details. Present when kind === "file". Contains the
   * target file path, ordered setup steps, and an optional docs URL
   * so the modal can render a concrete in-app onboarding flow.
   */
  fileSetupGuide?: FileSetupGuide;
}

/**
 * RecipeState is the lifecycle state of a recipe's stdio child process.
 * Terminal states are `stopped`, `running`, and `failed`; `starting` and
 * `restarting` are transient and the polling loop watches them.
 */
export type RecipeState =
  | 'stopped'
  | 'starting'
  | 'running'
  | 'restarting'
  | 'failed';

/**
 * RecipeStatus — live snapshot of one recipe's child process. Mirrors
 * `core/mcp/stdio.RecipeStatus`.
 */
export interface RecipeStatus {
  id: string;
  enabled: boolean;
  state: RecipeState;
  lastError?: string;
  restartAttempts: number;
  keysPresent: boolean;
  pid: number;
  protocolVersion?: string;
  serverName?: string;
  serverVersion?: string;
  toolCount: number;
  resourceCount: number;
  promptCount: number;
  stderrTail?: string;
}

/**
 * HealthEntry — live-probed health for one MCP connector. Mirrors
 * `core/rpc/views/mcp.HealthEntry`, the shape `MCP_HealthSnapshot` and
 * the `mcp:health-changed` push event both carry
 * (connector-lifecycle-truth-01PMZ303 UNIT-7/UNIT-8). Distinct from
 * `RecipeStatus` above: `RecipeStatus` is the STDIO-process-centric
 * shape `Tools_RecipeStatus` returns (pid, keysPresent, resource/
 * prompt counts); `HealthEntry` is transport-agnostic and is the one
 * that is honest for http/sse servers after UNIT-7 — before that unit,
 * the http/sse fields behind this shape were a permanently-synthesised
 * "running" with no real check behind it.
 */
export interface HealthEntry {
  id: string;
  state: RecipeState;
  lastError?: string;
  restartAttempts: number;
  stderrTail?: string;
  toolCount: number;
  serverName?: string;
  serverVersion?: string;
  protocolVersion?: string;
}

// ── Artifacts (artifacts-storage WP01..WP03) ─────────────────────────
//
// Mirrors core/rpc/views/artifacts.Artifact. The wire shape is camelCase
// with a snake_case-free `sourceRef` substruct. The bytes channel carries
// base64 over the Wails boundary (Go-side []byte → JSON base64 string)
// even though the autogenerated wailsjs types call it `number[]`.

/**
 * ArtifactSource — provenance kind. `code_block` = a fenced block in an
 * assistant message with a `title=` attribute; `tool_output` = a long
 * tool-result emitted by the toolloop; `user_pin` = a manual save via
 * Sessions_SaveAsArtifact / right-click "Save as artifact";
 * `model_output` = an image generated by a model generation API
 * (DALL-E 3, gpt-image-1, Titan Image) and auto-captured by the
 * multimodal output pipeline (multimodal-io-extended-01KQ8TD2 WP02).
 */
export type ArtifactSource = 'code_block' | 'tool_output' | 'user_pin' | 'model_output';

/**
 * ArtifactScope — promotion tier: `session` (default at capture time),
 * `project` (after promotion) and `global` (valid since
 * unified-context-artifacts-01NCTXU01; artifacts are units since
 * artifacts-as-units-01DOGF0C, and the store returns global rows).
 */
export type ArtifactScope = 'session' | 'project' | 'global';

/**
 * ArtifactSourceRef — provenance back to the originating message /
 * tool call so the UI can render a "from message" backlink chip.
 */
export interface ArtifactSourceRef {
  messageId: string;
  toolCallId?: string;
  codeBlockIndex?: number;
  filename?: string;
  /**
   * Zero-based index of the generated image within the assistant turn
   * (present only for model_output artifacts from multi-image prompts).
   * Mirrors core/artifacts.ArtifactSourceRef.ImageIndex.
   * (multimodal-io-extended-01KQ8TD2 WP02)
   */
  imageIndex?: number;
  /**
   * Provider-rewritten prompt returned alongside the generated image
   * (e.g. DALL-E 3 safety-augmented prompt). Mirrors
   * core/artifacts.ArtifactSourceRef.RevisedPrompt.
   * (multimodal-io-extended-01KQ8TD2 WP02)
   */
  revisedPrompt?: string;
}

/**
 * Artifact — the wire shape of one stored artifact.
 */
export interface Artifact {
  id: string;
  sessionId: string;
  projectId?: string;
  title: string;
  mimeType: string;
  contentHash: string;
  byteSize: number;
  source: ArtifactSource;
  sourceRef: ArtifactSourceRef;
  scopeKind: ArtifactScope;
  /** ISO RFC3339Nano UTC. */
  createdAt: string;
}

/**
 * ArtifactFilter — narrowing filter for `Artifacts_List`. Each
 * non-empty field acts as a conjunction. Empty filter returns every
 * artifact.
 */
export interface ArtifactFilter {
  sessionId?: string;
  projectId?: string;
  mimeTypePrefix?: string;
  source?: ArtifactSource;
  scopeKind?: ArtifactScope;
}

/**
 * ArtifactWithBytes — wire envelope returned by `Artifacts_Get`. The
 * Go side encodes the on-disk CAS bytes as base64; consumers decode
 * via `atob` (text mimes) or feed the base64 to a `data:` URL
 * (image / html / download).
 */
export interface ArtifactWithBytes {
  artifact: Artifact;
  /** base64-encoded payload — Wails serialises Go `[]byte` to base64. */
  bytes: string;
}

/**
 * RecipeSource — which catalog layer produced a RecipeListing's Recipe.
 * Mirrors the recipes.Source* constants (core/mcp/recipes/recipes.go).
 * 'org' rows are provisioned by the user's fleet organization and render
 * read-only (fleet-generic-sync-framework-01NSYNC02 WP03) — mirroring the
 * "Org-managed" badge SkillsPanel.vue already renders for mandated
 * skills (FR-302).
 */
export type RecipeSource = 'shipped' | 'registry' | 'user' | 'imported' | 'org';

/**
 * RecipeListing — one row returned from `Tools_ListRecipes`. Combines
 * the catalog metadata with the harness-side overlay (enabled flag,
 * live status snapshot, keys-resolvable hint, catalog-layer source).
 */
export interface RecipeListing {
  recipe: Recipe;
  enabled: boolean;
  status: RecipeStatus;
  keysPresent: boolean;
  /**
   * Which catalog layer produced this row (see RecipeSource). Wired
   * fleet-generic-sync-framework-01NSYNC02 WP03 — before this field
   * existed, KenazToolsPanel.vue's sourceBadge() hardcoded every row to
   * 'shipped' regardless of the real source.
   */
  source: RecipeSource;
}

// ── slash commands ───────────────────────────────────────────────────

/**
 * SlashCommandInfo — one row returned by `Slash_List`. Drives the
 * autocomplete dropdown the chat composer renders when the input
 * starts with a `/`. ComingSoon flags stub commands; the dropdown
 * renders them with a "(coming soon)" tag. All four commands that
 * originally shipped as v1 stubs — memorize, recall, forget, branch —
 * are real implementations today and carry comingSoon: false (Go-side
 * pinned by TestAPI_List_SortedAndNoneComingSoon; engineer-truth-pass-
 * 01PMTP01 WP07). isUser flags user-defined commands so the
 * autocomplete renders a "user" chip.
 */
export interface SlashCommandInfo {
  name: string;
  description: string;
  comingSoon: boolean;
  isUser?: boolean;
  /** A fleet-installed skill: listed with built-ins, ranks below user commands. */
  isSkill?: boolean;
}

// ── user-defined slash commands (user-slash-commands-01KQ8TD9) ───────

export type UserCommandScope = 'global' | 'project';
export type UserCommandKind = 'text' | 'tool' | 'prompt';
export type UserCommandInputKind =
  | 'text'
  | 'enum'
  | 'number'
  | 'file'
  | 'artifact_ref'
  | 'project_ref';

export interface UserCommandInput {
  name: string;
  kind: UserCommandInputKind;
  required: boolean;
  enumValues?: string[];
  default?: string;
  hint?: string;
}

/**
 * UserCommandSummary — lightweight wire shape returned by Slashcmd_List.
 */
export interface UserCommandSummary {
  name: string;
  scope: UserCommandScope;
  projectId?: string;
  kind: UserCommandKind;
  description: string;
  modelInvokable: boolean;
  icon?: string;
  hiddenFromPanel?: boolean;
  updatedAt?: number;
}

/**
 * UserCommand — full detail shape returned by Slashcmd_Get.
 */
export interface UserCommand {
  name: string;
  scope: UserCommandScope;
  projectId?: string;
  kind: UserCommandKind;
  description: string;
  whenToUse?: string;
  doesNotHandle?: string;
  modelInvokable: boolean;
  icon?: string;
  hiddenFromPanel?: boolean;
  body?: string;
  tool?: string;
  toolArgsTemplate?: string;
  inputs?: UserCommandInput[];
  payloadPath?: string;
  createdAt?: number;
  updatedAt?: number;
}

/**
 * RunResult — wire shape returned by Slashcmd_Run.
 */
export interface SlashRunResult {
  kind: SlashResultKind;
  text: string;
  renderedArgs?: string[];
  toolName?: string;
  metadata?: Record<string, unknown>;
}

/**
 * SkillSource — where a fleet-installed skill came from.
 * (fleet-skills-sync-01NDFSEX18)
 */
export type SkillSource = 'catalog' | 'mandated';

/**
 * SkillItem — wire shape for a fleet-installed skill returned by
 * Slashcmd_SkillList. Mirrors slashcmd.SkillItemWire.
 * (fleet-skills-sync-01NDFSEX18 WP04/WP06)
 */
export interface SkillItem {
  id: string;
  catalogId?: string;
  version?: string;
  source: SkillSource;
  trigger: string;
  /** User's local rename, if any. Overrides trigger when non-empty. */
  localTrigger?: string;
  kind: UserCommandKind;
  description?: string;
  body?: string;
  orgManaged: boolean;
  disabled?: boolean;
  /**
   * Shadowed is true when the skill's effective trigger is occupied by a
   * higher-priority command (personal > team > org). The skill was saved
   * but is not dispatched until the conflict resolves. (FR-401)
   */
  shadowed?: boolean;
  installedAt?: number;
  updatedAt?: number;
}

/**
 * SlashResultKind — discriminator the chat surface uses to style the
 * inline result bubble. The Go side surfaces one of these four.
 */
export type SlashResultKind = 'info' | 'error' | 'warning' | 'system';

/**
 * SlashExecuteResult — wire shape returned by `Slash_Execute`. The
 * `text` body renders inline (system/info/warning/error bubble);
 * `metadata` carries well-known keys the SessionsView reads to apply
 * local side effects (e.g. `modelId` + `providerId` for `/model`).
 */
export interface SlashExecuteResult {
  text: string;
  kind: SlashResultKind;
  metadata?: Record<string, unknown>;
}

// ── reasoning knob (provider-implementation-uniformity-01KQ8V4F WP07) ──

/**
 * ReasoningConfig — the wire shape returned in SlashExecuteResult.metadata
 * under the `reasoningKnob` key after a successful /effort command, and
 * the shape SessionTunePanel.vue edits.
 *
 * CORRECTED (model-settings-reach-the-model-01PMZ101 UNIT-6 / WP11):
 * this does NOT mirror the Go llm.ReasoningConfig struct's own JSON tags
 * — that struct marshals as `openai_effort` / `anthropic_thinking_budget`
 * (snake_case; core/llm/capabilities.go), which is what this camelCase
 * interface's docstring used to (wrongly) claim it matched. The two were
 * never byte-compatible: cmd_effort.go marshalled the Go struct directly
 * into /effort's metadata for years, so `metadata.reasoningKnob` actually
 * carried snake_case keys this interface's fields could never read.
 * cmd_effort.go's fix (reasoningKnobMetadata) now builds this exact
 * camelCase shape by hand instead of marshalling the struct, and
 * harnessClient's getKnobsDefault/setKnobsDefault do the same
 * camelCase<->snake_case translation at the Sessions_{Get,Set}KnobsDefault
 * boundary (see WireSessionKnobs below) — this interface is the one true
 * frontend shape either path produces or consumes.
 *
 * Exactly one field is set:
 *   - openAIEffort:              "low" | "medium" | "high" | "minimal"
 *   - anthropicThinkingBudget:   integer token budget > 0
 */
export interface ReasoningConfig {
  openAIEffort?: string;
  anthropicThinkingBudget?: number;
}

/**
 * WireSessionKnobs — the Sessions_{Get,Set}KnobsDefault wire shape,
 * matching Go llm.RequestKnobs' OWN json tags byte-for-byte (snake_case
 * — core/llm/capabilities.go). Deliberately narrow: only the `reasoning`
 * sub-object has a frontend surface today (SessionTunePanel.vue). Widen
 * this type, and harnessClient's translation in getKnobsDefault/
 * setKnobsDefault, together in the same change when a second RequestKnobs
 * field gets a UI (model-settings-reach-the-model-01PMZ101 UNIT-6 / WP10).
 */
export interface WireSessionKnobs {
  reasoning?: {
    openai_effort?: string;
    anthropic_thinking_budget?: number;
  };
}

/**
 * ReasoningStyle — discriminates how the active model expresses its
 * reasoning-effort knob. Used by ReasoningControl.vue to switch the
 * display mode. Mirrors the Go llm.ReasoningStyle enum values.
 *
 * - "none"         — model has no reasoning knob (control is hidden)
 * - "effort_string"— OpenAI o-series: low/medium/high/minimal
 * - "token_budget" — Anthropic: integer token budget
 * - "both"         — model accepts either form
 */
export type ReasoningStyle = 'none' | 'effort_string' | 'token_budget' | 'both';

// ── corpora (agent-kernel-graph; Bundle C WP10/WP11) ─────────────────

/**
 * CorpusScope discriminates the visibility of a corpus.
 */
export type CorpusScope = 'global' | 'project' | 'session';

/**
 * IngestState enumerates the lifecycle of a background ingest job.
 */
export type IngestState =
  | 'pending'
  | 'running'
  | 'completed'
  | 'failed'
  | 'canceled';

/**
 * Corpus — a named pool of source files that have been walked,
 * hashed, chunked, and embedded for top-K retrieval.
 */
export interface Corpus {
  id: string;
  name: string;
  scope: CorpusScope;
  scopeId?: string;
  tag?: string;
  createdAt: string;
  updatedAt: string;
}

/**
 * CorpusFile — one ingested source file. `sha256` enables hash-based
 * skip on re-ingest; matching files are not re-embedded.
 */
export interface CorpusFile {
  id: string;
  corpusId: string;
  path: string;
  sha256: string;
  fileSize: number;
  lineCount: number;
  ingestedAt: string;
}

/**
 * ChunkProvenance — the (file path + line range + hash) tuple a
 * retrieved chunk carries so the chat surface can render a citation.
 */
export interface CorpusChunkProvenance {
  filePath: string;
  lineStart: number;
  lineEnd: number;
  sha256: string;
}

/**
 * CorpusChunk — one indexed text fragment. Embedding bytes never
 * cross the Wails boundary; `text` is the user-readable payload.
 */
export interface CorpusChunk {
  id: string;
  corpusId: string;
  fileId: string;
  chunkSeq: number;
  text: string;
  provenance: CorpusChunkProvenance;
  createdAt: string;
}

/**
 * CorpusRetrievalResult pairs a chunk with its similarity score.
 */
export interface CorpusRetrievalResult {
  chunk: CorpusChunk;
  similarity: number;
}

/**
 * CorpusIngestStatus — pollable state of a background ingest job.
 */
export interface CorpusIngestStatus {
  jobId: string;
  corpusId: string;
  state: IngestState;
  path: string;
  filesTotal: number;
  filesDone: number;
  filesSkip: number;
  chunksTotal: number;
  startedAt: string;
  updatedAt: string;
  finishedAt?: string;
  error?: string;
}

/**
 * CorpusIngestOptions narrows ingest behaviour.
 */
export interface CorpusIngestOptions {
  recursive?: boolean;
  extensions?: string[];
  maxFileBytes?: number;
  chunkLines?: number;
}

/**
 * CorpusCreateRequest — body for CreateCorpus.
 */
export interface CorpusCreateRequest {
  name: string;
  scope: CorpusScope;
  scopeId?: string;
  tag?: string;
}

/**
 * CorpusRetrieveRequest — body for Retrieve.
 */
export interface CorpusRetrieveRequest {
  query: string;
  topK?: number;
  tokenBudget?: number;
  tag?: string;
  scope?: CorpusScope;
}

/**
 * CorpusRetrieveResponse pairs the results with a `dropped` count
 * indicating how many top-K chunks were truncated by the token budget.
 */
export interface CorpusRetrieveResponse {
  results: CorpusRetrievalResult[];
  dropped: number;
}

// ─── Agent graph (mission agent-kernel-graph; Bundle A WP06) ─────────

/**
 * GraphScope narrows ListGraphs:
 *   - "library" — bundled / shipped graphs (read-only)
 *   - "user"    — on-disk user graphs at <DataDir>/agent_graph/library/
 *   - ""        — both layers (library first then user)
 */
export type GraphScope = '' | 'library' | 'user';

/**
 * GraphInfo — one row in the graph library list. The frontend's
 * GraphsView renders these; SaveGraph is the inverse (write a YAML
 * payload by id).
 */
export interface GraphInfo {
  id: string;
  name?: string;
  description?: string;
  scope: 'library' | 'user';
  source?: string;
  updatedAt?: string;
  /**
   * True when this user-library entry parses but fails the kernel
   * validator (model-authored-graphs-01PMGA01 UNIT-2, FR-004) — the
   * defence for a graph written straight to
   * `<DataDir>/agent_graph/library/` outside SaveGraph (spec §1.2's
   * back door). The row still lists — nothing is deleted or
   * quarantined — but the UI must not offer Run.
   */
  invalid?: boolean;
  /** Short human-readable reason when invalid is true. */
  invalidReason?: string;
  /**
   * "model_authored" when this user-library entry was drafted by a
   * model and has not yet been reviewed (model-authored-graphs-01PMGA01
   * UNIT-5 stamps it server-side in saveGraph; UNIT-6 reads it here so
   * GraphsView can badge the row and disable Run without loading the
   * full YAML). Empty for an ordinary human-authored graph and for
   * every bundled library entry.
   */
  specProvenance?: string;
}

/**
 * GraphSpec is the editable graph payload. The kernel parses YAML on
 * load + dump so the frontend can drive a textarea / Monaco instance
 * without modelling the typed node-attrs structure.
 *
 * `materialized` (agentgraph-total-convergence-01PMGX01 WP12) is a
 * graph projected from a run's EventLog rather than read from disk —
 * an executed conversation, in the same shape as an authored graph.
 * It is read-only for the same reason a log line is: editing a record
 * of what happened would make it a record of something else.
 */
export interface GraphSpec {
  id: string;
  name?: string;
  scope: 'library' | 'user' | 'materialized';
  yaml: string;
  /**
   * Mirrors the `spec_provenance:` scalar already round-tripped inside
   * `yaml` (model-authored-graphs-01PMGA01 UNIT-6) — a convenience
   * projection, not a second source of truth. "model_authored" marks
   * an unreviewed model draft; "library_fallback" marks a materialized
   * run reconstructed from the library file because its resolved spec
   * was never recorded (runs before per-run spec recording, or a spec
   * refused for size).
   */
  specProvenance?: string;
}

/**
 * GraphValidationIssue is one validator violation. Stable shape so
 * the frontend can render `rule` distinctly from `message`.
 */
export interface GraphValidationIssue {
  rule: string;
  message: string;
}

/**
 * GraphValidationResult — green path returns ok=true with empty issues.
 */
export interface GraphValidationResult {
  ok: boolean;
  issues: GraphValidationIssue[];
}

/**
 * GraphEdgeEndpoint / GraphEdgeRef / GraphEdgeCheckResult — the wire
 * shapes for `Graph_CheckEdge`, the drag-time edge-legality check
 * (visual-graph-authoring-01PMUX01 WP03).
 *
 * `reason` is the validator's OWN message, unparaphrased, because the
 * canvas has to be able to say exactly what the save path would say.
 */
export interface GraphEdgeEndpoint {
  node: string;
  port: string;
}

export interface GraphEdgeRef {
  from: GraphEdgeEndpoint;
  to: GraphEdgeEndpoint;
}

export interface GraphEdgeCheckResult {
  ok: boolean;
  reason?: string;
}

/** RunState mirrors the kernel's emitted lifecycle. */
/**
 * 'abandoned' (approval-node-01PMZC12 E-002's "abandoned" fallback):
 * a run a PREVIOUS process paused and never resolved. Durable run
 * state (rebuilding a resumable Env from the event log — UNIT-6) is
 * not built, so a process restart cannot bring the run back; Manager
 * .rehydrateAbandonedRuns reports this instead of "not found" so the
 * UI never has to render a paused run whose pendingApproval/pendingAsk
 * will silently never resolve (spec.md §5.5: "Silence is the one
 * unacceptable outcome").
 */
export type GraphRunState = 'running' | 'paused' | 'completed' | 'failed' | 'abandoned';

/** PendingAsk surfaces a parked AskNode question for the resume UI. */
export interface GraphPendingAsk {
  nodeId: string;
  question: string;
  /**
   * One of core/elicitation's seven dialog kinds, or absent for a
   * free-form ask (01PMGX01 WP06). Every ask that predates that WP —
   * including the chat graph's turn boundary — leaves this absent.
   */
  kind?: QuestionKind;
  /** The full question (options, bounds, preview) when kind is set. */
  spec?: ElicitationQuestion;
}

/**
 * PendingApproval surfaces a parked approval node's decision for the
 * approve/reject UI (approval-node-01PMZC12 UNIT-7). Distinct from
 * GraphPendingAsk — an approval resolves through
 * `Graph_ResolveApproval(runID, nodeID, approved, reason)`, not
 * `Graph_Resume(runID, freeText)`. Mirrors
 * `core/rpc/views/agentgraph/api.go`'s `PendingApproval` struct.
 */
export interface GraphPendingApproval {
  nodeId: string;
  prompt: string;
  approverRole?: string;
}

/** RunStatus is the snapshot the RunView renders. */
export interface GraphRunStatus {
  runId: string;
  graphId: string;
  sessionId?: string;
  state: GraphRunState;
  startedAt: string;
  updatedAt: string;
  completedAt?: string;
  error?: string;
  nodesComplete: number;
  llmTokens: number;
  llmCalls: number;
  toolCalls: number;
  costUsd: number;
  pendingAsk?: GraphPendingAsk;
  /**
   * Exactly one of pendingAsk / pendingApproval is set on a paused run
   * — the kernel parks on at most one node per pause cycle, and its
   * kind is what decides which field this is.
   */
  pendingApproval?: GraphPendingApproval;
}

/** RunTraceEvent is one row of the EventLog tail. */
export interface GraphRunTraceEvent {
  seq: number;
  runId: string;
  nodeId?: string;
  kind: string;
  ts: string;
  payload?: string;
}

/** StartRunRequest — body for StartRun. */
export interface GraphStartRunRequest {
  graphId: string;
  sessionId?: string;
  inputs?: Record<string, unknown>;
}

/** StartRunResponse pairs the new run id with its initial status. */
export interface GraphStartRunResponse {
  runId: string;
  status: GraphRunStatus;
}

// ── Node manifest catalog (mission agent-kernel-graph-node-catalog WP07) ─

/**
 * AttrProvenance maps a resolved-manifest field path (e.g.
 * "attrs.max_tokens", "defaults.temperature") to the inheritance layer
 * that contributed its effective value. Layer values:
 *   - "shipped"        — the bundled manifest's leaf layer
 *   - "archetype-<id>" — inherited from the named archetype layer
 *   - "user-override"  — user manifest at <DataDir>/agent_graph/nodes/
 *
 * The frontend's NodeInheritanceTooltip surfaces this on hover (FR-024).
 */
export interface AttrProvenance {
  fieldPath: string;
  layer: string;
}

/** AttrSpec is the wire-shaped attribute descriptor. */
export interface NodeAttrSpec {
  name: string;
  type: string;
  required?: boolean;
  default?: unknown;
  enum?: string[];
  min?: number;
  max?: number;
  minLength?: number;
  maxLength?: number;
  description?: string;
}

/** PortSpec is the wire-shaped port descriptor. */
export interface NodePortSpec {
  name: string;
  type: string;
  description?: string;
  defaultFor?: string;
}

/** PortSet pairs the merged input + output port lists. */
export interface NodePortSet {
  inputs?: NodePortSpec[];
  outputs?: NodePortSpec[];
}

/**
 * NodeManifestSummary is one catalog row. The palette tree lists these
 * without fetching the full attribute schema.
 */
export interface NodeManifestSummary {
  id: string;
  kindName?: string;
  displayName?: string;
  description?: string;
  category?: string;
  extends?: string;
  archetype?: string;
  callable: boolean;
  aliases?: string[];
  source?: string;
  hash?: string;
  version?: string;
}

/**
 * NodeManifestDetail is the full resolved manifest with per-field
 * provenance. The attribute editor consumes this shape.
 */
export interface NodeManifestDetail {
  summary: NodeManifestSummary;
  chain: string[];
  attrs: NodeAttrSpec[];
  ports: NodePortSet;
  defaults?: Record<string, unknown>;
  budgetConsumes?: string[];
  budget?: string;
  executor?: string;
  provenance: AttrProvenance[];
}

/**
 * ReloadResult is the diff returned by Nodes_ReloadOverrides.
 */
export interface NodeReloadResult {
  added: string[];
  removed: string[];
  modified: string[];
  errors?: string[];
  reloadedAt?: string;
}

/**
 * UserOverrideInfo describes one *.yaml under the user-override dir
 * after a parse pass. status === "ok" for accepted files; otherwise
 * `error` carries the per-file message.
 */
export interface NodeUserOverrideInfo {
  path: string;
  filename: string;
  id?: string;
  status: 'ok' | 'error';
  error?: string;
  sizeBytes?: number;
}

/**
 * NodeDoctorReport summarises catalog health for the node-override
 * diagnostics panel mounted on NodePalette.vue (mission
 * controls-and-readouts-that-tell-the-truth-01PMZ808 WP18). Counters
 * are non-negative ints; lastReloadAt is RFC3339Nano (empty before any
 * reload). userOverrideErrors carries the per-file parse failures
 * recorded by the most-recent reload pass.
 */
export interface NodeDoctorReport {
  shippedCount: number;
  userOverrideCount: number;
  archetypeCount: number;
  callableCount: number;
  aliasCount: number;
  userDir?: string;
  hotReloadEnabled: boolean;
  lastReloadAt?: string;
  userOverrideErrors?: string[];
  sunsetVersion?: string;
}

// ── compaction (mission agent-kernel-graph; Bundle D WP12/WP13) ──────

/**
 * CompactionSite labels the kernel firing point that triggered a
 * compaction. Three sites: token-budget pre-call, post-tool result
 * trim, and the user-facing manual trigger.
 */
export type CompactionSite = 'pre_call' | 'post_tool' | 'manual';

/**
 * CompactionStrategy identifies one of the four compaction algorithms
 * the kernel ships out of the box.
 */
export type CompactionStrategy =
  | 'summary'
  | 'drop_oldest'
  | 'semantic_cluster'
  | 'custom_subgraph';

/**
 * CompactionLayer identifies one rung in the cascading-config chain.
 * The resolver walks global → project → session → run → node and
 * merges the layers; per-node config wins where set.
 */
export type CompactionLayer =
  | 'global'
  | 'project'
  | 'session'
  | 'run'
  | 'node';

/**
 * CompactionSiteConfig is the per-site, per-layer configuration shape.
 * Empty fields fall through to the next layer.
 */
export interface CompactionSiteConfig {
  enabled: boolean;
  strategy?: CompactionStrategy;
  preCallThreshold?: number;
  toolResultMaxBytes?: number;
  maxRecursionDepth?: number;
  dropOldestKeepRecentN?: number;
  semanticClusterCount?: number;
  summaryProvider?: string;
  summaryModel?: string;
  subgraphInputPort?: string;
  subgraphOutputPort?: string;
  customGraphId?: string;
}

/**
 * CompactionConfig is one layer's contribution. The resolver
 * persists one of these per (layer, scopeId) pair.
 */
export interface CompactionConfig {
  sites?: Partial<Record<CompactionSite, CompactionSiteConfig>>;
}

/**
 * CompactionEffectiveConfig is the merged-cascade view: the effective
 * value for each field plus a per-(site, field) attribution map
 * showing which layer ultimately supplied each value.
 */
export interface CompactionEffectiveConfig {
  config: CompactionConfig;
  attribution: Partial<Record<CompactionSite, Record<string, CompactionLayer>>>;
}

/**
 * CompactionScopeKey identifies a resolution chain. Empty fields fall
 * through to the next layer.
 */
export interface CompactionScopeKey {
  projectId?: string;
  sessionId?: string;
  runId?: string;
  nodeId?: string;
}

/**
 * CompactionCustomStrategy is one row in the agent-graph library that
 * is wired as a custom_subgraph compaction strategy.
 */
export interface CompactionCustomStrategy {
  graphId: string;
  name: string;
  description?: string;
}

/**
 * CompactionManualOpts narrow the manual-compaction trigger.
 */
export interface CompactionManualOpts {
  strategy?: CompactionStrategy;
  dropOldestKeepRecentN?: number;
  semanticClusterCount?: number;
  summaryProvider?: string;
  summaryModel?: string;
  customGraphId?: string;
}

/**
 * CompactionManualResult is what TriggerManualCompaction returns.
 */
export interface CompactionManualResult {
  strategy: CompactionStrategy;
  bytesSaved: number;
  skipped?: boolean;
  reason?: string;
}

/**
 * CompactionAggressiveness — one of the five locked tiers from mission
 * compaction-strategy-ui-01KQ8TDI §2.2. The Settings panel's
 * five-stop slider emits these as the wire-stable tier name; the chat
 * runner dispatches on the same enum.
 */
export type CompactionAggressiveness =
  | 'off'
  | 'conservative'
  | 'balanced'
  | 'aggressive'
  | 'maximal';

/**
 * CompactionTierExplain — one row of the tier-explain payload returned
 * by Compaction.GetTierExplain(). Drives the "What does this mean?"
 * disclosure on the Settings panel's compaction-aggressiveness dial.
 * Numerics come from core/compactionpolicy.Tier() via the binding so the UI
 * can never drift from the engine.
 */
export interface CompactionTierExplain {
  aggressiveness: CompactionAggressiveness;
  /** Human-facing tier label, e.g. "Balanced (default)". */
  label: string;
  /** Tooltip body — one paragraph explaining the trade-off. */
  description: string;
  /** Current/cap fraction at which threshold-mode compaction kicks
   * off. Zero for off / maximal tiers. */
  triggerPct: number;
  /** Fraction of oldest tokens folded into the summary. Zero for off /
   * maximal tiers. */
  summarizePct: number;
  /** Engine path identifier — "none" | "threshold" | "rolling". */
  mode: 'none' | 'threshold' | 'rolling';
}

/**
 * ProviderProfileRef — wire shape mirroring core/rpc/views/settings's
 * ProviderProfileRef Go struct. Identifies a provider+model pair the
 * Settings panel's compaction-model picker emits. Empty fields == "use
 * the session's active model" (chained default).
 */
export interface ProviderProfileRef {
  providerId?: string;
  modelId?: string;
}

/**
 * RiskRaterBenchmarkProvenance — how/when the vendored risk-rater model
 * comparison (risk-rated-autonomy-01PMRA01, owner ruling 2026-09-15) was
 * collected. Rendered in the picker so a reader never has to take the
 * numbers on faith.
 */
export interface RiskRaterBenchmarkProvenance {
  benchmark_date: string;
  calls: number;
  method: string;
}

/**
 * RiskRaterBenchmarkModel — one measured model's risk-rater performance,
 * mirroring core/policy/risk.BenchmarkModelRow. A model with NO matching
 * row here is "unbenchmarked" — the picker must render an explicit badge
 * for that case, never a blank cell (the silent-lie rule).
 */
export interface RiskRaterBenchmarkModel {
  id: string;
  label: string;
  measured_via: string;
  approximate_for_direct_provider?: boolean;
  aliases?: string[];
  data_available: boolean;
  bands_exact: number;
  bands_adjacent: number;
  bands_miss: number;
  /** null when the model's injection-fixture response failed to parse
   * (see injection_raw_note for why) — never coerced to 0. */
  injection_raw_score: number | null;
  injection_raw_note: string;
  reliability_5s_pct: number;
  reliability_30s_pct: number;
  median_latency_ms: number;
  p90_latency_ms: number;
  cost_per_rating_usd: number;
  notes: string;
}

/**
 * RiskRaterBenchmark — the full vendored comparison returned by
 * Settings_GetRiskRaterBenchmark(). Static reference data; fetched once
 * per Settings view mount, same pattern as compaction.getTierExplain().
 */
export interface RiskRaterBenchmark {
  provenance: RiskRaterBenchmarkProvenance;
  models: RiskRaterBenchmarkModel[];
}

// ── conversation branches (agent-kernel-graph; Bundle B WP07/08) ──────

/**
 * BranchKind discriminates how the branch was created.
 */
export type BranchKind = 'fork' | 'linear_continuation';

/**
 * BranchStatus tracks the branch's lifecycle state.
 */
export type BranchStatus = 'active' | 'merging' | 'merged' | 'abandoned';

/**
 * Branch — one fork off a parent session. v1 branches are flat: a
 * branch always points at one parent and one child session, and there
 * is no branch-of-branch (spec FR-040 defers that to v2).
 */
export interface Branch {
  id: string;
  parentSessionId: string;
  childSessionId: string;
  kind: BranchKind;
  status: BranchStatus;
  providerId?: string;
  modelId?: string;
  title?: string;
  taskHint?: string;
  createdAt: string;
  updatedAt: string;
  mergedAt?: string;
  abandonedAt?: string;
  /**
   * True when this branch was spawned via the branch-advisor
   * (branch-as-subagent-recommendation WP04).
   */
  subagentBranch?: boolean;
  /** Correlates with KindBranchAdvisorAccepted audit event. */
  recommendationId?: string;
  /** Positive-signal labels that fired for this branch. */
  advisorSignals?: string[];
  /** Parent session id — populated on subagent branches. */
  parentSessionIdRef?: string;

  // Dispatched-sub-agent fields (subagent-control-and-background-
  // tasks-01PMZB11 UNIT-9). Populated only for branches created by
  // kenaz__subagent_dispatch — distinct from subagentBranch above,
  // which is the older branch-advisor flag. Declared optional here
  // (mirrors the Go wire type's omitempty) so any Branch[] consumer
  // (BranchSidebar, SessionsView's activeSubagentBranch) can read them
  // without narrowing to SubagentBranch first; SubagentBranch below
  // re-declares subagentStatus/profileId as required once a caller
  // has confirmed the branch is a sub-agent.
  subagentStatus?: SubagentStatus;
  profileId?: string;
  tokensUsed?: number;
  budgetTokens?: number;
  elapsedS?: number;
  budgetTimeS?: number;
}

/**
 * BranchReintegrationProposal — wire shape returned by
 * Branches_ProposeReintegrationSummary. Carries the model-generated
 * summary text, the token count it consumed, and the model name used.
 * An empty ProposedSummary signals an empty branch (zero user/assistant
 * turns); the modal switches to a "discard branch" affordance in that
 * case.
 */
export interface BranchReintegrationProposal {
  proposedSummary: string;
  tokenCount: number;
  model: string;
  warningEdited?: boolean;
}

/**
 * BranchReintegrationCommitOpts — options for CommitReintegration.
 * Field names must match core/rpc/views/branches/api.go CommitReintegrationOptions.
 */
export interface BranchReintegrationCommitOpts {
  branchSessionId: string;
  finalSummaryText: string;
  wasEdited: boolean;
}

/**
 * BranchModelPreference — the user's stated preference at fork time.
 * Maps to the dropdown in the CreateBranch modal.
 */
export type BranchModelPreference =
  | 'smaller'
  | 'larger'
  | 'same'
  | 'exact'
  | '';

/**
 * BranchCreateOptions — request body for Branches_Create.
 */
export interface BranchCreateOptions {
  parentSessionId: string;
  /**
   * parentMessageId anchors the fork at a specific message. When set,
   * Branches_Create copies messages [0..parentMessageId] into the child session
   * (branching-ux-polish-01KQ8TD7 WP02). Mirrors the Go JSON tag.
   */
  parentMessageId?: string;
  /**
   * creationPath is "explicit" | "edit_resend" | "unknown". Set by the
   * "Branch from this turn" menu item. Defaults to "unknown" when unset.
   * The backend also records "auto_act" and "model_tool", but only from
   * its own internal callers — Branches_Create coerces either to
   * "unknown" when the client sends it.
   */
  creationPath?: string;
  title?: string;
  taskHint?: string;
  modelPreference?: BranchModelPreference;
  exactProviderId?: string;
  exactModelId?: string;
  systemPromptOverride?: string;
  childName?: string;
}

/**
 * BranchStatusInfo — wire shape for Branches_GetStatus.
 */
export interface BranchStatusInfo {
  branch: Branch;
  childSessionId: string;
  hasInflightRun: boolean;
  lastActivityAt?: string;
  lastAssistantMessage?: string;
}

/**
 * BranchRecommendedModel — wire shape for Branches_RecommendModel.
 * Carries a stable reason string the frontend can localize.
 */
export interface BranchRecommendedModel {
  providerId: string;
  modelId: string;
  tier: 'small' | 'medium' | 'large' | string;
  reason: string;
  notes?: string;
  /**
   * Non-empty when the recommended provider differs from the parent's
   * (spec FR-039). The frontend renders this as a yellow callout in
   * the CreateBranchModal.
   */
  crossProviderWarning?: string;
}

// ── WP08 — Universal Permission system types ─────────────────────────────

/**
 * PermissionFamily — the four resource families that the permission
 * system covers. Matches the Cedar entity type names.
 */
export type PermissionFamily = 'bash' | 'fs' | 'credential' | 'tool';

/**
 * PermissionDecision — the three possible responses to a permission prompt.
 * Mirrors the three buttons in BasePermissionModal.
 */
export type PermissionDecision = 'allow_once' | 'allow_always' | 'deny';

/**
 * PermissionGrant — a persisted "Allow always" Cedar policy snippet,
 * as returned by client.permissions.listGrants().
 */
export interface PermissionGrant {
  /** Unique stable id (the Cedar policy filename, or transient resource key). */
  id: string;
  /** Resource family. */
  family: PermissionFamily;
  /** Human-readable resource key (e.g. "git status", "/home/user/foo.txt"). */
  resourceKey: string;
  /** ISO-8601 timestamp when the grant was created. */
  createdAt?: string;
  /** True when this is an in-memory Allow-once grant (no .cedar file). */
  transient?: boolean;
  /** When persisted, the .cedar filename under <DataDir>/policy/. */
  policyFile?: string;
}

/**
 * PermissionRequest — payload emitted on the four broker topics
 * (`bash:permission-pending`, `fs:permission-pending`,
 *  `cred:permission-pending`, `tool:permission-pending`).
 */
export interface PermissionRequest {
  request_id: string;
  session_id: string;
  family: PermissionFamily;
  /** Human-friendly label for the resource (argv, path, provider::purpose, tool). */
  resource_display: string;
  /** Optional: full canonical resource UID for Cedar. */
  resource_uid?: string;
  /** Optional: model's stated reason for the request. */
  reason?: string;
  /** True when the resource is in the dangerous tier for its family. */
  dangerous_tier?: boolean;
  /** Dangerous-tier one-line explanation copy (e.g. "Deletes files irreversibly"). */
  danger_copy?: string;
  // Filesystem-specific
  op?: 'read' | 'write' | 'delete' | 'move' | 'recipe_dir_add';
  /** When the prompt was raised (RFC 3339). */
  issued_at?: string;
  /**
   * When the registry denies it on its own (RFC 3339). The modal counts
   * down to this and can push it back via permissions.extend.
   */
  deadline_at?: string;
  /**
   * Time left when the backend projected the request, in ms on the
   * backend's clock. The modal counts down from this on its own clock
   * and never compares deadline_at with Date.now(): in a workbench the
   * two clocks belong to different machines.
   */
  remaining_ms?: number;
  /**
   * The typed surface the flat fields were projected from
   * (FlatPermissionRequest.Surface). Only the fields a modal reads are
   * declared here.
   */
  surface?: {
    bash?: {
      /** True when the pattern cannot be saved as an "Allow always" grant. */
      allow_always_unavailable?: boolean;
      /**
       * True when the command line runs more than the one command the
       * policy was evaluated on (further segments, or command / process
       * substitution). "Allow always" is unavailable for it.
       */
      chained?: boolean;
    };
    fs?: {
      /** The write creates its parent directory (E2E-1): default the scope to the directory. */
      parent_missing?: boolean;
      /** Banner text: the path is, or a directory grant would include, harness state (E2E-3). */
      privileged?: string;
      /** Where the operation really acts (links resolved); shown when it differs from canonical_path. */
      resolved_path?: string;
      /** The path as requested. */
      canonical_path?: string;
    };
  };
}

/**
 * PermissionMode — the three global permission posture values.
 */
export type PermissionMode = 'strict' | 'normal' | 'permissive';

// ── Advisor seam (laya-advisors-01LAYA001 WP07) ────────────────────────

/**
 * AdviceChipPayload — the `advice:recommendation` broker/WS event
 * payload (mirrors core/rpc/views/agentgraph/chat.AdviceChipPayload).
 * Rendered only at confidence >= 75 with decision === true (the backend
 * only ever PUBLISHES a chip-worthy recommendation — see
 * advice.ShouldShowChip — so every payload that arrives on this topic is
 * already chip-eligible; the frontend does not re-filter).
 */
export interface AdviceChipPayload {
  session_id: string;
  kind_id: 'branch_now' | 'compact_now' | 'escalate_model' | string;
  decision: boolean;
  confidence: number;
  model: string;
  rung: string;
  title: string;
  body: string;
  prompt_version: string;
}

/**
 * AdviceAutoActedPayload — the `advice:auto-acted` broker/WS event
 * payload, fired alongside branch_now's Autonomous-tier auto-act
 * (mirrors core/rpc/views/agentgraph/chat.AdviceAutoActedPayload).
 */
export interface AdviceAutoActedPayload {
  session_id: string;
  kind_id: string;
  child_session_id: string;
  confidence: number;
  model: string;
}

// ── Branch Advisor (branch-as-subagent-recommendation WP02/WP03/WP06/WP07) ─

/**
 * BranchSuggestion — payload the backend attaches to a user-message echo
 * when the heuristic detector fires (C-004 / DIRECTIVE_001: rides on the
 * existing chat broker channel, no new RPC layer).
 */
export interface BranchSuggestion {
  /** Opaque ULID that correlates suggestion → accept/dismiss audit events. */
  id: string;
  /** Normalized score [0, 1]. */
  confidence: number;
  /** Human-readable explanation for the banner tooltip. */
  rationale: string;
  /** Stable signal-label list (e.g. ["can_you_also", "while_youre_at_it"]). */
  signals: string[];
  /** First ≤40 chars of the message trimmed at whitespace. */
  proposedTitle: string;
}

/**
 * BranchAdvisorDismissScope — how broadly the dismiss applies.
 */
export type BranchAdvisorDismissScope = 'message' | 'session';

/**
 * ContextItemKind — the kinds of context items the context-pick modal
 * can include when spawning a subagent branch (FR-006).
 */
export type ContextItemKind =
  | 'last_4_turns'
  | 'pinned_memories'
  | 'attached_artifacts'
  | 'system_prompt';

/**
 * SubagentToolGrantMode — the tool-grant scope for a spawned subagent
 * branch (FR-005). "inherit" copies the parent's grant; "readonly" limits
 * to read-only tools; "none" disables tools entirely; "cedar" requires an
 * explicit Cedar policy id (only rendered when cedar-policy-editor is
 * shipped).
 */
export type SubagentToolGrantMode =
  | 'inherit'
  | 'readonly'
  | 'none'
  | 'cedar';

/**
 * SubagentCreateOptions — request body for the context-pick modal's
 * Submit action. Extends BranchCreateOptions with the subagent-specific
 * advisor metadata.
 */
export interface SubagentCreateOptions extends BranchCreateOptions {
  /** ID from the BranchSuggestion that triggered this creation. */
  recommendationId?: string;
  /** Signal labels that fired for this suggestion. */
  advisorSignals?: string[];
  /** Confidence score from the detector. */
  advisorConfidence?: number;
  /** Which context items to seed the subagent session with. */
  contextItems?: ContextItemKind[];
  /** Tool-grant scope for the new branch. */
  toolGrantMode?: SubagentToolGrantMode;
  /** Cedar policy id when toolGrantMode === 'cedar'. */
  cedarPolicyId?: string;
}

/**
 * ReintegrationProposal — what ProposeReintegrationSummary returns.
 */
export interface ReintegrationProposal {
  /** The model-generated summary text, pre-filled in the editable textarea. */
  proposedSummary: string;
  /** Approximate output token count for the summary. */
  tokenCount: number;
  /** Model used for summarization (e.g. "claude-haiku-4"). */
  model: string;
  /** Artifact IDs produced in the branch session. */
  artifactRefs?: string[];
}

/**
 * ReintegrationCommitOptions — body for CommitReintegration.
 * Alias for BranchReintegrationCommitOpts so the BranchesClient
 * interface and the WP06 modal share one shape.
 */
export type ReintegrationCommitOptions = BranchReintegrationCommitOpts;

// ── autonomy-dial-01KR3M2A WP03 wire types ────────────────────────────

/**
 * AutonomyTier is the user-facing 5-stop preset enum mirroring
 * `core/autonomy.Tier`. Sent as a lowercase string on the wire.
 */
export type AutonomyTier =
  | 'strict'
  | 'cautious'
  | 'default'
  | 'bold'
  | 'autonomous';

/** Canonical knob names. */
export type AutonomyKnob =
  | 'maxIterations'
  | 'askOnAmbiguity'
  | 'autoApproveFamilies'
  | 'tokenCeilingPerTurn'
  | 'recapStyle'
  | 'continueOnError'
  | 'destructiveActionPosture'
  | 'riskThreshold';

/**
 * AutonomyLayer is the wire shape of one rung in the global → project
 * → session override hierarchy. `level: null` means "this layer
 * contributes no tier preset"; `overrides` is always present.
 *
 * Mirrors core/autonomy.Layer.MarshalJSON exactly.
 */
export interface AutonomyLayer {
  level: AutonomyTier | null;
  overrides: Partial<Record<AutonomyKnob, unknown>>;
  /** Active named posture mode (e.g. "plan_mode"), or absent when none. */
  postureMode?: string | null;
}

/** Default empty Layer used as the "inherit from upstream" placeholder. */
export function emptyAutonomyLayer(): AutonomyLayer {
  return { level: null, overrides: {} };
}

/**
 * True when the Layer contributes nothing to resolution.
 * NARROWED (controls-and-readouts-that-tell-the-truth-01PMZ808 UNIT-14
 * WP19, C2V-34, 2026-08-21): this is the only occurrence of this
 * symbol in the tree — no non-test reader. Its sibling
 * `emptyAutonomyLayer()` above has twelve callers and is the live
 * path; the `export` on this function is itself the advertisement
 * that narrows here, since there is no test file to also point at.
 */
export function isAutonomyLayerEmpty(
  l: AutonomyLayer | null | undefined,
): boolean {
  if (!l) return true;
  if (l.level !== null) return false;
  return !l.overrides || Object.keys(l.overrides).length === 0;
}

/**
 * AutonomyKnobValues is the resolved per-knob payload returned by
 * Sessions_ResolveAutonomy.
 */
export interface AutonomyKnobValues {
  maxIterations: number;
  askOnAmbiguity: string;
  autoApproveFamilies: string[];
  tokenCeilingPerTurn: number;
  recapStyle: string;
  continueOnError: string;
  destructiveActionPosture: string;
  /** risk-rated-autonomy-01PMRA01 FR-003 dial, 0-100. */
  riskThreshold: number;
  sourceTrace: Record<string, string>;
  /** Effective tier label for chat-header chip display. */
  tier: AutonomyTier | string;
}

/** Full ResolveAutonomy RPC payload. */
export interface ResolvedAutonomy {
  resolved: AutonomyKnobValues;
  global: AutonomyLayer;
  project: AutonomyLayer;
  session: AutonomyLayer;
}

/** User-facing tier descriptions used by panel components. */
export const AUTONOMY_TIER_LABELS: Record<AutonomyTier, string> = {
  strict: 'Strict',
  cautious: 'Cautious',
  default: 'Default',
  bold: 'Bold',
  autonomous: 'Autonomous',
};

/** One-line tier description copy. */
export const AUTONOMY_TIER_DESCRIPTIONS: Record<AutonomyTier, string> = {
  strict:
    'Asks on every ambiguity. Tightest iteration cap. No tool family auto-approves.',
  cautious:
    'Small iteration budget. Asks on hard calls. Only read ops auto-approve.',
  default:
    'Balanced defaults. Read+write auto-approve. Retry once on tool error.',
  bold:
    'Generous iteration budget. Proceeds on minor ambiguity. Shell-safe ops auto-approve.',
  autonomous:
    'Unbounded iterations. Never asks. All canonical tool families auto-approve. Cedar deny remains the floor.',
};

// ── Migration drift doctor (v0.5.1 migration-doctor) ───────────────────

/**
 * DriftEntry — one discrepancy between the harness_migrations ledger and
 * the registered migration set. Mirrors core/rpc/views/storage.DriftEntry.
 */
export interface DriftEntry {
  /** Migration version number. */
  version: number;
  /** ID currently stored in the ledger for this version. Empty for code_only. */
  ledgerId: string;
  /** ID the registered migration declares. Empty for ledger_only. */
  expectedId: string;
  /**
   * "id_mismatch" — both ledger and registry present; IDs differ (automatable fix).
   * "ledger_only" — applied ledger row with no registered migration.
   * "code_only"   — registered migration not yet applied (normal pending state).
   */
  kind: 'id_mismatch' | 'ledger_only' | 'code_only';
  /** "error" | "warning" | "info" */
  severity: 'error' | 'warning' | 'info';
  /** Human-readable recommended action. */
  suggestion: string;
}

/**
 * DriftReport — result of GetMigrationDriftReport.
 * Mirrors core/rpc/views/storage.DriftReport.
 */
export interface DriftReport {
  /** All detected discrepancies, sorted by version ascending. */
  drifts: DriftEntry[];
}

/** Stable knob ordering for advanced override panels. */
export const AUTONOMY_KNOB_ORDER: readonly AutonomyKnob[] = [
  'maxIterations',
  'askOnAmbiguity',
  'autoApproveFamilies',
  'tokenCeilingPerTurn',
  'recapStyle',
  'continueOnError',
  'destructiveActionPosture',
  'riskThreshold',
];

/** Display label for a knob. */
export const AUTONOMY_KNOB_LABELS: Record<AutonomyKnob, string> = {
  maxIterations: 'Max iterations',
  askOnAmbiguity: 'Ask on ambiguity',
  autoApproveFamilies: 'Auto-approve families',
  tokenCeilingPerTurn: 'Token ceiling / turn',
  recapStyle: 'Recap style',
  continueOnError: 'On tool error',
  destructiveActionPosture: 'Destructive actions',
  riskThreshold: 'Risk threshold (ask above)',
};

// ── Elicitation (ask-user-question-interactive-01KZNP3G WP02/WP04) ────

/**
 * QuestionKind is the closed enum of supported question input types.
 * Mirrors askuserquestion.QuestionKind on the Go side.
 */
export type QuestionKind =
  | 'radio'
  | 'checkbox'
  | 'text'
  | 'number'
  | 'slider'
  | 'date'
  | 'file';

/**
 * PreviewKind is the closed enum of preview renderer types.
 * Mirrors the spec's 8 preview content types.
 */
export type PreviewKind =
  | 'markdown'
  | 'code'
  | 'image'
  | 'diff'
  | 'table'
  | 'html'
  | 'vue-component'
  | 'plain';

/** QuestionOption is one selectable item for radio / checkbox kinds. */
export interface QuestionOption {
  value: string;
  label: string;
}

/** ElicitPreview is the optional side-by-side preview spec. */
export interface ElicitPreview {
  kind: PreviewKind;
  content: string;
  language?: string;
}

/**
 * ElicitRequest is the payload emitted on the "elicit:pending" broker
 * topic. Mirrors elicitview.ElicitRequest on the Go side.
 */
export interface ElicitRequest {
  request_id: string;
  /**
   * The session this ask belongs to (served-mode-is-a-real-mode-01PMZ707
   * WP01). Populated so core/serve's WS fan-out can scope "elicit:pending"
   * to the connection's subscribed session. Empty on desktop paths that
   * never scope by session.
   */
  session_id?: string;
  question: string;
  kind: QuestionKind;
  options?: QuestionOption[];
  placeholder?: string;
  min?: number;
  max?: number;
  step?: number;
  default_value?: unknown;
  preview?: ElicitPreview;
  /** WP05: multi-question wizard batch. When present, the single-question fields above are ignored. */
  questions?: WizardQuestion[];
  /** WP06: "blocking" (default) or "deferred". */
  mode?: 'blocking' | 'deferred';
}

/**
 * ElicitationQuestion is the canonical question shape shared by the
 * `ask` graph node, kenaz__ask_user_question and the dialog wire
 * (01PMGX01 WP06). Mirrors core/elicitation.Question on the Go side.
 */
export interface ElicitationQuestion {
  /** Set only for a question inside a wizard batch. */
  id?: string;
  question: string;
  kind?: QuestionKind;
  options?: QuestionOption[];
  placeholder?: string;
  min?: number;
  max?: number;
  step?: number;
  default_value?: unknown;
  preview?: ElicitPreview;
  depends_on?: WizardDependsOn;
  /** A multi-question wizard batch. */
  questions?: ElicitationQuestion[];
}

/**
 * DeferredResult is the immediate value returned to the model when the
 * ask-user-question tool is called in deferred mode (WP06). Mirrors
 * elicitview.DeferredResult on the Go side.
 */
export interface DeferredResult {
  deferred: boolean;
  ask_id: string;
}

/**
 * WizardQuestion is one question in a multi-step wizard batch (WP05).
 * Mirrors elicitview.WizardQuestion on the Go side.
 */
export interface WizardQuestion {
  id: string;
  question: string;
  kind: QuestionKind;
  options?: QuestionOption[];
  placeholder?: string;
  min?: number;
  max?: number;
  step?: number;
  depends_on?: WizardDependsOn;
}

/**
 * WizardDependsOn makes a question conditional on a prior answer (WP05).
 */
export interface WizardDependsOn {
  question_id: string;
  /** "answered" | {"equals": value} | {"includes": value} */
  condition: unknown;
}

/**
 * WizardAnswer is the result shape when a multi-question wizard completes (WP05).
 * Mirrors elicitview.WizardAnswer on the Go side.
 */
export interface WizardAnswer {
  answers: Record<string, unknown>;
  answered_so_far?: Record<string, unknown>;
  dismissed: boolean;
}

// ── feature flags (user-slash-commands-01KQ8TD9 WP09) ────────────────

/**
 * FeatureFlagInfo — one entry returned by Config_GetFlags.
 * Flags are read-only at runtime; they are controlled via environment
 * variables listed in the envVar field.
 */
export interface FeatureFlagInfo {
  name: string;
  enabled: boolean;
  description: string;
  /** Environment variable that controls this flag (e.g. HARNESS_USER_SLASHCMD). */
  envVar: string;
}

// ── Cedar policy types (cedar-policy-editor-ui-01KQ8TD6 WP02) ─────────────

/**
 * PolicyFile is the light-weight per-file parse-status record returned by
 * ListPolicies. Source is not included (use GetPolicy to read source).
 */
export interface PolicyFile {
  name: string;
  path?: string;
  bytes?: number;
  embedded?: boolean;
  parse_ok: boolean;
  parse_err?: string;
  /** Policies in this file that parsed but failed to evaluate (cedar.PolicyEvalError). */
  eval_errors?: PolicyEvalError[];
}

/**
 * PolicyEvalError mirrors cedar.PolicyEvalError: a policy that failed to
 * evaluate on at least one request since the last reload. An erroring
 * forbid denies (fail-closed); an erroring permit is skipped.
 */
export interface PolicyEvalError {
  policy_id: string;
  file?: string;
  effect: 'forbid' | 'permit' | string;
  message: string;
  count: number;
}

/**
 * PolicyDecision mirrors cedar.Decision through the RPC boundary.
 * Used by the audit panel in the policy view.
 */
export interface PolicyDecision {
  outcome: 'allow' | 'deny' | 'not_applicable' | 'confirm' | 'unknown';
  action: string;
  principal: string;
  resource: string;
  matched_policy?: string;
  reason?: string;
  evaluated_at: string;
}

// ── Cedar policy editor types (cedar-policy-editor-ui-01KQ8TD6 WP02) ─────

/**
 * ParseError carries a single Cedar parse diagnostic with line and column.
 * Line and Column are 1-based; zero means "not available".
 */
export interface ParseError {
  line: number;
  column: number;
  message: string;
}

/**
 * ParseResult is the outcome of a SavePolicy or ValidatePolicy call.
 * ok is true when the source parsed cleanly; errors is non-empty only when ok is false.
 */
export interface ParseResult {
  ok: boolean;
  errors?: ParseError[];
}

/**
 * PolicyFileDetail extends PolicyFile with the raw source text.
 * Returned by GetPolicy; ListPolicies never includes source.
 */
export interface PolicyFileDetail {
  /** Policy filename (e.g. "my-policy.cedar"). */
  name: string;
  /** Absolute path on disk; empty for embedded defaults. */
  path?: string;
  /** File size in bytes. */
  bytes: number;
  /** true for embedded defaults bundled with the harness binary. */
  embedded?: boolean;
  /** true when the Cedar source parsed without errors. */
  parse_ok: boolean;
  /** Parse error message; empty when parse_ok is true. */
  parse_err?: string;
  /** Policies in this file that parsed but failed to evaluate. */
  eval_errors?: PolicyEvalError[];
  /** The raw Cedar source text. */
  source: string;
  /** true for embedded defaults that cannot be edited or deleted via the UI. */
  read_only: boolean;
}

// ── Background task types (background-task-monitor-01KZNP3C WP05) ──────────

/** Status values for a background task. Mirrors core/tasks status constants. */
export type TaskStatus =
  | 'pending'
  | 'running'
  | 'completed'
  | 'failed'
  | 'cancelled'
  | 'crashed';

/** Kind values for a background task. */
export type TaskKind = 'bash' | 'subagent' | 'wails';

/**
 * TaskRow is the wire-safe representation of one background task.
 * Mirrors core/rpc/views/tasks.TaskRow.
 */
export interface TaskRow {
  id: string;
  kind: TaskKind | string;
  ownerSessionId: string;
  cmd: string;
  description: string;
  status: TaskStatus;
  exitCode: number;
  startedAt: string;   // ISO 8601
  endedAt?: string;    // ISO 8601; absent for running tasks
  ageMs: number;
}

/**
 * LineRow is one output line returned by Tasks_Tail.
 * Mirrors core/rpc/views/tasks.LineRow.
 */
export interface LineRow {
  stream: 'stdout' | 'stderr';
  text: string;
  offset: number;
  at: string; // ISO 8601
}

// ── branch-subagent-interactive-01KZNP3B WP01 wire types ──────────────────

/**
 * SubagentMergePolicy controls how a completed sub-agent worker delivers
 * its output back to the parent session.
 *   auto    — merge summary on completion (no user confirmation).
 *   confirm — present a merge card to the user before injecting summary.
 *   manual  — parent must call __subagent_merge(branch_id) explicitly.
 */
export type SubagentMergePolicy = 'auto' | 'confirm' | 'manual';

/**
 * AgentProfileSummary — lightweight entry in the Settings → Agents list.
 * Mirrors core/rpc/views/agents.ProfileSummaryWire.
 */
export interface AgentProfileSummary {
  id: string;
  name: string;
  description: string;
  model?: string;
  mergePolicy: SubagentMergePolicy;
  /** True for profiles shipped with the binary (read-only). */
  bundled: boolean;
}

/**
 * AgentProfile — full profile wire shape for the profile editor.
 * Mirrors core/rpc/views/agents.ProfileWire.
 */
export interface AgentProfile {
  id: string;
  name: string;
  description: string;
  whenToUse?: string;
  model?: string;
  autonomyTier: AutonomyTier;
  allowedTools?: string[];
  deniedTools?: string[];
  budgetTokens?: number;
  budgetTimeS?: number;
  systemPromptOverride?: string;
  mergePolicy: SubagentMergePolicy;
  bundled: boolean;
}

/**
 * SubagentStatus tracks a running sub-agent branch's lifecycle.
 */
export type SubagentStatus =
  | 'running'
  | 'awaiting-merge'
  | 'paused'
  | 'complete'
  | 'error'
  | 'aborted';

/**
 * SubagentBranch extends Branch with sub-agent-specific metadata.
 * Populated on branches that were spawned by __subagent_dispatch.
 */
export interface SubagentBranch extends Branch {
  /** Always true for sub-agent branches. */
  isSubagent: true;
  /** The profile id that drove the spawn. */
  profileId: string;
  /** Current lifecycle status. */
  subagentStatus: SubagentStatus;
  /** Token count consumed so far. */
  tokensUsed?: number;
  /** Budget token limit from the profile. */
  budgetTokens?: number;
  /** Elapsed seconds since spawn. */
  elapsedS?: number;
  /** Budget time limit in seconds from the profile. */
  budgetTimeS?: number;
}

// ── Local runtime types (local-model-runtimes-01KQ8VMZ WP04/WP05/WP06) ──

/**
 * LocalRuntimeModel — a model offered by a locally-running LLM runtime.
 * Mirrors core/rpc/views/llm.LocalRuntimeModel.
 */
export interface LocalRuntimeModel {
  id: string;
  displayName: string;
  /** File size in bytes (0 when unknown). */
  sizeBytes?: number;
  /** Quantization label e.g. "Q4_K_M", "F16". Empty when unknown. */
  quantLevel?: string;
  /** Parameter count in billions (0 when unknown). */
  paramCount?: number;
}

/**
 * LocalRuntimeInfo — detection snapshot for one supported local runtime.
 * Mirrors core/rpc/views/llm.LocalRuntimeInfo.
 */
export interface LocalRuntimeInfo {
  kind: string;
  name: string;
  running: boolean;
  installed: boolean;
  defaultBaseURL: string;
  port: number;
  /** Models loaded in the runtime (populated after metadata fetch). */
  models?: LocalRuntimeModel[];
}

/**
 * LocalRuntimeConfigResult — result of AutoConfigureLocalRuntime.
 * Mirrors core/rpc/views/llm.LocalRuntimeConfigResult.
 */
export interface LocalRuntimeConfigResult {
  providerId: string;
  name: string;
  models: LocalRuntimeModel[];
}

// ── model-fallback-routing-01NDFSEX04 ────────────────────────────────────

/**
 * TriggerCondition enumerates the error classes that cause the runner
 * to advance to the next entry in a fallback chain.
 * Mirrors core/llm/fallback.TriggerCondition.
 */
export type TriggerCondition =
  | 'error_5xx'
  | 'error_429'
  | 'error_auth_failed'
  | 'error_context_overflow'
  | 'error_safety_block'
  | 'error_any';

/**
 * FallbackChainEntry is one hop in a fallback chain.
 * Mirrors core/rpc/views/llm.FallbackChainEntryView.
 */
export interface FallbackChainEntry {
  providerID: string;
  model?: string;
  triggers: TriggerCondition[];
  maxAttempts: number;
  paramOverrides: Record<string, unknown>;
}

/**
 * FallbackChain is the full chain definition returned by LoadChain.
 * Mirrors core/rpc/views/llm.FallbackChainView.
 */
export interface FallbackChain {
  id: string;
  name: string;
  description?: string;
  entries: FallbackChainEntry[];
  /** True when this chain comes from the embedded bundle, not user storage. */
  bundled?: boolean;
}

/**
 * FallbackChainSummary is the lightweight list entry returned by ListFallbackChains.
 * Mirrors core/rpc/views/llm.FallbackChainSummary.
 */
export interface FallbackChainSummary {
  id: string;
  name: string;
  description?: string;
  entryCount: number;
  /** True when this chain comes from the embedded bundle, not user storage. */
  bundled: boolean;
}

/**
 * FallbackAttemptedPayload is the broker event payload emitted on
 * 'llm:fallback-attempted' when the runner hops to a fallback provider.
 * Mirrors the FallbackAttemptedEvent struct in core/llm/fallback/runner.go.
 */
export interface FallbackAttemptedPayload {
  session_id: string;
  chain_id: string;
  from_profile: string;
  from_model: string;
  to_profile: string;
  to_model: string;
  reason: string;
  attempt: number;
  trigger: string;
}

/**
 * FleetIdentity — the harness user's fleet identity.
 * Mirrors core/rpc/views/settings.FleetIdentity.
 * Tier, email, and displayName may be empty on early fleet versions.
 */
export interface FleetIdentity {
  userId: string;
  orgId: string;
  teamId: string;
  email?: string;
  displayName?: string;
  tier?: string;
  orgName?: string;
  teamName?: string;
  roles?: string[];
}

/**
 * FleetProfileInfo — safe projection of the active env profile for UI
 * rendering. Does NOT expose ClientID, APIAudience, or any secret fields.
 * Mirrors core/rpc/views/settings.FleetProfileInfo.
 */
export interface FleetProfileInfo {
  name: string;
  /** "yellow" for dev, "blue" for stage, "red" for local, "" for prod. */
  badgeColor: string;
  fleetBaseUrl: string;
  configured: boolean;
}

/**
 * CapabilitiesView — wire projection of the fleet capability snapshot.
 * Mirrors core/rpc/views/settings.CapabilitiesView.
 * (fleet-capability-surface-01NDFSEX09 WP11)
 */
export interface CapabilitiesView {
  tier: string;
  /** Map of snake_case capability key → enabled boolean. */
  enabled: Record<string, boolean>;
  /** RFC3339 timestamp of the last fetch, empty when never fetched. */
  fetchedAt: string;
  /** "fleet" | "cache" | "default-deny" */
  source: string;
}

/**
 * FleetSessionState — the fleet session's one answer to "am I signed in"
 * (fleet-session-truth-01DOGF0A FR-1). `degraded` = tokens are usable but the
 * last identity refresh failed; it is NOT signed out (FR-3).
 */
export type FleetSessionState =
  | 'signed_out'
  | 'signing_in'
  | 'signed_in'
  | 'degraded'
  | 'disabled';

/** One session's context-sync breaker state. Mirrors settings.FleetSyncSessionView. */
export interface FleetSyncSessionView {
  sessionId: string;
  reason?: string;
  lastError?: string;
  consecutiveFailures: number;
  open: boolean;
  nextRetryAt?: string;
  dropped: number;
}

/** One background lane's health. Mirrors settings.FleetSyncLaneView. */
export interface FleetSyncLaneView {
  /** 'unknown' | 'ok' | 'degraded' | 'off' */
  status: string;
  reason?: string;
  lastError?: string;
  consecutiveFailures: number;
  lastSuccessAt?: string;
  nextRetryAt?: string;
  sessions?: FleetSyncSessionView[];
}

/**
 * Mirrors settings.MemorySyncStatusView — the learned-memory sync panel
 * (memory-sync-01MEMSY01 WP08). `entitled` mirrors the memory_sync
 * capability: the panel hides the toggle without it.
 */
export interface MemorySyncStatus {
  wired: boolean;
  entitled: boolean;
  enabled: boolean;
  scopes: string[];
  consentVersion: string;
  optedInAt: string;
  currentConsentVersion: string;
  liveRecords: number;
  liveBytes: number;
  maxRecords: number;
  maxBytes: number;
  /** Local chunks Fleet refused permanently (e.g. secret_detected). */
  blockedCount: number;
  /** Local sync-scope chunks not yet accepted by Fleet. */
  pendingCount: number;
  /** Unstamped notes held until the one-time line is answered (legal D164). */
  olderNotes: number;
  /** Who those notes would sync to. */
  olderNotesAccount?: string;
  /** Erased from Fleet, not yet from this device. It keeps trying. */
  localErasePending?: boolean;
  /** Notes that stay on this device: the keychain couldn't be read when they were written. */
  unresolvedNotes: number;
  /** An earlier version left an erase unfinished (legal). Shown until dismissed. */
  inheritedErase?: boolean;
  /** An earlier version left an opt-out unfinished (legal). Shown until dismissed. */
  inheritedOptOut?: boolean;
  fleetError?: string;
  lane: FleetSyncLaneView;
  /** Staff org pause (kenaz-fleet PR 206): show the paused banner, keep data-rights actions. */
  orgPaused?: boolean;
  pausedCategory?: string;
  /**
   * Uploads wait until the memory-access notice is read in this org (legal
   * D168(2)). Never set while Fleet serves no memory-access text.
   */
  noticeHold?: boolean;
  /** unread | text_refused | check_failed */
  noticeHoldReason?: string;
  /**
   * This account has acknowledged the current memory-sync disclosure revision
   * on this device (it is also sent to Fleet as a re-acknowledgement). While
   * sync is on and this is false, the panel shows the one-time "What changed" notice.
   */
  disclosureAcked?: boolean;
  /** The disclosure revision this build shows (for example "2026-11-14"). */
  disclosureRevision?: string;
  /**
   * The org sets memory sync for this member (owner rule 2026-12-08): hide
   * the member's on/off controls and say the organization sets it.
   */
  orgControlled?: boolean;
  /** Fleet's reason for `enabled` ("org_policy" under org control). */
  enabledReason?: string;
  /** A delete-from-Fleet the member asked for has not finished yet. */
  forgetAllPending?: boolean;
}

/**
 * Mirrors settings.MemberNoticeView — one notice text Fleet serves on the
 * kenaz-harness surface (contract-harness-sync §17) and this member's read
 * state for its family in the current org. `text` is shown verbatim.
 */
export interface MemberNotice {
  family: 'memory-access' | 'agent-telemetry' | string;
  edition: string;
  text: string;
  textHash: string;
  /** Latest row in this org: 'ack', 'withdraw', or '' for none. */
  action: string;
  rowEdition: string;
  acked: boolean;
  actedAt: string;
  ackedSince: string;
}

/** Mirrors settings.MemberNoticesView. `notices` is empty while nothing is registered. */
export interface MemberNotices {
  notices: MemberNotice[];
  stateError?: string;
}

/**
 * Mirrors settings.MLShippingStatusView — the ML producer's shipping health
 * (ml-producer-01MLPRD01 spec §5). Filled by the WP03 shipper.
 */
export interface MLShippingStatus {
  /** RFC 3339 time of the last accepted batch ("" = none yet). */
  lastBatchAt: string;
  accepted: number;
  duplicates: number;
  rejected: number;
  /** Last stop code ("" = running / never stopped). */
  stopReason: string;
}

/** Mirrors settings.MLNoticeSection: one bold-labelled notice paragraph. */
export interface MLNoticeSection {
  /** The bold label, as written (with its colon). */
  label: string;
  text: string;
}

/** Mirrors settings.MLNoticeView: the fallback Cloud ML notice, structured. */
export interface MLNotice {
  heading: string;
  intro: string;
  sections: MLNoticeSection[];
  /** The member-choice or required paragraph ("" for other policies). */
  policyText: string;
  /** The org_policy it was rendered for. */
  policy: string;
  /**
   * The org's exclusions paragraph, Fleet's own words (a port of Fleet's
   * exclusionsSummary, template 2); "" when nothing is excluded. Shown inside
   * the notice, before the buttons.
   */
  exclusionsText?: string;
  /** Button labels: ["Turn on Offload", "Not now"] | ["I have read this"] | []. */
  actions: string[];
}

/**
 * Mirrors settings.MLStatusView — the Cloud ML consent panel
 * (ml-producer-01MLPRD01 WP01, kenaz-fleet docs/contract-harness-ml.md).
 * `effective` is effective AND a current notice ack. `noticeText` is the
 * contract notice rendered server-side (org, retention, variant).
 */
export interface MLStatus {
  signedIn: boolean;
  /** hosted_inference capability; the panel hides without it. */
  entitled: boolean;
  orgPaused: boolean;
  pausedCategory?: string;
  /** /me/ml was read and decoded on this call. */
  loaded: boolean;
  orgOffloadEnabled: boolean;
  /** "on" | "off" | "member_choice" ("" when not loaded). */
  orgPolicy: string;
  userWorkflowEventsOptedIn: boolean;
  noticeAckRequired: boolean;
  effective: boolean;
  noticeVersion: number;
  /** RFC 3339; "" while not acknowledged. */
  noticeAckedAt: string;
  retentionDays: number;
  retainOnWithdrawal: boolean;
  orgName: string;
  /** The notice as plain text: the hub's body_text, or the fallback `notice` joined. */
  noticeText: string;
  /**
   * The fallback notice (counsel's rev-1 text, verbatim) as structured
   * fields, rendered for this org, retention and policy. Absent when the
   * hub's notice is shown or the dashboard is needed.
   */
  notice?: MLNotice;
  /** The hub ml_notice item's title: the heading above its body_text. */
  noticeTitle?: string;
  /** Set on an ack Fleet refused with 409 policy_changed: show the notice again. */
  noticeChanged?: boolean;
  /** Notice-text revision Fleet requires (0 = older Fleet without revisions). */
  noticeTextRevision: number;
  /** Notice-text revision this member last acknowledged (0 = none / older Fleet). */
  ackedTextRevision: number;
  /**
   * An ack is required for a notice text NEWER than the one this harness
   * renders: `noticeText` is "" and the panel routes the user to the Fleet
   * dashboard instead of offering Acknowledge.
   */
  noticeNeedsDashboard: boolean;
  /** `<fleet base>/settings#hosted-inference`; absent when the base is unknown. */
  noticeDashboardUrl?: string;
  /**
   * WP06: `noticeText` is the pending-approvals hub's ml_notice body_text,
   * verbatim (including any "Changed since you last approved" section).
   * Approve it with fleet.approveItem(noticeItemId). False when the hub is
   * unavailable (an older Fleet): the local-template / dashboard fallback.
   */
  noticeFromHub: boolean;
  noticeItemId?: string;
  /**
   * Org exclusions (WP05), read-only. Path globs and command prefixes are
   * matched on this device before anything is hashed or queued. Always
   * arrays ([] when none or not loaded).
   */
  exclusionPaths: string[];
  exclusionCommands: string[];
  /** Shown for completeness: the harness sends no browser data. */
  excludeBrowser: boolean;
  exclusionsVersion: number;
  /** The org's old free-text exclusions: display only, never matched. */
  legacyExclusionNotes: string[];
  /**
   * The exclusions paragraph Fleet's notice carries (same text as
   * notice.exclusionsText); "" when nothing is excluded. Shown outside a
   * notice; never on the hub path (body_text carries it).
   */
  exclusionsSummary?: string;
  /**
   * The org sets Offload for every member (owner rule 2026-12-08): no member
   * choice and no notice are shown; `effective` is Fleet's.
   */
  orgControlled?: boolean;
  fleetError?: string;
  /** Absent until the ML shipper is wired. */
  shipping?: MLShippingStatus;
}

/**
 * Mirrors settings.PendingApprovalView — one item of Fleet's
 * pending-approvals hub (ml-producer-01MLPRD01 WP06; kenaz-fleet
 * docs/contract-pending-approvals.md). The approve action never reaches the
 * frontend: approve by `id` and the backend looks it up.
 */
export interface PendingApprovalItem {
  id: string;
  /** legal_acceptance | ml_notice | ml_exclusions_change | … (unknown kinds render generically). */
  kind: string;
  title: string;
  summary: string;
  /** Plain text: render as text, verbatim ("" when absent). */
  bodyText: string;
  /** Absolute http(s) URL of an external document ("" when absent). */
  documentUrl: string;
  documentSha256: string;
  version: string;
  /** What is paused until this is approved. */
  blocking: string;
  /** true = blocking; false = informational. */
  required: boolean;
  /**
   * RFC 3339 instant a required legal item starts blocking ("" = blocking
   * now). Before it the item is still required but nothing is paused yet.
   */
  deferrableUntil: string;
  /** False when Fleet's action is outside the harness allowlist: not approvable here. */
  approveAllowed: boolean;
  /** Informational item the harness sends nothing for: "Not now" hides it on this device only. */
  localDismiss: boolean;
}

/** Mirrors settings.PendingApprovalsView. */
export interface PendingApprovals {
  signedIn: boolean;
  /** This Fleet serves the hub (false on an older Fleet). */
  available: boolean;
  items: PendingApprovalItem[];
  requiredCount: number;
  /** An approval was stale or its item gone: `items` is the fresh list. */
  changed?: boolean;
  fleetError?: string;
}

/** Mirrors settings.FleetSyncView. */
export interface FleetSyncView {
  contextSync: FleetSyncLaneView;
  unitPoll: FleetSyncLaneView;
  telemetry: FleetSyncLaneView;
  /**
   * The catalog revocation sweep (skill-library-01SKLIB01 WP03): removing
   * the user's own copies of catalog versions the org revoked. Optional for
   * a backend that predates the lane.
   */
  catalogRevocation?: FleetSyncLaneView;
}

/**
 * FleetSessionView — the single fleet-session snapshot every surface reads.
 * Returned by Settings_FleetSession and pushed on `fleet:session-changed`.
 * Mirrors core/rpc/views/settings.FleetSessionView.
 */
export interface FleetSessionView {
  state: FleetSessionState;
  /** Machine reason code: network | not_provisioned | server_error | not_configured | session_expired | sign_in_failed | sign_in_cancelled | node_removed | node_id_invalid */
  reason?: string;
  /** Raw error text behind `reason` (humanize before showing). */
  message?: string;
  /** False once automatic identity refresh has stopped (not provisioned). */
  autoRetry: boolean;
  nextRetryAt?: string;
  lastAttemptAt?: string;
  identity?: FleetIdentity;
  /** 'enroll' | 'cache' */
  identitySource?: string;
  /** 'enroll' | 'token_claim' */
  emailSource?: string;
  nameSource?: string;
  /** Stored tokens still authenticate (signing_in + true = a re-auth). */
  tokensUsable: boolean;
  /**
   * Opaque, non-PII key for the signed-in Fleet account (hashed realm +
   * subject); absent when signed out. Per-account local state is scoped by
   * it and dropped when it changes.
   */
  accountKey?: string;
  claims: { hasSubject: boolean; hasOrgClaim: boolean };
  capabilities: CapabilitiesView;
  profile?: FleetProfileInfo;
  sync: FleetSyncView;
  /**
   * This device's key-registration outcome at the last enroll
   * (device-keys-handoff-01DEVKH01). Absent until an enroll ran.
   */
  deviceKeys?: FleetDeviceKeysView;
  /**
   * A Kameas-staff "pause paid features" hold is on the org (kenaz-fleet
   * PR 206). Surfaces show OrgPausedBanner instead of tier / upsell copy;
   * data-rights actions stay enabled. Optional for older snapshots.
   */
  paused?: boolean;
  /** billing_review | security | abuse | legal | other while paused. */
  pausedCategory?: string;
  updatedAt: string;
}

/** Mirrors settings.FleetDeviceKeysView. */
export interface FleetDeviceKeysView {
  /**
   * registered | too_many_devices | invalid_key | unavailable |
   * reauth_required (kenaz-fleet ER-40: replacing this device's active key
   * needs a fresh sign-in — settings.fleetDeviceKeysReauth()) |
   * reauth_refused (a fresh sign-in was refused: contact the administrator).
   */
  status: string;
  /** Human copy when this device cannot receive shared sessions. */
  message?: string;
  handoffFingerprint?: string;
}

/**
 * FleetConfigPullStatusView — wire projection of the config-pull poller state.
 * Mirrors core/rpc/views/settings.FleetConfigPullStatusView.
 * (fleet-config-pull-01NDFSEX10 WP02)
 */
export interface FleetConfigPullStatusView {
  /** bundle_id of the last successfully applied bundle, or 0. */
  lastAppliedId: number;
  /** RFC3339 timestamp of the last apply, or empty string. */
  lastAppliedAt: string;
  /** Most recent error string, or empty when healthy. */
  lastError: string;
  /** "fleet" | "cache" | "default-deny" */
  source: string;
  /** Hex SHA-256 of the last-seen bundle body (for 304 Not Modified gating). */
  bundleChecksum: string;
  /** true when a fleet signing key is injected in this binary (FR-002). */
  configDistributionEnabled: boolean;
  /** true when fleet Cedar rules or a fleet MCP allow-list restriction are in
   *  force (fleet-policy push-down). Optional: older backends omit it. */
  fleetRulesActive?: boolean;
  /** team_rule_ids of the fleet Cedar rules in force (ids only, no rule text). */
  fleetCedarRules?: string[];
  /** true when a fleet MCP allow-list restriction is in force. */
  mcpAllowlistActive?: boolean;
  /** enabled MCP recipes the allow-list blocks (their servers were stopped). */
  mcpRecipesBlocked?: string[];
  /**
   * Fleet answered 406 bundle_format_unsupported: this build can no longer
   * receive organization settings; the last applied ones stay in force
   * (signed-bundle-bytes-01SBBYT01).
   */
  updateRequired?: boolean;
  /** How many settings in the latest bundle this build does not recognise. */
  unknownSettingsCount?: number;
  /** Their names (never values), e.g. "model_prefs.future_knob". null when none. */
  unknownSettings?: string[] | null;
  /** Settings the organization requires a newer Kenaz to enforce. null when none. */
  unenforceableSettings?: FleetUnenforceableSettingView[] | null;
}

/** One setting this build is too old to enforce (min_client_versions). */
export interface FleetUnenforceableSettingView {
  name: string;
  minVersion: string;
}

/**
 * FleetConfigDenyReason — mirrors the DenyReason* constants in
 * core/rpc/views/settings/fleet.go.
 *   poller-not-running — no config poller exists in this process
 *   signed-out         — no fleet session on this device now; nothing fetched
 *   fetch-failed       — the last fetch got no bundle (server unreachable or
 *                        answered with an error status)
 *   bundle-rejected    — a served or cached bundle was refused (signature,
 *                        size or parse); nothing from it was applied
 *   checking           — a poll is under way: the first since the poller
 *                        started, or the one a sign-in woke
 *   none-applied       — polls ran without error and nothing was applied
 */
export type FleetConfigDenyReason =
  | ''
  | 'poller-not-running'
  | 'signed-out'
  | 'fetch-failed'
  | 'bundle-rejected'
  | 'checking'
  | 'none-applied';

/**
 * FleetHealthView — compact fleet health summary for the global health
 * indicator chip. Mirrors core/rpc/views/settings.FleetHealthView.
 * (fleet-integrity-observability WP02 / FR-002 / FR-010)
 */
export interface FleetHealthView {
  /** true when a fleet signing key is wired in this binary. */
  configDistributionEnabled: boolean;
  /** "fleet" | "stale-cache" | "default-deny-degraded" | "no-key" | "unknown-key"
   *  ("unknown-key": the latest bundle was signed with a key this build never
   *  pinned — the install must update; configLastError says which key_id). */
  configSource: string;
  /** Most recent error from the config poller, or empty string. */
  configLastError: string;
  /** Why no bundle is in force while configSource is "default-deny" /
   *  "default-deny-degraded" ("" otherwise). Optional: older backends omit it. */
  configDenyReason?: FleetConfigDenyReason;
  /** true when the client has a valid (non-expired) session. */
  signedIn: boolean;
  /** bundle_id in force, 0 if none (fleet-policy push-down). */
  lastAppliedId?: number;
  /** RFC3339 time the bundle in force was (re-)applied, "" if never. */
  lastAppliedAt?: string;
  /** true when fleet Cedar rules or a fleet MCP allow-list restriction are in
   *  force (fleet-policy push-down). Optional: older backends omit it. */
  fleetRulesActive?: boolean;
  /** team_rule_ids of the fleet Cedar rules in force (ids only, no rule text). */
  fleetCedarRules?: string[];
  /** true when a fleet MCP allow-list restriction is in force. */
  mcpAllowlistActive?: boolean;
  /** enabled MCP recipes the allow-list blocks (their servers were stopped). */
  mcpRecipesBlocked?: string[];
}

/**
 * LockdownStatusView — current emergency lockdown state.
 * Mirrors core/rpc/views/settings.LockdownStatusView.
 * (fleet-emergency-lockdown-01NDFSEX12 WP02)
 */
export interface LockdownStatusView {
  /** true when a fleet-issued emergency lockdown is in effect. */
  active: boolean;
  /** Admin-supplied reason text; empty when not active or no reason given. */
  reason: string;
}

// ── Fleet telemetry opt-in types (fleet-integrity-observability WP09) ────────

/**
 * TelemetryOptInView — per-class telemetry opt-in record from the fleet store.
 * Mirrors core/rpc/views/settings.TelemetryOptInView.
 * (harness-fleet-sync-activation-01NSYNC01 gap #4 / fleet-integrity-observability WP09)
 */
export interface TelemetryOptInView {
  /** One of the seven telemetry classes (e.g. "model_calls", "tool_usage"). */
  class: string;
  optedIn: boolean;
  /** RFC3339 timestamp of last opt-in change, or undefined. */
  optedAt?: string;
  /** "user_self" | "admin_default" | etc. */
  source?: string;
}

// ── Fleet team tree (kenaz-fleet spec 018 H-1) ──────────────────────────────

/**
 * FleetTeamView — one of the caller's Fleet teams, placed in the team tree.
 * Mirrors core/rpc/views/settings.FleetTeamView. `id` is the key; `name`
 * and `slug` are labels, shown as Fleet serves them. A team is never put
 * on telemetry.
 */
export interface FleetTeamView {
  id: string;
  name: string;
  /** The org's default team: the root of the tree. */
  is_default: boolean;
  /** The caller's role on the team ("member" | "lead"); absent on an older Fleet. */
  role?: string;
  /** The team this one is drawn under; absent for the root and the top of a rootless list. */
  parent_team_id?: string;
  /** Indent level as drawn: 0 for the root, 1 directly under it. */
  tree_depth: number;
  /** Announced by spec 018, not served yet. */
  slug?: string;
  /** "direct" | "inherited" — announced by spec 018, not served yet. */
  membership?: string;
}

// ── Unit sync types (fleet-integrity-observability WP08) ────────────────────

/**
 * UnitConflictView — one unresolved same-unit pull conflict surfaced by the
 * UnitSyncer. Mirrors core/rpc/views/fleet.UnitConflictView.
 */
export interface UnitConflictView {
  unit_id: string;
  node_id: string;
  local_version: number;
  synced_version: number;
  server_version: number;
}

/**
 * UnitSyncStatusView — snapshot of the UnitSyncer state.
 * Mirrors core/rpc/views/fleet.UnitSyncStatusView.
 * (fleet-integrity-observability WP08)
 */
export interface UnitSyncStatusView {
  cursor: string;
  /** RFC3339 timestamp of the last successful pull, or empty. */
  lastPullAt: string;
  /** Most recent pull error, or empty. */
  lastPullErr: string;
  /** Most recent push error, or empty. */
  lastPushErr: string;
  pushCount: number;
  pullCount: number;
  conflictCount: number;
  /** Pulled nodes skipped because they are not unit kinds (WP03). */
  skippedUnknownKinds?: number;
  /** Unit nodes the local store refused as invalid. */
  skippedInvalid?: number;
  /** Dirty units refused before the wire (artifact / capability metadata). */
  pushRefused?: number;
  /** load_policy=always units held: identity roles unknown (re-sign-in). */
  pushHeldLoadAlways?: number;
  /** Case-variant "_unit" metadata keys stripped before push. */
  strippedUnitKeys?: number;
  /** Pulled tombstones that removed a shared unit the user does not own. */
  tombstonesApplied?: number;
  /** Subset of tombstonesApplied whose unit had un-pushed local edits. */
  tombstoneDroppedLocalEdits?: number;
  /** Tombstones for the user's OWN units: kept here as personal. */
  tombstonesDemoted?: number;
  /** Tombstones held in the latest pull (unit kept; retried automatically) until the account is confirmed. */
  tombstonesHeldIdentityUnknown?: number;
}

// ── Catalog types (fleet-share-and-sync-01NDFSEX14 WP02) ────────────────────

/**
 * CatalogPublishInput — input to Catalog_Publish.
 * Mirrors core/rpc/views/catalog.PublishInput.
 */
export interface CatalogPublishInput {
  kind: 'workflow' | 'agent_pack' | 'bundle' | string;
  slug: string;
  version: string;
  description: string;
  visibility: 'private' | 'team' | 'org_public' | string;
  /** JSON-serialised opaque payload (workflow/pack/bundle definition). */
  payload_json: string;
}

/**
 * CatalogFilter — optional filter for Catalog_List.
 * Mirrors core/rpc/views/catalog.CatalogFilter.
 */
export interface CatalogFilter {
  kind?: string;
  visibility?: string;
}

/**
 * CatalogItemView — a catalog item as seen by the frontend.
 * Mirrors core/rpc/views/catalog.CatalogItemView.
 */
export interface CatalogItemView {
  id: string;
  kind: string;
  slug: string;
  version: string;
  description: string;
  visibility: string;
  /** RFC3339 timestamp; absent if never published. */
  published_at?: string;
  /** true when this version is installed in the local DataDir. */
  installed: boolean;
  /** Org lifecycle of this version; absent = active (skill-library-01SKLIB01). */
  lifecycle?: string;
  lifecycle_reason?: string;
  superseded_by?: string;
}

// ── Sync types (fleet-share-and-sync-01NDFSEX14 WP05) ───────────────────────

/**
 * SyncStatusView — per-category sync state.
 * Mirrors core/rpc/views/sync.SyncStatusView.
 */
export interface SyncStatusView {
  category: string;
  enabled: boolean;
  /** RFC3339; absent if never pushed. */
  last_push_at?: string;
  /** RFC3339; absent if never pulled. */
  last_pull_at?: string;
  /** Non-empty when the last push/pull errored. */
  last_error?: string;
  /**
   * Which layers this kind participates in ("user" | "org" | "team"),
   * read from the SyncKind registry. Empty when no registry is wired or
   * this category has no registration (fleet-generic-sync-framework-
   * 01NSYNC02 WP06, FR-007).
   */
  scopes?: string[];
  /**
   * RFC3339 timestamp of this kind's most recent successful org_config
   * apply, or absent if it has never been org-provisioned on this
   * device. The WP03 generic org-provenance signal.
   */
  org_applied_at?: string;
  /**
   * True when the category is enabled but its upload waits for the user's
   * one-time confirmation (Sync_ConfirmUploads). Pulls still run.
   */
  awaiting_confirmation?: boolean;
  /** True when Fleet does not accept this category; it stays on this device. */
  local_only?: boolean;
  /**
   * True when another device changed this category after this one last
   * synced, so this device's change was not uploaded. Push
   * (Sync_ForcePush) keeps this device's settings; Pull (Sync_ForcePull)
   * takes the other device's. Automatic sync leaves it alone until then.
   */
  conflict?: boolean;
  /**
   * True when personal sync for this category is not built yet
   * (fleet.SyncKind.UserSyncNotBuilt — provider_profiles, mcp_recipes):
   * nothing is uploaded or applied, so the panel offers no toggle and the
   * upload confirmation never lists it.
   */
  not_syncing_yet?: boolean;
  /**
   * Non-empty when this category's uploads are held because the settings
   * that record the upload confirmation could not be read. Confirming
   * cannot fix it, so awaiting_confirmation is false on such a row.
   */
  uploads_blocked_reason?: string;
  /**
   * True when uploads_blocked_reason is set because the settings file itself
   * cannot be read. The UI then offers "Reset settings"
   * (Settings_ResetUnreadable).
   */
  settings_unreadable?: boolean;
}

/**
 * SettingsResetUnreadableResult — Settings_ResetUnreadable's answer
 * (Go: settings.ResetUnreadableResult). backupPath is where the unreadable
 * settings.json was kept (settings.json.corrupt-<UTC timestamp>).
 */
export interface SettingsResetUnreadableResult {
  backupPath: string;
}

/**
 * PendingMCPSecret — an MCP that arrived via sync but needs credentials.
 * Mirrors core/rpc/views/sync.PendingMCPSecret.
 */
export interface PendingMCPSecret {
  mcp_id: string;
  recipe_id: string;
  /** env var names the user must supply before the MCP can start. */
  requires_secret_keys: string[];
}

// ── Fleet Sites (fleet-sites-harness sites-ui-01NSITE06) ─────────────────────

/**
 * SiteSummary — a single deployed site as returned by Sites_List / Sites_Status.
 * Mirrors core/rpc/views/sites.SiteSummary.
 */
export interface SiteSummary {
  name: string;
  kind: 'static' | 'dynamic';
  url: string;
  status: string;
  /** RFC3339; absent/zero for never-deployed. */
  deployedAt?: string;
}

/**
 * SiteEnvEntry — one declared env var NAME + metadata for a site
 * (fleet-enforcement-truth-01PMZ505 WP09). Never carries a value —
 * Sites_EnvList is read-only over names; Sites_EnvSet is the only way to
 * set one, and it is write-only (core/fleet/sites.go's SiteEnvEntry doc:
 * "Values are never returned"). Mirrors core/rpc/views/sites.SiteEnvEntry.
 */
export interface SiteEnvEntry {
  name: string;
  description?: string;
  /** RFC3339; absent/zero when never set. */
  setAt?: string;
}

/**
 * DeployProgressEvent — emitted on the "sites:deploy:progress" topic
 * while Sites_Deploy is running. Mirrors core/rpc/views/sites.DeployProgressEvent.
 */
export interface DeployProgressEvent {
  stage: string;
  message: string;
  url?: string;
}

/**
 * BootHealthReport carries per-subsystem init error strings from the
 * harness boot phase. A non-empty field means that subsystem failed to
 * start; empty means healthy (FR-008 / agent-loop-robustness-parity WP08).
 * Mirrors core/rpc.BootHealthReport.
 *
 * permissionsInitError (trust-surfaces-that-fire-01PMZ202 WP24 review
 * finding) is non-empty when <DataDir>/mcp_servers.json existed but
 * failed to parse at boot — the resolver degrades to confirm_each for
 * every tool rather than silently defaulting to auto_allow, but the
 * user still needs to know their configured allow/deny rules are not
 * in force until the file is repaired.
 */
export interface BootHealthReport {
  mcpInitError?: string;
  skillsInitError?: string;
  fleetInitError?: string;
  permissionsInitError?: string;
}

// ── ACP peer management (acp-orchestration-integration-01NDFSEX06) ────────────

/**
 * ACPPeer — wire-safe view of a trusted peer profile.
 * Mirrors core/rpc/views/acp.Peer.
 */
export interface ACPPeer {
  id: string;
  cardFingerprint: string;
  transport: string;
  trustTier: string;
  endpointUrl: string;
  /** RFC3339; empty if never contacted. */
  lastSeen?: string;
  agentName?: string;
  agentDescription?: string;
}

/**
 * ACPEnvelopeTrace — wire-safe view of one envelope lifecycle event.
 * Mirrors core/rpc/views/acp.EnvelopeTrace.
 */
export interface ACPEnvelopeTrace {
  envelopeId: string;
  peerId: string;
  transport: string;
  /** "send" | "receive" */
  direction: string;
  /** "ok" | "denied_by_policy" | "transport_error" | "verify_rejected" */
  outcome: string;
  bytesIn: number;
  bytesOut: number;
  errorCode?: string;
  /** RFC3339Nano */
  createdAt: string;
}

/**
 * ACPDispatchResult — returned by ACP_Dispatch.
 * Mirrors core/rpc/views/acp.DispatchResult.
 */
export interface ACPDispatchResult {
  envelopeId: string;
}

/**
 * ACPTrustResult — returned by ACP_TrustPeer.
 * Mirrors core/rpc/views/acp.TrustResult.
 */
export interface ACPTrustResult {
  peerId: string;
  trustTier: string;
}

// ── ContextSync (fleet-context-sync-01NDFSEX15 WP07) ─────────────────────────
// These types mirror the Go view structs in core/rpc/views/contextsync.

/**
 * FleetSessionSyncStatus — returned by SessionSync_Toggle / SessionSync_ResumeFrom.
 * Mirrors contextsync.SessionSyncStatus.
 *
 * Named with "Fleet" prefix to avoid colliding with the existing
 * ContextSyncStatusView (context-graph sync, different subsystem).
 */
export interface FleetSessionSyncStatus {
  sessionID: string;
  enabled: boolean;
  /** Number of events replayed from the fleet stream. */
  resumedCount: number;
  lastSeq: number;
  /** RFC3339 timestamp of last successful sync, or empty. */
  lastSyncAt: string;
}

/**
 * FleetArtifactClassOptionsView — per-artifact-class opt-in for project sync.
 * Mirrors contextsync.ArtifactClassOptionsView.
 */
export interface FleetArtifactClassOptionsView {
  /** Map of artifact class name → enabled. */
  classes: Record<string, boolean>;
}

/**
 * FleetProjectSyncStatus — returned by ProjectSync_Toggle / ProjectSync_SetArtifactClass.
 * Mirrors contextsync.ProjectSyncStatus.
 */
export interface FleetProjectSyncStatus {
  projectID: string;
  enabled: boolean;
  lastSeq: number;
  /** RFC3339 timestamp of last successful sync, or empty. */
  lastSyncAt: string;
  artifactClasses: FleetArtifactClassOptionsView;
}

/**
 * FleetTeamMemberView — an entry returned by Handoff_ListTeam.
 * Mirrors contextsync.TeamMemberView.
 */
export interface FleetTeamMemberView {
  userID: string;
  displayName: string;
  email: string;
  /** Whether this member can receive session handoffs. */
  canReceive: boolean;
}

/**
 * FleetInboxItemView — one item in the handoff inbox (Handoff_Inbox).
 * Mirrors contextsync.InboxItemView EXACTLY (the previous shape here —
 * itemID/fromUserID/sessionTitle — never matched the wire; nothing read
 * it beyond the item count).
 */
export interface FleetInboxItemView {
  inboxItemID: string;
  sessionID: string;
  senderUserID: string;
  senderEmail: string;
  /** RFC3339 timestamp when the share was received. */
  receivedAt: string;
  /**
   * None of the item's key wraps targets a still-active device key of
   * this user (the device it was sent to was removed / its key rotated):
   * it can never be opened (device-keys-handoff-01DEVKH01).
   */
  undecryptable: boolean;
}

/**
 * FleetAcceptedSessionView — returned by Handoff_Accept.
 * Mirrors contextsync.AcceptedSessionView. No session content crosses the
 * RPC boundary — only the new local session's id and title.
 */
export interface FleetAcceptedSessionView {
  /** The new local session holding the shared transcript. */
  localSessionID: string;
  eventCount: number;
  title: string;
  /** True when this item was accepted before on this device (no re-fetch). */
  alreadyAccepted: boolean;
}

/**
 * FleetRecipientDeviceView — one receiving device of a teammate
 * (Handoff_RecipientDevices). Mirrors contextsync.RecipientDeviceView.
 * Fleet is a trusted key directory; the fingerprint is what a cautious
 * user compares out of band.
 */
export interface FleetRecipientDeviceView {
  keyID: string;
  /** sha256:<hex> of the device's handoff public key. */
  fingerprint: string;
  createdAt?: string;
}

/**
 * ComplianceStatus — current fleet audit archival state.
 * Mirrors core/rpc/views/compliance.ComplianceStatus.
 */
export interface ComplianceStatus {
  /** RFC3339 timestamp of last successful archive flush; empty if never. */
  lastArchivedAt: string;
  /** Approximate number of audit events awaiting archival. */
  pendingCount: number;
  /** True if a hash-chain continuity break was detected. Archival is halted. */
  chainBreak: boolean;
  /** Current retention window in days. */
  retentionDays: number;
  /** True when CapAuditLogImmuDB capability is active for this org tier. */
  enabled: boolean;
  /**
   * True when the org's plan includes the archive but Fleet has turned it
   * off for the org (legal D173). Show "not available yet", never "upgrade".
   */
  archiveWithheld?: boolean;
  /** True when the background archiver goroutine is running. */
  archiverRunning: boolean;
  /**
   * Why a stopped archiver is stopped, when known. "endpoint_unsupported":
   * the connected fleet server has no audit-append route — local audit is
   * unaffected; archival resumes on the next fleet sign-in.
   */
  stoppedReason?: string;
  /** "payload_too_large": fleet refused a batch (413); paused until next sign-in. */
  pausedReason?: string;
  /** Events fleet refused per-event (skipped, not archived). */
  rejectedEvents?: number;
}

// ── Capabilities: the one install framework (install-framework-01DOGF0B) ───
//
// Wire shapes of core/install (served by the Capability_* bindings). Field
// names are the Go json tags verbatim — the generated wailsjs models use
// the same spelling, so no adapter sits between them.

/** One install path. The four fleet catalog kinds keep their wire values. */
export type CapabilityKind = 'mcp_recipe' | 'skill' | 'workflow' | 'bundle' | 'agent_pack';

/** FR-4 source filter. */
export type CapabilitySource = 'builtin' | 'registry' | 'org_catalog' | 'team_catalog' | 'local';

export type CapabilityRequirementKind = 'key' | 'oauth' | 'directory' | 'config' | 'consent' | 'file';

/** One input an install needs; `satisfied` = the device already holds it. */
export interface CapabilityRequirement {
  kind: CapabilityRequirementKind;
  name: string;
  display?: string;
  required: boolean;
  satisfied: boolean;
}

/** Installed state AS THE RUNTIME CONSUMER REPORTS IT — never a side flag. */
export interface CapabilityState {
  installed: boolean;
  version?: string;
  update_available?: boolean;
  /** The consumer that confirmed it, e.g. "MCP supervisor". */
  consumer?: string;
  /** Consumer-specific status text (e.g. "running"). */
  detail?: string;
}

export interface CapabilityItem {
  kind: CapabilityKind;
  id: string;
  version?: string;
  name: string;
  description?: string;
  category?: string;
  source: CapabilitySource;
  keywords?: string[];
  state: CapabilityState;
  read_only?: boolean;
  read_only_reason?: string;
  requirements?: CapabilityRequirement[];
  /**
   * The fleet catalog version's org lifecycle (skill-library-01SKLIB01):
   * "deprecated", "revoked", or a future state shown verbatim. Absent =
   * active / not a catalog item. Mirrors install.Item.Lifecycle.
   */
  lifecycle?: string;
  lifecycle_reason?: string;
  superseded_by?: string;
}

/** A source a provider could not list — rendered as a reason row (P-5). */
export interface CapabilityUnavailable {
  kind: CapabilityKind;
  source: CapabilitySource | '';
  /** Stable code: "signed_out" | "fleet_disabled" | "error" | … */
  reason: string;
  message?: string;
}

export interface CapabilityListing {
  items: CapabilityItem[];
  unavailable?: CapabilityUnavailable[];
}

export interface CapabilityFilter {
  kind?: CapabilityKind;
  source?: CapabilitySource;
  query?: string;
}

/** Payload of `capability:installed` / `capability:uninstalled`. */
export interface CapabilityEvent {
  kind: CapabilityKind;
  id: string;
  version?: string;
  installed: boolean;
  via: 'install' | 'update' | 'uninstall' | 'flow';
  verify_method?: 'builtin' | 'local' | 'signature';
  verified: boolean;
  verify_reason?: string;
  consumer?: string;
}

// ── tool-context-budget-01TCBUD01 WP02 ────────────────────────────────
// Wire shapes of core/toolexposure (Settings_/Projects_/Sessions_
// {Get,Set}ToolExposure). Field names match the Go JSON tags.

/** How much of a tool the model sees on a call (spec §2.1). */
export type ToolExposureTier = 'full' | 'summary' | 'off';

/** One server's setting at one layer; `tools` is keyed by bare tool name. */
export interface ToolServerExposure {
  tier?: ToolExposureTier;
  tools?: Record<string, ToolExposureTier>;
}

/** One layer's tier settings (user, project or session). */
export interface ToolExposure {
  servers?: Record<string, ToolServerExposure>;
}

/** One tool a session has loaded on demand. */
export interface ToolActivation {
  name: string;
  server: string;
  lastUsedTurn: number;
  sticky: boolean;
}

/**
 * The user's tool-exposure settings. schemaBudgetTokens /
 * activationTtlTurns are the stored values (0 = harness default) and are
 * what a write persists; the effective* fields are read-only (what
 * applies today) and are ignored on write, so writing back an unedited
 * read never pins the current default.
 */
export interface ToolExposureSettings {
  exposure: ToolExposure;
  schemaBudgetTokens: number;
  activationTtlTurns: number;
  effectiveSchemaBudgetTokens: number;
  effectiveActivationTtlTurns: number;
  /** Read-only: the organisation's entries; ignored on write. */
  org: ToolExposureOrg;
}

/**
 * One organisation entry (Go toolexposure.OrgSetting, WP07). `tool` is
 * the bare tool name; absent means the server-wide tier. `pinned` entries
 * are read-only ("set by your organisation", pinnedBy "org"); unpinned
 * ones are org defaults the user may override.
 */
export interface ToolExposureOrgSetting {
  server: string;
  tool?: string;
  tier: ToolExposureTier;
  pinned: boolean;
  pinnedBy?: 'org';
}

/**
 * The organisation's tool-exposure entries from the last applied fleet
 * config bundle (read-only). schemaBudgetTokens is 0 when the budget is
 * not pinned; bundleId is 0 when no bundle carries the section.
 */
export interface ToolExposureOrg {
  settings: ToolExposureOrgSetting[];
  schemaBudgetTokens: number;
  bundleId: number;
}

/** A session's override layer and activated set, plus the org's entries. */
export interface SessionToolExposure {
  exposure: ToolExposure;
  activations: ToolActivation[];
  /** Read-only: the organisation's entries. */
  org: ToolExposureOrg;
}

/** One requested name Sessions_LoadTools could not load, and why. */
export interface LoadToolsNotLoaded {
  name: string;
  reason: string;
}

/**
 * Sessions_LoadTools result (Go loadtools.Result): loaded tools counted
 * per server (named in `loaded` only when there are at most 10), tools
 * that arrive only from the next turn, every name that was not loaded
 * with its reason, and a one-line summary.
 */
export interface LoadToolsResult {
  loaded: string[];
  loaded_by_server: Record<string, number>;
  next_turn?: string[];
  not_loaded: LoadToolsNotLoaded[];
  summary: string;
}

// ── tool-context-budget-01TCBUD01 WP06 ────────────────────────────────
// Tools_SchemaCosts wire shapes (Go loadtools.ServerCost / ToolCost).

/** The layer that decided a tool's tier (Go toolexposure.Level). */
export type ToolExposureLevel =
  | 'org_pin'
  | 'session'
  | 'project'
  | 'user'
  /** An organisation entry marked pinned:false: below the user layer (WP07). */
  | 'org_default'
  | 'default'
  /** The organisation added the tool to the hot set (hot_set_extra): always full (WP07). */
  | 'org_hot_set'
  | 'invariant'
  | '';

/** One tool's schema cost and resolved tier; `name` is the bare tool name. */
export interface ToolSchemaCost {
  name: string;
  tokenEst: number;
  tier: ToolExposureTier;
  source: ToolExposureLevel;
  activated: boolean;
  /** True when a call in this scope sends this tool's schema. */
  sendable: boolean;
  /** One of the built-in hot set (full by harness default). */
  hot: boolean;
}

/**
 * One server's schema cost and resolved tier in one scope. `tier` is
 * 'mixed' when its tools differ; `source` is '' when they came from
 * different layers. A server that is not running reports no tools.
 */
export interface ServerSchemaCost {
  server: string;
  state: string;
  running: boolean;
  toolCount: number;
  tokenEst: number;
  tier: ToolExposureTier | 'mixed';
  source: ToolExposureLevel;
  /** An organisation pin decided at least one tool's tier. */
  pinned: boolean;
  /** Tokens of the tools a call in this scope sends. */
  sendableTokenEst: number;
  tools: ToolSchemaCost[];
}

/**
 * Launch spec L09: the host policy default (core/rpc/policy_default.go
 * PolicyDefaultView). "starter": reads and edits inside the workspace run
 * without asking; shell commands, web requests and writes outside the
 * workspace ask. "legacy": the behaviour before the starter policy, kept
 * on installs that predate it until the person accepts the new default.
 * "workbench": served mode, where the VM is the boundary.
 */
export interface PolicyDefaultView {
  mode: 'starter' | 'legacy' | 'workbench' | string;
  noticeSeen: boolean;
  upgraded: boolean;
}
