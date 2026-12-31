/**
 * harnessClient — the typed wrapper over `window.go.rpc.Bindings`.
 *
 * This is the ONLY module that knows about the Wails-generated surface.
 * Components and composables consume the nested view-scoped client objects
 * (e.g., `client.sessions.list()`); ESLint forbids `wailsjs/*` imports
 * outside this file (FR-007 / C-001 / plan §4.1).
 *
 * The Wails-generated bindings live under `frontend/wailsjs/go/rpc/Bindings`
 * once `wails generate module` runs against the `Bindings` struct. Until
 * regeneration, `WailsBindings` resolves through the runtime-attached
 * `window.go.rpc.Bindings` object Wails injects at boot. Both paths flow
 * through the same `WailsBindingsLike` interface so swapping in a fake
 * client is purely a TypeScript concern.
 */

import { ServedTransport } from './servedTransport';
import { ServedUnsupportedError } from './errors';
import { dispatchServedEvent, SESSION_LIST_CHANGED_TOPIC } from './useServedEvents';
import { SERVED_STREAM_TOPICS } from './servedStreamTopics.gen';

import type {
  AutonomyLayer,
  ResolvedAutonomy,
  ReasoningConfig,
  WireSessionKnobs,
  Session,
  SiteSummary,
  SiteEnvEntry,
  Project,
  DocumentSummary,
  DocumentRecord,
  DocumentPreview,
  KnowledgeSiteBuild,
  Provider,
  CredentialKey,
  AddProviderInput,
  TestResult,
  ModelInfo,
  MCPServer,
  MCPTestResult,
  MCPToolPolicy,
  MCPToolPolicyRule,
  A2ACard,
  Job,
  SecretReference,
  ContextEntry,
  ContextNode,
  Attachment,
  AttachmentAddInput,
  AttachmentScopeKind,
  ModuleAttachment,
  Bundle,
  TrustAnchor,
  InstallTrustAnchorRequest,
  ContentBlock,
  Denial,
  AuditEntry,
  AuditFilter,
  VerifyChainResult,
  AuditFilterQuery,
  SavedAuditQuery,
  AuditExportOptions,
  ShellStatus,
  AppInfo,
  CompactionOverheadInfo,
  Settings,
  Theme,
  ListMessagesResult,
  ResumeMessageResult,
  Message,
  MessageRole,
  MemoryChunk,
  MemoryListFilter,
  MemoryScopeKind,
  MemoryJournalEntry,
  MemoryPruneStats,
  MemoryPrunePreview,
  MemoryHealthSnapshot,
  MemoryCaptureRateSnapshot,
  MemoryEmbedderEligibility,
  Hook,
  BuiltinDescriptor,
  DryRunResult,
  Recipe,
  RecipeAuth,
  PrimaryAuth,
  RecipeCategory,
  RecipeListing,
  RecipeSource,
  RecipeState,
  RecipeStatus,
  HealthEntry,
  MissingPrereq,
  EnvKey,
  ConfigOption,
  ConfigKind,
  Artifact,
  ArtifactFilter,
  ArtifactScope,
  ArtifactWithBytes,
  SlashCommandInfo,
  SlashExecuteResult,
  UserCommand,
  UserCommandSummary,
  SlashRunResult,
  SkillItem,
  FeatureFlagInfo,
  Corpus,
  CorpusFile,
  CorpusChunk,
  CorpusIngestStatus,
  CorpusIngestOptions,
  CorpusCreateRequest,
  CorpusRetrieveRequest,
  CorpusRetrieveResponse,
  GraphInfo,
  GraphScope,
  GraphSpec,
  GraphValidationResult,
  GraphEdgeRef,
  GraphEdgeCheckResult,
  GraphRunStatus,
  GraphRunTraceEvent,
  GraphStartRunRequest,
  GraphStartRunResponse,
  NodeManifestSummary,
  NodeManifestDetail,
  NodeReloadResult,
  NodeUserOverrideInfo,
  NodeDoctorReport,
  CompactionConfig,
  CompactionCustomStrategy,
  CompactionEffectiveConfig,
  CompactionLayer,
  CompactionManualOpts,
  CompactionManualResult,
  CompactionScopeKey,
  CompactionTierExplain,
  RiskRaterBenchmark,
  Branch,
  BranchCreateOptions,
  BranchStatusInfo,
  BranchRecommendedModel,
  ReintegrationProposal,
  ReintegrationCommitOptions,
  BranchReintegrationProposal,
  BranchReintegrationCommitOpts,
  MCPImportRequest,
  MCPImportResponse,
  MCPImportEntry,
  MCPImportStatus,
  MCPTranslationReport,
  MCPImportWrotePath,
  MCPSaveCustomRecipeRequest,
  PermissionGrant,
  PermissionRequest,
  PermissionMode,
  SessionUsage,
  ModelCall,
  ModelCallTelemetrySettings,
  FleetDeviceNameSettings,
  SettingsResetUnreadableResult,
  MLLocalActivity,
  TurnRun,
  DriftReport,
  PolicyFileDetail,
  ParseResult,
  PolicyFile,
  PolicyDecision,
  NarrativeJobStatus,
  NarrativeMetrics,
  AttachmentLimitsView,
  RotationResult,
  ScoredChunk,
  RetrievalReport,
  ChunkProvenance,
  ExportResult,
  LocalRuntimeInfo,
  LocalRuntimeConfigResult,
  CustomTemplateSummary,
  CustomProbeRequest,
  CustomProbeResult,
  FallbackChain,
  FallbackChainSummary,
  FleetIdentity,
  FleetProfileInfo,
  FleetSessionView,
  MemorySyncStatus,
  MemberNotices,
  MLStatus,
  PendingApprovals,
  CapabilitiesView,
  FleetConfigPullStatusView,
  FleetHealthView,
  LockdownStatusView,
  ContextPublishRequest,
  ContextPublishResult,
  ContextPromoteResult,
  ContextSyncStatusView,
  ContextSearchHitView,
  ContextExportView,
  CatalogPublishInput,
  CatalogItemView,
  CatalogFilter,
  CapabilityFilter,
  CapabilityItem,
  CapabilityKind,
  CapabilityListing,
  SyncStatusView,
  PendingMCPSecret,
  BootHealthReport,
  TaskRow,
  LineRow,
  ACPPeer,
  ACPEnvelopeTrace,
  ACPDispatchResult,
  ACPTrustResult,
  FleetSessionSyncStatus,
  FleetProjectSyncStatus,
  FleetArtifactClassOptionsView,
  FleetTeamMemberView,
  FleetInboxItemView,
  FleetAcceptedSessionView,
  FleetRecipientDeviceView,
  ComplianceStatus,
  ToolExposure,
  ToolExposureSettings,
  SessionToolExposure,
  LoadToolsResult,
  ServerSchemaCost,
  PolicyDefaultView,
} from './types';

/**
 * ShellReadFileResult — wire shape returned by Shell_ReadFile. The
 * binding base64-encodes the file bytes so the frontend can hand
 * them straight to Attachments_AddMedia (image/PDF) or decode for
 * text-snapshot attachments.
 */
export interface ShellReadFileResult {
  dataBase64: string;
  mediaType: string;
}

/** Wire shape returned by Settings_GetEmbedderConfig. */
export interface EmbedderConfigResult {
  /** Profile ID of the embedder provider; empty = auto-pick. */
  profileId: string;
  /** Model override; empty = per-Kind default. */
  modelOverride: string;
}

/**
 * Minimal shape of the runtime-attached bindings. The full surface is
 * generated by Wails; we duck-type only what the client uses so the
 * frontend builds without `wails generate module` having run.
 */
interface WailsBindingsLike {
  ShellStatus(): Promise<ShellStatus>;
  AppInfo(): Promise<AppInfo>;
  /**
   * CompactionOverhead — chat-turn-integrity-01PMZ606 WP12. Hand-declared
   * here (not in wailsjs/go/rpc/Bindings.d.ts) per the established
   * WailsBindingsLike convention: `wails generate module` opens a REAL
   * database (see CLAUDE.md's tooling footguns) and is never run by an
   * agent, so a new Go-side binding is declared by hand on this
   * interface until the next real `wails generate module` regenerates
   * the file for real.
   */
  CompactionOverhead(): Promise<CompactionOverheadInfo>;
  LoadRoute(): Promise<string>;
  SaveRoute(route: string): Promise<void>;
  LogRouteChange(from: string, to: string): Promise<void>;
  LoadTheme(): Promise<string>;
  SaveTheme(theme: string): Promise<void>;

  Sessions_List(): Promise<Session[]>;
  Sessions_Get(id: string): Promise<Session>;
  Sessions_Create(name: string): Promise<Session>;
  Sessions_Rename(id: string, name: string): Promise<void>;
  Sessions_Delete(id: string): Promise<void>;
  Sessions_Reorder(ids: string[]): Promise<void>;
  Sessions_StartStream(id: string): Promise<string>;
  Sessions_StopStream(id: string): Promise<void>;
  Sessions_ListMessages(id: string): Promise<Message[]>;
  Sessions_ListMessagesActive(id: string): Promise<ListMessagesResult>;
  Sessions_ListMessagesAll(id: string): Promise<ListMessagesResult>;
  Sessions_AppendMessage(
    id: string,
    role: MessageRole,
    content: string,
  ): Promise<Message>;
  Sessions_SendMessageWithBlocks(
    id: string,
    contentBlocks: ContentBlock[],
  ): Promise<Message>;
  Sessions_SaveDraft(id: string, draft: string): Promise<void>;
  Sessions_LoadDraft(id: string): Promise<string>;
  Sessions_SaveScrollPosition(id: string, pos: number): Promise<void>;
  Sessions_LoadScrollPosition(id: string): Promise<number>;
  Sessions_SetSystemPrompt(
    id: string,
    content: string,
    kind: 'system' | 'user_seed',
  ): Promise<void>;
  Sessions_MoveToProject(id: string, projectID: string): Promise<void>;
  Sessions_ResumeMessage(
    sessionID: string,
    messageID: string,
  ): Promise<ResumeMessageResult>;
  /** Returns the cumulative token + cost aggregate (token-cost-telemetry WP03). */
  Sessions_GetUsage(id: string): Promise<SessionUsage>;
  // ── llm-call-telemetry-01LLMTEL01 WP02 ──────────────────────────────
  Sessions_ModelCalls(id: string, limit: number): Promise<ModelCall[] | null>;
  Settings_GetModelCallTelemetry(): Promise<ModelCallTelemetrySettings>;
  Settings_SetModelCallTelemetry(mc: ModelCallTelemetrySettings): Promise<void>;
  // ── Fleet ER-43: device display name ────────────────────────────────
  Settings_GetFleetDeviceName(): Promise<FleetDeviceNameSettings>;
  Settings_SetFleetDeviceName(dn: FleetDeviceNameSettings): Promise<void>;
  /** "Reset settings" recovery for an unreadable settings.json. Desktop-only. */
  Settings_ResetUnreadable(): Promise<SettingsResetUnreadableResult>;
  // ── ml-producer-01MLPRD01 WP11 ──────────────────────────────────────
  Settings_GetMLLocalActivity(): Promise<MLLocalActivity>;
  Settings_SetMLLocalActivityRetention(days: number): Promise<MLLocalActivity>;
  Settings_DeleteMLLocalActivity(): Promise<MLLocalActivity>;
  /** Turn -> run links (agentgraph-settings-linkage-01DOGF0D WP03). Desktop-only. */
  Sessions_TurnRuns(sessionID: string): Promise<TurnRun[]>;
  Sessions_SaveAsArtifact(
    sessionID: string,
    messageID: string,
    title: string,
    rangeStart: number,
    rangeEnd: number,
  ): Promise<Artifact>;
  Sessions_SuggestTitle(id: string): Promise<string>;
  Sessions_ClearTitle(id: string): Promise<void>;
  /** Export a session to the local filesystem (session-export-01NDFSEX05 WP02). */
  Sessions_Export(sessionId: string, format: string): Promise<ExportResult>;

  Artifacts_List(filter: ArtifactFilter): Promise<Artifact[]>;
  Artifacts_Get(id: string): Promise<WireArtifactWithBytes>;
  Artifacts_Promote(
    id: string,
    newScopeKind: string,
    newScopeID: string,
  ): Promise<Artifact>;
  Artifacts_Delete(id: string): Promise<void>;
  Artifacts_SaveAs(id: string, suggestedName: string): Promise<string>;

  Projects_List(): Promise<Project[]>;
  Projects_Get(id: string): Promise<Project>;
  Projects_Create(name: string, description: string): Promise<Project>;
  Projects_Rename(id: string, name: string): Promise<void>;
  Projects_UpdateDescription(id: string, description: string): Promise<void>;
  Projects_Delete(id: string, deleteSessions: boolean): Promise<void>;
  Projects_AddSession(projectID: string, sessionID: string): Promise<void>;
  Projects_RemoveSession(sessionID: string): Promise<void>;
  Projects_ListSessions(projectID: string): Promise<Session[]>;
  // ── documents (contracts/documents-rpc.md) ─────────────────────────
  // Hand-declared per the convention documented on CompactionOverhead
  // above: no agent runs `wails generate module`.
  Documents_List(sessionID: string): Promise<DocumentSummary[]>;
  Documents_Get(sessionID: string, id: string): Promise<DocumentRecord>;
  Documents_Create(sessionID: string, title: string, body: string): Promise<DocumentRecord>;
  Documents_Update(
    sessionID: string,
    id: string,
    baseVersion: number,
    body: string,
  ): Promise<DocumentRecord>;
  Documents_Preview(body: string): Promise<DocumentPreview>;
  Documents_BuildSite(
    sessionID: string,
    slug: string,
    title: string,
    documentIDs: string[],
  ): Promise<KnowledgeSiteBuild>;
  Documents_ExportsDir(): Promise<{ dir: string }>;
  // ── autonomy-dial-01KR3M2A WP03 ─────────────────────────────────────
  Settings_GetAutonomy(): Promise<AutonomyLayer>;
  Settings_SetAutonomy(layer: AutonomyLayer): Promise<void>;
  Projects_GetAutonomy(projectID: string): Promise<AutonomyLayer>;
  Projects_SetAutonomy(projectID: string, layer: AutonomyLayer): Promise<void>;
  Sessions_GetAutonomy(sessionID: string): Promise<AutonomyLayer>;
  Sessions_SetAutonomy(sessionID: string, layer: AutonomyLayer): Promise<void>;
  Sessions_ResolveAutonomy(sessionID: string): Promise<ResolvedAutonomy>;
  /**
   * Sessions_{Get,Set}KnobsDefault — model-settings-reach-the-model-
   * 01PMZ101 UNIT-6 / WP10. Hand-declared here (not in
   * wailsjs/go/rpc/Bindings.d.ts) per the CompactionOverhead precedent
   * above: `wails generate module` opens a REAL database and was not run
   * for this change — see core/rpc/bindings.go's matching doc comment.
   * The wire shape is WireSessionKnobs (snake_case, matching Go
   * llm.RequestKnobs' own JSON tags), NOT the camelCase ReasoningConfig
   * SessionTunePanel edits — getKnobsDefault/setKnobsDefault below do
   * the translation, the same class of fix as cmd_effort.go's
   * reasoningKnobMetadata.
   */
  Sessions_GetKnobsDefault(id: string): Promise<WireSessionKnobs | null>;
  Sessions_SetKnobsDefault(
    id: string,
    knobs: WireSessionKnobs | null,
  ): Promise<void>;
  // ── tool-context-budget-01TCBUD01 WP02 ──────────────────────────────
  Settings_GetToolExposure(): Promise<ToolExposureSettings>;
  Settings_SetToolExposure(settings: ToolExposureSettings): Promise<void>;
  Projects_GetToolExposure(projectID: string): Promise<ToolExposure>;
  Projects_SetToolExposure(
    projectID: string,
    exposure: ToolExposure,
  ): Promise<void>;
  Sessions_GetToolExposure(sessionID: string): Promise<SessionToolExposure>;
  Sessions_SetToolExposure(
    sessionID: string,
    exposure: ToolExposure,
  ): Promise<void>;
  Sessions_LoadTools(
    sessionID: string,
    servers: string[],
    tools: string[],
    sticky: boolean,
  ): Promise<LoadToolsResult>;

  LLM_ListProviders(): Promise<Provider[]>;
  LLM_ListCredentialKeys(): Promise<CredentialKey[]>;
  LLM_StartStream(
    profileID: string,
    sessionID: string,
    modelOverride: string,
  ): Promise<string>;
  LLM_StopStream(id: string): Promise<void>;
  LLM_AddProvider(input: AddProviderInput): Promise<void>;
  LLM_UpdateProvider(input: AddProviderInput): Promise<void>;
  LLM_RemoveProvider(id: string): Promise<void>;
  LLM_TestProvider(id: string): Promise<TestResult>;
  LLM_ListModels(kind: string, plaintextApiKey: string): Promise<ModelInfo[]>;
  LLM_GetAttachmentLimits(
    provider: string,
    model: string,
  ): Promise<AttachmentLimitsView>;
  LLM_TestAndRotateKey(
    profileID: string,
    plaintextApiKey: string,
    source: string,
  ): Promise<RotationResult>;
  LLM_ResumeAfterKeyRotation(resumeToken: string): Promise<void>;
  LLM_TestProviderKey(
    kind: string,
    host: string,
    plaintextKey: string,
  ): Promise<import('./types').ProviderKeyTestResult>;
  LLM_ListDetectedLocalRuntimes(): Promise<LocalRuntimeInfo[]>;
  LLM_AutoConfigureLocalRuntime(kind: string): Promise<LocalRuntimeConfigResult>;
  LLM_RescanLocalRuntimes(): Promise<LocalRuntimeInfo[]>;
  Settings_GetLocalRuntimeRAMOverrideGB(): Promise<number>;
  Settings_SetLocalRuntimeRAMOverrideGB(gb: number): Promise<void>;
  LLM_ListCustomTemplates(): Promise<CustomTemplateSummary[]>;
  LLM_RecognizeTemplate(rawURL: string): Promise<{ matched: boolean; template?: CustomTemplateSummary }>;
  LLM_ProbeCustomEndpoint(in_: CustomProbeRequest): Promise<CustomProbeResult>;

  // model-fallback-routing-01NDFSEX04
  LLM_ListFallbackChains(): Promise<FallbackChainSummary[]>;
  LLM_LoadChain(id: string): Promise<FallbackChain>;
  LLM_SaveChain(chain: FallbackChain): Promise<void>;
  LLM_DeleteChain(id: string): Promise<void>;

  MCP_ListServers(): Promise<MCPServer[]>;
  MCP_StartStream(id: string): Promise<string>;
  MCP_StopStream(id: string): Promise<void>;
  MCP_HealthSnapshot(): Promise<Record<string, WireHealthEntry>>;
  MCP_SubscribeHealthChanges(): Promise<string>;
  MCP_TestRecipe(
    recipeID: string,
    env: Record<string, string>,
    config: Record<string, unknown>,
  ): Promise<MCPTestResult>;
  MCP_ImportClaudeDesktopConfig(
    req: MCPImportRequest,
  ): Promise<MCPImportResponse>;
  MCP_SaveCustomRecipe(
    req: MCPSaveCustomRecipeRequest,
  ): Promise<{ id: string }>;
  // trust-surfaces-that-fire-01PMZ202 WP24 (CHAT-05): the writer for the
  // static permission source. Read once at chassis boot — a write here
  // applies starting with the next restart.
  MCP_SetToolPolicy(
    server: string,
    tool: string,
    policy: string,
    reason: string,
  ): Promise<void>;
  MCP_ListToolPolicies(): Promise<MCPToolPolicyRule[]>;

  A2A_ListCards(): Promise<A2ACard[]>;
  A2A_StartStream(): Promise<string>;
  A2A_StopStream(id: string): Promise<void>;

  Workflow_ListJobs(): Promise<Job[]>;
  Workflow_StartStream(): Promise<string>;
  Workflow_StopStream(id: string): Promise<void>;

  Trust_ListSecretReferences(): Promise<SecretReference[]>;
  Trust_GetSecretReference(id: string): Promise<SecretReference>;
  Trust_ListAnchors(): Promise<TrustAnchor[]>;
  Trust_InstallAnchor(req: InstallTrustAnchorRequest): Promise<TrustAnchor>;

  Context_List(): Promise<ContextEntry[]>;
  Context_StartStream(): Promise<string>;
  Context_StopStream(id: string): Promise<void>;

  Contexts_List(): Promise<ContextNode>;
  Contexts_ListAll(): Promise<ContextNode>;
  Contexts_Get(path: string): Promise<string>;
  Contexts_Save(path: string, content: string): Promise<void>;
  Contexts_CreateFolder(path: string): Promise<void>;
  Contexts_AttachModule(
    scopeKind: string,
    scopeId: string,
    dirPath: string,
  ): Promise<ModuleAttachment>;
  Contexts_Rename(oldPath: string, newPath: string): Promise<void>;
  Contexts_Delete(path: string): Promise<void>;
  Contexts_RecentlyApplied(limit: number): Promise<string[]>;
  Contexts_RootPath(): Promise<string>;
  Contexts_ContextPublish(req: ContextPublishRequest): Promise<ContextPublishResult>;
  Contexts_ContextPromote(nodeID: string): Promise<ContextPromoteResult>;
  Contexts_ContextShareStates(nodeIDs: string[]): Promise<import('./types').ContextShareStateView[]>;
  Contexts_ContextSyncStatus(): Promise<ContextSyncStatusView>;
  // A-14 Tier 1: bound in bindings.go / Bindings.d.ts already; this
  // declaration was the missing type-safety site (controls-and-readouts
  // UNIT-11 / WP16).
  Contexts_ContextSearch(
    query: string,
    teamID: string,
    limit: number,
  ): Promise<ContextSearchHitView[]>;
  Contexts_ContextExport(teamID: string, format: string): Promise<ContextExportView>;

  Attachments_List(scopeKind: string, scopeID: string): Promise<Attachment[]>;
  Attachments_ListResolved(sessionID: string): Promise<Attachment[]>;
  Attachments_Add(input: AttachmentAddInput): Promise<Attachment>;
  Attachments_AddMedia(input: AttachmentAddMediaInput): Promise<Attachment>;
  Attachments_Remove(id: string): Promise<void>;
  Attachments_Reorder(
    scopeKind: string,
    scopeID: string,
    idsInOrder: string[],
  ): Promise<void>;
  Attachments_Refresh(id: string): Promise<Attachment>;

  Bundle_List(): Promise<Bundle[]>;
  Bundle_Get(id: string): Promise<Bundle>;
  // url is already part of the generated bundle.InstallRequest model
  // (frontend/wailsjs/go/models.ts — UNIT-6/UNIT-7's http_mirror
  // channel shipped it), just never reflected in this hand-written
  // WailsBindingsLike surface until UNIT-8 gave the frontend a second
  // channel to actually pass it for.
  Bundle_Install(req: { kind: string; path: string; url?: string }): Promise<Bundle>;
  Bundle_Remove(id: string): Promise<void>;

  Policy_Explain(input: Record<string, unknown>): Promise<Denial>;
  Policy_StartStream(): Promise<string>;
  Policy_StopStream(id: string): Promise<void>;

  Audit_ListEntries(filter: AuditFilter): Promise<AuditEntry[]>;
  Audit_VerifyEntry(id: string): Promise<boolean>;
  Audit_VerifyChain(fromID: string, toID: string): Promise<VerifyChainResult>;
  Audit_Filter(query: AuditFilterQuery): Promise<AuditEntry[]>;
  Audit_ListSavedQueries(): Promise<SavedAuditQuery[]>;
  Audit_SaveQuery(q: SavedAuditQuery): Promise<void>;
  Audit_DeleteQuery(id: string): Promise<void>;
  Audit_Export(opts: AuditExportOptions): Promise<string>;
  Audit_BulkPurge(eventIDs: string[]): Promise<void>;
  Audit_StartStream(filter: AuditFilter): Promise<string>;
  Audit_StopStream(id: string): Promise<void>;
  // ── Runtime logs (mission 01NLOGS01 WP04) ───────────────────────────────
  Logs_Tail(filter: LogFilter): Promise<LogRow[]>;

  Settings_Get(): Promise<Settings>;
  Settings_Set(s: Settings): Promise<void>;
  Settings_GetMemory(): Promise<boolean>;
  Settings_SetMemory(enabled: boolean): Promise<void>;
  Settings_GetWebFetchEnabled(): Promise<boolean>;
  Settings_SetWebFetchEnabled(enabled: boolean): Promise<void>;
  Settings_GetWebSearch(): Promise<boolean>;
  Settings_SetWebSearch(enabled: boolean): Promise<void>;
  Settings_GetBash(): Promise<boolean>;
  Settings_SetBash(enabled: boolean): Promise<void>;
  Settings_GetSaveArtifactEnabled(): Promise<boolean>;
  Settings_SetSaveArtifactEnabled(enabled: boolean): Promise<void>;
  Settings_GetMaxAgentTurns(): Promise<number>;
  Settings_SetMaxAgentTurns(turns: number): Promise<void>;
  // WP06 monthly-spend notification dial (token-cost-telemetry-01KQ8TD7)
  Settings_GetMonthlyCostNotifyUSD(): Promise<number>;
  Settings_SetMonthlyCostNotifyUSD(usd: number): Promise<void>;
  // WP08 permission dials
  Settings_GetPermissionMode(): Promise<string>;
  Settings_SetPermissionMode(mode: string): Promise<void>;
  Settings_GetPermissionCacheDangerousOps(): Promise<boolean>;
  Settings_SetPermissionCacheDangerousOps(enabled: boolean): Promise<void>;
  Settings_GetBashAllowlistMigrated(): Promise<boolean>;
  Settings_SetBashAllowlistMigrated(migrated: boolean): Promise<void>;
  Settings_GetPermissionsMigrationToastShown(): Promise<boolean>;
  Settings_SetPermissionsMigrationToastShown(shown: boolean): Promise<void>;
  // Launch spec L09 host policy default (desktop only).
  Settings_GetPolicyDefault?(): Promise<PolicyDefaultView>;
  Settings_SetPolicyDefault?(mode: string): Promise<void>;
  Settings_DismissPolicyDefaultNotice?(): Promise<void>;
  // WP05 credential-gate strictness dial
  Settings_GetCedarStrictCredentialMode(): Promise<boolean>;
  Settings_SetCedarStrictCredentialMode(enabled: boolean): Promise<void>;
  // builtin filesystem tool dials (builtin-filesystem-tools-01KR3N4P)
  Settings_GetFSReadEnabled(): Promise<boolean>;
  Settings_SetFSReadEnabled(enabled: boolean): Promise<void>;
  Settings_GetFSWriteEnabled(): Promise<boolean>;
  Settings_SetFSWriteEnabled(enabled: boolean): Promise<void>;
  // runtime filesystem-access request built-in toggle
  Settings_GetFSRequestAccessEnabled(): Promise<boolean>;
  Settings_SetFSRequestAccessEnabled(enabled: boolean): Promise<void>;
  // todo_write tool dial (builtin-tools-search-and-elicitation-01KZNP3D)
  Settings_GetTodoEnabled(): Promise<boolean>;
  Settings_SetTodoEnabled(enabled: boolean): Promise<void>;
  // MCP auto-restart dial. Wails-binding pair existed on the Go side
  // (core/rpc/bindings.go) and in wailsjs/go/rpc/Bindings.{d.ts,js} but
  // was never declared on this interface — type-safety hole until v0.8.x.
  Settings_GetMCPAutoRestart(): Promise<boolean>;
  Settings_SetMCPAutoRestart(enabled: boolean): Promise<void>;
  Settings_GetAutoTitleEnabled(): Promise<boolean>;
  Settings_SetAutoTitleEnabled(enabled: boolean): Promise<void>;
  /** Read the user's chat custom-instructions text (default empty). */
  Settings_GetChatCustomInstructions(): Promise<string>;
  /** Persist the user's chat custom-instructions text (empty clears it). */
  Settings_SetChatCustomInstructions(text: string): Promise<void>;
  /** Returns the persisted embedder provider profile ID and model override. */
  Settings_GetEmbedderConfig(): Promise<EmbedderConfigResult>;
  /** Persists the embedder provider selection and optional model override. */
  Settings_SetEmbedderConfig(profileID: string, modelOverride: string): Promise<void>;
  /** Returns the vendored risk-rater model comparison
   * (risk-rated-autonomy-01PMRA01, owner ruling 2026-09-15) the
   * risk-rater-model picker renders alongside each candidate model. */
  Settings_GetRiskRaterBenchmark(): Promise<RiskRaterBenchmark>;
  // per-message-token-meter-01KR3PQR
  Settings_GetShowPerMessageTokenMeter(): Promise<boolean>;
  Settings_SetShowPerMessageTokenMeter(enabled: boolean): Promise<void>;
  // multimodal-io-01KQ8TDF WP08 / FR-022 / FR-023
  Settings_GetMultimodalInput(): Promise<boolean>;
  Settings_SetMultimodalInput(enabled: boolean): Promise<void>;
  // multimodal-io-extended-01KQ8TD2 WP06 — generated image capture dials
  Settings_GetAutoCaptureGeneratedImages(): Promise<boolean>;
  Settings_SetAutoCaptureGeneratedImages(enabled: boolean): Promise<void>;
  Settings_GetMaxGeneratedImageBytes(): Promise<number>;
  Settings_SetMaxGeneratedImageBytes(bytes: number): Promise<void>;
  // provider-keychain-rotation-01KQ8TD9 WP07
  Settings_GetAutoResumeOnKeyRotation(): Promise<boolean>;
  Settings_SetAutoResumeOnKeyRotation(enabled: boolean): Promise<void>;
  // artifact-preview-binary-rendering-01KQ8TD5 WP07
  Settings_GetArtifactPreview(): Promise<{ enabled: boolean; maxBytes: number; timeoutMs: number }>;
  // fleet-auth-foundation-01NDFSEX08 WP05
  Settings_FleetSignIn(): Promise<FleetIdentity>;
  Settings_FleetSignOut(): Promise<void>;
  Settings_FleetSignInCancel(): Promise<void>;
  // kenaz-fleet ER-40: step-up before replacing this device's keys
  Settings_FleetDeviceKeysReauth(): Promise<void>;
  Settings_FleetRefreshIdentity(): Promise<FleetIdentity>;
  Settings_FleetProfile(): Promise<FleetProfileInfo>;
  // fleet-session-truth-01DOGF0A FR-1
  Settings_FleetSession(): Promise<FleetSessionView>;
  // fleet-capability-surface-01NDFSEX09 WP11
  Settings_FleetCapabilities(): Promise<CapabilitiesView>;
  Settings_FleetRefreshCapabilities(): Promise<CapabilitiesView>;
  // fleet-config-pull-01NDFSEX10 WP02
  Settings_FleetConfigPullStatus(): Promise<FleetConfigPullStatusView>;
  // fleet-emergency-lockdown-01NDFSEX12 WP02
  Settings_FleetLockdownStatus(): Promise<LockdownStatusView>;
  // fleet-integrity-observability WP02 — global fleet health indicator
  Settings_FleetHealth(): Promise<FleetHealthView>;

  Memory_ListChunks(filter: MemoryListFilter): Promise<MemoryChunk[]>;
  Memory_RememberMessage(
    sessionID: string,
    messageID: string,
    scope: string,
  ): Promise<string>;
  Memory_PromoteScope(
    chunkID: string,
    newScopeKind: string,
    newScopeID: string,
  ): Promise<string>;
  Memory_Forget(id: string): Promise<void>;
  Memory_Pin(id: string, pinned: boolean): Promise<void>;
  Memory_JournalTail(
    scope: string,
    sinceSeq: number,
    limit: number,
  ): Promise<MemoryJournalEntry[]>;
  Memory_PrunePreview(scope: string): Promise<MemoryPrunePreview>;
  Memory_RunPruneNow(scope: string): Promise<MemoryPruneStats>;
  Memory_HealthSnapshot(): Promise<MemoryHealthSnapshot>;
  Memory_TestEmbedder(): Promise<number>;
  Memory_CaptureRate(): Promise<MemoryCaptureRateSnapshot>;
  Memory_EmbedderEligibility(): Promise<MemoryEmbedderEligibility>;
  Memory_MarkImportant(chunkID: string, pinned: boolean): Promise<void>;
  Memory_NarrativeFailedCount(): Promise<number>;
  Memory_NarrativeFailedList(): Promise<NarrativeJobStatus[]>;
  Memory_RetryFailedNarrative(jobID: string): Promise<void>;
  Memory_NarrativeMetricsForChunk(chunkID: string): Promise<NarrativeMetrics>;
  // Capstone (memory-inspection-ui-01KX5R8E).
  Memory_LastRetrieval(sessionID: string): Promise<RetrievalReport>;
  Memory_EmbeddingProbe(query: string, limit: number): Promise<ScoredChunk[]>;
  Memory_ResummarizeChunk(chunkID: string): Promise<MemoryChunk>;
  Memory_GetChunkProvenance(chunkID: string): Promise<ChunkProvenance>;

  Hooks_List(): Promise<Hook[]>;
  Hooks_Get(id: string): Promise<Hook>;
  Hooks_Add(input: Hook): Promise<Hook>;
  Hooks_Update(input: Hook): Promise<void>;
  Hooks_Remove(id: string): Promise<void>;
  Hooks_AvailableBuiltins(): Promise<BuiltinDescriptor[]>;
  Hooks_InstallStarterMemory(): Promise<void>;
  Hooks_RemoveStarterMemory(): Promise<void>;
  Hooks_DryRun(hookID: string, syntheticPayload: string): Promise<DryRunResult>;

  Tools_ListRecipes(): Promise<WireRecipeListing[]>;
  Tools_InstallRecipe(
    id: string,
    env: Record<string, string>,
    config: Record<string, unknown>,
  ): Promise<WireRecipeStatus>;
  Tools_SignInRecipe(id: string): Promise<WireRecipeStatus>;
  Tools_UninstallRecipe(id: string): Promise<void>;
  Tools_ForgetRecipeKey(id: string, envName: string): Promise<void>;
  Tools_RecipeStatus(id: string): Promise<WireRecipeStatus>;
  Tools_RecipeConfig(id: string): Promise<Record<string, unknown>>;
  Tools_CheckRecipePrereqs(id: string): Promise<WireMissingPrereq[]>;
  Tools_PlaceRecipeFile(recipeID: string, srcPath: string): Promise<void>;
  Tools_BeginDeviceAuth(id: string): Promise<{
    userCode: string;
    verificationUri: string;
    expiresIn: number;
  }>;
  Tools_PollDeviceAuth(id: string): Promise<WireRecipeStatus>;
  Tools_PickDirectory(title: string, defaultDir: string): Promise<string>;
  Tools_RequestAdditionalAllowedDir(
    recipeID: string,
    path: string,
    reason: string,
  ): Promise<{ granted: boolean; expanded: string; message: string }>;
  // ── tool-context-budget-01TCBUD01 WP06 ──────────────────────────────
  Tools_SchemaCosts(
    sessionID: string,
    projectID: string,
  ): Promise<ServerSchemaCost[]>;

  Bash_Exec(sessionID: string, command: string): Promise<BashExecResult>;

  Shell_OpenInOSBrowser(path: string): Promise<void>;
  Shell_PathComplete(partial: string): Promise<string[]>;
  Shell_PickFile(title: string, defaultDir: string, filters: string[]): Promise<string>;
  Shell_ReadFile(path: string): Promise<ShellReadFileResult>;

  Slash_Execute(
    sessionID: string,
    raw: string,
  ): Promise<SlashExecuteResult>;
  Slash_List(): Promise<SlashCommandInfo[]>;

  // ── user-defined slash commands (user-slash-commands-01KQ8TD9) ──
  Slashcmd_List(projectID: string): Promise<UserCommandSummary[]>;
  Slashcmd_Get(name: string, projectID: string): Promise<UserCommand>;
  Slashcmd_Save(cmd: UserCommand): Promise<void>;
  Slashcmd_Delete(name: string, projectID: string): Promise<void>;
  Slashcmd_Run(
    name: string,
    args: Record<string, string>,
    sessionID: string,
    projectID: string,
    cwd: string,
    selection: string,
  ): Promise<SlashRunResult>;

  // ── fleet skill CRUD (fleet-skills-sync-01NDFSEX18 WP04/WP06) ──────
  /** Returns all fleet-installed skills (catalog + mandated). */
  Slashcmd_SkillList(): Promise<SkillItem[]>;
  /** Downloads and live-registers a skill from the catalog. NOT signature-verified today — fleet signs only the org config bundle (mandated items); catalog payloads carry no fleet signature (register C-2). */
  Slashcmd_SkillInstall(catalogID: string, version: string): Promise<void>;
  /** Removes and live-unregisters a skill by its store ID. */
  Slashcmd_SkillUninstall(skillID: string): Promise<void>;
  /** Signs and publishes a user command as a fleet skill. */
  Slashcmd_SkillPublish(name: string, projectID: string, visibility: string): Promise<void>;
  /** Sets a local trigger alias to resolve a shadow conflict. Empty newTrigger clears it. */
  Slashcmd_SkillRenameLocalTrigger(skillID: string, newTrigger: string): Promise<void>;

  Corpus_ListCorpora(scope: string): Promise<Corpus[]>;
  Corpus_CreateCorpus(req: CorpusCreateRequest): Promise<Corpus>;
  Corpus_GetCorpus(corpusID: string): Promise<Corpus>;
  Corpus_DeleteCorpus(corpusID: string): Promise<void>;
  Corpus_ListFiles(corpusID: string): Promise<CorpusFile[]>;
  Corpus_ListChunks(corpusID: string, fileID: string): Promise<CorpusChunk[]>;
  Corpus_IngestPath(
    corpusID: string,
    path: string,
    opts: CorpusIngestOptions,
  ): Promise<CorpusIngestStatus>;
  Corpus_JobStatus(jobID: string): Promise<CorpusIngestStatus>;
  Corpus_Retrieve(
    corpusID: string,
    req: CorpusRetrieveRequest,
  ): Promise<CorpusRetrieveResponse>;

  Graph_ListGraphs(scope: GraphScope): Promise<GraphInfo[]>;
  Graph_LoadGraph(id: string): Promise<GraphSpec>;
  Graph_SaveGraph(spec: GraphSpec): Promise<void>;
  Graph_DeleteGraph(id: string): Promise<void>;
  Graph_Validate(yaml: string): Promise<GraphValidationResult>;
  Graph_CheckEdge(
    graphJSON: string,
    edge: GraphEdgeRef,
  ): Promise<GraphEdgeCheckResult>;
  Graph_StartRun(req: GraphStartRunRequest): Promise<GraphStartRunResponse>;
  Graph_GetRunStatus(runID: string): Promise<GraphRunStatus>;
  Graph_GetRunTrace(
    runID: string,
    since: number,
  ): Promise<GraphRunTraceEvent[]>;
  Graph_Resume(runID: string, askResponse: string): Promise<void>;
  Graph_ResolveApproval(
    runID: string,
    nodeID: string,
    approved: boolean,
    reason: string,
  ): Promise<void>;
  Graph_CancelRun(runID: string): Promise<void>;
  Graph_MaterializeRun(runID: string): Promise<GraphSpec>;

  Compaction_GetConfig(
    layer: CompactionLayer,
    scopeID: string,
  ): Promise<CompactionConfig>;
  Compaction_GetEffective(
    scope: CompactionScopeKey,
  ): Promise<CompactionEffectiveConfig>;
  Compaction_SetConfig(
    layer: CompactionLayer,
    scopeID: string,
    cfg: CompactionConfig,
  ): Promise<void>;
  Compaction_TriggerManual(
    sessionID: string,
    opts: CompactionManualOpts,
  ): Promise<CompactionManualResult>;
  Compaction_ListCustomStrategies(): Promise<CompactionCustomStrategy[]>;
  Compaction_GetTierExplain(): Promise<CompactionTierExplain[]>;

  // Nodes view (manifest-driven node catalog; WP07).
  Nodes_Catalog(): Promise<NodeManifestSummary[]>;
  Nodes_Get(id: string): Promise<NodeManifestDetail>;
  Nodes_ReloadOverrides(): Promise<NodeReloadResult>;
  Nodes_ListUserOverrides(): Promise<NodeUserOverrideInfo[]>;
  Nodes_Doctor(): Promise<NodeDoctorReport>;

  // Cedar policy panel (WP14).
  CedarPolicy_ListPolicies(): Promise<PolicyFile[]>;
  CedarPolicy_ReloadPolicies(): Promise<void>;
  CedarPolicy_RecentDecisions(limit: number): Promise<PolicyDecision[]>;
  // Cedar policy snippet writer/revoker (WP09).
  CedarPolicy_WriteSnippet(name: string, body: string): Promise<void>;
  CedarPolicy_RevokeSnippet(name: string): Promise<void>;
  // Cedar policy editor (cedar-policy-editor-ui-01KQ8TD6 WP01).
  CedarPolicy_Get(name: string): Promise<PolicyFileDetail>;
  CedarPolicy_Save(name: string, source: string): Promise<ParseResult>;
  CedarPolicy_Delete(name: string): Promise<void>;
  CedarPolicy_Validate(source: string): Promise<ParseResult>;
  CedarPolicy_InstallTemplate(templateName: string, destName: string): Promise<PolicyFileDetail>;

  // Branches view (agent-kernel-graph; Bundle B WP07/08).
  Branches_List(parentSessionID: string): Promise<Branch[]>;
  Branches_Create(opts: BranchCreateOptions): Promise<Branch>;
  Branches_GetStatus(branchID: string): Promise<BranchStatusInfo>;
  Branches_Merge(branchID: string): Promise<void>;
  Branches_Abandon(branchID: string): Promise<void>;
  Branches_RecommendModel(
    parentSessionID: string,
    taskHint: string,
    preference: string,
  ): Promise<BranchRecommendedModel>;

  // Sub-agent control verbs (subagent-control-and-background-tasks-
  // 01PMZB11 UNIT-8/UNIT-10). Real, codegenned bindings — NOT the
  // CompactionOverhead hand-declared-pending-regeneration shape;
  // `wails generate module` already ran for these (see
  // core/rpc/bindings.go + frontend/wailsjs/go/rpc/Bindings.{d.ts,js}),
  // this interface just hadn't been told about them yet.
  Subagent_Abort(branchID: string): Promise<void>;
  Subagent_Steer(branchID: string, message: string): Promise<void>;
  Subagent_Pause(branchID: string): Promise<void>;
  Subagent_Resume(branchID: string): Promise<void>;

  // Search view (cross-session-search mission + unified-search-01KX5R8C).
  Search_Sessions(
    query: string,
    filters: SearchFilters,
  ): Promise<SearchHit[]>;
  Search_Unified(
    query: string,
    filters: SearchFilters,
  ): Promise<SearchHit[]>;
  // Branch-advisor RPC (branch-as-subagent-recommendation WP05/WP07).
  Branches_ProposeReintegrationSummary(
    branchSessionID: string,
  ): Promise<ReintegrationProposal>;
  Branches_CommitReintegration(
    opts: ReintegrationCommitOptions,
  ): Promise<void>;
  Branches_SetAdvisorDismissed(
    sessionID: string,
    dismissed: boolean,
  ): Promise<void>;

  // branching-ux-polish-01KQ8TD7 WP02/WP03.
  Branches_ListWithBranchTree(projectID: string): Promise<SessionWithBranchPointer[]>;

  // Permissions view (cedar-credential-policy WP07/WP08).
  Permissions_ListGrants(family: string): Promise<PermissionGrant[]>;
  Permissions_RevokeGrant(id: string): Promise<void>;
  Permissions_Resolve(requestID: string, decision: string): Promise<void>;
  Permissions_Extend(requestID: string): Promise<string>;
  // consent-surfaces-truth-01PMTR01 WP03 — rehydration on reload.
  Permissions_ListPending(): Promise<PermissionRequest[]>;
  // WP06 — reintegration propose + commit.
  Branches_ProposeReintegrationSummary(
    branchSessionID: string,
  ): Promise<BranchReintegrationProposal>;
  Branches_CommitReintegration(
    opts: BranchReintegrationCommitOpts,
  ): Promise<void>;

  // ── storage health (v0.5.1 migration-doctor) ────────────────────────
  Storage_GetMigrationDriftReport(): Promise<DriftReport>;
  Storage_ApplyDriftFix(version: number): Promise<void>;

  // ── onboarding (harness-self-mcp-onboarding-01KQ8TDU WP08) ──────────
  Onboarding_State(): Promise<OnboardingState>;
  Onboarding_Begin(): Promise<OnboardingStepResponse>;
  Onboarding_Step(req: OnboardingStepRequest): Promise<OnboardingStepResponse>;
  Onboarding_Dismiss(): Promise<void>;
  Onboarding_RestartPhase2(req: OnboardingRestartPhase2Request): Promise<OnboardingRestartPhase2Response>;
  Onboarding_ListStarters(): Promise<StarterSummary[]>;
  // WP04 fleet handoff intake seam.
  Onboarding_AcceptHandoffHint(hint: HandoffHint): Promise<void>;
  Onboarding_GetHandoffHint(): Promise<HandoffHint>;
  // WP07 progress sync seam.
  Onboarding_RecordProgress(step: ProgressStep): Promise<void>;
  // WP06 context-bootstrap trigger seam.
  Onboarding_RunBootstrap(consentedSources: string[]): Promise<string>;

  // ── Context bootstrap (context-bootstrap-harness-integration WP05) ──
  ContextBootstrap_Start(req: StartBootstrapRunRequest): Promise<StartBootstrapRunResult>;
  ContextBootstrap_Status(): Promise<ContextBootstrapRunStatus>;
  ContextBootstrap_Resume(runID: string): Promise<StartBootstrapRunResult>;
  ContextBootstrap_Health(): Promise<ContextHealth>;
  ContextBootstrap_Sources(): Promise<BootstrapSource[]>;

  // ── Elicitation (ask-user-question-interactive-01KZNP3G WP04-WP06) ──
  //
  // `answer` is the answer VALUE, not a JSON string of it. The Go
  // parameter is a json.RawMessage, and Wails fills it by unmarshalling
  // the argument's JSON text straight into the RawMessage — so whatever
  // shape is passed here is the shape the model receives. Passing
  // JSON.stringify(value) therefore double-encodes: a checkbox answer
  // arrives at the model as the string "[\"a\",\"b\"]" instead of an
  // array, contradicting the tool's own schema.
  Elicit_SubmitAnswer(
    requestID: string,
    answer: unknown,
    cancelled: boolean,
  ): Promise<void>;
  Elicit_ListPending(): Promise<import('./types').ElicitRequest[]>;

  // ── Confirm-each (confirm-each-enforcement-01PMAG05 WP02/WP03) ──
  Confirm_Resolve(
    sessionID: string,
    callID: string,
    approved: boolean,
    reason: string,
    rememberSession: boolean,
  ): Promise<void>;
  Confirm_ResolveAlways(sessionID: string, callID: string, reason: string): Promise<void>;
  Confirm_ApproveBatch(batchID: string, rememberSession: boolean): Promise<number>;
  Confirm_CancelBatch(batchID: string, reason: string): Promise<number>;
  Confirm_ListPending(sessionID: string): Promise<import('./types').ToolConfirmPending[]>;

  // ── Advisor seam (laya-advisors-01LAYA001 WP07) ──
  Advice_Respond(sessionID: string, kindID: string, action: string): Promise<string>;
  // WP05 multi-step wizard sequencing. Same value-not-string contract as
  // Elicit_SubmitAnswer above.
  Elicit_SubmitWizardStep(
    requestID: string,
    questionID: string,
    answer: unknown,
    dismissed: boolean,
  ): Promise<void>;
  // WP06 async / deferred mode.
  Elicit_RegisterDeferred(
    sessionID: string,
    req: import('./types').ElicitRequest,
  ): Promise<import('./types').DeferredResult>;
  Elicit_AnswerDeferred(askID: string, answer: unknown): Promise<string>;

  // ── feature flags (user-slash-commands-01KQ8TD9 WP09) ───────────────
  Config_GetFlags(): Promise<FeatureFlagInfo[]>;

  // ── Model-Accessible Secrets (model-secret-references-01KW7M5A WP10) ─
  /** Returns all currently exposed secrets. No plaintext in the result. */
  Secrets_List(): Promise<import('./types').ModelSecretRow[]>;
  /** Exposes a new secret under the given locator. Plaintext is zeroed server-side. */
  Secrets_Expose(req: import('./types').ModelSecretExposeRequest): Promise<void>;
  /** Removes a secret from the exposure index. */
  Secrets_Revoke(locator: string): Promise<void>;

  // ── Sub-agent profiles (branch-subagent-interactive-01KZNP3B WP01) ─────
  Agents_ListProfiles(): Promise<import('./types').AgentProfileSummary[]>;
  Agents_LoadProfile(id: string): Promise<import('./types').AgentProfile>;
  Agents_SaveProfile(profile: import('./types').AgentProfile): Promise<void>;
  Agents_DeleteProfile(id: string): Promise<void>;

  // ── Crash reporting (sentry-error-monitoring-01KX5R8G WP05) ─────────────
  Sentry_GetLastFive(): Promise<
    Array<{
      ID: string;
      CapturedAt: string;
      Kind: string;
      Summary: string;
      SentryEventID: string;
    }>
  >;
  Sentry_GenerateLocalReport(): Promise<{ Path: string; ByteCount: number }>;
  Sentry_TestDSN(dsn: string): Promise<{ OK: boolean; Error: string }>;

  // ── Local ML engine (laya-advisors-01LAYA001 WP13) ──────────────────────
  Sidecar_Status(): Promise<SidecarStatusView>;
  Sidecar_Enable(): Promise<SidecarStatusView>;
  Sidecar_Update(): Promise<SidecarStatusView>;
  Sidecar_Repair(): Promise<SidecarStatusView>;
  Sidecar_Uninstall(): Promise<SidecarStatusView>;

  // ── Fleet telemetry consent (fleet-otel-archival-01NDFSEX11 WP06) ────────
  /** Returns the current fleet telemetry consent level: "none" | "aggregate" | "full". */
  Fleet_GetTelemetryConsent(): Promise<string>;
  /** Persists a new fleet telemetry consent level. Returns an error if the org tier is insufficient. */
  Fleet_SetTelemetryConsent(level: string, noticeEdition: string): Promise<void>;
  Fleet_MemberNotices(): Promise<MemberNotices>;
  Fleet_RespondMemberNotice(family: string, edition: string, textHash: string, action: string): Promise<MemberNotices>;
  Fleet_TelemetryStatus(): Promise<FleetTelemetryStatus>;
  // ── Fleet learned-memory sync (memory-sync-01MEMSY01 WP08) ────────────
  Fleet_MemorySyncStatus(): Promise<MemorySyncStatus>;
  Fleet_MemorySyncEnable(scopes: string[], consentVersion: string): Promise<MemorySyncStatus>;
  Fleet_MemorySyncContinueOlderNotes(): Promise<MemorySyncStatus>;
  Fleet_MemorySyncDismissNotice(notice: string): Promise<MemorySyncStatus>;
  Fleet_MemorySyncDisable(deleteFromFleet: boolean, confirm: string): Promise<MemorySyncStatus>;
  // ── Fleet Cloud ML consent (ml-producer-01MLPRD01 WP01) ───────────────
  Fleet_MLStatus(): Promise<MLStatus>;
  Fleet_MLAckNotice(noticeVersion: number, button: string): Promise<MLStatus>;
  Fleet_SetWorkflowEventsOptIn(optedIn: boolean): Promise<MLStatus>;
  // ── Fleet pending-approvals hub (ml-producer-01MLPRD01 WP06) ──────────
  Fleet_PendingApprovals(): Promise<PendingApprovals>;
  Fleet_ApproveItem(id: string): Promise<PendingApprovals>;
  Fleet_DismissItemLocally(id: string): Promise<PendingApprovals>;

  // ── Capabilities: the one install framework (install-framework-01DOGF0B) ──
  /** Every install provider's items (consumer-derived state) + unreachable sources with reasons. */
  Capability_List(filter: CapabilityFilter): Promise<CapabilityListing>;
  /** Install a zero-input item; returns its refreshed row. */
  Capability_Install(kind: string, id: string, version: string): Promise<CapabilityItem>;
  /** Uninstall through the provider; the consumer must confirm. Org-managed items are refused. */
  Capability_Uninstall(kind: string, id: string): Promise<void>;
  /** Install the newest version of an installed item. */
  Capability_Update(kind: string, id: string): Promise<CapabilityItem>;

  // ── Catalog (fleet-share-and-sync-01NDFSEX14 WP02) ────────────────────────
  /** Sign and publish a workflow/agent-pack/bundle to the fleet catalog. */
  Catalog_Publish(input: CatalogPublishInput): Promise<CatalogItemView>;
  /** List catalog items, optionally filtered by kind or visibility. */
  Catalog_List(filter: CatalogFilter): Promise<CatalogItemView[]>;
  /**
   * Refuses every catalog kind (install-framework-01DOGF0B WP02): no kind has
   * an install on this path that anything consumes. Skills install via
   * Slashcmd_SkillInstall, workflows via the Add-capability surface (both
   * through the install framework). Writes nothing.
   */
  Catalog_Install(catalogID: string, version: string): Promise<void>;
  /** Remove a downloaded catalog payload (installed/ residue) from the local DataDir. Idempotent. */
  Catalog_Uninstall(kind: string, catalogID: string, version: string): Promise<void>;
  /** List all catalog items currently installed in the local DataDir. */
  Catalog_Installed(): Promise<CatalogItemView[]>;
  /**
   * Withdraws catalogID from the org listing (fleet-enforcement-truth-01PMZ505
   * WP11). Distinct from Catalog_Uninstall, which only removes the local
   * copy. The server enforces "owner or fleet admin only"; a 403 surfaces
   * as a forbidden error, not a subscription-tier error.
   */
  Catalog_Unpublish(catalogID: string): Promise<void>;

  // ── Sync (fleet-share-and-sync-01NDFSEX14 WP05) ───────────────────────────
  /** Enable or disable sync for a category. On enable, triggers an immediate push. */
  Sync_Toggle(category: string, enabled: boolean): Promise<void>;
  /** Returns sync status for all categories. */
  Sync_Status(): Promise<SyncStatusView[]>;
  /** Immediately push local state for the category to fleet. */
  Sync_ForcePush(category: string): Promise<void>;
  /** Immediately pull remote state for the category and apply it. */
  Sync_ForcePull(category: string): Promise<void>;
  /** MCPs that arrived via sync but need credentials before they can start. */
  Sync_PendingMCPSecrets(): Promise<PendingMCPSecret[]>;
  /**
   * Record the one-time confirmation that enabled settings categories may
   * upload to Fleet, then upload the held ones (provider-credentials-client-
   * 01PCCLI01 A2, owner ruling H1).
   */
  Sync_ConfirmUploads(): Promise<void>;

  // ── Cedar team publish (fleet-share-and-sync-01NDFSEX14 WP07) ────────────
  /** Publish a Cedar rule to the team via fleet. Requires policy_admin role. */
  Cedar_PublishToTeam(ruleID: string, ruleSource: string): Promise<void>;

  // ── Fleet telemetry opt-ins (fleet-integrity-observability WP09) ─────────
  /** Returns the per-class telemetry opt-in set from the fleet store. */
  Settings_FleetTelemetryOptIns(): Promise<import('./types').TelemetryOptInView[]>;
  /** Flip a single telemetry class opt-in in the fleet store. */
  Settings_FleetSetTelemetryOptIn(className: string, optedIn: boolean): Promise<void>;
  /** The caller's Fleet teams as a tree, root first (kenaz-fleet spec 018 H-1). */
  Settings_FleetTeams(): Promise<import('./types').FleetTeamView[]>;

  // ── Unit sync conflicts (fleet-integrity-observability WP08) ─────────────
  /** Returns the current unit syncer state: pull/push errors, conflict count. */
  Unit_SyncStatus(): Promise<import('./types').UnitSyncStatusView>;
  /** Returns the list of unresolved same-unit pull conflicts. */
  Unit_ListConflicts(): Promise<import('./types').UnitConflictView[]>;
  /** Applies a whole-body MERGE resolution to a conflicted unit. */
  Unit_ResolveMerge(unitID: string, resolvedBody: string): Promise<void>;
  /** Applies an ENSHRINE resolution: creates a coexisting unit. Returns the new unit ID. */
  Unit_ResolveEnshrine(srcUnitID: string, enshrinedTitle: string, enshrinedBody: string, reason: string): Promise<string>;

  // ── audit-log-enhancement-01KX5R8F WP07 — retention settings ──────────
  Settings_GetAuditSettings(): Promise<import('./types').AuditSettings>;
  Settings_SetAuditSettings(s: import('./types').AuditSettings): Promise<void>;

  // ── Fleet Sites (sites-ui-01NSITE06) ─────────────────────────────────────
  Sites_List(): Promise<SiteSummary[]>;
  Sites_Deploy(rootDir: string): Promise<SiteSummary>;
  Sites_Status(site: string): Promise<SiteSummary>;
  Sites_Logs(site: string, tailLines: number): Promise<string>;
  Sites_Delete(site: string): Promise<void>;
  /**
   * Sets one or more declared environment variable values for site
   * (fleet-enforcement-truth-01PMZ505 WP09). Write-only — values are never
   * returned by Sites_EnvList. This is the ONLY way secrets reach a site;
   * they must never ride in a deploy/manifest payload.
   */
  Sites_EnvSet(site: string, vars: Record<string, string>): Promise<void>;
  /** Returns declared env var names + metadata for site. Never returns a value. */
  Sites_EnvList(site: string): Promise<import('./types').SiteEnvEntry[]>;
  // ── plan-mode-posture-01KZNP3F WP06 — plan approval actions ─────────────
  Planmode_Approve(req: { session_id: string; plan_id: string }): Promise<Record<string, unknown>>;
  Planmode_Discard(req: { session_id: string; plan_id: string }): Promise<Record<string, unknown>>;
  Planmode_Edit(req: { session_id: string; plan_id: string; edited_plan: string }): Promise<Record<string, unknown>>;
  // agent-loop-robustness-parity WP08: boot-health surface (FR-008)
  BootHealth_Get(): Promise<BootHealthReport>;
  // background-task-monitor WP05: task management bindings
  Tasks_List(): Promise<TaskRow[]>;
  Tasks_Get(id: string): Promise<TaskRow>;
  Tasks_Tail(id: string, fromOffset: number): Promise<LineRow[]>;
  Tasks_Abort(id: string): Promise<void>;
  Tasks_AbortBySession(sessionID: string): Promise<void>;
  Tasks_ListBySession(sessionID: string): Promise<TaskRow[]>;
  // ── ACP peer management (acp-orchestration-integration-01NDFSEX06) ──────
  ACP_ListPeers(): Promise<ACPPeer[]>;
  ACP_TrustPeer(cardBlob: string): Promise<ACPTrustResult>;
  ACP_RevokePeer(peerID: string): Promise<void>;
  ACP_Dispatch(peerID: string, turnPayload: string): Promise<ACPDispatchResult>;
  ACP_GetTrace(envelopeID: string): Promise<ACPEnvelopeTrace>;
  ACP_ListTraces(peerID: string): Promise<ACPEnvelopeTrace[]>;
  // ── ContextSync (fleet-context-sync-01NDFSEX15 WP07) ─────────────────────
  SessionSync_Toggle(sessionID: string, enable: boolean): Promise<FleetSessionSyncStatus>;
  SessionSync_DeleteRemote(sessionID: string): Promise<void>;
  SessionSync_ResumeFrom(sessionID: string, sinceSeq: number): Promise<number>;
  ProjectSync_Toggle(projectID: string, enable: boolean): Promise<FleetProjectSyncStatus>;
  ProjectSync_DeleteRemote(projectID: string): Promise<void>;
  ProjectSync_SetArtifactClass(projectID: string, opts: FleetArtifactClassOptionsView): Promise<FleetProjectSyncStatus>;
  Handoff_ListTeam(): Promise<FleetTeamMemberView[]>;
  Handoff_Share(sessionID: string, recipientUserID: string): Promise<void>;
  Handoff_RecipientDevices(recipientUserID: string): Promise<FleetRecipientDeviceView[]>;
  Handoff_Inbox(): Promise<FleetInboxItemView[]>;
  Handoff_Accept(inboxItemID: string): Promise<FleetAcceptedSessionView>;
  Handoff_Delete(inboxItemID: string): Promise<void>;
  ContextSync_GenerateRecoveryCode(): Promise<string>;
  ContextSync_ApplyRecoveryCode(code: string): Promise<void>;
  // ── Compliance (fleet-audit-archival-01NDFSEX13 WP05) ─────────────────
  Compliance_Status(): Promise<ComplianceStatus>;
  Compliance_ArchiveNow(): Promise<void>;
  Compliance_SetRetention(days: number): Promise<void>;
  // fleet-enforcement-truth-01PMZ505 WP06.
  Compliance_SkipToID(toID: string): Promise<void>;
}


/**
 * AttachmentAddMediaInput — wire shape Attachments_AddMedia accepts.
 * mediaBytesBase64 is the raw base64-encoded payload (no
 * `data:<mt>;base64,` prefix). The Go binding decodes once, validates
 * size + media type, and pipes it through the MediaStore CAS path.
 */
export interface AttachmentAddMediaInput {
  scopeKind: AttachmentScopeKind;
  scopeId?: string;
  mediaBytesBase64: string;
  mediaType: string;
  originalName?: string;
}

// ── Wails wire shapes for recipes (snake_case-tagged Go structs) ───────
//
// The Go-side `core/mcp/recipes.Recipe` and `core/mcp/stdio.RecipeStatus`
// carry snake_case JSON tags that Wails preserves verbatim, while the
// view-layer `RecipeListing` wrapper is camelCase. We translate to the
// camelCase TS surface in `adaptRecipeListing` / `adaptRecipeStatus`.

interface WireEnvKey {
  name: string;
  display: string;
  docs_url?: string;
  required: boolean;
}

interface WireCapabilities {
  tools: boolean;
  resources: boolean;
  prompts: boolean;
  sampling: boolean;
}

interface WireConfigOption {
  name: string;
  display: string;
  kind: string;
  default?: unknown;
  required: boolean;
  description: string;
  choices?: string[];
}

interface WireFileSetupGuide {
  target_path: string;
  steps: string[];
  docs_url?: string;
}

interface WireMissingPrereq {
  name: string;
  install_hint: string;
  /** Optional — present when kind == "file". */
  kind?: string;
  /** Optional — present when kind == "file". */
  file_setup_guide?: WireFileSetupGuide;
}

/**
 * WireRecipeAuth mirrors core/mcp/recipes.RecipeAuth's JSON shape. Notably
 * absent: client_secret. The Go struct carries it (credential material,
 * only ever an unresolved "${VAR}" placeholder at rest — the substituted
 * value never leaves the backend), but the frontend type has no field for
 * it and adaptRecipeAuth below does not read it, so it never reaches any
 * Vue component or wire type (privacy CI invariant, check-no-credential-
 * in-ui.sh).
 */
// Exported (rather than kept module-private like most Wire* shapes) so
// __tests__/adaptRecipe.test.ts can drive adaptRecipe with a
// type-checked, realistic wire payload — the exact shape the Go bridge
// sends over Tools_ListRecipes — instead of a hand-built Recipe that
// bypasses the adapter entirely. See adaptRecipe's doc comment for why
// that bypass is the thing this test exists to prevent.
export interface WireRecipeAuth {
  kind: string;
  client_id?: string;
  scopes?: string[];
  token_env_var?: string;
}

export interface WireRecipe {
  id: string;
  display_name: string;
  description: string;
  category: string;
  aliases?: string[];
  command?: string[];
  env_keys?: WireEnvKey[];
  capabilities: WireCapabilities;
  docs_url?: string;
  init_timeout_ms?: number;
  ping_period_ms?: number;
  sampling_policy?: { allowed: boolean; default: boolean };
  args_template?: string[];
  config_options?: WireConfigOption[];
  warning?: string;
  /** warning severity; omitempty on the Go side. "" / "info" → calm notice, "danger" → red hazard. */
  warning_severity?: string;
  recommended_policy_template?: string;
  /** primary_auth hint; omitempty on the Go side (absent when empty). */
  primary_auth?: string;
  /**
   * OAuth sign-in declaration (core/mcp/recipes.RecipeAuth); omitempty on
   * the Go side. Present for every recipe whose Auth.Kind == "mcp_oauth".
   */
  auth?: WireRecipeAuth;
}

interface WireRecipeStatus {
  id: string;
  enabled: boolean;
  state: string;
  last_error?: string;
  restart_attempts: number;
  last_restart_at?: string;
  keys_present: boolean;
  pid: number;
  protocol_version?: string;
  server_name?: string;
  server_version?: string;
  tool_count: number;
  resource_count: number;
  prompt_count: number;
  stderr_tail?: string;
  updated_at?: string;
}

/**
 * WireArtifactWithBytes — Wails-generated shape for `Artifacts_Get`.
 * The autogenerated TS calls `bytes` a `number[]`, but the runtime
 * payload is a base64 string (Go-side `[]byte` → JSON base64). We
 * normalise to a `string` in the typed `ArtifactWithBytes` surface.
 */
interface WireArtifactWithBytes {
  artifact: Artifact;
  bytes: unknown;
}

function adaptArtifactBytes(raw: unknown): string {
  if (typeof raw === 'string') return raw;
  // Defensive: the Wails generator sometimes types []byte as number[];
  // if a number array slips through, base64-encode it on the fly.
  if (Array.isArray(raw)) {
    let bin = '';
    for (const n of raw) {
      if (typeof n === 'number') bin += String.fromCharCode(n & 0xff);
    }
    return typeof btoa === 'function' ? btoa(bin) : '';
  }
  return '';
}

interface WireRecipeListing {
  recipe: WireRecipe;
  enabled: boolean;
  status: WireRecipeStatus;
  keysPresent: boolean;
  source: string;
}

export function adaptCategory(raw: string): RecipeCategory {
  // RecipeCategory is an open type: the Tools catalog groups by the 16
  // canonical categories and renders a title-cased + generic-icon fallback
  // for anything unrecognised (FR-005), so the raw category string passes
  // through unchanged rather than being collapsed to a catch-all bucket.
  //
  // Normalize case once here at the wire→model boundary: the canonical set
  // is lowercase, and the catalog buckets by the raw string, so a mixed-case
  // wire value like "Automation" must fold to "automation" or it would split
  // into a duplicate section with no curated icon.
  return ((raw || '').toLowerCase()) as RecipeCategory;
}

const KNOWN_STATES: readonly RecipeState[] = [
  'stopped',
  'starting',
  'running',
  'restarting',
  'failed',
];

function adaptState(raw: string): RecipeState {
  return (KNOWN_STATES as readonly string[]).includes(raw)
    ? (raw as RecipeState)
    : 'stopped';
}

function adaptEnvKey(w: WireEnvKey): EnvKey {
  return {
    name: w.name,
    display: w.display,
    docsUrl: w.docs_url || undefined,
    required: w.required,
  };
}

const KNOWN_CONFIG_KINDS: readonly ConfigKind[] = [
  'directory_list',
  'boolean',
  'string',
  'enum',
];

function adaptConfigKind(raw: string): ConfigKind {
  return (KNOWN_CONFIG_KINDS as readonly string[]).includes(raw)
    ? (raw as ConfigKind)
    : 'string';
}

function adaptConfigOption(w: WireConfigOption): ConfigOption {
  return {
    name: w.name,
    display: w.display,
    kind: adaptConfigKind(w.kind),
    default: w.default,
    required: w.required,
    description: w.description,
    choices: Array.isArray(w.choices)
      ? w.choices.filter((c): c is string => typeof c === 'string')
      : undefined,
  };
}

// UNIT-3 3g (spec.md §1.8, kitty-specs/connector-lifecycle-truth-01PMZ303):
// 'browser_oauth_dcr' and 'browser_oauth_pkce' were missing here, so
// adaptPrimaryAuth silently dropped them to undefined for all 46 recipes
// that declare one — `rtk proxy grep -rn "browser_oauth" frontend/src/`
// returned nothing precisely because of this line.
const KNOWN_PRIMARY_AUTH = new Set<PrimaryAuth>([
  'oauth',
  'browser_oauth_dcr',
  'browser_oauth_pkce',
  'device_code',
  'keys',
  'none',
]);

function adaptPrimaryAuth(raw: string | undefined): PrimaryAuth | undefined {
  if (!raw) return undefined;
  return KNOWN_PRIMARY_AUTH.has(raw as PrimaryAuth) ? (raw as PrimaryAuth) : undefined;
}

// UNIT-3 3g: adaptRecipe (below) did not map `w.auth` at all — every
// recipe's `.auth` was undefined in the frontend regardless of what the Go
// side sent, so the install modal's "Sign in" button never rendered for any
// mcp_oauth recipe, including GitHub's device-code lane (isHarnessDeviceFlow
// also gates on `recipe.auth?.kind === 'mcp_oauth'`). client_secret is
// intentionally not read — see WireRecipeAuth's doc comment.
function adaptRecipeAuth(w: WireRecipeAuth | undefined): RecipeAuth | undefined {
  if (!w || w.kind !== 'mcp_oauth') return undefined;
  return {
    kind: 'mcp_oauth',
    clientId: w.client_id,
    scopes: w.scopes ? [...w.scopes] : undefined,
    tokenEnvVar: w.token_env_var,
  };
}

function adaptMissingPrereq(w: WireMissingPrereq): MissingPrereq {
  const base: MissingPrereq = {
    name: w.name,
    installHint: w.install_hint,
  };
  if (w.kind === 'file' || w.kind === 'runtime') base.kind = w.kind;
  if (w.file_setup_guide) {
    base.fileSetupGuide = {
      targetPath: w.file_setup_guide.target_path,
      steps: w.file_setup_guide.steps,
      docsUrl: w.file_setup_guide.docs_url,
    };
  }
  return base;
}

// UNIT-3 3g follow-up (2026-08-25 review finding 3): every component test
// for the install modal constructs `Recipe` objects directly, so none of
// them exercise this function — the exact blind spot (CLAUDE.md blind
// spot #2) that let `auth: adaptRecipeAuth(w.auth)` below go missing for
// a full release with the full suite green. Exported so
// __tests__/adaptRecipe.test.ts can assert the wire→model mapping
// (including client_secret exclusion) directly instead of through a
// fixture that skips the adapter.
export function adaptRecipe(w: WireRecipe): Recipe {
  const configOptions = w.config_options
    ? w.config_options.map(adaptConfigOption)
    : undefined;
  return {
    id: w.id,
    displayName: w.display_name,
    description: w.description,
    category: adaptCategory(w.category),
    aliases: w.aliases ? [...w.aliases] : undefined,
    envKeys: (w.env_keys ?? []).map(adaptEnvKey),
    capabilities: w.capabilities,
    docsUrl: w.docs_url || undefined,
    argsTemplate: w.args_template ? [...w.args_template] : undefined,
    configOptions,
    warning: w.warning || undefined,
    warningSeverity:
      w.warning_severity === 'danger'
        ? 'danger'
        : w.warning_severity === 'info'
          ? 'info'
          : undefined,
    recommendedPolicyTemplate: w.recommended_policy_template || undefined,
    primaryAuth: adaptPrimaryAuth(w.primary_auth),
    auth: adaptRecipeAuth(w.auth),
  };
}

function adaptRecipeStatus(w: WireRecipeStatus): RecipeStatus {
  return {
    id: w.id,
    enabled: w.enabled,
    state: adaptState(w.state),
    lastError: w.last_error || undefined,
    restartAttempts: w.restart_attempts,
    keysPresent: w.keys_present,
    pid: w.pid,
    protocolVersion: w.protocol_version || undefined,
    serverName: w.server_name || undefined,
    serverVersion: w.server_version || undefined,
    toolCount: w.tool_count,
    resourceCount: w.resource_count,
    promptCount: w.prompt_count,
    stderrTail: w.stderr_tail || undefined,
  };
}

/**
 * WireHealthEntry — Wails-generated shape for `mcp.HealthEntry`
 * (connector-lifecycle-truth-01PMZ303 UNIT-7/UNIT-8): both
 * `MCP_HealthSnapshot`'s map values and the raw `mcp:health-changed`
 * push-event payload `useEventStream` receives before adaptation.
 * Exported (with adaptHealthEntry below) so a subscriber consuming the
 * push event directly — rather than through the mcp client's
 * `healthSnapshot()` — can adapt the same wire shape instead of
 * re-declaring it and drifting from PublishHealthChange's real JSON
 * tags (see core/rpc/views/mcp.HealthEntry).
 */
export interface WireHealthEntry {
  id: string;
  state: string;
  last_error?: string;
  restart_attempts: number;
  stderr_tail?: string;
  tool_count: number;
  server_name?: string;
  server_version?: string;
  protocol_version?: string;
}

export function adaptHealthEntry(w: WireHealthEntry): HealthEntry {
  return {
    id: w.id,
    state: adaptState(w.state),
    lastError: w.last_error || undefined,
    restartAttempts: w.restart_attempts,
    stderrTail: w.stderr_tail || undefined,
    toolCount: w.tool_count,
    serverName: w.server_name || undefined,
    serverVersion: w.server_version || undefined,
    protocolVersion: w.protocol_version || undefined,
  };
}

const KNOWN_RECIPE_SOURCES: readonly RecipeSource[] = [
  'shipped',
  'registry',
  'user',
  'imported',
  'org',
];

function adaptRecipeSource(raw: string): RecipeSource {
  return (KNOWN_RECIPE_SOURCES as readonly string[]).includes(raw)
    ? (raw as RecipeSource)
    : 'shipped';
}

function adaptRecipeListing(w: WireRecipeListing): RecipeListing {
  return {
    recipe: adaptRecipe(w.recipe),
    enabled: w.enabled,
    status: adaptRecipeStatus(w.status),
    keysPresent: w.keysPresent,
    source: adaptRecipeSource(w.source),
  };
}

declare global {
  interface Window {
    go?: {
      rpc?: {
        Bindings?: WailsBindingsLike;
      };
    };
    runtime?: {
      EventsOn?: (
        topic: string,
        cb: (payload: unknown) => void,
      ) => () => void;
      EventsOff?: (topic: string) => void;
      ClipboardSetText?: (text: string) => Promise<boolean>;
    };
  }
}

// ── view-scoped client interfaces ──────────────────────────────────────

export interface SessionsClient {
  list(): Promise<Session[]>;
  get(id: string): Promise<Session>;
  create(name: string): Promise<Session>;
  rename(id: string, name: string): Promise<void>;
  delete(id: string): Promise<void>;
  reorder(ids: string[]): Promise<void>;
  startStream(id: string): Promise<string>;
  stopStream(subscriptionId: string): Promise<void>;

  /**
   * listMessages returns the chat-message history for a session in
   * append-order. Pagination lands when long-context replays do; for now
   * the full transcript is returned.
   */
  listMessages(id: string): Promise<Message[]>;
  /**
   * listMessagesActive returns only the messages whose archivedAt is
   * empty — the default scrollback view once a session has compacted
   * history (compaction-strategy-ui WP07). The wrapped envelope also
   * carries a SweptCount counter the frontend uses to render an
   * "N earlier turns no longer available" placeholder. SweptCount is
   * a stub zero today; WP09 lands the per-session counter.
   */
  listMessagesActive(id: string): Promise<ListMessagesResult>;
  /**
   * listMessagesAll returns every message including soft-archived
   * rows. Used when the user toggles "Show full history" in the chat
   * view (compaction-strategy-ui WP07).
   */
  listMessagesAll(id: string): Promise<ListMessagesResult>;
  /**
   * appendMessage commits a single message to the session transcript and
   * returns the canonical Message (with server-assigned id + createdAt).
   * The Go side enforces redaction policy before persistence.
   */
  appendMessage(
    id: string,
    role: MessageRole,
    content: string,
  ): Promise<Message>;
  /**
   * sendMessageWithBlocks persists a user turn carrying polymorphic
   * content blocks (text + image + document) and returns the stored
   * Message. The LLM stream is NOT triggered — callers must invoke
   * `llm.startStream` afterwards (multimodal-io WP04).
   */
  sendMessageWithBlocks(
    id: string,
    contentBlocks: ContentBlock[],
  ): Promise<Message>;
  /** Persist a draft input for the session (debounced caller). */
  saveDraft(id: string, draft: string): Promise<void>;
  /** Load the persisted draft (empty string if none). */
  loadDraft(id: string): Promise<string>;
  /**
   * Persist the chat message list's scroll offset for the session
   * (debounced caller — see MessageList.vue's onScroll).
   * (controls-and-readouts-that-tell-the-truth-01PMZ808 UNIT-8 WP13,
   * FR-021.)
   */
  saveScrollPosition(id: string, pos: number): Promise<void>;
  /** Load the persisted scroll offset for the session (0 if none). */
  loadScrollPosition(id: string): Promise<number>;
  /**
   * Persist the per-session starting context (Mission A). kind is
   * 'system' (invisible system prompt prepended on every send) or
   * 'user_seed' (visible — caller is responsible for ALSO appending
   * the content as a user message via appendMessage). The Go side
   * validates kind and rejects unknown values.
   */
  setSystemPrompt(
    id: string,
    content: string,
    kind: 'system' | 'user_seed',
  ): Promise<void>;
  /**
   * moveToProject sets the session's project membership. Empty
   * projectId detaches the session and makes it loose.
   */
  moveToProject(id: string, projectId: string): Promise<void>;
  /**
   * resumeMessage opens a continuation chat-stream against a partial
   * assistant row that the chat runner persisted after a stream drop
   * (long-turn-resilience-01KR3PRS WP03). Returns the new chat-stream
   * subscription id so the caller can drain the same llm:stream-chunk +
   * llm:stream-closed topics it already subscribes to for fresh turns.
   *
   * The frontend wires this from the Resume button on the partial
   * MessageBubble, which is rendered when the message's
   * streamingFailedAt + streamingRecoverable fields are set.
   */
  resumeMessage(
    sessionId: string,
    messageId: string,
  ): Promise<ResumeMessageResult>;
  /**
   * getUsage returns the cumulative token + cost aggregate for the
   * session (token-cost-telemetry-01KQ8TD7 WP03).
   */
  getUsage(id: string): Promise<SessionUsage>;
  /**
   * modelCalls lists the session's most recent stored model provider
   * calls, newest first (llm-call-telemetry-01LLMTEL01 WP02) — the
   * read-only "Model calls" disclosure under the cost readout. limit <= 0
   * means 50 (max 500). Never content. Desktop-only.
   */
  modelCalls(id: string, limit?: number): Promise<ModelCall[]>;
  /**
   * turnRuns returns the session's recorded chat turn -> agent-graph run
   * links, oldest first (agentgraph-settings-linkage-01DOGF0D WP03). Turns
   * that predate the mapping have no entry. Desktop-only: served mode
   * rejects with ServedUnsupportedError (the run routes it feeds are
   * Graph_* surfaces with no serve dispatch, D-701).
   */
  turnRuns(sessionId: string): Promise<TurnRun[]>;
  /**
   * saveAsArtifact pins a message (or a sub-range thereof) as a
   * `user_pin` artifact. `rangeStart` / `rangeEnd` are byte offsets
   * into the message's content; `(0, 0)` captures the full message.
   * Defaults the range to `(0, 0)` when omitted.
   */
  saveAsArtifact(
    sessionId: string,
    messageId: string,
    title: string,
    rangeStart?: number,
    rangeEnd?: number,
  ): Promise<Artifact>;
  /** Ask the auto-title engine to generate a new title for the session. Returns the new title. */
  suggestTitle(id: string): Promise<string>;
  /** Clear the user-set title and revert to the auto-title engine's suggestion. */
  clearTitle(id: string): Promise<void>;

  // ── autonomy-dial-01KR3M2A WP03 ─────────────────────────────────────
  /**
   * Read the session's persisted autonomy.Layer override.
   * NARROWED (controls-and-readouts-that-tell-the-truth-01PMZ808
   * UNIT-14 WP19, C2V-31, 2026-08-21): zero `.vue` callers today —
   * `resolveAutonomy` (below) is the live path (AutonomyChip.vue,
   * SessionHeader.vue, SessionAutonomyPanel.vue).
   */
  getAutonomy(id: string): Promise<AutonomyLayer>;
  /** Persist the session's autonomy.Layer override. */
  setAutonomy(id: string, layer: AutonomyLayer): Promise<void>;
  /**
   * Resolve the effective autonomy for the session by folding
   * global → project → session layers. Used by the chat header chip
   * + per-session panel.
   */
  resolveAutonomy(id: string): Promise<ResolvedAutonomy>;

  // ── model-settings-reach-the-model-01PMZ101 UNIT-6 / WP10 ───────────
  /**
   * Read the session-level reasoning-knob default persisted via
   * setKnobsDefault, or null when none has been set. SessionTunePanel
   * reads this on mount.
   */
  getKnobsDefault(id: string): Promise<ReasoningConfig | null>;
  /**
   * Persist the session-level reasoning-knob default. null clears any
   * existing override (SessionTunePanel's "Reset"). The stored value
   * merges onto every GenerationRequest.Knobs the session issues —
   * this is the "reaches the model" half; without it the value only
   * round-trips through the database.
   */
  setKnobsDefault(id: string, knobs: ReasoningConfig | null): Promise<void>;

  // ── tool-context-budget-01TCBUD01 WP02 ──────────────────────────────
  /** Read the session's tool-exposure override layer and activated set. */
  getToolExposure(id: string): Promise<SessionToolExposure>;
  /** Persist the session's tool-exposure override; an empty layer clears it. */
  setToolExposure(id: string, exposure: ToolExposure): Promise<void>;
  /**
   * Load tools into the session (server names, exact "server__tool"
   * names or "server__prefix*" globs) — the activation the model's
   * kenaz__load_tools performs. Reports every name not loaded and why.
   */
  loadTools(
    id: string,
    servers: string[],
    tools: string[],
    sticky: boolean,
  ): Promise<LoadToolsResult>;

  // ── session-export-01NDFSEX05 WP03 ──────────────────────────────────
  /**
   * Export the session to a user-chosen local file via the OS-native
   * save dialog. format is "markdown" or "json".
   *
   * Returns ExportResult{path, byteCount} on success.
   * Rejects with ErrExportCancelled when the user dismisses the dialog.
   * Rejects with a Cedar denial error when the policy gate refuses.
   */
  export(
    sessionId: string,
    format: 'markdown' | 'json',
  ): Promise<ExportResult>;
}

/**
 * ArtifactsClient — view-scoped surface backing the artifacts table.
 *
 *   - `list({sessionId, projectId, mimeTypePrefix, source, scopeKind})`
 *     returns rows ordered by createdAt DESC. Empty filter returns
 *     every artifact.
 *   - `get(id)` returns metadata + base64-encoded bytes (Wails
 *     serialises Go `[]byte` to base64).
 *   - `promote(id, scopeKind, scopeId)` moves an artifact's scope.
 *     v1 supports `session → project` only; the spec reserves
 *     a future `global` tier.
 *   - `remove(id)` deletes the artifact (refcount-aware: the on-disk
 *     CAS file is removed only when the last reference drops).
 */
export interface ArtifactsClient {
  list(filter?: ArtifactFilter): Promise<Artifact[]>;
  get(id: string): Promise<ArtifactWithBytes>;
  promote(
    id: string,
    scopeKind: ArtifactScope,
    scopeId: string,
  ): Promise<Artifact>;
  remove(id: string): Promise<void>;
  /**
   * Save the artifact's bytes to a user-chosen path via the OS-native
   * save dialog. Returns the absolute path written, or empty string
   * when the user cancels. Bytes resolve server-side from the media
   * store — no JS-side base64 round-trip.
   */
  saveAs(id: string, suggestedName?: string): Promise<string>;
}

/**
 * ProjectsClient — top-level Project entity CRUD + session membership.
 * Projects group related sessions; sessions outside a project are loose.
 */
/**
 * DocumentsClient — the Documents_* family (contracts/documents-rpc.md).
 * Every call but preview/exportsDir names a session; the backend checks the
 * session exists and decides what it may see. Errors carry
 * "documents: <code>: <message>" — see parseDocumentsError.
 */
export interface DocumentsClient {
  list(sessionId: string): Promise<DocumentSummary[]>;
  get(sessionId: string, id: string): Promise<DocumentRecord>;
  create(sessionId: string, title: string, body: string): Promise<DocumentRecord>;
  update(
    sessionId: string,
    id: string,
    baseVersion: number,
    body: string,
  ): Promise<DocumentRecord>;
  preview(body: string): Promise<DocumentPreview>;
  buildSite(
    sessionId: string,
    slug: string,
    title: string,
    documentIds: string[],
  ): Promise<KnowledgeSiteBuild>;
  exportsDir(): Promise<{ dir: string }>;
}

export interface ProjectsClient {
  list(): Promise<Project[]>;
  get(id: string): Promise<Project>;
  create(name: string, description?: string): Promise<Project>;
  rename(id: string, name: string): Promise<void>;
  updateDescription(id: string, description: string): Promise<void>;
  /**
   * remove deletes the project. When deleteSessions=true, every
   * session attached to the project is deleted as part of the same
   * operation; otherwise sessions become loose.
   */
  remove(id: string, deleteSessions: boolean): Promise<void>;
  addSession(projectId: string, sessionId: string): Promise<void>;
  removeSession(sessionId: string): Promise<void>;
  listSessions(projectId: string): Promise<Session[]>;

  // ── autonomy-dial-01KR3M2A WP03 ─────────────────────────────────────
  /** Read the project's persisted autonomy.Layer override. */
  getAutonomy(id: string): Promise<AutonomyLayer>;
  /** Persist the project's autonomy.Layer override. */
  setAutonomy(id: string, layer: AutonomyLayer): Promise<void>;

  // ── tool-context-budget-01TCBUD01 WP02 ──────────────────────────────
  /** Read the project's tool-exposure override layer (empty when unset). */
  getToolExposure(id: string): Promise<ToolExposure>;
  /** Persist the project's tool-exposure override; an empty layer clears it. */
  setToolExposure(id: string, exposure: ToolExposure): Promise<void>;
}

export interface LLMConnectorClient {
  listProviders(): Promise<Provider[]>;
  /**
   * Every key the configured profiles use, one row per key, labelled by
   * scope (local / user_sync / org / team). Read-only; never key bytes.
   */
  listCredentialKeys(): Promise<CredentialKey[]>;
  /**
   * startStream begins an assistant completion against `profileID` for
   * `sessionID`. modelOverride (optional) selects a non-default model
   * from the profile's authorised set — the backend validates and
   * substitutes it into the request. Returns the subscription id used
   * by `stopStream` and as the correlation key on `llm:stream-chunk`
   * events.
   */
  startStream(
    profileID: string,
    sessionID: string,
    modelOverride?: string,
  ): Promise<string>;
  stopStream(id: string): Promise<void>;
  /**
   * AddProvider persists a personal provider profile. The plaintextApiKey,
   * if supplied, is written to the OS keychain by the backend and zeroed
   * before any further processing. Only the CredentialReference enters
   * providers.json.
   */
  addProvider(input: AddProviderInput): Promise<void>;
  /**
   * UpdateProvider replaces an existing personal provider profile.
   * plaintextApiKey is OPTIONAL — when omitted, the keychain entry
   * is left in place so the user can edit model/region without
   * re-entering their credential.
   */
  updateProvider(input: AddProviderInput): Promise<void>;
  removeProvider(id: string): Promise<void>;
  testProvider(id: string): Promise<TestResult>;
  /**
   * Probe the provider for the set of models the supplied API key is
   * authorized to call. Returns an empty list when the kind has no
   * adapter or no /models endpoint — UI should fall back to manual
   * model entry in that case.
   */
  listModels(kind: string, plaintextApiKey: string): Promise<ModelInfo[]>;
  /**
   * getAttachmentLimits returns the descriptor-driven per-provider attachment
   * capability limits for (provider, model). The chat composer uses these to
   * replace hard-coded byte/count caps with values from the capability YAML.
   * Returns a zero descriptor (imageInput=false, documentInput=false) when the
   * provider or model is unknown. (multimodal-io-01KQ8TDF WP04 / FR-007)
   */
  getAttachmentLimits(
    provider: string,
    model: string,
  ): Promise<AttachmentLimitsView>;
  /**
   * testAndRotateKey — validates plaintextApiKey against the provider's
   * /models endpoint and, on success, overwrites the keychain entry and
   * emits a KindProviderKeyRotated audit event. The plaintext is consumed
   * and zeroed server-side before returning.
   * source should be "inline-toast" or "manual".
   * (provider-keychain-rotation-01KQ8TD9 WP04)
   */
  testAndRotateKey(
    profileID: string,
    plaintextApiKey: string,
    source: string,
  ): Promise<RotationResult>;
  /**
   * resumeAfterKeyRotation — drives a fresh kernel run for the paused
   * chat turn identified by resumeToken (the profileID from RotationResult).
   * No-op when no paused turn exists.
   * (provider-keychain-rotation-01KQ8TD9 WP04)
   */
  resumeAfterKeyRotation(resumeToken: string): Promise<void>;
  /**
   * testProviderKey — validates a plaintext API key against the given provider
   * kind and resource host without writing to the keychain. Used by the
   * AddProvider form to show connection status before the user clicks Submit.
   * The plaintext key is consumed and zeroed server-side before returning.
   * (azure-openai-adapter-01KQ8VMZ WP03)
   */
  testProviderKey(
    kind: string,
    host: string,
    plaintextKey: string,
  ): Promise<import('./types').ProviderKeyTestResult>;

  /**
   * listDetectedLocalRuntimes — returns the detection snapshot for all
   * supported local runtimes (Ollama, llama-server, LM Studio, Jan, GPT4All).
   * Cached for 5 min. Returns [] when HARNESS_LOCAL_RUNTIMES=0.
   * (local-model-runtimes-01KQ8VMZ WP04)
   */
  listDetectedLocalRuntimes(): Promise<LocalRuntimeInfo[]>;

  /**
   * autoConfigureLocalRuntime — detects models from the running runtime
   * and persists a personal provider profile with kind="custom-openai".
   * Throws when the runtime is not running or the feature flag is off.
   * (local-model-runtimes-01KQ8VMZ WP04)
   */
  autoConfigureLocalRuntime(kind: string): Promise<LocalRuntimeConfigResult>;

  /**
   * rescanLocalRuntimes — invalidates the detection cache and triggers a
   * fresh scan. Returns the refreshed snapshot.
   * (local-model-runtimes-01KQ8VMZ WP04)
   */
  rescanLocalRuntimes(): Promise<LocalRuntimeInfo[]>;

  /**
   * listCustomTemplates returns the built-in template summaries from the
   * custom-openai adapter's embedded registry. Returns an empty array when
   * the feature is disabled (HARNESS_CUSTOM_OPENAI=0).
   * (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
   */
  listCustomTemplates(): Promise<CustomTemplateSummary[]>;

  /**
   * recognizeTemplate looks up the best-matching template for the supplied
   * base URL via glob matching. Returns { matched: false } when no template
   * matches.
   * (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
   */
  recognizeTemplate(
    rawURL: string,
  ): Promise<{ matched: boolean; template?: CustomTemplateSummary }>;

  /**
   * probeCustomEndpoint runs the three-step capability probe against a
   * custom OpenAI-compatible endpoint. The plaintext API key is consumed
   * and zeroed server-side.
   * (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
   */
  probeCustomEndpoint(in_: CustomProbeRequest): Promise<CustomProbeResult>;

  // ── model-fallback-routing-01NDFSEX04 ──────────────────────────────────

  /**
   * listFallbackChains returns all known fallback chain summaries —
   * bundled defaults merged with user-managed chains (user wins on ID
   * collision).
   */
  listFallbackChains(): Promise<FallbackChainSummary[]>;

  /**
   * loadChain returns the full chain definition for the given id.
   * Throws ErrFallbackChainNotFound when the id is unknown.
   */
  loadChain(id: string): Promise<FallbackChain>;

  /**
   * saveChain persists a chain (create or overwrite). Throws when
   * maxAttempts exceeds the whole-chain ceiling (5) or the chain is
   * bundled (read-only).
   */
  saveChain(chain: FallbackChain): Promise<void>;

  /**
   * deleteChain removes the chain from user storage. Idempotent —
   * calling it on a non-existent chain is a no-op. Throws when the
   * chain is bundled (read-only).
   */
  deleteChain(id: string): Promise<void>;
}

export interface MCPClient {
  listServers(): Promise<MCPServer[]>;
  startStream(id: string): Promise<string>;
  stopStream(id: string): Promise<void>;
  /**
   * healthSnapshot — the current live-probed health for every installed
   * recipe, keyed by recipe id (connector-lifecycle-truth-01PMZ303
   * UNIT-7/UNIT-8). Before UNIT-7, the state behind this call was a
   * permanently-synthesised "running" for every http/sse recipe; it is
   * now the real, transport-delegated status. Use
   * `subscribeHealthChanges` for push updates rather than polling this
   * repeatedly.
   */
  healthSnapshot(): Promise<Record<string, HealthEntry>>;
  /**
   * subscribeHealthChanges — registers for live `mcp:health-changed`
   * push events (UNIT-8, ruling A-2). Returns a subscription id for
   * `stopStream`. After calling this once, listen for payloads with
   * `useEventStream<HealthEntry>('mcp:health-changed', handler)` — the
   * subscription id itself is only needed for teardown, not for
   * receiving events (the broker delivers on the fixed `view:kind`
   * topic, not a per-subscription channel).
   */
  subscribeHealthChanges(): Promise<string>;
  /**
   * testRecipe — run a one-shot connection test against the recipe
   * identified by recipeID (mission mcp-server-install-01KQ8TDP, WP07).
   *
   * `env` and `config` override the recipe's stored values and are safe
   * to pass as empty objects. The result is always returned; transport-
   * level failures are reflected in `result.ok === false` / `result.error`
   * rather than a thrown error. A thrown error indicates a pre-flight
   * failure (recipe not found, catalog not wired).
   */
  testRecipe(
    recipeID: string,
    env?: Record<string, string>,
    config?: Record<string, unknown>,
  ): Promise<MCPTestResult>;
  /**
   * importClaudeDesktopConfig — translate a pasted Claude Desktop /
   * Cursor `mcpServers` JSON config into harness recipes (mission
   * mcp-server-install-01KQ8TDP, WP08).
   *
   * Pass `dryRun: true` to render the per-entry ✓/✗ summary in the
   * Add MCP Server modal without writing anything to disk. Pass
   * `dryRun: false` (with optional per-entry `keepIds` filter) to
   * commit kept entries to `<DataDir>/mcp/recipes/_imports/`.
   */
  importClaudeDesktopConfig(
    req: MCPImportRequest,
  ): Promise<MCPImportResponse>;
  /**
   * saveCustomRecipe — persist a user-authored recipe from the Custom tab
   * (mission mcp-connector-lifecycle-01PMMC01, WP06). Throws on
   * validation failure (empty command for a stdio recipe, missing URL
   * for http/sse, etc.) — the same rule every shipped recipe satisfies.
   * The resolved value's `id` echoes the saved id; callers that need the
   * full saved recipe should re-fetch via Tools_ListRecipes.
   */
  saveCustomRecipe(req: MCPSaveCustomRecipeRequest): Promise<{ id: string }>;
  /**
   * setToolPolicy — the writer for the static permission source
   * (trust-surfaces-that-fire-01PMZ202 WP24, finding CHAT-05):
   * `<DataDir>/mcp_servers.json` had a reader
   * (toolloop.NewStaticResolverFromDataDir) but nothing that ever wrote
   * it, so a "confirm each use" / "deny" policy could never be produced
   * from a shipped surface. `tool: '*'` sets a whole-server policy.
   * The static resolver is read once at chassis boot — this takes
   * effect on the next restart, not the running session.
   */
  setToolPolicy(
    server: string,
    tool: string,
    policy: MCPToolPolicy,
    reason?: string,
  ): Promise<void>;
  /** listToolPolicies — every rule currently persisted in mcp_servers.json. */
  listToolPolicies(): Promise<MCPToolPolicyRule[]>;
}

export type {
  MCPTestResult,
  MCPImportRequest,
  MCPImportResponse,
  MCPImportEntry,
  MCPImportStatus,
  MCPTranslationReport,
  MCPImportWrotePath,
  MCPSaveCustomRecipeRequest,
  MCPToolPolicy,
  MCPToolPolicyRule,
  AttachmentLimitsView,
};

export interface A2AClient {
  listCards(): Promise<A2ACard[]>;
  startStream(): Promise<string>;
  stopStream(id: string): Promise<void>;
}

export interface WorkflowClient {
  listJobs(): Promise<Job[]>;
  startStream(): Promise<string>;
  stopStream(id: string): Promise<void>;
}

export interface TrustClient {
  listSecretReferences(): Promise<SecretReference[]>;
  getSecretReference(id: string): Promise<SecretReference>;
}

/**
 * TrustAnchorsClient — writer for core/trust's persisted AnchorStore
 * (bundle-download-and-verify-01PMZ909 UNIT-3). Distinct from
 * TrustClient above, which is an unrelated secret-reference surface.
 */
export interface TrustAnchorsClient {
  list(): Promise<TrustAnchor[]>;
  install(req: InstallTrustAnchorRequest): Promise<TrustAnchor>;
}

export interface ContextClient {
  list(): Promise<ContextEntry[]>;
  startStream(): Promise<string>;
  stopStream(id: string): Promise<void>;
}

/**
 * ContextsClient — file-tree CRUD for the Context Library (/contexts).
 *
 * The frontend treats the library as a flat content pool: scope (global
 * / project / session) is a separate concern handled by later WPs. Path
 * arguments are slash-separated and relative to the library root; the
 * Go side validates ".." / absolute / symlink-escape before any I/O.
 */
export interface ContextsClient {
  list(): Promise<ContextNode>;
  /**
   * listAll returns the tree with dotfiles included (excluding the
   * chassis-internal .trash and .recent.json metadata). Backs the
   * "Show hidden" toggle in /contexts (WP05).
   */
  listAll(): Promise<ContextNode>;
  get(path: string): Promise<string>;
  save(path: string, content: string): Promise<void>;
  createFolder(path: string): Promise<void>;
  /**
   * attachModule attaches a whole context module *directory* (one with a
   * root context.md / agents.md) to a scope. The module's root + its
   * front-matter `always:` files load eagerly; the rest are read on demand
   * via read_context_file. Rejects a directory that has no root file.
   */
  attachModule(
    scopeKind: AttachmentScopeKind,
    scopeId: string,
    dirPath: string,
  ): Promise<ModuleAttachment>;
  rename(oldPath: string, newPath: string): Promise<void>;
  delete(path: string): Promise<void>;
  recentlyApplied(limit: number): Promise<string[]>;
  rootPath(): Promise<string>;
  // ── Fleet context-graph sync (fleet-context-graph-sync-01NDFSEX17) ──
  /** Publish a local team/org entry to the fleet context graph. */
  publish(req: ContextPublishRequest): Promise<ContextPublishResult>;
  /** Elevate a team_shared entry to org_shared on the fleet server. */
  promote(nodeID: string): Promise<ContextPromoteResult>;
  /**
   * Where this device last shared each of the given local node ids (layer,
   * and team id for a team share), for the signed-in fleet user. Never-shared
   * ids are omitted (kenaz-fleet spec 018 H-1).
   */
  shareStates(nodeIDs: string[]): Promise<import('./types').ContextShareStateView[]>;
  /** Return a snapshot of the fleet context-graph syncer state. */
  syncStatus(): Promise<ContextSyncStatusView>;
  /**
   * Server-side title+body search over the caller's visible fleet context
   * graph (not the local library tree — that's a client-side filter).
   * teamID narrows to one team; empty searches everything visible. Returns
   * an empty array (no error) when fleet is disabled / unentitled.
   */
  search(
    query: string,
    teamID: string,
    limit: number,
  ): Promise<ContextSearchHitView[]>;
  /**
   * Export the caller's visible fleet context graph as NDJSON ("jsonl") or
   * a gzipped tarball ("tarball"). Returns an empty view (no error) when
   * fleet is disabled / unentitled — callers must check `byte_len`.
   */
  export(teamID: string, format: string): Promise<ContextExportView>;
}

/**
 * AttachmentsClient — scoped context attachments (WP03 backend / WP04 UI).
 *
 * Attachments are durable snapshots of starting context at one of three
 * scopes (`global` / `project` / `session`). The persistence shape lives
 * in core/attachments; the rpc view exposes the typed wire surface
 * mirrored here.
 *
 * `list({scopeKind, scopeId})` returns rows for one scope ordered by
 * position; `listResolved(sessionID)` returns the merged stream in
 * [global..., project..., session...] order, suitable for the chat
 * surface's resolved-context panel.
 *
 * `add` accepts either an inline snapshot (`contentSource: "inline:<sha>"`)
 * or a library reference (`contentSource: "library:<root-rel>"`). The
 * snapshot survives deletion of the underlying library file (FR-202).
 *
 * `refresh(id)` re-reads a `library:<path>` attachment from the Context
 * Library. inline-source attachments are a no-op.
 */
export interface AttachmentsClient {
  list(filter: {
    scopeKind: AttachmentScopeKind | '';
    scopeId?: string;
  }): Promise<Attachment[]>;
  listResolved(sessionID: string): Promise<Attachment[]>;
  add(input: AttachmentAddInput): Promise<Attachment>;
  /**
   * addMedia uploads a base64-encoded image / PDF payload through the
   * MediaStore CAS path (multimodal-io WP02/WP03). The returned
   * Attachment carries `mediaId`, which the chat surface inspects to
   * resolve back to the on-disk binary.
   */
  addMedia(
    scopeKind: AttachmentScopeKind,
    scopeId: string,
    mediaBytesBase64: string,
    mediaType: string,
    originalName: string,
  ): Promise<Attachment>;
  remove(id: string): Promise<void>;
  reorder(
    scopeKind: AttachmentScopeKind,
    scopeId: string,
    idsInOrder: string[],
  ): Promise<void>;
  refresh(id: string): Promise<Attachment>;
}

export interface BundleClient {
  list(): Promise<Bundle[]>;
  get(id: string): Promise<Bundle>;
  // path is used by the local_path channel; url by every network channel
  // (UNIT-6's http_mirror today). Exactly one is meaningful per kind —
  // core/rpc/views/bundle.InstallRequest documents the same split, and
  // core/bundle/channels.Registry.Open refuses any kind with no
  // registered factory, so an unsupported kind fails server-side even
  // if the picker (BundlesView.vue's CHANNEL_KINDS) ever drifts.
  install(req: { kind: string; path?: string; url?: string }): Promise<Bundle>;
  remove(id: string): Promise<void>;
}

export interface PolicyClient {
  explain(input: Record<string, unknown>): Promise<Denial>;
  startStream(): Promise<string>;
  stopStream(id: string): Promise<void>;
}

export interface AuditClient {
  listEntries(filter: AuditFilter): Promise<AuditEntry[]>;
  /**
   * Membership check ONLY — reports whether an entry id is present in
   * the store (or the ring, ring-only posture), nothing about tamper-
   * evidence. core/rpc/views/audit/impl.go's own doc comment on
   * VerifyEntry says as much in Go ("this is membership only"), but
   * that concession never reached this client interface — narrowed
   * here (audit-that-tells-the-truth-01PMZA10 UNIT-6, spec FR-024 /
   * C2V-26). For chain/tamper verification use verifyChain below,
   * which is what AuditView.vue's "Verify chain" button actually
   * calls; verifyEntry has no caller in this codebase.
   */
  verifyEntry(id: string): Promise<boolean>;
  verifyChain(fromID: string, toID: string): Promise<VerifyChainResult>;
  filter(query: AuditFilterQuery): Promise<AuditEntry[]>;
  listSavedQueries(): Promise<SavedAuditQuery[]>;
  saveQuery(q: SavedAuditQuery): Promise<void>;
  deleteQuery(id: string): Promise<void>;
  /** Export audit entries to a file. Returns the absolute file path. */
  export(opts: AuditExportOptions): Promise<string>;
  /** Bulk-delete selected event IDs. Gated by Cedar audit.bulk_purge policy. */
  bulkPurge(eventIDs: string[]): Promise<void>;
  startStream(filter: AuditFilter): Promise<string>;
  stopStream(id: string): Promise<void>;
}

// ── Runtime logs client (mission 01NLOGS01 WP03) ─────────────────────────────

/** Wire-shape for a single runtime log row returned by Logs_Tail. */
export interface LogRow {
  timestamp: string;
  level: 'debug' | 'info' | 'warn' | 'error';
  source: string;
  message: string;
}

/** Filter passed to Logs_Tail. */
export interface LogFilter {
  level?: 'debug' | 'info' | 'warn' | 'error';
  source?: string;
  search?: string;
  limit?: number;
}

/** Client surface for the in-app runtime log store. */
export interface RuntimeLogsClient {
  /** Returns log rows newest-first, filtered by f. */
  tail(filter: LogFilter): Promise<LogRow[]>;
}

export interface SettingsClient {
  get(): Promise<Settings>;
  set(s: Settings): Promise<void>;
  loadRoute(): Promise<string>;
  saveRoute(route: string): Promise<void>;
  logRouteChange(from: string, to: string): Promise<void>;
  loadTheme(): Promise<Theme>;
  saveTheme(theme: Theme): Promise<void>;
  /** Read the long-term-memory opt-in flag (default false). */
  getMemory(): Promise<boolean>;
  /** Persist the long-term-memory opt-in flag. */
  setMemory(enabled: boolean): Promise<void>;
  /**
   * Read the kenaz__web_fetch built-in opt-in (default false).
   * Surfaced as a toggle row in the Tools panel.
   */
  getWebFetchEnabled(): Promise<boolean>;
  /** Persist the kenaz__web_fetch built-in opt-in flag. */
  setWebFetchEnabled(enabled: boolean): Promise<void>;
  /**
   * Read the local-first web-search built-in opt-in (default false).
   * Surfaced as a toggle row in the Tools panel.
   */
  getWebSearch(): Promise<boolean>;
  /** Persist the web-search built-in opt-in flag. */
  setWebSearch(enabled: boolean): Promise<void>;
  /**
   * Read the local-first bash built-in opt-in (default false). Bash
   * is also gated by its per-command allowlist regardless of this
   * toggle.
   */
  getBash(): Promise<boolean>;
  /** Persist the bash built-in opt-in flag. */
  setBash(enabled: boolean): Promise<void>;
  /**
   * Read the kenaz__save_artifact built-in opt-in (default true —
   * saving deliverables is a low-risk primitive that should work on
   * a fresh install). Surfaced as a toggle row in the Tools panel.
   */
  getSaveArtifact(): Promise<boolean>;
  /** Persist the save_artifact built-in opt-in flag. */
  setSaveArtifact(enabled: boolean): Promise<void>;
  /**
   * Read the chat-graph LoopNode iteration cap. Zero on the wire
   * means "use the spec default" (DefaultMaxAgentTurns = 25); the
   * frontend renders the placeholder accordingly.
   */
  getMaxAgentTurns(): Promise<number>;
  /**
   * Persist the chat-graph LoopNode iteration cap. Zero clears the
   * override (resets to the spec default); negatives are normalised
   * to zero by the store.
   */
  setMaxAgentTurns(turns: number): Promise<void>;

  /**
   * Read the monthly-spend notification threshold dial in USD
   * (token-cost-telemetry-01KQ8TD7 WP06). Zero (the default) means
   * the scheduler is disabled; the frontend renders a placeholder
   * accordingly.
   */
  getMonthlyCostNotifyUSD(): Promise<number>;
  /**
   * Persist the monthly-spend notification threshold dial in USD.
   * Zero disables the scheduler. Negatives are normalised to zero by
   * the store; values above $10,000 are rejected with a typed error.
   * The dial takes effect on the next chat turn — the threshold
   * checker reads it fresh on every Manager.Add tail.
   */
  setMonthlyCostNotifyUSD(usd: number): Promise<void>;

  // ── WP08 permission dials ─────────────────────────────────────────

  /**
   * Read the global permission posture dial. "normal" when unset.
   */
  getPermissionMode(): Promise<PermissionMode>;
  /** Persist the global permission posture. */
  setPermissionMode(mode: PermissionMode): Promise<void>;
  /**
   * Read the dangerous-ops override flag (default false).
   * When true, "Allow always" is offered for dangerous-tier resources.
   */
  getPermissionCacheDangerousOps(): Promise<boolean>;
  /** Persist the dangerous-ops override flag. */
  setPermissionCacheDangerousOps(enabled: boolean): Promise<void>;
  /**
   * Read the WP10 migration marker (set by the first-boot migration).
   * The UI reads this to suppress the one-time migration toast.
   */
  getBashAllowlistMigrated(): Promise<boolean>;
  /** Mark the WP10 migration as completed. */
  setBashAllowlistMigrated(migrated: boolean): Promise<void>;
  /** Read the one-time migration toast marker. */
  getPermissionsMigrationToastShown(): Promise<boolean>;
  /** Mark the migration toast as shown. */
  setPermissionsMigrationToastShown(shown: boolean): Promise<void>;
  /**
   * Launch spec L09: the host policy default — "starter", "legacy" (an
   * install that predates the starter policy), or "workbench" (served).
   * Optional: absent on clients with no desktop backend.
   */
  getPolicyDefault?(): Promise<PolicyDefaultView>;
  /** Switch the host policy default ("starter" | "legacy"). */
  setPolicyDefault?(mode: 'starter' | 'legacy'): Promise<void>;
  /** Dismiss the first-run policy notice without changing the default. */
  dismissPolicyDefaultNotice?(): Promise<void>;

  // ── WP05 credential-gate strictness dial ──────────────────────────

  /**
   * Read the WP05 Cedar credential-gate strictness flag (default
   * false / lenient). When false, NotApplicable Cedar outcomes allow
   * credential access. When true (strict), NotApplicable for
   * non-mcp_spawn purposes is treated as deny.
   */
  getCedarStrictCredentialMode(): Promise<boolean>;
  /**
   * Persist the Cedar credential-gate strictness flag. Changes take
   * effect on the next credential Use call without restarting the
   * harness.
   */
  setCedarStrictCredentialMode(enabled: boolean): Promise<void>;
  // ── Builtin filesystem tool dials (builtin-filesystem-tools-01KR3N4P) ──

  /**
   * Read the read-family builtin filesystem tools opt-in
   * (kenaz__read_file, kenaz__list_dir, kenaz__glob, kenaz__grep,
   * kenaz__list_open_worklist). Default false.
   * Surfaced as a toggle row in the Tools panel.
   */
  getFSReadEnabled(): Promise<boolean>;
  /** Persist the read-family filesystem tools opt-in flag. */
  setFSReadEnabled(enabled: boolean): Promise<void>;
  /**
   * Read the write-family builtin filesystem tools opt-in
   * (kenaz__write_file, kenaz__edit_file). Default false.
   * Surfaced as a toggle row in the Tools panel.
   */
  getFSWriteEnabled(): Promise<boolean>;
  /** Persist the write-family filesystem tools opt-in flag. */
  setFSWriteEnabled(enabled: boolean): Promise<void>;
  /**
   * Return whether the runtime filesystem-access-request built-in
   * (`kenaz__request_filesystem_access`) is enabled. Default: true.
   */
  getFSRequestAccessEnabled(): Promise<boolean>;
  /**
   * Persist the runtime filesystem-access-request built-in toggle.
   * Changes take effect on the next model turn without restarting.
   */
  setFSRequestAccessEnabled(enabled: boolean): Promise<void>;

  // ── Todo tool dial (builtin-tools-search-and-elicitation-01KZNP3D WP07) ──

  /**
   * Read the kenaz__todo_write builtin opt-in (default false — tool off
   * until the user enables it from the Tools panel).
   */
  getTodoEnabled(): Promise<boolean>;
  /** Persist the kenaz__todo_write builtin opt-in flag. */
  setTodoEnabled(enabled: boolean): Promise<void>;

  // ── autonomy-dial-01KR3M2A WP03 ─────────────────────────────────────
  /** Read the persisted global autonomy.Layer. */
  getAutonomy(): Promise<AutonomyLayer>;
  /** Persist the global autonomy.Layer. Empty Layer clears overrides. */
  setAutonomy(layer: AutonomyLayer): Promise<void>;

  // ── mcp-server-health-ui-01KQ8TD6 WP06 ──────────────────────────────
  /**
   * Returns whether MCP servers should auto-restart after two consecutive
   * ping failures. Default: true.
   */
  getMCPAutoRestart(): Promise<boolean>;
  /**
   * Model-call telemetry settings (llm-call-telemetry-01LLMTEL01 WP02):
   * the OpenRouter stats pull, retention, and the default-off "Share
   * model-call telemetry with Fleet" opt-in.
   */
  getModelCallTelemetry(): Promise<ModelCallTelemetrySettings>;
  /** Persist them; turning sharing on exports only calls that start afterwards. */
  setModelCallTelemetry(mc: ModelCallTelemetrySettings): Promise<void>;
  /**
   * The device name Fleet admins see for this install (Fleet ER-43):
   * share on/off (default on), computer name or custom name. The
   * read-only fields carry the computer, default and effective names.
   */
  getFleetDeviceName(): Promise<FleetDeviceNameSettings>;
  /** Persist it; when signed in, Fleet sees the change at once. */
  setFleetDeviceName(dn: FleetDeviceNameSettings): Promise<void>;
  /**
   * Recovery for a settings file that cannot be read: moves it aside to
   * settings.json.corrupt-<UTC timestamp> (returned as backupPath), writes
   * the defaults, and turns settings sync off. Rejects, changing nothing,
   * when the file reads fine. Desktop-only (no served dispatch).
   */
  resetUnreadable(): Promise<SettingsResetUnreadableResult>;
  /**
   * The local ML activity store (ml-producer-01MLPRD01 WP11): row counts,
   * size, retention, and whether new activity is also shared with Fleet.
   */
  getMLLocalActivity(): Promise<MLLocalActivity>;
  /** Days to keep local activity (0 = the 90-day default; 1..3650). */
  setMLLocalActivityRetention(days: number): Promise<MLLocalActivity>;
  /** "Delete local activity data": wipes the store, the unsent outbox and task state. */
  deleteMLLocalActivity(): Promise<MLLocalActivity>;
  /** Persist the MCP auto-restart dial. */
  setMCPAutoRestart(enabled: boolean): Promise<void>;

  // ── tool-context-budget-01TCBUD01 WP02 ──────────────────────────────
  /**
   * The user's per-server / per-tool exposure tiers, schema budget and
   * activation TTL as stored (0 = default), plus the read-only effective
   * budget and TTL.
   */
  getToolExposure(): Promise<ToolExposureSettings>;
  /** Persist exposure tiers, budget and TTL (0 = default); effective* fields are ignored. Unknown tiers are refused. */
  setToolExposure(settings: ToolExposureSettings): Promise<void>;
  /** Returns the persisted embedder provider profileId and modelOverride. */
  getEmbedderConfig(): Promise<EmbedderConfigResult>;
  /** Persists embedder provider selection and optional model override.
   *  Pass empty strings to reset to auto-pick / per-Kind-default behaviour.
   */
  setEmbedderConfig(profileID: string, modelOverride: string): Promise<void>;

  // ── per-message-token-meter-01KR3PQR ─────────────────────────────────
  /**
   * Returns whether the per-message token meter chip is shown.
   * Default false (chip hidden — keeps chat uncluttered).
   */
  getShowPerMessageTokenMeter(): Promise<boolean>;
  /** Persist the per-message token meter visibility toggle. */
  setShowPerMessageTokenMeter(enabled: boolean): Promise<void>;

  // ── multimodal-io-01KQ8TDF WP08 / FR-022 / FR-023 ────────────────────
  /**
   * Returns whether the multimodal input feature (image + PDF attachments)
   * is enabled. Default true on a fresh install. When false, ChatInput hides
   * the paperclip button and drop overlay. The HARNESS_MULTIMODAL_IN env flag
   * can independently force-disable this.
   */
  getMultimodalInput(): Promise<boolean>;
  /**
   * Persists the multimodal input feature toggle. When false, ChatInput hides
   * the paperclip, the drop overlay becomes a no-op, and image/PDF clipboard
   * items are ignored on paste.
   */
  setMultimodalInput(enabled: boolean): Promise<void>;

  // ── multimodal-io-extended-01KQ8TD2 WP06 — generated image capture dials ──
  /**
   * Returns whether model-generated images are automatically captured into
   * the artifact store. Default true (zero-value disabled → enabled).
   */
  getAutoCaptureGeneratedImages(): Promise<boolean>;
  /**
   * Persists the auto-capture toggle. When false, generated images are
   * streamed to the UI but not written to the artifact store.
   */
  setAutoCaptureGeneratedImages(enabled: boolean): Promise<void>;
  /**
   * Returns the effective per-image byte cap for the auto-capture pipeline.
   * Returns the server default (20 MiB) when the persisted value is zero.
   */
  getMaxGeneratedImageBytes(): Promise<number>;
  /**
   * Persists the per-image byte cap in bytes. Zero resets to the server
   * default (20 MiB). Negative values are clamped to zero server-side.
   */
  setMaxGeneratedImageBytes(bytes: number): Promise<void>;

  // ── provider-keychain-rotation-01KQ8TD9 WP07 ─────────────────────────
  /**
   * Returns whether the harness should automatically redrive the paused turn
   * after the user rotates an API key. Default true. Hidden when
   * appInfo.keychainRotationEnabled === false.
   */
  getAutoResumeOnKeyRotation(): Promise<boolean>;
  /**
   * Persists the auto-resume-after-key-rotation toggle. When false,
   * TestAndRotateKey returns an empty AutoResumeToken and the user must
   * manually resend the failed turn.
   */
  setAutoResumeOnKeyRotation(enabled: boolean): Promise<void>;

  // ── artifact-preview-binary-rendering-01KQ8TD5 WP07 ─────────────────
  /**
   * Returns the runtime artifact-preview feature config:
   *   - enabled: false when HARNESS_ARTIFACT_BINARY_PREVIEW=false (default true)
   *   - maxBytes: byte cap from HARNESS_ARTIFACT_PREVIEW_MAX_BYTES (default 5 MiB)
   *   - timeoutMs: preview abort timeout (default 2000 ms)
   */
  getArtifactPreview(): Promise<{ enabled: boolean; maxBytes: number; timeoutMs: number }>;
  /** Read the auto-title opt-in flag (default true). */
  getAutoTitleEnabled(): Promise<boolean>;
  /** Persist the auto-title opt-in flag. */
  setAutoTitleEnabled(enabled: boolean): Promise<void>;

  /** Read the user's chat custom-instructions text (default empty). */
  getChatCustomInstructions(): Promise<string>;
  /** Persist the user's chat custom-instructions text (empty clears it). */
  setChatCustomInstructions(text: string): Promise<void>;

  /**
   * Returns the vendored risk-rater model comparison
   * (risk-rated-autonomy-01PMRA01, owner ruling 2026-09-15: 234 calls /
   * 9 models) the risk-rater-model picker renders alongside each
   * candidate model. Static reference data — fetch once per view mount.
   */
  getRiskRaterBenchmark(): Promise<RiskRaterBenchmark>;

  // ── audit-log-enhancement-01KX5R8F WP07 — retention settings ──────────
  /** Read the audit-log retention strategy and window. */
  getAuditSettings(): Promise<import('./types').AuditSettings>;
  /** Persist the audit-log retention strategy and window. */
  setAuditSettings(s: import('./types').AuditSettings): Promise<void>;

  // ── fleet-auth-foundation-01NDFSEX08 WP05 ───────────────────────────────
  /**
   * Kick off the PKCE loopback auth flow. Opens the system browser,
   * waits for the callback, exchanges the code, enrolls with fleet, and
   * returns the user's Identity. Returns an error when fleet is disabled.
   */
  fleetSignIn(): Promise<FleetIdentity>;
  /**
   * Cancel the in-flight sign-in flow (fleet-session-truth-01DOGF0A FR-5).
   * The pending fleetSignIn() rejects with "context canceled". No-op when
   * no flow is running.
   */
  fleetSignInCancel(): Promise<void>;
  /**
   * kenaz-fleet ER-40: Fleet refused to replace this device's keys without a
   * fresh sign-in (deviceKeys.status === 'reauth_required'). Opens the
   * browser for a fresh sign-in, then retries the key update once. Cancel
   * with fleetSignInCancel() (rejects with "context canceled"; the
   * reauth_required state stays on the session).
   */
  fleetDeviceKeysReauth(): Promise<void>;
  /** Clear tokens and identity cache. */
  fleetSignOut(): Promise<void>;
  /** Re-call the fleet enroll endpoint and update the cached identity. */
  fleetRefreshIdentity(): Promise<FleetIdentity>;
  /**
   * Return the active env profile info for UI rendering. Does NOT
   * expose ClientID, APIAudience, or any secret fields.
   */
  fleetProfile(): Promise<FleetProfileInfo>;
  /**
   * The single fleet-session snapshot (fleet-session-truth-01DOGF0A FR-1).
   * Components do not call this directly — they read `useFleetSession()`,
   * which calls it once and then follows `fleet:session-changed`.
   */
  fleetSession(): Promise<FleetSessionView>;
  /**
   * Effective harness model slots and where each came from
   * (Settings_ModelSlots; fleet-workbench-next-plan B11). Served-only and
   * read-only: undefined on the desktop client, which has per-slot pickers.
   */
  modelSlots?(): Promise<ModelSlotsView>;

  // ── fleet-capability-surface-01NDFSEX09 WP11 ────────────────────────────
  /** Return the in-memory fleet capability snapshot. */
  fleetCapabilities(): Promise<CapabilitiesView>;
  /** Force a fresh fetch of capabilities from the fleet server. */
  fleetRefreshCapabilities(): Promise<CapabilitiesView>;

  // ── fleet-config-pull-01NDFSEX10 WP02 ───────────────────────────────────
  /**
   * Return the current config-pull poller state: last applied bundle_id,
   * last applied timestamp, last error (if any), and source.
   */
  fleetConfigPullStatus(): Promise<FleetConfigPullStatusView>;
  // ── fleet-emergency-lockdown-01NDFSEX12 WP02 ────────────────────────────
  /** Return the current fleet emergency lockdown state. */
  fleetLockdownStatus(): Promise<LockdownStatusView>;
  // ── fleet-integrity-observability WP02 ──────────────────────────────────
  /** Global fleet health summary: signing-key presence + config source + session state. */
  fleetHealth(): Promise<FleetHealthView>;
  // ── fleet-integrity-observability WP09 ──────────────────────────────────
  /** Returns the per-class telemetry opt-in set from the fleet store. */
  fleetTelemetryOptIns(): Promise<import('./types').TelemetryOptInView[]>;
  /** Flip a single telemetry class opt-in. */
  setFleetTelemetryOptIn(className: string, optedIn: boolean): Promise<void>;
  /**
   * The caller's Fleet teams from GET /api/v1/me as a tree (kenaz-fleet spec
   * 018 H-1): the default team first as the org root, parent before
   * children, each with the indent level it is drawn at. Keyed by id; an
   * older Fleet without tree fields yields a flat list.
   */
  fleetTeams(): Promise<import('./types').FleetTeamView[]>;
}

/**
 * PermissionsClient — the WP08 permission grants + resolution surface.
 *
 * Grants are persisted Cedar policy snippets written by "Allow always"
 * decisions. The settings panels call listGrants(family) to populate
 * their lists; revokeGrant deletes the underlying .cedar file and
 * triggers a Cedar engine reload.
 *
 * resolve() is called by the four permission modals when the user
 * clicks Allow Once, Allow Always, or Deny (or Esc / timeout fires
 * the deny path automatically).
 */
export interface PermissionsClient {
  /**
   * List accumulated "Allow always" grants, optionally scoped to one
   * resource family. Empty string or omitted = all families.
   */
  listGrants(family?: string): Promise<PermissionGrant[]>;
  /**
   * Revoke a grant by id. Deletes the underlying .cedar file and
   * triggers a Cedar engine reload. The settings panel calls this from
   * the row's "Revoke" button.
   */
  revokeGrant(id: string): Promise<void>;
  /**
   * Resolve a pending permission prompt. Called by each modal after
   * the user decides. The pending backend goroutine unblocks server-side.
   */
  resolve(requestID: string, decision: string): Promise<void>;
  /**
   * List every in-flight pending permission prompt across all four
   * families, already flattened through the harness's single
   * projection (rpc.FlattenPendingRequest) — byte-identical to what the
   * live `<family>:permission-pending` topic pushes. Each family's
   * modal calls this on mount and filters by `family` client-side
   * (consent-surfaces-truth-01PMTR01 WP03 / dead-code-audit A11): a
   * prompt issued before a reload, hot-reload, or WS reconnect is
   * otherwise lost to the frontend even though the goroutine backing it
   * is still parked server-side, and the turn hangs until the
   * registry's 5-minute timeout fail-closed denies it.
   */
  listPending(): Promise<PermissionRequest[]>;
  /**
   * Restart a pending prompt's timeout ("I need more time", WCAG 2.2
   * SC 2.2.1). Resolves to the new deadline (RFC 3339). Rejects with the
   * registry's unknown-request error when the prompt already resolved.
   */
  extend(requestID: string): Promise<string>;
}

/**
 * MemoryClient backs the chat-surface "📌 remember this" button + the
 * /memory management view. Privacy: chunks live in the harness's data
 * directory; the only network call is the embedding request when a
 * new pin is staged.
 *
 * Scope (WP06): RememberMessage accepts a third arg, one of
 * `'session' | 'project' | 'global'`, defaulting to `'session'` when
 * the caller omits it. PromoteScope moves an existing chunk to a wider
 * scope in place and resolves to the SAME id (memory-sync-01MEMSY01
 * WP03; UI must still refresh after the call to pick up the new scope).
 */
export interface MemoryClient {
  listChunks(filter?: MemoryListFilter): Promise<MemoryChunk[]>;
  rememberMessage(
    sessionID: string,
    messageID: string,
    scope?: MemoryScopeKind,
  ): Promise<string>;
  promoteScope(
    chunkID: string,
    newScopeKind: MemoryScopeKind,
    newScopeID: string,
  ): Promise<string>;
  forget(id: string): Promise<void>;
  /** Pin / unpin a chunk so it survives the prune sweep (WP15). */
  pin(id: string, pinned: boolean): Promise<void>;
  /** Tail the greedy-memory hook journal — what was captured at each
   * kernel boundary (WP16). */
  journalTail(
    scope: string,
    sinceSeq: number,
    limit: number,
  ): Promise<MemoryJournalEntry[]>;
  /** Compute the would-prune set without mutating the store (WP15). */
  prunePreview(scope: string): Promise<MemoryPrunePreview>;
  /** Apply the prune sweep immediately (WP15). */
  runPruneNow(scope: string): Promise<MemoryPruneStats>;
  /** Return the §2.4 health snapshot (counts, activity, embedder info). */
  healthSnapshot(): Promise<MemoryHealthSnapshot>;
  /** Probe the wired embedder against "hello world"; returns vector dims. */
  testEmbedder(): Promise<number>;
  /** Return the §2.7 LegendBar capture-rate snapshot. */
  captureRate(): Promise<MemoryCaptureRateSnapshot>;
  /**
   * Inspect configured provider profiles for embedder eligibility — no
   * Embedder is constructed. The Settings → Memory banner calls this on mount
   * to determine whether to surface the "no memory provider" affordance.
   */
  embedderEligibility(): Promise<MemoryEmbedderEligibility>;
  /**
   * Toggle the "user pin" (Mark as important) flag on a chunk. Pins
   * increment the user_pins promotion counter, raising its score.
   * (memory-narrative-layer-01KQ8TD1 WP07).
   */
  markImportant(chunkID: string, pinned: boolean): Promise<void>;
  /** Count narrative synthesis jobs that have exhausted all retries. */
  narrativeFailedCount(): Promise<number>;
  /** List narrative synthesis jobs that have exhausted all retries. */
  narrativeFailedList(): Promise<NarrativeJobStatus[]>;
  /** Reset a failed narrative job so the Promoter will retry it. */
  retryFailedNarrative(jobID: string): Promise<void>;
  /** Return the retrieval/citation/pin counters and score for a chunk. */
  narrativeMetricsForChunk(chunkID: string): Promise<NarrativeMetrics>;
  // ── Capstone (memory-inspection-ui-01KX5R8E) ─────────────────────────
  /** Return the most recent retrieval report for a session (§2.1 inspector, FR-001). */
  lastRetrieval(sessionID: string): Promise<RetrievalReport>;
  /** Embed query and return ranked ScoredChunks (§2.2 embedding probe, FR-003). */
  embeddingProbe(query: string, limit?: number): Promise<ScoredChunk[]>;
  /** Re-run narrative synthesis on a chunk (§2.3, FR-004). */
  resummarizeChunk(chunkID: string): Promise<MemoryChunk>;
  /** Return the full audit chain for a chunk (§2.6 provenance drawer, FR-007). */
  getChunkProvenance(chunkID: string): Promise<ChunkProvenance>;
}

/**
 * HooksClient backs the /hooks management view. Hooks are stored in
 * <DataDir>/hooks.json (mode 0600) and dispatched on the chat
 * pre_send / post_send lifecycle. Memory.retrieve / memory.persist
 * are the v1 preinstalled builtins; the surface ships extension
 * points for `shell` and `mcp` hooks the user configures.
 *
 * hooks-event-surface-expansion-01KZNP3A WP07b.
 */
export interface HooksClient {
  list(): Promise<Hook[]>;
  /**
   * Fetch a single hook by id.
   * NARROWED (controls-and-readouts-that-tell-the-truth-01PMZ808
   * UNIT-14 WP19, C2V-27, 2026-08-21): zero `.vue` callers today —
   * `list()` is the live path HooksSettingsView.vue reads.
   */
  get(id: string): Promise<Hook>;
  add(input: Hook): Promise<Hook>;
  update(input: Hook): Promise<void>;
  remove(id: string): Promise<void>;
  availableBuiltins(): Promise<BuiltinDescriptor[]>;
  /** Auto-install the two preinstalled memory hooks (idempotent). */
  installStarterMemory(): Promise<void>;
  /** Remove the two preinstalled memory hooks (idempotent). */
  removeStarterMemory(): Promise<void>;
  /**
   * Fire the hook against a synthetic JSON payload string and return the
   * per-hook HookOutput + MergedOutput for the DryRunDrawer.
   * Shell hooks are actually executed; builtin/mcp hooks return a stub.
   */
  dryRun(hookID: string, syntheticPayload: string): Promise<DryRunResult>;
}

/**
 * ToolsRecipesClient — view-scoped surface for the shipped MCP recipes
 * catalog. Drives the Tools panel toggles + key-prompt modal.
 *
 *   - `list()` returns every shipped recipe overlaid with its
 *     enabled-state, live status snapshot, and keys-resolvable hint.
 *   - `install(id, env)` enables the recipe, stores any provided keys
 *     in the OS keychain, and spawns the server. The plaintext env
 *     map crosses the Wails boundary once and is zeroed on the Go
 *     side; the frontend caller should not retain it.
 *   - `uninstall(id)` stops the running server (SIGTERM grace) and
 *     removes the recipe from the persisted enabled list. Keychain
 *     entries are NOT deleted — explicit deletion goes through
 *     `forgetKey`.
 *   - `forgetKey(id, envName)` removes one keychain entry.
 *   - `status(id)` returns the live status snapshot for one recipe.
 */
export interface ToolsRecipesClient {
  list(): Promise<RecipeListing[]>;
  /**
   * install enables the recipe, stores any provided env keys in the
   * OS keychain, expands the per-install ConfigOption values
   * (directory_list paths, booleans, strings), and spawns the server.
   * `config` is optional — recipes that declare no ConfigOptions
   * (e.g. Brave Search) accept any value (including undefined / {}).
   */
  install(
    id: string,
    env: Record<string, string>,
    config?: Record<string, unknown>,
  ): Promise<RecipeStatus>;
  /**
   * signIn runs the MCP OAuth authorization flow for a remote recipe whose
   * `recipe.auth.kind === 'mcp_oauth'`: it opens the system browser, the user
   * approves access, and the harness stores the bearer token and respawns the
   * recipe authenticated. Rejects when the recipe is not OAuth-capable or has
   * no configured client_id.
   */
  signIn(id: string): Promise<RecipeStatus>;
  uninstall(id: string): Promise<void>;
  forgetKey(id: string, envName: string): Promise<void>;
  status(id: string): Promise<RecipeStatus>;
  /**
   * config returns the persisted per-install ConfigOption map for an
   * enabled recipe (e.g. {allowed_directories: [...]} for the
   * filesystem recipe). Returns an empty object for recipes that are
   * not enabled or have no config.
   */
  config(id: string): Promise<Record<string, unknown>>;
  /**
   * checkPrereqs inspects the recipe's command and returns any runtimes
   * (uv/uvx, npx/node) that are not present in $PATH. An empty array means
   * all prerequisites are satisfied. Call this when the install dialog opens
   * so missing-runtime errors surface before the user clicks Install.
   */
  checkPrereqs(id: string): Promise<MissingPrereq[]>;

  /**
   * placeRecipeFile copies the user-selected credentials file (srcPath) into
   * the target location declared by the recipe's file prereq
   * (e.g. ~/.gmail-mcp/gcp-oauth.keys.json). The harness creates the target
   * directory (0700) if absent and writes the file at mode 0600.
   *
   * Security: recipeID must be a known recipe with a registered file prereq —
   * the destination is always the recipe's declared TargetPath.
   */
  placeRecipeFile(recipeID: string, srcPath: string): Promise<void>;

  /**
   * beginDeviceAuth starts the RFC 8628 device-authorization flow for a
   * recipe whose `primary_auth === 'device_code'`. Posts to the provider
   * device-authorization endpoint and returns the display-safe
   * DeviceAuthBeginResult (user_code + verification_uri). The device_code
   * is held server-side and never crosses the Wails boundary.
   * Call pollDeviceAuth after showing user_code to the user.
   */
  beginDeviceAuth(id: string): Promise<DeviceAuthBeginResult>;

  /**
   * pollDeviceAuth blocks until the user approves the device authorization,
   * the code expires, the user denies, or the call is cancelled. On success
   * the token is persisted to the OS keychain server-side (never returned
   * here) and the recipe is respawned authenticated. Returns RecipeStatus.
   */
  pollDeviceAuth(id: string): Promise<RecipeStatus>;
}

/**
 * DeviceAuthBeginResult is the display-safe shape returned by beginDeviceAuth.
 * The frontend renders userCode prominently and opens verificationUri in a
 * browser tab so the user can authorize the device.
 */
export interface DeviceAuthBeginResult {
  /** Short human-readable code the user enters at verificationUri. */
  userCode: string;
  /** URL to open in a browser so the user can enter userCode. */
  verificationUri: string;
  /** Seconds until the device code expires. */
  expiresIn: number;
}

/** Result returned by requestAdditionalAllowedDir. */
export interface FSAccessResult {
  granted: boolean;
  /** The expanded (resolved) absolute path, populated when granted. */
  expanded: string;
  /** Human-readable message for granted=false cases. */
  message: string;
}

export interface ToolsClient {
  recipes: ToolsRecipesClient;
  /**
   * Open the OS-native directory-picker dialog and return the
   * absolute path the user selects. Returns empty string when the
   * user cancels.
   */
  pickDirectory(title?: string, defaultDir?: string): Promise<string>;
  /**
   * Request that the harness add path to the filesystem recipe's
   * allowed_directories at runtime. Fires the Cedar interactive
   * prompt; blocks until the user resolves or the context cancels.
   * Returns { granted: true, expanded: canonicalPath } on approval.
   */
  requestAdditionalAllowedDir(
    path: string,
    reason: string,
    recipeID?: string,
  ): Promise<FSAccessResult>;
  /**
   * Every tool server's schema cost and resolved exposure tier
   * (tool-context-budget-01TCBUD01 §2.5). With sessionId set the tiers
   * are that session's (override and activated set included); otherwise
   * projectId's, or the user's default when projectId is empty.
   */
  schemaCosts(sessionId: string, projectId: string): Promise<ServerSchemaCost[]>;
}

/**
 * ShellClient — view-scoped surface for OS-shell affordances.
 *
 *   - openInOSBrowser opens an absolute filesystem path in the OS
 *     file browser via Wails's BrowserOpenURL.
 *   - pathComplete resolves up to 32 path completions for the
 *     supplied partial. Completions whose canonical form lands in
 *     the deny-list are filtered out (multimodal-io WP04 backs the
 *     chat-input @filepath shortcut).
 *   - readFile reads a single file's bytes + MIME type, with deny-
 *     list enforcement and per-kind size caps. The bytes are
 *     base64-encoded on the wire.
 */
export interface ShellClient {
  openInOSBrowser(path: string): Promise<void>;
  pathComplete(partial: string): Promise<string[]>;
  readFile(path: string): Promise<ShellReadFileResult>;
  /**
   * pickFile opens the OS-native file-picker dialog and returns the absolute
   * path of the chosen file, or an empty string if the user cancels.
   * Used by the AskUserQuestion dialog's "file" kind (WP10).
   *
   * @param title      Dialog title; defaults to "Choose a file" when empty.
   * @param defaultDir Starting directory hint; pass "" to let the OS decide.
   * @param filters    Optional display+pattern filter pairs in the form
   *                   "Display Name|*.ext1;*.ext2". Pass [] for no filtering.
   */
  pickFile(title: string, defaultDir: string, filters: string[]): Promise<string>;
}

/**
 * BashExecResult — kenaz__bash tool's JSON return shape, surfaced via
 * the Bash_Exec binding for the chat-input `!cmd` shell-escape.
 */
export interface BashExecResult {
  stdout: string;
  stderr: string;
  exitCode: number;
  truncated: boolean;
}

/**
 * BashClient — chat-input shell-escape surface. `!cmd` in the composer
 * dispatches here (Cedar gate applies); result is rendered inline as a
 * synthetic system message.
 */
export interface BashClient {
  exec(sessionID: string, command: string): Promise<BashExecResult>;
}

/**
 * SlashClient — view-scoped surface for in-chat slash commands.
 *
 *   - list returns the registered visible commands (sorted) so the
 *     autocomplete dropdown can render without a round-trip per
 *     keystroke (single fetch on mount).
 *   - execute parses raw ("/foo arg1 arg2") and dispatches to the
 *     registered handler. Unknown commands and parse errors surface
 *     as SlashExecuteResults with kind="error" — the surface never
 *     crashes the composer.
 */
export interface SlashClient {
  list(): Promise<SlashCommandInfo[]>;
  execute(sessionID: string, raw: string): Promise<SlashExecuteResult>;
}

/**
 * SlashcmdClient — user-defined slash command CRUD + dispatch
 * (mission user-slash-commands-01KQ8TD9) and fleet skill CRUD
 * (mission fleet-skills-sync-01NDFSEX18).
 */
export interface SlashcmdClient {
  list(projectID: string): Promise<UserCommandSummary[]>;
  get(name: string, projectID: string): Promise<UserCommand>;
  save(cmd: UserCommand): Promise<void>;
  delete(name: string, projectID: string): Promise<void>;
  run(
    name: string,
    args: Record<string, string>,
    sessionID: string,
    projectID: string,
    cwd: string,
    selection: string,
  ): Promise<SlashRunResult>;
  // ── fleet skill CRUD (fleet-skills-sync-01NDFSEX18 WP04/WP06) ─────────
  /** Returns all fleet-installed skills (catalog + mandated). */
  skillList(): Promise<SkillItem[]>;
  /** Downloads and live-registers a skill from the catalog. NOT signature-verified today — fleet signs only the org config bundle (mandated items); catalog payloads carry no fleet signature (register C-2). */
  skillInstall(catalogID: string, version: string): Promise<void>;
  /** Removes and live-unregisters a skill by its store ID. */
  skillUninstall(skillID: string): Promise<void>;
  /** Signs and publishes a user command as a fleet skill. */
  skillPublish(name: string, projectID: string, visibility: string): Promise<void>;
  /** Sets a local trigger alias to resolve a shadow conflict (FR-401). */
  skillRenameLocalTrigger(skillID: string, newTrigger: string): Promise<void>;
}

/**
 * CorpusClient — bulk-ingest knowledge corpora (mission
 * agent-kernel-graph; Bundle C WP10/WP11). Backs the Knowledge view's
 * three surfaces:
 *
 *   - listCorpora / createCorpus / deleteCorpus drive the corpus list.
 *   - ingestPath kicks off a background job; jobStatus polls progress.
 *   - listFiles / listChunks render the per-corpus detail view.
 *   - retrieve runs cosine top-K with an enforced token-budget cap.
 *
 * The Go side persists chunk text + embeddings under
 * `<DataDir>/corpora/<id>/`; only the text crosses the Wails boundary.
 */
export interface CorpusClient {
  listCorpora(scope: string): Promise<Corpus[]>;
  createCorpus(req: CorpusCreateRequest): Promise<Corpus>;
  getCorpus(corpusID: string): Promise<Corpus>;
  deleteCorpus(corpusID: string): Promise<void>;
  listFiles(corpusID: string): Promise<CorpusFile[]>;
  listChunks(corpusID: string, fileID: string): Promise<CorpusChunk[]>;
  ingestPath(
    corpusID: string,
    path: string,
    opts: CorpusIngestOptions,
  ): Promise<CorpusIngestStatus>;
  jobStatus(jobID: string): Promise<CorpusIngestStatus>;
  retrieve(
    corpusID: string,
    req: CorpusRetrieveRequest,
  ): Promise<CorpusRetrieveResponse>;
}

/**
 * GraphClient — the agent-graph subsystem (mission agent-kernel-graph;
 * Bundle A WP06). Backs the /agentgraph route's three surfaces:
 *
 *   - listGraphs / loadGraph / saveGraph / deleteGraph drive the library
 *     listing + the editor.
 *   - validate runs the kernel's validator without persisting.
 *   - startRun / getRunStatus / getRunTrace / resume / cancelRun expose
 *     the kernel run lifecycle to the RunView.
 *
 * The Go side persists user graph specs at
 * `<DataDir>/agent_graph/library/<id>.yaml`. The bundled library
 * (`toolloop_default`) is read-only.
 */
export interface GraphClient {
  listGraphs(scope: GraphScope): Promise<GraphInfo[]>;
  loadGraph(id: string): Promise<GraphSpec>;
  saveGraph(spec: GraphSpec): Promise<void>;
  deleteGraph(id: string): Promise<void>;
  validate(yaml: string): Promise<GraphValidationResult>;
  /**
   * checkEdge asks whether one edge may be drawn, at drag time
   * (visual-graph-authoring-01PMUX01 WP03, FR-002). `graphJSON` is the
   * editor buffer the canvas already holds parsed, so the answer is
   * about exactly what is on screen. `reason` is the validator's own
   * message — the same rules the save path applies, from the same Go
   * functions, so the canvas and the save can never disagree.
   */
  checkEdge(
    graphJSON: string,
    edge: GraphEdgeRef,
  ): Promise<GraphEdgeCheckResult>;
  startRun(req: GraphStartRunRequest): Promise<GraphStartRunResponse>;
  getRunStatus(runID: string): Promise<GraphRunStatus>;
  getRunTrace(runID: string, since: number): Promise<GraphRunTraceEvent[]>;
  resume(runID: string, askResponse: string): Promise<void>;
  /**
   * resolveApproval resolves a paused run's pending approval node —
   * approve or reject, with an optional reason
   * (approval-node-01PMZC12 UNIT-3/UNIT-7). This is the sibling verb to
   * `resume`, not a widened form of it: an approval resolution is a
   * verdict, not free text, and resolving an approval through `resume`
   * (or an ask through this) is refused server-side.
   */
  resolveApproval(
    runID: string,
    nodeID: string,
    approved: boolean,
    reason: string,
  ): Promise<void>;
  cancelRun(runID: string): Promise<void>;
  /**
   * materializeRun projects a run — including a chat turn — into a
   * read-only graph spec: one node per action the run took, the agent
   * loop unrolled per iteration, and every tool call its own node
   * (agentgraph-total-convergence-01PMGX01 WP12). The returned spec
   * carries scope 'materialized', which is what opens it read-only.
   */
  materializeRun(runID: string): Promise<GraphSpec>;
}

/**
 * CompactionClient — view-scoped client for the configurable
 * compaction subsystem (mission agent-kernel-graph; Bundle D
 * WP12/WP13). Three operations:
 *
 *   - getConfig / setConfig — read/write one persisted layer.
 *   - getEffective — fetch the merged-cascade view + attribution.
 *   - triggerManualCompaction — fire the manual site for a session.
 *   - listCustomStrategies — agent-graph library entries available
 *     as custom_subgraph strategies.
 */
export interface CompactionClient {
  getConfig(layer: CompactionLayer, scopeID: string): Promise<CompactionConfig>;
  getEffective(scope: CompactionScopeKey): Promise<CompactionEffectiveConfig>;
  setConfig(
    layer: CompactionLayer,
    scopeID: string,
    cfg: CompactionConfig,
  ): Promise<void>;
  triggerManualCompaction(
    sessionID: string,
    opts: CompactionManualOpts,
  ): Promise<CompactionManualResult>;
  listCustomStrategies(): Promise<CompactionCustomStrategy[]>;
  /**
   * Fetch the static tier-explain payload that drives the
   * "What does this mean?" disclosure on the
   * compaction-aggressiveness dial in Settings (mission
   * compaction-strategy-ui-01KQ8TDI §2.2 / §2.9). Numerics come from
   * core/compactionpolicy.Tier() so the UI can never drift.
   */
  getTierExplain(): Promise<CompactionTierExplain[]>;
}

/**
 * NodesClient — manifest-driven node catalog (mission
 * agent-kernel-graph-node-catalog; WP07). Backs WP06's NodePaletteTree
 * + NodeAttributeEditor; `reloadOverrides`/`listUserOverrides`/`doctor`
 * back the node-override diagnostics panel mounted directly on
 * NodePalette.vue (mission controls-and-readouts-that-tell-the-truth-01PMZ808
 * WP18) — there is no standalone debug view for the node catalog.
 */
export interface NodesClient {
  /** List every callable kind + archetype (palette tree source). */
  catalog(): Promise<NodeManifestSummary[]>;
  /** Full resolved manifest with provenance for one id. */
  get(id: string): Promise<NodeManifestDetail>;
  /** Re-scan <DataDir>/agent_graph/nodes/ and atomically swap the catalog. */
  reloadOverrides(): Promise<NodeReloadResult>;
  /** Inspect the user-override directory; list each YAML's parse status. */
  listUserOverrides(): Promise<NodeUserOverrideInfo[]>;
  /** Catalog health one-shot for the NodePalette.vue diagnostics panel. */
  doctor(): Promise<NodeDoctorReport>;
}

/**
 * BranchesClient — conversation branches subsystem (mission
 * agent-kernel-graph; Bundle B WP07/08). Backs the BranchSidebar +
 * CreateBranchModal + MergeSuggestionToast surfaces.
 *
 * v1 is intentionally simple: one parent → one child, one merge action.
 * Spec §4.6 / FR-040 explicitly defers semantic merge / multi-merge /
 * branch-of-branch to v2.
 */
/**
 * SessionWithBranchPointer — flat wire shape returned by
 * Branches_ListWithBranchTree. The frontend builds the tree by grouping
 * on parentSessionId. (branching-ux-polish-01KQ8TD7 WP02/WP03)
 */
export interface SessionWithBranchPointer {
  sessionId: string;
  sessionName: string;
  createdAt: string;
  parentSessionId?: string;
  parentMessageId?: string;
  branchTitle?: string;
  branchDepth?: number;
  parentSessionTitle?: string;
}

export interface BranchesClient {
  list(parentSessionID: string): Promise<Branch[]>;
  create(opts: BranchCreateOptions): Promise<Branch>;
  /** createExplicit creates a branch anchored at a specific message. */
  createExplicit(opts: Pick<BranchCreateOptions, 'parentSessionId' | 'parentMessageId' | 'title'>): Promise<Branch>;
  /**
   * Fetch a single branch's status.
   * NARROWED (controls-and-readouts-that-tell-the-truth-01PMZ808
   * UNIT-14 WP19, C2V-28, 2026-08-21): zero `.vue` callers today —
   * `Branch.status` already ships on every `list()` row and
   * BranchSidebar.vue reads it from there.
   */
  status(branchID: string): Promise<BranchStatusInfo>;
  merge(branchID: string): Promise<void>;
  abandon(branchID: string): Promise<void>;
  recommendModel(
    parentSessionID: string,
    taskHint: string,
    preference: string,
  ): Promise<BranchRecommendedModel>;
  /** Propose a reintegration summary for a subagent branch (WP05/WP06). */
  proposeReintegrationSummary(branchSessionID: string): Promise<ReintegrationProposal>;
  /** Commit the reintegration — inserts summary into parent (WP07). */
  commitReintegration(opts: ReintegrationCommitOptions): Promise<void>;
  /** Persist per-session branch-advisor dismiss flag (WP02). */
  setAdvisorDismissed(sessionID: string, dismissed: boolean): Promise<void>;
  /**
   * listWithBranchTree returns a flat list of sessions with parent
   * pointers for branches under a project. The frontend builds the tree
   * by grouping on parentSessionId. BranchDepth is pre-computed server-side.
   * (branching-ux-polish-01KQ8TD7 WP02/WP03)
   */
  listWithBranchTree(projectId: string): Promise<SessionWithBranchPointer[]>;
  /**
   * Stop a dispatched sub-agent's underlying run and mark its task
   * cancelled (subagent-control-and-background-tasks-01PMZB11 UNIT-8,
   * wired to SubagentTab's Abort button in UNIT-10).
   */
  abortSubagent(branchID: string): Promise<void>;
  /** Append a steering message to a dispatched sub-agent's child session. */
  steerSubagent(branchID: string, message: string): Promise<void>;
  /**
   * Arm a dispatched sub-agent's turn-pause signal — finishes the
   * current turn, starts no further one (owner ruling E-002; NOT
   * immediate).
   */
  pauseSubagent(branchID: string): Promise<void>;
  /** Clear a dispatched sub-agent's turn-pause signal. */
  resumeSubagent(branchID: string): Promise<void>;
}

/**
 * CedarPolicyClient — view-scoped surface for writing and revoking
 * Cedar policy snippets on disk (mission cedar-credential-policy-01KQ8TDE,
 * WP09) plus the full policy editor surface (cedar-policy-editor-ui-01KQ8TD6 WP02).
 */
export interface CedarPolicyClient {
  // ── Panel / list methods (WP14) ───────────────────────────────────
  /** List all loaded policy files (no source). */
  listPolicies(): Promise<PolicyFile[]>;
  /** Re-walk <DataDir>/policy/ and rebuild the active bundle. */
  reloadPolicies(): Promise<void>;
  /** Return up to limit recent gate decisions, newest first. */
  recentDecisions(limit: number): Promise<PolicyDecision[]>;

  /**
   * NARROWED (controls-and-readouts-that-tell-the-truth-01PMZ808
   * UNIT-14 WP19, C2V-29, 2026-08-21): zero `.vue` callers today —
   * PolicyView.vue uses `savePolicy`/`deletePolicy` below instead.
   * Client + Wails bindings only; the Go implementation
   * (`CedarPolicyImpl.WritePolicySnippet`, `core/tools/bash/migrate.go`
   * and `core/rpc/views/tools/impl.go`) stays — it has real non-test
   * production callers unrelated to this client method.
   */
  writeSnippet(name: string, body: string): Promise<void>;
  /** See writeSnippet's narrowing note above; same disposition. */
  revokeSnippet(name: string): Promise<void>;
  // ── Editor methods (cedar-policy-editor-ui-01KQ8TD6) ──────────────
  /** Read a policy file's source. Embedded defaults are read-only. */
  getPolicy(name: string): Promise<PolicyFileDetail>;
  /** Validate source and atomically write if parse succeeds. */
  savePolicy(name: string, source: string): Promise<ParseResult>;
  /** Delete a user-authored policy file. Fails for embedded defaults. */
  deletePolicy(name: string): Promise<void>;
  /** Parse-only: validate source without touching disk. */
  validatePolicy(source: string): Promise<ParseResult>;
  /** Copy a shipped template to <DataDir>/policy/<destName>. */
  installTemplate(templateName: string, destName: string): Promise<PolicyFileDetail>;
}

// ── Search types (cross-session-search mission) ───────────────────────

/**
 * SearchFilters — optional predicates for a Search_Sessions or Search_Unified call.
 * Zero values mean "no filter". Limit defaults to 50 server-side when 0.
 */
export interface SearchFilters {
  projectId?: string;
  sessionId?: string;
  roleFilter?: string;
  limit?: number;
  /**
   * corpora restricts which source corpora are queried in a UnifiedSearch call.
   * Valid values: "messages", "artifacts", "memory", "corpus", "audit".
   * Empty array (or omitted) enables all five corpora.
   */
  corpora?: string[];
}

/** A byte-offset range [start, end) within a SearchHit.snippet string. */
export interface SearchHighlight {
  start: number;
  end: number;
}

/**
 * SearchHit — a single full-text match returned by Search_Sessions or Search_Unified.
 */
export interface SearchHit {
  /** corpus identifies the source ("messages" | "artifacts" | "memory" | "corpus" | "audit"). */
  corpus?: string;
  /** entityId is the stable id within the corpus (messageId for messages, artifact id, etc.). */
  entityId?: string;
  sessionId: string;
  sessionName: string;
  messageId: string;
  role: string;
  snippet: string;
  highlights: SearchHighlight[];
  createdAt: string;
  projectId?: string;
  /** score is a normalised relevance score in [0,1]; higher = more relevant. */
  score?: number;
}

/**
 * SearchClient — full-text search across all session messages + unified cross-corpus.
 */
export interface SearchClient {
  sessions(query: string, filters?: SearchFilters): Promise<SearchHit[]>;
  /**
   * unified fans out across all five corpora (messages, artifacts, memory,
   * corpus, audit) and returns a merged, ranked result list.
   * filters.corpora narrows which corpora are queried.
   */
  unified(query: string, filters?: SearchFilters): Promise<SearchHit[]>;
}

/**
 * StorageClient — storage-health operations (v0.5.1 migration-doctor).
 *
 * getMigrationDriftReport reads the harness_migrations ledger and the
 * registered migration set, compares them, and returns every discrepancy.
 * Never modifies the database.
 *
 * applyDriftFix repairs an id_mismatch entry by backing up data.db and
 * renaming the ledger row's id to match the registered migration's ID.
 * Returns an error for ledger_only / code_only entries.
 */
export interface StorageClient {
  getMigrationDriftReport(): Promise<DriftReport>;
  applyDriftFix(version: number): Promise<void>;
}

// ── Onboarding types (harness-self-mcp-onboarding-01KQ8TDU WP08) ─────────

/**
 * OnboardingState — boot-time state the frontend reads on mount to decide
 * whether to show the onboarding dialog.
 */
export interface OnboardingState {
  firstRun: boolean;
  completed: boolean;
  phase?: string;
  currentState?: string;
  harnessSelfMCPDisabled: boolean;
  /** True after a successful sign-in in the account step (WP03). */
  signedIn?: boolean;
  /**
   * True when the fleet sign-in surface is wired (HARNESS_FLEET_DISABLED != 1).
   * When false the account step CTA may be hidden or rendered as unavailable.
   */
  accountStepAvailable?: boolean;
}

/**
 * OnboardingStepRequest — the (state, event, payload) tuple for FSM.Step.
 */
export interface OnboardingStepRequest {
  state: string;
  event: string;
  payload?: Record<string, string>;
}

/**
 * OnboardingCard — the render descriptor returned by each FSM step.
 */
export interface OnboardingCard {
  title: string;
  body?: string;
  actions?: Array<{ id: string; label: string; primary?: boolean }>;
  fields?: Array<{ id: string; label: string; placeholder?: string; secret?: boolean }>;
  error_message?: string;
  provider_hint?: string;
}

/**
 * OnboardingStepResponse — FSM state + render card returned by Begin/Step.
 */
export interface OnboardingStepResponse {
  state: string;
  card: OnboardingCard;
}

/**
 * StarterSummary — one curated starter prompt descriptor.
 */
export interface StarterSummary {
  id: string;
  title: string;
  description: string;
  recommendedProvider?: string;
  recommendedModel?: string;
  recommendedRecipes?: string[];
}

/**
 * OnboardingRestartPhase2Request — picks the starter for a new onboarding session.
 */
export interface OnboardingRestartPhase2Request {
  starterId: string;
}

/**
 * OnboardingRestartPhase2Response — carries the new session id to navigate to.
 */
export interface OnboardingRestartPhase2Response {
  sessionId: string;
}

/**
 * HandoffHint — non-authenticating deep-link hint from the Fleet welcome page.
 * Pre-fills the email in the account step; never used as authentication.
 * WP04 fleet handoff intake seam.
 */
export interface HandoffHint {
  /** Email address to pre-fill in the sign-in form (display-only). */
  emailHint?: string;
  /** Where the hint came from: "deep_link" | "cli_arg". */
  source?: string;
}

/**
 * ProgressStep — named onboarding step for progress sync (WP07).
 * Mirrors the Go-side ProgressStep string alias.
 */
export type ProgressStep = string;

/**
 * ── Context bootstrap (context-bootstrap-harness-integration) ──────────────
 *
 * Wire types for the context-bootstrap run + health surface. Mirror the Go
 * shapes in core/contextbootstrap (RunStatus) and core/fleet (ContextHealth).
 */

/** Per-connector extraction progress in a bootstrap run. */
export interface ContextConnectorProgress {
  connector_id: string;
  label: string;
  /** "pending" | "running" | "done" | "skipped" | "failed" */
  status: string;
  items_fetched: number;
  nodes_extracted: number;
  budget_hit?: boolean;
}

/** Live progress snapshot pushed on the "contextbootstrap:progress" topic. */
export interface ContextBootstrapRunStatus {
  run_id: string;
  /** "idle" | "interview" | "gating" | "extraction" | "clarify" | "done" | "failed" */
  phase: string;
  started_at?: string;
  connectors: ContextConnectorProgress[];
  total_nodes_written: number;
  coverage_report?: Array<{
    connector_id: string;
    label: string;
    items_fetched: number;
    budget_kind: string;
    budget_limit: number;
  }>;
  error_summary?: string;
  /**
   * Why extracted nodes were not shared beyond this device — today always
   * "personal_requires_share_consent": bootstrap context stays local until
   * the user shares an entry from Knowledge › Curated (fleet contract WP04).
   */
  sharing_skipped?: string;
}

/** A user-declared trusted person, weighted higher in the confidence model. */
export interface BootstrapTrustedPerson {
  identifier: string;
  trust_level: string;
  source: string;
}

/** Request to start a bootstrap run. */
export interface StartBootstrapRunRequest {
  consented_sources: string[];
  trusted_people?: BootstrapTrustedPerson[];
}

/** Result of StartRun / Resume. */
export interface StartBootstrapRunResult {
  run_id: string;
  recipe_version: string;
  status: string;
  fleet_backed: boolean;
}

/** Compact latest-run summary in the health rollup. */
export interface BootstrapLatestRun {
  run_id: string;
  status: string;
  finished_at?: string;
}

/** Context-graph health rollup for the compact health card. */
export interface ContextHealth {
  total_nodes: number;
  nodes_by_source_kind: Record<string, number>;
  last_sync?: string;
  connected_sources: string[];
  latest_run?: BootstrapLatestRun;
}

/**
 * ContextBootstrapClient — view-scoped surface for the context-bootstrap engine.
 * Drives the onboarding bootstrap step (start/status) and the context-health
 * card (health). Live progress arrives on the "contextbootstrap:progress"
 * event topic (subscribe via useEventStream).
 */
export interface ContextBootstrapClient {
  /** Kick a run over the consented connector ids. Blocks until finished. */
  start(req: StartBootstrapRunRequest): Promise<StartBootstrapRunResult>;
  /** Read the latest run status snapshot (progress also streams via events). */
  status(): Promise<ContextBootstrapRunStatus>;
  /** Resume a paused/interrupted run by id. */
  resume(runID: string): Promise<StartBootstrapRunResult>;
  /** Read the context-graph health rollup for the compact card. */
  health(): Promise<ContextHealth>;
  /**
   * Connectors a run could read right now: recipe connectors whose MCP
   * server is running. The onboarding consent step offers only these.
   */
  sources(): Promise<BootstrapSource[]>;
}

/** One connector a bootstrap run may read. Mirrors rpc.BootstrapSource. */
export interface BootstrapSource {
  id: string;
  label: string;
}

/**
 * OnboardingClient — view-scoped surface for the harness first-run dialog.
 * Mission: harness-self-mcp-onboarding-01KQ8TDU WP08.
 */
export interface OnboardingClient {
  state(): Promise<OnboardingState>;
  begin(): Promise<OnboardingStepResponse>;
  step(req: OnboardingStepRequest): Promise<OnboardingStepResponse>;
  dismiss(): Promise<void>;
  restartPhase2(req: OnboardingRestartPhase2Request): Promise<OnboardingRestartPhase2Response>;
  listStarters(): Promise<StarterSummary[]>;
  /**
   * Store a non-authenticating hint from the Fleet welcome page (WP04).
   * Pre-fills the email in the account step. No-ops when fleet is disabled.
   */
  acceptHandoffHint(hint: HandoffHint): Promise<void>;
  /**
   * Return the most recently stored HandoffHint (WP04).
   * NARROWED (controls-and-readouts-that-tell-the-truth-01PMZ808
   * UNIT-14 WP19, C2V-22): no account step exists —
   * OnboardingDialog.vue has no email/account phase — and this method
   * has zero `.vue` callers. The Go implementation is live and correct;
   * only the advertised consumer was false.
   */
  getHandoffHint(): Promise<HandoffHint>;
  /**
   * Record a named onboarding step as complete (WP07).
   * Best-effort: errors are non-fatal and the call never blocks the UX.
   */
  recordProgress(step: ProgressStep): Promise<void>;
  /**
   * Kick a context-bootstrap run over the consented connector ids and mark
   * the bootstrap_run milestone complete when it finishes (WP06). Returns the
   * run id. Degrades to a local no-op (empty run id) when no engine is wired.
   */
  runBootstrap(consentedSources: string[]): Promise<string>;
}

/**
 * ElicitClient — view-scoped surface for the ask-user-question dialog.
 * Mission: ask-user-question-interactive-01KZNP3G WP04.
 *
 * The frontend subscribes to "elicit:pending" events via useEventStream;
 * when the user submits or cancels, it calls submitAnswer which unblocks
 * the model-side kenaz__ask_user_question tool call.
 */
export interface ElicitClient {
  /**
   * Submit the user's answer (or a cancellation) for a pending elicitation.
   * requestID was received on the "elicit:pending" event topic.
   *
   * `answer` is the answer VALUE — a string, number, string[], … — not a
   * JSON-encoded string of it. The transport encodes it once; encoding it
   * here as well hands the model a quoted blob where its own tool schema
   * promised an array or a number.
   *
   * This call is the ONLY thing that unblocks the parked turn: the
   * backend's OpenDialog is sitting on a channel with a ten-minute
   * deadline. Not calling it is not "leaving the dialog open", it is
   * stalling the model for ten minutes.
   */
  submitAnswer(requestID: string, answer: unknown, cancelled: boolean): Promise<void>;

  /**
   * Submit one step of a multi-question wizard (WP05).
   * requestID identifies the OpenWizard call; questionID is the id of the
   * question being answered; `answer` is the answer value (see
   * submitAnswer for why it is not pre-stringified); dismissed is true
   * when the user cancels the wizard mid-flow.
   */
  submitWizardStep(requestID: string, questionID: string, answer: unknown, dismissed: boolean): Promise<void>;

  /**
   * Register a deferred ask (WP06). Returns immediately with AskID so the
   * model can continue. The user sees a pill in the chat header.
   */
  registerDeferred(sessionID: string, req: import('./types').ElicitRequest): Promise<{ deferred: boolean; ask_id: string }>;

  /**
   * Answer a deferred ask (WP06). Returns the system_reminder text to inject.
   */
  answerDeferred(askID: string, answer: unknown): Promise<string>;

  /**
   * List in-flight elicitation requests. Used for reconnect reconciliation.
   */
  listPending(): Promise<import('./types').ElicitRequest[]>;
}

/**
 * ConfirmClient — the return leg of the confirm-each tool pause
 * (confirm-each-enforcement-01PMAG05 WP02/WP03).
 *
 * A `confirm_each` verdict PARKS the tool call server-side with no
 * deadline (owner decision 1: elapsed time resolves to nothing) and
 * publishes a ToolConfirmPending on the `tool:confirm-pending` topic.
 * Every method here is a way that pause ends. If none is called, the run
 * stays parked — which is why dismissing the dialog must call
 * cancelBatch rather than simply unmounting it.
 *
 * Nothing in this surface moves argument values in either direction.
 */
export interface ConfirmClient {
  /**
   * Answer one row.
   *
   * `approved: false` denies — the parked call returns a tool error the
   * model can read. `rememberSession` records a per-tool, per-session
   * grant so the same tool stops asking for the rest of the session; it
   * is honoured only on an approval and never written to disk.
   *
   * Rejects when the row was already answered (double-click, a stale
   * dialog, a batch cancelled in another window). Treat that as
   * "someone else got there first", not as a failure to surface.
   */
  resolve(
    sessionID: string,
    callID: string,
    approved: boolean,
    reason: string,
    rememberSession: boolean,
  ): Promise<void>;

  /**
   * Approve one row AND write a DURABLE allow rule for its
   * (server, tool) — the "always allow" control.
   *
   * Deliberately a separate call from `resolve`, matching the modal's
   * visually-separated control (owner decision 2). The rule survives
   * restarts and is revoked from Settings → Permissions, not from this
   * dialog.
   */
  resolveAlways(sessionID: string, callID: string, reason: string): Promise<void>;

  /**
   * Approve every row still parked under `batchID`; resolves with how
   * many were answered. Backs approve-all. Rows already answered
   * individually are untouched.
   */
  approveBatch(batchID: string, rememberSession: boolean): Promise<number>;

  /**
   * DENY every row still parked under `batchID`; resolves with how many
   * were answered. This is the dismissal / window-close path —
   * dismissal is deny-all, never allow-all (FR-003).
   */
  cancelBatch(batchID: string, reason: string): Promise<number>;

  /**
   * List rows currently parked so the dialog can be rebuilt after a
   * reload or a dropped connection. Empty `sessionID` returns all.
   */
  listPending(sessionID: string): Promise<import('./types').ToolConfirmPending[]>;
}

/**
 * AdviceClient — laya-advisors-01LAYA001 WP07's chip response surface.
 * The chip itself arrives via the `advice:recommendation` event topic
 * (AdviceChipPayload, see types.ts); this is the accept/dismiss round
 * trip back to the advisor seam.
 */
export interface AdviceClient {
  /**
   * Respond to the most recently shown recommendation for
   * (sessionID, kindID). `action` is `"accept"` or `"dismiss"`.
   *
   * Returns the newly created child session id for a `branch_now`
   * accept (spec §2: accept invokes the kind's consumer action — for
   * branch_now that action IS branch creation); an empty string for
   * every other case, including a successful dismiss. A benign no-op
   * (empty string, no error) when the chip has already expired
   * server-side (e.g. the app restarted since it was shown).
   */
  respond(
    sessionID: string,
    kindID: string,
    action: 'accept' | 'dismiss',
  ): Promise<string>;
}

/**
 * ConfigClient — feature flag reads.
 * (user-slash-commands-01KQ8TD9 WP09)
 */
export interface ConfigClient {
  /** Returns all known feature flags and their current enabled state. */
  getFlags(): Promise<FeatureFlagInfo[]>;
}

/**
 * SecretsClient — model-accessible secrets panel surface.
 * Mission: model-secret-references-01KW7M5A WP10.
 *
 * No plaintext is ever returned to the frontend. The `ref` field in
 * ModelSecretRow is the @secret:<locator> token the model writes in
 * tool arguments (web_fetch headers, bash commands, etc.).
 */
export interface SecretsClient {
  /** List all secrets currently exposed to the model. */
  list(): Promise<import('./types').ModelSecretRow[]>;
  /** Expose a new secret. Plaintext is zeroed server-side immediately. */
  expose(req: import('./types').ModelSecretExposeRequest): Promise<void>;
  /** Revoke an exposed secret by locator. */
  revoke(locator: string): Promise<void>;
}

// ── agents client (branch-subagent-interactive-01KZNP3B WP01) ────────────

export interface AgentsClient {
  /** List all profiles (bundled + user-authored) as summary entries. */
  listProfiles(): Promise<import('./types').AgentProfileSummary[]>;
  /** Load the full profile by id. */
  loadProfile(id: string): Promise<import('./types').AgentProfile>;
  /** Create or update a user-authored profile. Rejects for bundled ids. */
  saveProfile(profile: import('./types').AgentProfile): Promise<void>;
  /** Delete a user-authored profile. Rejects for bundled ids or unknown ids. */
  deleteProfile(id: string): Promise<void>;
}

// ── sentry client (sentry-error-monitoring-01KX5R8G WP05) ────────────────

export interface SentryClient {
  /** Returns the most-recent ≤5 cached crash events. */
  getLastFive(): Promise<
    Array<{
      id: string;
      capturedAt: string;
      kind: string;
      summary: string;
      sentryEventId?: string;
    }>
  >;
  /** Generates a redacted local crash report JSON file. Returns path + byteCount. */
  generateLocalReport(): Promise<{ path: string; byteCount: number }>;
  /** Tests a Sentry DSN by parsing + HEAD to ingestion URL. Returns ok + optional error. */
  testDsn(dsn: string): Promise<{ ok: boolean; error?: string }>;
}

// ── local ML engine client (laya-advisors-01LAYA001 WP13) ────────────────

/**
 * Every value of SidecarStatusView.state. The first seven are
 * core/mlsidecar.State strings verbatim; `installed_idle` is the one
 * view-only state (Go: core/rpc/views/sidecar.StateInstalledIdle) for the
 * normal "installed, engine stopped, starts when needed" condition.
 */
export type SidecarState =
  | 'not_installed'
  | 'installing'
  | 'healthy'
  | 'installed_unhealthy'
  | 'unverified'
  | 'contract_unsupported'
  | 'legacy_unverified'
  | 'installed_idle';

/** Go: core/rpc/views/sidecar.StatusView. */
export interface SidecarStatusView {
  state: SidecarState;
  /** crash | port_conflict | digest_mismatch | update_pending | legacy_engine | ... ('' when none). */
  reason: string;
  detail: string;
  engineVersion: string;
  installed: boolean;
  installedVersion: string;
  /** false on platforms the engine is not built for. */
  supported: boolean;
  /** The single "may the Enable button be offered" bit. */
  available: boolean;
  unavailableReason: string;
  /** What Enable would download — disclosed before the click. */
  release: { version: string; sizeMB: number };
  /** Where the engine, its models and its config live on this device. */
  installLocation: string;
  updateAvailable: boolean;
  /**
   * Advice kinds whose label sync lane is PAUSED (contract mismatch,
   * unknown kind, refused rows — design A4). Empty when everything
   * flows; nothing is lost while paused (the cursor holds).
   */
  labelLanes: SidecarLaneView[];
}

/** One paused label lane. */
export interface SidecarLaneView {
  kind: string;
  reason: string;
  /** The engine's typed error code, when it sent one. */
  code: string;
  detail: string;
  /** Next retry time, RFC3339. */
  until: string;
}

export interface SidecarClient {
  /** Read-only observation (never spawns) + the pre-download disclosure. */
  status(): Promise<SidecarStatusView>;
  /** Download, verify, install and start the engine. Blocks for the duration. */
  enable(): Promise<SidecarStatusView>;
  /** Install the newer pinned engine. Always an explicit user action. */
  update(): Promise<SidecarStatusView>;
  /** Re-attempt to start an installed engine that is not answering. */
  repair(): Promise<SidecarStatusView>;
  /** Stop the engine and remove it, its models and its config. */
  uninstall(): Promise<SidecarStatusView>;
}

/** The fake client's (and the no-binding fallback's) honest "unavailable" status. */
export function fakeSidecarStatus(): Promise<SidecarStatusView> {
  return Promise.resolve({
    state: 'not_installed',
    reason: '',
    detail: '',
    engineVersion: '',
    installed: false,
    installedVersion: '',
    supported: false,
    available: false,
    unavailableReason: 'not available in test mode',
    release: { version: '', sizeMB: 0 },
    installLocation: '',
    updateAvailable: false,
    labelLanes: [],
  });
}

// ── fleet telemetry client (fleet-otel-archival-01NDFSEX11 WP06) ─────────

/** One harness model slot (Go: harnessmodels.Effective). */
export interface ModelSlot {
  slot: 'subagent_default' | 'advisor' | 'compaction' | 'branch_advisor' | 'risk_rater';
  providerId?: string;
  modelId?: string;
  /** Which layer decided: org > settings > host > derived; none = unresolved. */
  source: 'org' | 'settings' | 'host' | 'derived' | 'profile' | 'none';
}

/** Settings_ModelSlots result (Go: settings.ModelSlotsView). */
export interface ModelSlotsView {
  providerId?: string;
  models?: string[];
  slots: ModelSlot[];
  orgErrors?: string[];
}

/** Payload-free export health (Go: settings.FleetTelemetryStatusView). */
export interface FleetTelemetryStatus {
  wired: boolean;
  enrolled: boolean;
  stored_consent: string;
  effective_consent: string;
  org_tier: string;
  open_conversations: number;
  /** This USER's per-class preferences as last confirmed by Fleet (not an org default). */
  opted_in_classes: string[] | null;
  preferences_fetched_at?: string;
  pipeline: {
    active: boolean;
    log_lane_enabled: boolean;
    last_export_at?: string;
    last_export_code?: number;
    events_accepted: number;
    events_dropped_inactive: number;
    events_dropped_gated: number;
    counts_recorded: number;
    counts_dropped_inactive: number;
    counts_dropped_gated: number;
    exports_ok: number;
    exports_failed: number;
    exports_unauthorized: number;
    exports_identity_mismatch: number;
    /** "Share model-call telemetry with Fleet" is on (llm-call-telemetry WP02). */
    model_calls_shared?: boolean;
    model_calls_exported?: number;
    model_calls_withheld?: number;
  };
  /**
   * "org" while the org sets telemetry for every member (owner rule
   * 2026-12-08): hide the tier picker and show `org_message` verbatim.
   */
  controlled_by?: string;
  /** Fleet's message for the member, shown verbatim. */
  org_message?: string;
  /** The viewer is an admin who could change the org setting in Fleet (a hint only). */
  org_setting_editable?: boolean;
  /** Served mode only: the enroll supervisor. */
  enroll?: {
    auth_state: string;
    enrolled: boolean;
    enroll_attempts: number;
    enroll_failures: number;
    last_error?: string;
    last_enroll_at?: string;
  };
}

export interface FleetClient {
  /** Export health, for diagnosing "enrolled but not reporting". */
  getTelemetryStatus(): Promise<FleetTelemetryStatus>;
  /** Returns the current fleet telemetry consent level. */
  getTelemetryConsent(): Promise<'none' | 'aggregate' | 'full'>;
  /**
   * Persists a new consent level. Rejects when the org tier is insufficient.
   * noticeEdition is the Agent Telemetry notice edition shown with the
   * choice (contract-harness-sync §17.2), omitted when none was shown.
   */
  setTelemetryConsent(level: 'none' | 'aggregate' | 'full', noticeEdition?: string): Promise<void>;
  /**
   * Notice texts Fleet serves on the kenaz-harness surface, with this
   * member's read state in the current org. Empty while nothing is registered.
   */
  memberNotices(): Promise<MemberNotices>;
  /** "I have read this" (ack) or withdraw, for the memory-access text shown. */
  respondMemberNotice(
    family: string,
    edition: string,
    textHash: string,
    action: 'ack' | 'withdraw',
  ): Promise<MemberNotices>;
  /** Learned-memory sync panel state (memory-sync-01MEMSY01 WP08). */
  memorySyncStatus(): Promise<MemorySyncStatus>;
  /** Opt in with scopes ⊆ long_term/global and the accepted disclosure version. */
  memorySyncEnable(scopes: string[], consentVersion: string): Promise<MemorySyncStatus>;
  /**
   * Opt out (Fleet keeps the data). deleteFromFleet erases everything on
   * Fleet first; confirm must then be exactly "forget-all".
   */
  memorySyncContinueOlderNotes(): Promise<MemorySyncStatus>;
  memorySyncDismissNotice(
    notice: 'inherited_erase' | 'inherited_opt_out' | 'disclosure_update',
  ): Promise<MemorySyncStatus>;
  memorySyncDisable(deleteFromFleet: boolean, confirm: string): Promise<MemorySyncStatus>;
  /** Cloud ML consent panel state: a fresh GET /me/ml read (ml-producer-01MLPRD01 WP01). */
  mlStatus(): Promise<MLStatus>;
  /**
   * Acknowledge the notice version that was shown, through the notice button
   * clicked ("Turn on Offload" or "I have read this"; it picks the ack action
   * Fleet records). On 409 policy_changed the re-read state comes back with
   * noticeChanged set (show the notice again).
   */
  mlAckNotice(noticeVersion: number, button: string): Promise<MLStatus>;
  /** The member's own workflow_events opt-in (policy member_choice). */
  setWorkflowEventsOptIn(optedIn: boolean): Promise<MLStatus>;
  /** Fleet's pending-approvals hub: everything the member must agree to (WP06). */
  pendingApprovals(): Promise<PendingApprovals>;
  /**
   * Approve one hub item by id. The backend re-reads the list, looks the
   * action up and sends it only when it is in the harness allowlist. A stale
   * item comes back as the fresh list with `changed` set.
   */
  approveItem(id: string): Promise<PendingApprovals>;
  /**
   * "Not now" on an informational item (`localDismiss`): hidden on THIS
   * device until the item's version changes. Nothing is sent to Fleet —
   * legal rules a decline is never recorded.
   */
  dismissItemLocally(id: string): Promise<PendingApprovals>;
}

// ── Capabilities client (install-framework-01DOGF0B) ────────────────────────

/**
 * CapabilitiesClient — the one install framework's generic surface. Every
 * per-kind install binding (tools.recipes.install, slashcmd.skillInstall,
 * the workflow catalog install) routes through the same Go pipeline; this
 * client is what the shared list/detail UI uses for zero-input installs,
 * uninstalls and updates.
 */
export interface CapabilitiesClient {
  list(filter?: CapabilityFilter): Promise<CapabilityListing>;
  install(kind: CapabilityKind, id: string, version?: string): Promise<CapabilityItem>;
  uninstall(kind: CapabilityKind, id: string): Promise<void>;
  update(kind: CapabilityKind, id: string): Promise<CapabilityItem>;
}

// ── Catalog client (fleet-share-and-sync-01NDFSEX14 WP02) ───────────────────

export interface CatalogClient {
  /** Sign and publish a workflow/agent-pack/bundle to the fleet catalog. */
  publish(input: CatalogPublishInput): Promise<CatalogItemView>;
  /** List catalog items, optionally filtered. */
  list(filter?: CatalogFilter): Promise<CatalogItemView[]>;
  /** Refused server-side for every kind (install-framework-01DOGF0B WP02). */
  install(catalogID: string, version: string): Promise<void>;
  /** Remove a downloaded catalog payload (installed/ residue). Idempotent. */
  uninstall(kind: string, catalogID: string, version: string): Promise<void>;
  /**
   * List all catalog items currently installed locally.
   * NARROWED (controls-and-readouts-that-tell-the-truth-01PMZ808
   * UNIT-14 WP19, C2V-24, 2026-08-21): zero `.vue` callers today —
   * `list()` rows already carry an `installed` flag
   * (the Capabilities surface's catalog browse — views/capabilities/
   * catalogBrowse.ts — reads `item.installed` directly), which is
   * the live path. The Go implementation is correct and unused, not
   * broken.
   */
  installed(): Promise<CatalogItemView[]>;
  /**
   * Withdraws catalogID from the org listing (fleet-enforcement-truth-01PMZ505
   * WP11). Distinct from uninstall(), which only removes the local copy.
   * The server enforces the authorization rule (owner or fleet admin) —
   * the harness has no publisher identity on the wire to evaluate it
   * itself, so this shows the action on every listed item, sends the
   * request, and reports the server's answer. A 403 surfaces as a
   * forbidden error, distinct from the subscription-tier error used
   * elsewhere in this client.
   */
  unpublish(catalogID: string): Promise<void>;
}

// ── Sync client (fleet-share-and-sync-01NDFSEX14 WP05) ──────────────────────

export interface SyncClient {
  /** Enable or disable sync for a category. On enable, triggers immediate push. */
  toggle(category: string, enabled: boolean): Promise<void>;
  /** Returns sync status for all categories. */
  status(): Promise<SyncStatusView[]>;
  /** Force-push local state for a category. */
  forcePush(category: string): Promise<void>;
  /** Force-pull remote state for a category and apply. */
  forcePull(category: string): Promise<void>;
  /** MCPs that arrived via sync but need credentials. */
  pendingMCPSecrets(): Promise<PendingMCPSecret[]>;
  /** Confirm once that enabled categories may upload, then upload them. */
  confirmUploads(): Promise<void>;
}

// ── CedarPublish client (fleet-share-and-sync-01NDFSEX14 WP07) ──────────────

export interface CedarPublishClient {
  /** Publish a Cedar rule to the team. Requires policy_admin role. */
  publishToTeam(ruleID: string, ruleSource: string): Promise<void>;
}

// ── Sites client (sites-ui-01NSITE06) ─────────────────────────────────────

export interface SitesClient {
  /** List all deployed sites for the current fleet org. */
  list(): Promise<SiteSummary[]>;
  /**
   * Deploy a local directory. rootDir must contain a kameas-site.json manifest.
   * Progress events are emitted on the "sites:deploy:progress" topic while running.
   */
  deploy(rootDir: string): Promise<SiteSummary>;
  /**
   * Fetch the current status of a single site.
   * NARROWED (controls-and-readouts-that-tell-the-truth-01PMZ808
   * UNIT-14 WP19, C2V-25, 2026-08-21): zero `.vue` callers today —
   * `SiteSummary.status` already ships on every `list()` row and
   * SitesView.vue reads it from there.
   */
  status(site: string): Promise<SiteSummary>;
  /**
   * Fetch the last `tailLines` log lines for a dynamic site.
   * tailLines is clamped to 2000 by the backend.
   */
  logs(site: string, tailLines: number): Promise<string>;
  /** Delete a site and all its deployments. */
  delete(site: string): Promise<void>;
  /**
   * Sets one or more declared environment variable values for site
   * (fleet-enforcement-truth-01PMZ505 WP09). Write-only: values are
   * accepted here and never surfaced by envList(). This is the ONLY way
   * secrets reach a site — they must never ride in a deploy manifest.
   */
  envSet(site: string, vars: Record<string, string>): Promise<void>;
  /** Returns declared env var names + metadata for site. Never returns a value. */
  envList(site: string): Promise<SiteEnvEntry[]>;
}

// ── Compliance client (fleet-audit-archival-01NDFSEX13 WP05) ────────────────

export interface ComplianceClient {
  /** Returns current archival status. Rejects when CapAuditLogImmuDB is inactive. */
  status(): Promise<ComplianceStatus>;
  /** Trigger an immediate archive flush outside the normal batch interval. */
  archiveNow(): Promise<void>;
  /** Update the local audit retention window. Days must be 30 | 60 | 90 | 365. */
  setRetention(days: number): Promise<void>;
  /**
   * Operator recovery action after a hash-chain break: manually advances
   * the archiver's cursor to toID, clearing the halt so archiveNow() can
   * proceed again (fleet-enforcement-truth-01PMZ505 WP06). Rejects when
   * the capability is not enabled or the archiver is not wired.
   */
  skipToId(toID: string): Promise<void>;
}

export interface HarnessClient {
  shellStatus(): Promise<ShellStatus>;
  appInfo(): Promise<AppInfo>;
  /**
   * compactionOverhead returns the running compaction-driven LLM cost
   * tally (chat-turn-integrity-01PMZ606 WP12, owner ruling X-7 / CK-08).
   * Zero value, not a rejection, when compaction is disabled.
   */
  compactionOverhead(): Promise<CompactionOverheadInfo>;

  // openExternalURL forwards to Wails's BrowserOpenURL so the user's
  // default system browser handles the link (vs opening inside the
  // webview). Centralized here because the wailsjs-isolation guard
  // (privacy CI #1 / FR-007) only permits wailsjs/* imports from
  // this file.
  openExternalURL(url: string): void;

  sessions: SessionsClient;
  projects: ProjectsClient;
  documents: DocumentsClient;
  llm: LLMConnectorClient;
  mcp: MCPClient;
  a2a: A2AClient;
  workflow: WorkflowClient;
  trust: TrustClient;
  trustAnchors: TrustAnchorsClient;
  context: ContextClient;
  contexts: ContextsClient;
  attachments: AttachmentsClient;
  bundle: BundleClient;
  policy: PolicyClient;
  audit: AuditClient;
  /** Runtime log store — Settings → Logs panel (mission 01NLOGS01 WP03). */
  runtimeLogs: RuntimeLogsClient;
  settings: SettingsClient;
  permissions: PermissionsClient;
  memory: MemoryClient;
  hooks: HooksClient;
  tools: ToolsClient;
  shell: ShellClient;
  bash: BashClient;
  slash: SlashClient;
  slashcmd: SlashcmdClient;
  artifacts: ArtifactsClient;
  corpus: CorpusClient;
  graph: GraphClient;
  compaction: CompactionClient;
  branches: BranchesClient;
  nodes: NodesClient;
  cedarPolicy: CedarPolicyClient;
  search: SearchClient;
  storage: StorageClient;
  onboarding: OnboardingClient;
  /** Context-bootstrap run + health surface (context-bootstrap-harness-integration). */
  contextBootstrap: ContextBootstrapClient;
  /** Elicitation surface for the ask-user-question dialog (WP04). */
  elicit: ElicitClient;
  /** Confirm-each tool-confirmation surface (confirm-each-enforcement-01PMAG05 WP02). */
  confirm: ConfirmClient;
  /** Advisor-seam chip response surface (laya-advisors-01LAYA001 WP07). */
  advice: AdviceClient;
  /** Config / feature-flag client (slash-commands WP09). */
  config: ConfigClient;
  /** Model-accessible secrets panel client (model-secret-references-01KW7M5A WP10). */
  secrets: SecretsClient;
  /** Sub-agent profile registry (branch-subagent-interactive-01KZNP3B WP01). */
  agents: AgentsClient;
  /** Crash-reporting surface (sentry-error-monitoring-01KX5R8G WP05). */
  sentry: SentryClient;
  /** Local ML engine install/status surface (laya-advisors-01LAYA001 WP13). */
  sidecar: SidecarClient;
  /** Fleet telemetry consent surface (fleet-otel-archival-01NDFSEX11 WP06). */
  fleet: FleetClient;
  /** Catalog publish/list/install surface (fleet-share-and-sync-01NDFSEX14 WP02). */
  catalog: CatalogClient;
  /** The one install framework's surface (install-framework-01DOGF0B). */
  capabilities: CapabilitiesClient;
  /** Per-category settings sync surface (fleet-share-and-sync-01NDFSEX14 WP05). */
  sync: SyncClient;
  /** Team Cedar policy publish surface (fleet-share-and-sync-01NDFSEX14 WP07). */
  cedarPublish: CedarPublishClient;
  /** Fleet Sites hosting surface (sites-ui-01NSITE06). */
  sites: SitesClient;
  /** Fleet audit archival compliance surface (fleet-audit-archival-01NDFSEX13 WP05). */
  compliance: ComplianceClient;
  // ── Unit sync (fleet-integrity-observability WP08) ────────────────────
  Unit_SyncStatus(): Promise<import('./types').UnitSyncStatusView>;
  Unit_ListConflicts(): Promise<import('./types').UnitConflictView[]>;
  Unit_ResolveMerge(unitID: string, resolvedBody: string): Promise<void>;
  Unit_ResolveEnshrine(srcUnitID: string, enshrinedTitle: string, enshrinedBody: string, reason: string): Promise<string>;
  // ── Plan mode approval (plan-mode-posture-01KZNP3F WP06;
  // trust-surfaces-that-fire-01PMZ202 WP21 / UNIT-19 — routed through
  // harnessClient so served mode raises ServedUnsupportedError instead
  // of the optional-chained `window.go?.rpc?.Bindings?.X` call silently
  // resolving `undefined` and reading as an approval that was never
  // sent). ─────────────────────────────────────────────────────────────
  Planmode_Approve(req: { session_id: string; plan_id: string }): Promise<Record<string, unknown>>;
  Planmode_Discard(req: { session_id: string; plan_id: string }): Promise<Record<string, unknown>>;
  Planmode_Edit(req: { session_id: string; plan_id: string; edited_plan: string }): Promise<Record<string, unknown>>;
  // ── Boot health (agent-loop-robustness-parity WP08 / FR-008) ──────────
  /** Returns per-subsystem init error strings from the boot phase. */
  BootHealth_Get(): Promise<BootHealthReport>;
  // ── Background tasks (background-task-monitor WP05) ───────────────────
  Tasks_List(): Promise<TaskRow[]>;
  Tasks_Get(id: string): Promise<TaskRow>;
  Tasks_Tail(id: string, fromOffset: number): Promise<LineRow[]>;
  Tasks_Abort(id: string): Promise<void>;
  Tasks_AbortBySession(sessionID: string): Promise<void>;
  Tasks_ListBySession(sessionID: string): Promise<TaskRow[]>;
  // ── ACP peer management (acp-orchestration-integration-01NDFSEX06) ──────
  ACP_ListPeers(): Promise<ACPPeer[]>;
  ACP_TrustPeer(cardBlob: string): Promise<ACPTrustResult>;
  ACP_RevokePeer(peerID: string): Promise<void>;
  ACP_Dispatch(peerID: string, turnPayload: string): Promise<ACPDispatchResult>;
  ACP_GetTrace(envelopeID: string): Promise<ACPEnvelopeTrace>;
  ACP_ListTraces(peerID: string): Promise<ACPEnvelopeTrace[]>;
  // ── ContextSync (fleet-context-sync-01NDFSEX15 WP06) ─────────────────────
  SessionSync_Toggle(sessionID: string, enable: boolean): Promise<FleetSessionSyncStatus>;
  SessionSync_DeleteRemote(sessionID: string): Promise<void>;
  SessionSync_ResumeFrom(sessionID: string, sinceSeq: number): Promise<number>;
  ProjectSync_Toggle(projectID: string, enable: boolean): Promise<FleetProjectSyncStatus>;
  ProjectSync_DeleteRemote(projectID: string): Promise<void>;
  ProjectSync_SetArtifactClass(projectID: string, opts: FleetArtifactClassOptionsView): Promise<FleetProjectSyncStatus>;
  Handoff_ListTeam(): Promise<FleetTeamMemberView[]>;
  Handoff_Share(sessionID: string, recipientUserID: string): Promise<void>;
  Handoff_RecipientDevices(recipientUserID: string): Promise<FleetRecipientDeviceView[]>;
  Handoff_Inbox(): Promise<FleetInboxItemView[]>;
  Handoff_Accept(inboxItemID: string): Promise<FleetAcceptedSessionView>;
  Handoff_Delete(inboxItemID: string): Promise<void>;
  ContextSync_GenerateRecoveryCode(): Promise<string>;
  ContextSync_ApplyRecoveryCode(code: string): Promise<void>;
}

// ── runtime client ─────────────────────────────────────────────────────

/**
 * ARRAY_RETURNING_BINDINGS — every `*Bindings` method in
 * core/rpc/bindings.go whose Go signature is `([]X, error)`.
 *
 * Wails marshals a Go `nil` slice to JSON `null`, not `[]`. Every one of
 * these bindings is declared on WailsBindingsLike as returning
 * `Promise<T[]>` — never `T[] | null` — so a Go implementation that takes
 * an early-return-nil path ("not wired yet" guard, empty registry,
 * disabled-feature short circuit, no rows matched a filter, ...) delivers
 * `null` to a `ref<T[]>` with zero compile-time signal. The first array
 * method the view calls on it (`.filter`, `.map`, even a bare `.length`
 * in a template) throws "null is not an object" / "Cannot read
 * properties of null".
 *
 * This is exactly what took down TasksPanel.vue / BackgroundTaskChip.vue
 * under a fleet-session-expired state: Tasks_List returns `nil, nil` when
 * the task registry isn't wired, and Tasks_ListBySession returns `nil,
 * nil` whenever no task matches the session (the common case — most
 * sessions have never spawned a background task). The same shape was
 * found in ~10 other bindings (Unit_ListConflicts when the fleet syncer
 * is offline, Search_Unified when search is disabled, Shell_PathComplete
 * on an empty `@` token, Slashcmd_SkillList / Memory_NarrativeFailedList
 * when their subsystem isn't wired, ...).
 *
 * wailsBindings() wraps the raw generated client in a Proxy that
 * normalises a `null`/`undefined` resolution from exactly these methods
 * to `[]`, so no individual view has to guard a binding result itself.
 * Keep this set in sync with bindings.go — `grep -c '(\[\]' core/rpc/bindings.go`
 * catches drift by count; a name typo here is silently inert (the Proxy
 * only intercepts an exact match), so prefer regenerating this list over
 * hand-editing it.
 */
const ARRAY_RETURNING_BINDINGS: ReadonlySet<string> = new Set([
  'Sessions_List', 'Sessions_ListMessages', 'LLM_ListProviders', 'LLM_ListCredentialKeys', 'LLM_ListModels',
  'LLM_ListCustomTemplates', 'LLM_ListFallbackChains', 'MCP_ListServers', 'MCP_ListToolPolicies', 'A2A_ListCards',
  'Workflow_ListJobs', 'Trust_ListSecretReferences', 'Context_List', 'Contexts_RecentlyApplied',
  'Contexts_ContextSearch', 'Bundle_List', 'Trust_ListAnchors', 'CedarPolicy_ListPolicies',
  'CedarPolicy_RecentDecisions', 'Permissions_ListGrants', 'Permissions_ListPending', 'Audit_ListEntries',
  'Audit_Filter', 'Audit_ListSavedQueries', 'Logs_Tail', 'Settings_FleetTelemetryOptIns', 'Settings_FleetTeams', 'Contexts_ContextShareStates',
  'Memory_ListChunks', 'Memory_JournalTail', 'Memory_NarrativeFailedList', 'Memory_EmbeddingProbe',
  'Projects_List', 'Projects_ListSessions', 'Documents_List', 'Artifacts_List', 'Attachments_List',
  'Attachments_ListResolved', 'Hooks_List', 'Hooks_AvailableBuiltins', 'Tools_ListRecipes',
  'Tools_CheckRecipePrereqs', 'Shell_PathComplete', 'Slash_List', 'Slashcmd_List',
  'Slashcmd_SkillList', 'Config_GetFlags', 'Corpus_ListCorpora', 'Corpus_ListFiles',
  'Corpus_ListChunks', 'Graph_ListGraphs', 'Graph_GetRunTrace', 'Compaction_ListCustomStrategies',
  'Compaction_GetTierExplain', 'Branches_List', 'Branches_ListWithBranchTree', 'Workflows_List',
  'Workflows_ScheduleList', 'Workflows_ScheduleRunHistory', 'ScheduledChat_List',
  'ScheduledChat_History', 'Update_ListSkippedVersions', 'Nodes_Catalog', 'Nodes_ListUserOverrides',
  'CedarPolicy_ListPlanModeActions', 'Search_Sessions', 'Search_Unified', 'Onboarding_ListStarters',
  'Elicit_ListPending', 'Confirm_ListPending', 'Secrets_List', 'LLM_ListDetectedLocalRuntimes',
  'LLM_RescanLocalRuntimes', 'Agents_ListProfiles', 'Sentry_GetLastFive', 'Unit_ListConflicts',
  'Unit_ResolveLoadable', 'Catalog_List', 'Catalog_Installed', 'Sync_Status',
  'Sync_PendingMCPSecrets', 'Sites_List', 'Tasks_List', 'Tasks_Tail',
  'Tasks_ListBySession', 'ACP_ListPeers', 'ACP_ListTraces', 'Handoff_ListTeam',
  'Handoff_Inbox', 'Handoff_RecipientDevices',
]);

/**
 * reasoningConfigToWire / wireToReasoningConfig — the camelCase <->
 * snake_case translation at the Sessions_{Get,Set}KnobsDefault boundary
 * (model-settings-reach-the-model-01PMZ101 UNIT-6 / WP11). See
 * WireSessionKnobs' doc comment in types.ts: Go llm.RequestKnobs.Reasoning
 * marshals as `openai_effort` / `anthropic_thinking_budget`, not the
 * camelCase SessionTunePanel.vue edits. Retagging the Go struct was
 * rejected for the same reason cmd_effort.go's fix rejected it — that
 * struct is also KnobsToParams' and the send-path merge's wire type, so
 * changing its tags would silently break both. The translation lives
 * here instead, the one place both directions cross the RPC boundary.
 */
function reasoningConfigToWire(
  knobs: ReasoningConfig | null,
): WireSessionKnobs | null {
  if (!knobs) return null;
  const reasoning: WireSessionKnobs['reasoning'] = {};
  if (knobs.openAIEffort) reasoning.openai_effort = knobs.openAIEffort;
  if (knobs.anthropicThinkingBudget && knobs.anthropicThinkingBudget > 0) {
    reasoning.anthropic_thinking_budget = knobs.anthropicThinkingBudget;
  }
  if (Object.keys(reasoning).length === 0) return null;
  return { reasoning };
}

function wireToReasoningConfig(
  wire: WireSessionKnobs | null | undefined,
): ReasoningConfig | null {
  if (!wire?.reasoning) return null;
  const cfg: ReasoningConfig = {};
  if (wire.reasoning.openai_effort) {
    cfg.openAIEffort = wire.reasoning.openai_effort;
  }
  if (
    wire.reasoning.anthropic_thinking_budget &&
    wire.reasoning.anthropic_thinking_budget > 0
  ) {
    cfg.anthropicThinkingBudget = wire.reasoning.anthropic_thinking_budget;
  }
  return Object.keys(cfg).length > 0 ? cfg : null;
}

/**
 * Wraps the raw Wails bindings object so every call listed in
 * ARRAY_RETURNING_BINDINGS resolves `null`/`undefined` to `[]` instead of
 * handing a JS `null` to code that trusts the declared `Promise<T[]>`
 * return type. See ARRAY_RETURNING_BINDINGS for why this exists.
 */
function withArrayNullSafety(bindings: WailsBindingsLike): WailsBindingsLike {
  return new Proxy(bindings, {
    get(target, prop, receiver) {
      const value = Reflect.get(target, prop, receiver);
      if (typeof prop !== 'string' || typeof value !== 'function' || !ARRAY_RETURNING_BINDINGS.has(prop)) {
        return value;
      }
      return (...args: unknown[]) =>
        Promise.resolve((value as (...a: unknown[]) => unknown).apply(target, args)).then(
          (result) => result ?? [],
        );
    },
  }) as WailsBindingsLike;
}

// Memoized so repeated calls don't allocate a new Proxy per RPC — the
// underlying window.go.rpc.Bindings reference is a stable singleton once
// Wails has injected it.
let _cachedRawBindings: WailsBindingsLike | undefined;
let _cachedWrappedBindings: WailsBindingsLike | undefined;

function wailsBindings(): WailsBindingsLike {
  const b = (typeof window !== 'undefined' && window.go?.rpc?.Bindings) || undefined;
  if (!b) {
    throw new Error(
      'window.go.rpc.Bindings is not available. The harness frontend must run inside Wails.',
    );
  }
  if (b !== _cachedRawBindings) {
    _cachedRawBindings = b;
    _cachedWrappedBindings = withArrayNullSafety(b);
  }
  return _cachedWrappedBindings as WailsBindingsLike;
}

// Lazy import: BrowserOpenURL is loaded only when a real Wails runtime
// is present (i.e. window.go is set). Tests run under jsdom without
// the wailsjs runtime, so we fall back to window.open.
async function loadBrowserOpenURL(): Promise<((url: string) => void) | null> {
  if (typeof window === 'undefined' || !window.go) {
    return null;
  }
  try {
    const rt = await import('../../wailsjs/runtime/runtime');
    return typeof rt.BrowserOpenURL === 'function' ? rt.BrowserOpenURL : null;
  } catch {
    return null;
  }
}

export function createHarnessClient(): HarnessClient {
  const b: () => WailsBindingsLike = () => wailsBindings();

  const openExternalURL = (url: string): void => {
    void loadBrowserOpenURL().then((open) => {
      if (open) {
        open(url);
      } else if (typeof window !== 'undefined' && typeof window.open === 'function') {
        window.open(url, '_blank', 'noopener,noreferrer');
      }
    });
  };

  return {
    shellStatus: () => b().ShellStatus(),
    appInfo: () => b().AppInfo(),
    compactionOverhead: () => b().CompactionOverhead(),
    openExternalURL,

    sessions: {
      list: () => b().Sessions_List(),
      get: (id) => b().Sessions_Get(id),
      create: (name) => b().Sessions_Create(name),
      rename: (id, name) => b().Sessions_Rename(id, name),
      delete: (id) => b().Sessions_Delete(id),
      reorder: (ids) => b().Sessions_Reorder(ids),
      startStream: (id) => b().Sessions_StartStream(id),
      stopStream: (id) => b().Sessions_StopStream(id),
      listMessages: (id) => b().Sessions_ListMessages(id),
      listMessagesActive: (id) => b().Sessions_ListMessagesActive(id),
      listMessagesAll: (id) => b().Sessions_ListMessagesAll(id),
      appendMessage: (id, role, content) =>
        b().Sessions_AppendMessage(id, role, content),
      sendMessageWithBlocks: (id, contentBlocks) =>
        b().Sessions_SendMessageWithBlocks(id, contentBlocks),
      saveDraft: (id, draft) => b().Sessions_SaveDraft(id, draft),
      loadDraft: (id) => b().Sessions_LoadDraft(id),
      saveScrollPosition: (id, pos) => b().Sessions_SaveScrollPosition(id, pos),
      loadScrollPosition: (id) => b().Sessions_LoadScrollPosition(id),
      setSystemPrompt: (id, content, kind) =>
        b().Sessions_SetSystemPrompt(id, content, kind),
      moveToProject: (id, projectId) =>
        b().Sessions_MoveToProject(id, projectId),
      resumeMessage: (sessionId, messageId) =>
        b().Sessions_ResumeMessage(sessionId, messageId),
      getUsage: (id: string): Promise<SessionUsage> =>
        b().Sessions_GetUsage(id),
      modelCalls: async (id: string, limit = 0): Promise<ModelCall[]> =>
        (await b().Sessions_ModelCalls(id, limit)) ?? [],
      turnRuns: (sessionId: string): Promise<TurnRun[]> =>
        b().Sessions_TurnRuns(sessionId),
      saveAsArtifact: (sessionId, messageId, title, rangeStart, rangeEnd) =>
        b().Sessions_SaveAsArtifact(
          sessionId,
          messageId,
          title,
          rangeStart ?? 0,
          rangeEnd ?? 0,
        ),
      suggestTitle: (id) => b().Sessions_SuggestTitle(id),
      clearTitle: (id) => b().Sessions_ClearTitle(id),
      getAutonomy: (id) => b().Sessions_GetAutonomy(id),
      setAutonomy: (id, layer) => b().Sessions_SetAutonomy(id, layer),
      resolveAutonomy: (id) => b().Sessions_ResolveAutonomy(id),
      getKnobsDefault: (id) =>
        b()
          .Sessions_GetKnobsDefault(id)
          .then(wireToReasoningConfig),
      setKnobsDefault: (id, knobs) =>
        b().Sessions_SetKnobsDefault(id, reasoningConfigToWire(knobs)),
      getToolExposure: (id) => b().Sessions_GetToolExposure(id),
      setToolExposure: (id, exposure) =>
        b().Sessions_SetToolExposure(id, exposure),
      loadTools: (id, servers, tools, sticky) =>
        b().Sessions_LoadTools(id, servers, tools, sticky),
      export: (sessionId, format) => b().Sessions_Export(sessionId, format),
    },
    artifacts: {
      list: (filter) => b().Artifacts_List(filter ?? {}),
      get: async (id) => {
        const wire = await b().Artifacts_Get(id);
        return {
          artifact: wire.artifact,
          bytes: adaptArtifactBytes(wire.bytes),
        };
      },
      promote: (id, scopeKind, scopeId) =>
        b().Artifacts_Promote(id, scopeKind, scopeId),
      remove: (id) => b().Artifacts_Delete(id),
      saveAs: (id, suggestedName) =>
        b().Artifacts_SaveAs(id, suggestedName ?? ''),
    },
    projects: {
      list: () => b().Projects_List(),
      get: (id) => b().Projects_Get(id),
      create: (name, description) =>
        b().Projects_Create(name, description ?? ''),
      rename: (id, name) => b().Projects_Rename(id, name),
      updateDescription: (id, description) =>
        b().Projects_UpdateDescription(id, description),
      remove: (id, deleteSessions) =>
        b().Projects_Delete(id, deleteSessions),
      addSession: (projectId, sessionId) =>
        b().Projects_AddSession(projectId, sessionId),
      removeSession: (sessionId) => b().Projects_RemoveSession(sessionId),
      listSessions: (projectId) => b().Projects_ListSessions(projectId),
      getAutonomy: (id) => b().Projects_GetAutonomy(id),
      setAutonomy: (id, layer) => b().Projects_SetAutonomy(id, layer),
      getToolExposure: (id) => b().Projects_GetToolExposure(id),
      setToolExposure: (id, exposure) =>
        b().Projects_SetToolExposure(id, exposure),
    },
    documents: {
      list: (sessionId) => b().Documents_List(sessionId),
      get: (sessionId, id) => b().Documents_Get(sessionId, id),
      create: (sessionId, title, body) => b().Documents_Create(sessionId, title, body),
      update: (sessionId, id, baseVersion, body) =>
        b().Documents_Update(sessionId, id, baseVersion, body),
      preview: (body) => b().Documents_Preview(body),
      buildSite: (sessionId, slug, title, documentIds) =>
        b().Documents_BuildSite(sessionId, slug, title, documentIds),
      exportsDir: () => b().Documents_ExportsDir(),
    },
    llm: {
      listProviders: () => b().LLM_ListProviders(),
      listCredentialKeys: () => b().LLM_ListCredentialKeys(),
      startStream: (profileID, sessionID, modelOverride) =>
        b().LLM_StartStream(profileID, sessionID, modelOverride ?? ''),
      stopStream: (id) => b().LLM_StopStream(id),
      addProvider: (input) => b().LLM_AddProvider(input),
      updateProvider: (input) => b().LLM_UpdateProvider(input),
      removeProvider: (id) => b().LLM_RemoveProvider(id),
      testProvider: (id) => b().LLM_TestProvider(id),
      listModels: (kind, plaintextApiKey) =>
        b().LLM_ListModels(kind, plaintextApiKey),
      getAttachmentLimits: (provider, model) =>
        b().LLM_GetAttachmentLimits(provider, model),
      testAndRotateKey: (profileID, plaintextApiKey, source) =>
        b().LLM_TestAndRotateKey(profileID, plaintextApiKey, source),
      resumeAfterKeyRotation: (resumeToken) =>
        b().LLM_ResumeAfterKeyRotation(resumeToken),
      testProviderKey: (kind, host, plaintextKey) =>
        b().LLM_TestProviderKey(kind, host, plaintextKey),
      listDetectedLocalRuntimes: () => b().LLM_ListDetectedLocalRuntimes(),
      autoConfigureLocalRuntime: (kind) =>
        b().LLM_AutoConfigureLocalRuntime(kind),
      rescanLocalRuntimes: () => b().LLM_RescanLocalRuntimes(),
      listCustomTemplates: () => b().LLM_ListCustomTemplates(),
      recognizeTemplate: (rawURL) => b().LLM_RecognizeTemplate(rawURL),
      probeCustomEndpoint: (in_) => b().LLM_ProbeCustomEndpoint(in_),
      listFallbackChains: () => b().LLM_ListFallbackChains(),
      loadChain: (id) => b().LLM_LoadChain(id),
      saveChain: (chain) => b().LLM_SaveChain(chain),
      deleteChain: (id) => b().LLM_DeleteChain(id),
    },
    mcp: {
      listServers: () => b().MCP_ListServers(),
      startStream: (id) => b().MCP_StartStream(id),
      stopStream: (id) => b().MCP_StopStream(id),
      healthSnapshot: async () => {
        const raw = await b().MCP_HealthSnapshot();
        const out: Record<string, HealthEntry> = {};
        for (const [id, entry] of Object.entries(raw)) {
          out[id] = adaptHealthEntry(entry);
        }
        return out;
      },
      subscribeHealthChanges: () => b().MCP_SubscribeHealthChanges(),
      testRecipe: (recipeID, env = {}, config = {}) =>
        b().MCP_TestRecipe(recipeID, env, config),
      importClaudeDesktopConfig: (req) => b().MCP_ImportClaudeDesktopConfig(req),
      saveCustomRecipe: (req) => b().MCP_SaveCustomRecipe(req),
      setToolPolicy: (server, tool, policy, reason = '') =>
        b().MCP_SetToolPolicy(server, tool, policy, reason),
      listToolPolicies: () => b().MCP_ListToolPolicies(),
    },
    a2a: {
      listCards: () => b().A2A_ListCards(),
      startStream: () => b().A2A_StartStream(),
      stopStream: (id) => b().A2A_StopStream(id),
    },
    workflow: {
      listJobs: () => b().Workflow_ListJobs(),
      startStream: () => b().Workflow_StartStream(),
      stopStream: (id) => b().Workflow_StopStream(id),
    },
    trust: {
      listSecretReferences: () => b().Trust_ListSecretReferences(),
      getSecretReference: (id) => b().Trust_GetSecretReference(id),
    },
    trustAnchors: {
      list: () => b().Trust_ListAnchors(),
      install: (req) => b().Trust_InstallAnchor(req),
    },
    context: {
      list: () => b().Context_List(),
      startStream: () => b().Context_StartStream(),
      stopStream: (id) => b().Context_StopStream(id),
    },
    contexts: {
      list: () => b().Contexts_List(),
      listAll: () => b().Contexts_ListAll(),
      get: (path) => b().Contexts_Get(path),
      save: (path, content) => b().Contexts_Save(path, content),
      createFolder: (path) => b().Contexts_CreateFolder(path),
      attachModule: (scopeKind, scopeId, dirPath) =>
        b().Contexts_AttachModule(scopeKind, scopeId, dirPath),
      rename: (oldPath, newPath) => b().Contexts_Rename(oldPath, newPath),
      delete: (path) => b().Contexts_Delete(path),
      recentlyApplied: (limit) => b().Contexts_RecentlyApplied(limit),
      rootPath: () => b().Contexts_RootPath(),
      publish: (req: ContextPublishRequest) => b().Contexts_ContextPublish(req),
      promote: (nodeID: string) => b().Contexts_ContextPromote(nodeID),
      shareStates: (nodeIDs: string[]) => b().Contexts_ContextShareStates(nodeIDs),
      syncStatus: () => b().Contexts_ContextSyncStatus(),
      search: (query, teamID, limit) =>
        b().Contexts_ContextSearch(query, teamID, limit),
      export: (teamID, format) => b().Contexts_ContextExport(teamID, format),
    },
    attachments: {
      list: ({ scopeKind, scopeId }) =>
        b().Attachments_List(scopeKind, scopeId ?? ''),
      listResolved: (sessionID) => b().Attachments_ListResolved(sessionID),
      add: (input) => b().Attachments_Add(input),
      addMedia: (scopeKind, scopeId, mediaBytesBase64, mediaType, originalName) =>
        b().Attachments_AddMedia({
          scopeKind,
          scopeId,
          mediaBytesBase64,
          mediaType,
          originalName,
        }),
      remove: (id) => b().Attachments_Remove(id),
      reorder: (scopeKind, scopeId, idsInOrder) =>
        b().Attachments_Reorder(scopeKind, scopeId, idsInOrder),
      refresh: (id) => b().Attachments_Refresh(id),
    },
    bundle: {
      list: () => b().Bundle_List(),
      get: (id) => b().Bundle_Get(id),
      // bundle.InstallRequest.path is a plain `string` in wailsjs's
      // generated model (models.ts), not optional, even though the Go
      // struct leaves it "" for URL-based channels — normalize here
      // rather than widening the generated type.
      install: (req) => b().Bundle_Install({ kind: req.kind, path: req.path ?? '', url: req.url }),
      remove: (id) => b().Bundle_Remove(id),
    },
    policy: {
      explain: (input) => b().Policy_Explain(input),
      startStream: () => b().Policy_StartStream(),
      stopStream: (id) => b().Policy_StopStream(id),
    },
    audit: {
      listEntries: (filter) => b().Audit_ListEntries(filter),
      verifyEntry: (id) => b().Audit_VerifyEntry(id),
      verifyChain: (fromID, toID) => b().Audit_VerifyChain(fromID, toID),
      filter: (query) => b().Audit_Filter(query),
      listSavedQueries: () => b().Audit_ListSavedQueries(),
      saveQuery: (q) => b().Audit_SaveQuery(q),
      deleteQuery: (id) => b().Audit_DeleteQuery(id),
      export: (opts) => b().Audit_Export(opts),
      bulkPurge: (eventIDs) => b().Audit_BulkPurge(eventIDs),
      startStream: (filter) => b().Audit_StartStream(filter),
      stopStream: (id) => b().Audit_StopStream(id),
    },
    // ── Runtime logs (mission 01NLOGS01 WP03) ────────────────────────────────
    runtimeLogs: {
      tail: (filter) => b().Logs_Tail(filter),
    },
    settings: {
      get: () => b().Settings_Get(),
      set: (s) => b().Settings_Set(s),
      loadRoute: () => b().LoadRoute(),
      saveRoute: (r) => b().SaveRoute(r),
      logRouteChange: (f, t) => b().LogRouteChange(f, t),
      loadTheme: () => b().LoadTheme() as Promise<Theme>,
      saveTheme: (t) => b().SaveTheme(t),
      getMemory: () => b().Settings_GetMemory(),
      setMemory: (enabled) => b().Settings_SetMemory(enabled),
      getWebFetchEnabled: () => b().Settings_GetWebFetchEnabled(),
      setWebFetchEnabled: (enabled) => b().Settings_SetWebFetchEnabled(enabled),
      getWebSearch: () => b().Settings_GetWebSearch(),
      setWebSearch: (enabled) => b().Settings_SetWebSearch(enabled),
      getBash: () => b().Settings_GetBash(),
      setBash: (enabled) => b().Settings_SetBash(enabled),
      getSaveArtifact: () => b().Settings_GetSaveArtifactEnabled(),
      setSaveArtifact: (enabled) => b().Settings_SetSaveArtifactEnabled(enabled),
      getMaxAgentTurns: () => b().Settings_GetMaxAgentTurns(),
      setMaxAgentTurns: (turns) => b().Settings_SetMaxAgentTurns(turns),
      getMonthlyCostNotifyUSD: () => b().Settings_GetMonthlyCostNotifyUSD(),
      setMonthlyCostNotifyUSD: (usd) =>
        b().Settings_SetMonthlyCostNotifyUSD(usd),
      getPermissionMode: () =>
        b().Settings_GetPermissionMode() as Promise<PermissionMode>,
      setPermissionMode: (mode) => b().Settings_SetPermissionMode(mode),
      getPermissionCacheDangerousOps: () =>
        b().Settings_GetPermissionCacheDangerousOps(),
      setPermissionCacheDangerousOps: (enabled) =>
        b().Settings_SetPermissionCacheDangerousOps(enabled),
      getBashAllowlistMigrated: () => b().Settings_GetBashAllowlistMigrated(),
      setBashAllowlistMigrated: (migrated) =>
        b().Settings_SetBashAllowlistMigrated(migrated),
      getPermissionsMigrationToastShown: () =>
        b().Settings_GetPermissionsMigrationToastShown(),
      setPermissionsMigrationToastShown: (shown) =>
        b().Settings_SetPermissionsMigrationToastShown(shown),
      getPolicyDefault: async () => {
        const bb = b();
        if (!bb.Settings_GetPolicyDefault) throw new Error('policy default is not available');
        return bb.Settings_GetPolicyDefault();
      },
      setPolicyDefault: async (mode) => {
        const bb = b();
        if (!bb.Settings_SetPolicyDefault) throw new Error('policy default is not available');
        return bb.Settings_SetPolicyDefault(mode);
      },
      dismissPolicyDefaultNotice: async () => {
        const bb = b();
        if (!bb.Settings_DismissPolicyDefaultNotice) return;
        return bb.Settings_DismissPolicyDefaultNotice();
      },
      getCedarStrictCredentialMode: () =>
        b().Settings_GetCedarStrictCredentialMode(),
      setCedarStrictCredentialMode: (enabled) =>
        b().Settings_SetCedarStrictCredentialMode(enabled),
      getFSReadEnabled: () => b().Settings_GetFSReadEnabled(),
      setFSReadEnabled: (enabled) => b().Settings_SetFSReadEnabled(enabled),
      getFSWriteEnabled: () => b().Settings_GetFSWriteEnabled(),
      setFSWriteEnabled: (enabled) => b().Settings_SetFSWriteEnabled(enabled),
      getFSRequestAccessEnabled: () =>
        b().Settings_GetFSRequestAccessEnabled(),
      setFSRequestAccessEnabled: (enabled) =>
        b().Settings_SetFSRequestAccessEnabled(enabled),
      getTodoEnabled: () => b().Settings_GetTodoEnabled(),
      setTodoEnabled: (enabled) => b().Settings_SetTodoEnabled(enabled),
      getAutonomy: () => b().Settings_GetAutonomy(),
      setAutonomy: (layer) => b().Settings_SetAutonomy(layer),
      getMCPAutoRestart: () => b().Settings_GetMCPAutoRestart(),
      getModelCallTelemetry: () => b().Settings_GetModelCallTelemetry(),
      setModelCallTelemetry: (mc) => b().Settings_SetModelCallTelemetry(mc),
      getFleetDeviceName: () => b().Settings_GetFleetDeviceName(),
      setFleetDeviceName: (dn) => b().Settings_SetFleetDeviceName(dn),
      resetUnreadable: () => b().Settings_ResetUnreadable(),
      getMLLocalActivity: () => b().Settings_GetMLLocalActivity(),
      setMLLocalActivityRetention: (days) => b().Settings_SetMLLocalActivityRetention(days),
      deleteMLLocalActivity: () => b().Settings_DeleteMLLocalActivity(),
      setMCPAutoRestart: (enabled) => b().Settings_SetMCPAutoRestart(enabled),
      getToolExposure: () => b().Settings_GetToolExposure(),
      setToolExposure: (settings) => b().Settings_SetToolExposure(settings),
      getEmbedderConfig: () => b().Settings_GetEmbedderConfig(),
      setEmbedderConfig: (profileID, modelOverride) =>
        b().Settings_SetEmbedderConfig(profileID, modelOverride),
      getShowPerMessageTokenMeter: () =>
        b().Settings_GetShowPerMessageTokenMeter(),
      setShowPerMessageTokenMeter: (enabled) =>
        b().Settings_SetShowPerMessageTokenMeter(enabled),
      getMultimodalInput: () => b().Settings_GetMultimodalInput(),
      setMultimodalInput: (enabled) => b().Settings_SetMultimodalInput(enabled),
      getAutoCaptureGeneratedImages: () =>
        b().Settings_GetAutoCaptureGeneratedImages(),
      setAutoCaptureGeneratedImages: (enabled) =>
        b().Settings_SetAutoCaptureGeneratedImages(enabled),
      getMaxGeneratedImageBytes: () => b().Settings_GetMaxGeneratedImageBytes(),
      setMaxGeneratedImageBytes: (bytes) =>
        b().Settings_SetMaxGeneratedImageBytes(bytes),
      getAutoResumeOnKeyRotation: () =>
        b().Settings_GetAutoResumeOnKeyRotation(),
      setAutoResumeOnKeyRotation: (enabled) =>
        b().Settings_SetAutoResumeOnKeyRotation(enabled),
      getArtifactPreview: () => b().Settings_GetArtifactPreview(),
      getAutoTitleEnabled: () => b().Settings_GetAutoTitleEnabled(),
      setAutoTitleEnabled: (enabled) => b().Settings_SetAutoTitleEnabled(enabled),
      getChatCustomInstructions: () => b().Settings_GetChatCustomInstructions(),
      setChatCustomInstructions: (text) => b().Settings_SetChatCustomInstructions(text),
      getRiskRaterBenchmark: () => b().Settings_GetRiskRaterBenchmark(),
      // audit-log-enhancement-01KX5R8F WP07
      getAuditSettings: () => b().Settings_GetAuditSettings(),
      setAuditSettings: (s) => b().Settings_SetAuditSettings(s),
      // fleet-auth-foundation-01NDFSEX08 WP05
      fleetSignIn: () => b().Settings_FleetSignIn(),
      fleetSignOut: () => b().Settings_FleetSignOut(),
      fleetSignInCancel: () => b().Settings_FleetSignInCancel(),
      fleetDeviceKeysReauth: () => b().Settings_FleetDeviceKeysReauth(),
      fleetRefreshIdentity: () => b().Settings_FleetRefreshIdentity(),
      fleetProfile: () => b().Settings_FleetProfile(),
      fleetSession: () => b().Settings_FleetSession(),
      // fleet-capability-surface-01NDFSEX09 WP11
      fleetCapabilities: () => b().Settings_FleetCapabilities(),
      fleetRefreshCapabilities: () => b().Settings_FleetRefreshCapabilities(),
      // fleet-config-pull-01NDFSEX10 WP02
      fleetConfigPullStatus: () => b().Settings_FleetConfigPullStatus(),
      // fleet-emergency-lockdown-01NDFSEX12 WP02
      fleetLockdownStatus: () => b().Settings_FleetLockdownStatus(),
      // fleet-integrity-observability WP02
      fleetHealth: () => b().Settings_FleetHealth(),
      // fleet-integrity-observability WP09
      fleetTelemetryOptIns: () => b().Settings_FleetTelemetryOptIns(),
      setFleetTelemetryOptIn: (className, optedIn) =>
        b().Settings_FleetSetTelemetryOptIn(className, optedIn),
      fleetTeams: () => b().Settings_FleetTeams(),
    },
    permissions: {
      listGrants: (family) =>
        b().Permissions_ListGrants(family ?? ''),
      revokeGrant: (id) => b().Permissions_RevokeGrant(id),
      resolve: (requestID, decision) =>
        b().Permissions_Resolve(requestID, decision),
      listPending: () => b().Permissions_ListPending(),
      extend: (requestID) => b().Permissions_Extend(requestID),
    },
    memory: {
      listChunks: (filter) => b().Memory_ListChunks(filter ?? {}),
      rememberMessage: (sessionID, messageID, scope) =>
        b().Memory_RememberMessage(sessionID, messageID, scope ?? 'session'),
      promoteScope: (chunkID, newScopeKind, newScopeID) =>
        b().Memory_PromoteScope(chunkID, newScopeKind, newScopeID),
      forget: (id) => b().Memory_Forget(id),
      pin: (id, pinned) => b().Memory_Pin(id, pinned),
      journalTail: (scope, sinceSeq, limit) =>
        b().Memory_JournalTail(scope, sinceSeq, limit),
      prunePreview: (scope) => b().Memory_PrunePreview(scope),
      runPruneNow: (scope) => b().Memory_RunPruneNow(scope),
      healthSnapshot: () => b().Memory_HealthSnapshot(),
      testEmbedder: () => b().Memory_TestEmbedder(),
      captureRate: () => b().Memory_CaptureRate(),
      embedderEligibility: () => b().Memory_EmbedderEligibility(),
      markImportant: (chunkID, pinned) => b().Memory_MarkImportant(chunkID, pinned),
      narrativeFailedCount: () => b().Memory_NarrativeFailedCount(),
      narrativeFailedList: () => b().Memory_NarrativeFailedList(),
      retryFailedNarrative: (jobID) => b().Memory_RetryFailedNarrative(jobID),
      narrativeMetricsForChunk: (chunkID) => b().Memory_NarrativeMetricsForChunk(chunkID),
      lastRetrieval: (sessionID) => b().Memory_LastRetrieval(sessionID),
      embeddingProbe: (query, limit = 10) => b().Memory_EmbeddingProbe(query, limit),
      resummarizeChunk: (chunkID) => b().Memory_ResummarizeChunk(chunkID),
      getChunkProvenance: (chunkID) => b().Memory_GetChunkProvenance(chunkID),
    },
    hooks: {
      list: () => b().Hooks_List(),
      get: (id) => b().Hooks_Get(id),
      add: (input) => b().Hooks_Add(input),
      update: (input) => b().Hooks_Update(input),
      remove: (id) => b().Hooks_Remove(id),
      availableBuiltins: () => b().Hooks_AvailableBuiltins(),
      installStarterMemory: () => b().Hooks_InstallStarterMemory(),
      removeStarterMemory: () => b().Hooks_RemoveStarterMemory(),
      dryRun: (hookID, syntheticPayload) => b().Hooks_DryRun(hookID, syntheticPayload),
    },
    tools: {
      recipes: {
        list: async () =>
          (await b().Tools_ListRecipes()).map(adaptRecipeListing),
        install: async (id, env, config) =>
          adaptRecipeStatus(
            await b().Tools_InstallRecipe(id, env, config ?? {}),
          ),
        signIn: async (id) =>
          adaptRecipeStatus(await b().Tools_SignInRecipe(id)),
        uninstall: (id) => b().Tools_UninstallRecipe(id),
        forgetKey: (id, envName) => b().Tools_ForgetRecipeKey(id, envName),
        status: async (id) =>
          adaptRecipeStatus(await b().Tools_RecipeStatus(id)),
        config: (id) => b().Tools_RecipeConfig(id),
        checkPrereqs: async (id) =>
          (await b().Tools_CheckRecipePrereqs(id)).map(adaptMissingPrereq),
        placeRecipeFile: (recipeID, srcPath) =>
          b().Tools_PlaceRecipeFile(recipeID, srcPath),
        beginDeviceAuth: async (id) => {
          const r = await b().Tools_BeginDeviceAuth(id);
          return {
            userCode: r.userCode,
            verificationUri: r.verificationUri,
            expiresIn: r.expiresIn,
          };
        },
        pollDeviceAuth: async (id) =>
          adaptRecipeStatus(await b().Tools_PollDeviceAuth(id)),
      },
      pickDirectory: (title?: string, defaultDir?: string) =>
        b().Tools_PickDirectory(title ?? '', defaultDir ?? ''),
      requestAdditionalAllowedDir: (path, reason, recipeID = 'filesystem') =>
        b().Tools_RequestAdditionalAllowedDir(recipeID, path, reason),
      schemaCosts: async (sessionId, projectId) =>
        (await b().Tools_SchemaCosts(sessionId, projectId)) ?? [],
    },
    shell: {
      openInOSBrowser: (path) => b().Shell_OpenInOSBrowser(path),
      pathComplete: (partial) => b().Shell_PathComplete(partial),
      readFile: (path) => b().Shell_ReadFile(path),
      pickFile: (title, defaultDir, filters) => b().Shell_PickFile(title, defaultDir, filters),
    },
    bash: {
      exec: (sessionID, command) => b().Bash_Exec(sessionID, command),
    },
    slash: {
      list: () => b().Slash_List(),
      execute: (sessionID, raw) => b().Slash_Execute(sessionID, raw),
    },
    slashcmd: {
      list: (projectID) => b().Slashcmd_List(projectID),
      get: (name, projectID) => b().Slashcmd_Get(name, projectID),
      save: (cmd) => b().Slashcmd_Save(cmd),
      delete: (name, projectID) => b().Slashcmd_Delete(name, projectID),
      run: (name, args, sessionID, projectID, cwd, selection) =>
        b().Slashcmd_Run(name, args, sessionID, projectID, cwd, selection),
      // fleet skill methods (fleet-skills-sync-01NDFSEX18 WP04/WP06)
      skillList: () => b().Slashcmd_SkillList(),
      skillInstall: (catalogID, version) => b().Slashcmd_SkillInstall(catalogID, version),
      skillUninstall: (skillID) => b().Slashcmd_SkillUninstall(skillID),
      skillPublish: (name, projectID, visibility) =>
        b().Slashcmd_SkillPublish(name, projectID, visibility),
      skillRenameLocalTrigger: (skillID, newTrigger) =>
        b().Slashcmd_SkillRenameLocalTrigger(skillID, newTrigger),
    },
    corpus: {
      listCorpora: (scope) => b().Corpus_ListCorpora(scope),
      createCorpus: (req) => b().Corpus_CreateCorpus(req),
      getCorpus: (id) => b().Corpus_GetCorpus(id),
      deleteCorpus: (id) => b().Corpus_DeleteCorpus(id),
      listFiles: (id) => b().Corpus_ListFiles(id),
      listChunks: (id, fileID) => b().Corpus_ListChunks(id, fileID),
      ingestPath: (id, path, opts) => b().Corpus_IngestPath(id, path, opts),
      jobStatus: (jobID) => b().Corpus_JobStatus(jobID),
      retrieve: (id, req) => b().Corpus_Retrieve(id, req),
    },
    graph: {
      listGraphs: (scope) => b().Graph_ListGraphs(scope),
      loadGraph: (id) => b().Graph_LoadGraph(id),
      saveGraph: (spec) => b().Graph_SaveGraph(spec),
      deleteGraph: (id) => b().Graph_DeleteGraph(id),
      validate: (yaml) => b().Graph_Validate(yaml),
      checkEdge: (graphJSON, edge) => b().Graph_CheckEdge(graphJSON, edge),
      startRun: (req) => b().Graph_StartRun(req),
      getRunStatus: (runID) => b().Graph_GetRunStatus(runID),
      getRunTrace: (runID, since) => b().Graph_GetRunTrace(runID, since),
      resume: (runID, askResponse) => b().Graph_Resume(runID, askResponse),
      resolveApproval: (runID, nodeID, approved, reason) =>
        b().Graph_ResolveApproval(runID, nodeID, approved, reason),
      cancelRun: (runID) => b().Graph_CancelRun(runID),
      materializeRun: (runID) => b().Graph_MaterializeRun(runID),
    },
    compaction: {
      getConfig: (layer, scopeID) => b().Compaction_GetConfig(layer, scopeID),
      getEffective: (scope) => b().Compaction_GetEffective(scope),
      setConfig: (layer, scopeID, cfg) =>
        b().Compaction_SetConfig(layer, scopeID, cfg),
      triggerManualCompaction: (sessionID, opts) =>
        b().Compaction_TriggerManual(sessionID, opts),
      listCustomStrategies: () => b().Compaction_ListCustomStrategies(),
      getTierExplain: () => b().Compaction_GetTierExplain(),
    },
    branches: {
      list: (parentSessionID) => b().Branches_List(parentSessionID),
      create: (opts) => b().Branches_Create(opts),
      createExplicit: (opts) => b().Branches_Create({
        parentSessionId: opts.parentSessionId,
        parentMessageId: opts.parentMessageId,
        title: opts.title,
        creationPath: 'explicit',
      }),
      status: (branchID) => b().Branches_GetStatus(branchID),
      merge: (branchID) => b().Branches_Merge(branchID),
      abandon: (branchID) => b().Branches_Abandon(branchID),
      recommendModel: (parentSessionID, taskHint, preference) =>
        b().Branches_RecommendModel(parentSessionID, taskHint, preference),
      proposeReintegrationSummary: (branchSessionID) =>
        b().Branches_ProposeReintegrationSummary(branchSessionID),
      commitReintegration: (opts) =>
        b().Branches_CommitReintegration(opts),
      setAdvisorDismissed: (sessionID, dismissed) =>
        b().Branches_SetAdvisorDismissed(sessionID, dismissed),
      listWithBranchTree: (projectId) =>
        b().Branches_ListWithBranchTree(projectId),
      abortSubagent: (branchID) => b().Subagent_Abort(branchID),
      steerSubagent: (branchID, message) => b().Subagent_Steer(branchID, message),
      pauseSubagent: (branchID) => b().Subagent_Pause(branchID),
      resumeSubagent: (branchID) => b().Subagent_Resume(branchID),
    },
    nodes: {
      catalog: () => b().Nodes_Catalog(),
      get: (id) => b().Nodes_Get(id),
      reloadOverrides: () => b().Nodes_ReloadOverrides(),
      listUserOverrides: () => b().Nodes_ListUserOverrides(),
      doctor: () => b().Nodes_Doctor(),
    },
    cedarPolicy: {
      // cedar panel (WP14)
      listPolicies: () => b().CedarPolicy_ListPolicies(),
      reloadPolicies: () => b().CedarPolicy_ReloadPolicies(),
      recentDecisions: (limit) => b().CedarPolicy_RecentDecisions(limit),
      writeSnippet: (name, body) => b().CedarPolicy_WriteSnippet(name, body),
      revokeSnippet: (name) => b().CedarPolicy_RevokeSnippet(name),
      // cedar-policy-editor-ui-01KQ8TD6 WP02 editor methods
      getPolicy: (name) => b().CedarPolicy_Get(name),
      savePolicy: (name, source) => b().CedarPolicy_Save(name, source),
      deletePolicy: (name) => b().CedarPolicy_Delete(name),
      validatePolicy: (source) => b().CedarPolicy_Validate(source),
      installTemplate: (templateName, destName) => b().CedarPolicy_InstallTemplate(templateName, destName),
    },
    search: {
      sessions: (query, filters) =>
        b().Search_Sessions(query, filters ?? {}),
      unified: (query, filters) =>
        b().Search_Unified(query, filters ?? {}),
    },
    storage: {
      getMigrationDriftReport: () => b().Storage_GetMigrationDriftReport(),
      applyDriftFix: (version) => b().Storage_ApplyDriftFix(version),
    },
    onboarding: {
      state: () => b().Onboarding_State(),
      begin: () => b().Onboarding_Begin(),
      step: (req) => b().Onboarding_Step(req),
      dismiss: () => b().Onboarding_Dismiss(),
      restartPhase2: (req) => b().Onboarding_RestartPhase2(req),
      listStarters: () => b().Onboarding_ListStarters(),
      acceptHandoffHint: (hint) => b().Onboarding_AcceptHandoffHint(hint),
      getHandoffHint: () => b().Onboarding_GetHandoffHint(),
      recordProgress: (step) => b().Onboarding_RecordProgress(step),
      runBootstrap: (consentedSources) => b().Onboarding_RunBootstrap(consentedSources),
    },
    contextBootstrap: {
      start: (req) => b().ContextBootstrap_Start(req),
      status: () => b().ContextBootstrap_Status(),
      resume: (runID) => b().ContextBootstrap_Resume(runID),
      health: () => b().ContextBootstrap_Health(),
      sources: () => b().ContextBootstrap_Sources(),
    },
    elicit: {
      submitAnswer: (requestID, answerJSON, cancelled) =>
        b().Elicit_SubmitAnswer(requestID, answerJSON, cancelled),
      submitWizardStep: (requestID, questionID, answerJSON, dismissed) =>
        b().Elicit_SubmitWizardStep(requestID, questionID, answerJSON, dismissed),
      registerDeferred: (sessionID, req) =>
        b().Elicit_RegisterDeferred(sessionID, req),
      answerDeferred: (askID, answer) =>
        b().Elicit_AnswerDeferred(askID, answer),
      listPending: () => b().Elicit_ListPending(),
    },
    confirm: {
      resolve: (sessionID, callID, approved, reason, rememberSession) =>
        b().Confirm_Resolve(sessionID, callID, approved, reason, rememberSession),
      resolveAlways: (sessionID, callID, reason) =>
        b().Confirm_ResolveAlways(sessionID, callID, reason),
      approveBatch: (batchID, rememberSession) =>
        b().Confirm_ApproveBatch(batchID, rememberSession),
      cancelBatch: (batchID, reason) => b().Confirm_CancelBatch(batchID, reason),
      listPending: (sessionID) => b().Confirm_ListPending(sessionID),
    },
    advice: {
      respond: (sessionID, kindID, action) =>
        b().Advice_Respond(sessionID, kindID, action),
    },
    config: {
      getFlags: () => b().Config_GetFlags(),
    },
    secrets: {
      list: () => b().Secrets_List(),
      expose: (req) => b().Secrets_Expose(req),
      revoke: (locator) => b().Secrets_Revoke(locator),
    },
    agents: {
      listProfiles: () => b().Agents_ListProfiles(),
      loadProfile: (id) => b().Agents_LoadProfile(id),
      saveProfile: (profile) => b().Agents_SaveProfile(profile),
      deleteProfile: (id) => b().Agents_DeleteProfile(id),
    },
    sentry: {
      getLastFive: () =>
        b()
          .Sentry_GetLastFive()
          .then((entries) =>
            entries.map((e) => ({
              id: e.ID,
              capturedAt: e.CapturedAt,
              kind: e.Kind,
              summary: e.Summary,
              sentryEventId: e.SentryEventID || undefined,
            })),
          ),
      generateLocalReport: () =>
        b()
          .Sentry_GenerateLocalReport()
          .then((r) => ({ path: r.Path, byteCount: r.ByteCount })),
      testDsn: (dsn) =>
        b()
          .Sentry_TestDSN(dsn)
          .then((r) => ({ ok: r.OK, error: r.Error || undefined })),
    },
    // ── local ML engine (laya-advisors-01LAYA001 WP13) ─────────────────────
    sidecar: {
      status: () => b().Sidecar_Status(),
      enable: () => b().Sidecar_Enable(),
      update: () => b().Sidecar_Update(),
      repair: () => b().Sidecar_Repair(),
      uninstall: () => b().Sidecar_Uninstall(),
    },
    // ── fleet telemetry (fleet-otel-archival-01NDFSEX11 WP06) ──────────────
    fleet: {
      getTelemetryConsent: () =>
        b()
          .Fleet_GetTelemetryConsent()
          .then((level) => (level as 'none' | 'aggregate' | 'full') ?? 'none'),
      setTelemetryConsent: (level, noticeEdition) =>
        b().Fleet_SetTelemetryConsent(level, noticeEdition ?? ''),
      memberNotices: () => b().Fleet_MemberNotices(),
      respondMemberNotice: (family, edition, textHash, action) =>
        b().Fleet_RespondMemberNotice(family, edition, textHash, action),
      getTelemetryStatus: () => b().Fleet_TelemetryStatus(),
      memorySyncStatus: () => b().Fleet_MemorySyncStatus(),
      memorySyncEnable: (scopes, consentVersion) => b().Fleet_MemorySyncEnable(scopes, consentVersion),
      memorySyncContinueOlderNotes: () => b().Fleet_MemorySyncContinueOlderNotes(),
      memorySyncDismissNotice: (notice) => b().Fleet_MemorySyncDismissNotice(notice),
      memorySyncDisable: (deleteFromFleet, confirm) => b().Fleet_MemorySyncDisable(deleteFromFleet, confirm),
      mlStatus: () => b().Fleet_MLStatus(),
      mlAckNotice: (noticeVersion, button) => b().Fleet_MLAckNotice(noticeVersion, button),
      setWorkflowEventsOptIn: (optedIn) => b().Fleet_SetWorkflowEventsOptIn(optedIn),
      pendingApprovals: () => b().Fleet_PendingApprovals(),
      approveItem: (id) => b().Fleet_ApproveItem(id),
      dismissItemLocally: (id) => b().Fleet_DismissItemLocally(id),
    },
    // ── Capabilities (install-framework-01DOGF0B) ─────────────────────────
    capabilities: {
      list: (filter = {}) =>
        b()
          .Capability_List(filter)
          .then((l) => ({ items: l?.items ?? [], unavailable: l?.unavailable ?? [] })),
      install: (kind, id, version = '') => b().Capability_Install(kind, id, version),
      uninstall: (kind, id) => b().Capability_Uninstall(kind, id),
      update: (kind, id) => b().Capability_Update(kind, id),
    },
    // ── Catalog (fleet-share-and-sync-01NDFSEX14 WP02) ────────────────────
    catalog: {
      publish: (input) => b().Catalog_Publish(input),
      list: (filter = {}) => b().Catalog_List(filter),
      install: (catalogID, version) => b().Catalog_Install(catalogID, version),
      uninstall: (kind, catalogID, version) => b().Catalog_Uninstall(kind, catalogID, version),
      installed: () => b().Catalog_Installed(),
      // fleet-enforcement-truth-01PMZ505 WP11.
      unpublish: (catalogID) => b().Catalog_Unpublish(catalogID),
    },
    // ── Sync (fleet-share-and-sync-01NDFSEX14 WP05) ────────────────────────
    sync: {
      toggle: (category, enabled) => b().Sync_Toggle(category, enabled),
      status: () => b().Sync_Status(),
      forcePush: (category) => b().Sync_ForcePush(category),
      forcePull: (category) => b().Sync_ForcePull(category),
      pendingMCPSecrets: () => b().Sync_PendingMCPSecrets(),
      confirmUploads: () => b().Sync_ConfirmUploads(),
    },
    // ── CedarPublish (fleet-share-and-sync-01NDFSEX14 WP07) ──────────────
    cedarPublish: {
      publishToTeam: (ruleID, ruleSource) => b().Cedar_PublishToTeam(ruleID, ruleSource),
    },
    // ── Sites (sites-ui-01NSITE06) ────────────────────────────────────────
    sites: {
      list: () => b().Sites_List(),
      deploy: (rootDir) => b().Sites_Deploy(rootDir),
      status: (site) => b().Sites_Status(site),
      logs: (site, tailLines) => b().Sites_Logs(site, tailLines),
      delete: (site) => b().Sites_Delete(site),
      // fleet-enforcement-truth-01PMZ505 WP09.
      envSet: (site, vars) => b().Sites_EnvSet(site, vars),
      envList: (site) => b().Sites_EnvList(site),
    },
    // ── Compliance (fleet-audit-archival-01NDFSEX13 WP05) ────────────────
    compliance: {
      status: () => b().Compliance_Status(),
      archiveNow: () => b().Compliance_ArchiveNow(),
      setRetention: (days) => b().Compliance_SetRetention(days),
      // fleet-enforcement-truth-01PMZ505 WP06.
      skipToId: (toID) => b().Compliance_SkipToID(toID),
    },
    // ── Unit sync (fleet-integrity-observability WP08) ────────────────────
    Unit_SyncStatus: () => b().Unit_SyncStatus(),
    Unit_ListConflicts: () => b().Unit_ListConflicts(),
    Unit_ResolveMerge: (unitID, resolvedBody) => b().Unit_ResolveMerge(unitID, resolvedBody),
    Unit_ResolveEnshrine: (srcUnitID, enshrinedTitle, enshrinedBody, reason) =>
      b().Unit_ResolveEnshrine(srcUnitID, enshrinedTitle, enshrinedBody, reason),
    // ── Plan mode approval (trust-surfaces-that-fire-01PMZ202 WP21) ───────
    Planmode_Approve: (req) => b().Planmode_Approve(req),
    Planmode_Discard: (req) => b().Planmode_Discard(req),
    Planmode_Edit: (req) => b().Planmode_Edit(req),
    // ── Boot health (agent-loop-robustness-parity WP08 / FR-008) ──────────
    BootHealth_Get: () => b().BootHealth_Get(),
    // ── Background tasks (background-task-monitor WP05) ───────────────────
    Tasks_List: () => b().Tasks_List(),
    Tasks_Get: (id) => b().Tasks_Get(id),
    Tasks_Tail: (id, fromOffset) => b().Tasks_Tail(id, fromOffset),
    Tasks_Abort: (id) => b().Tasks_Abort(id),
    Tasks_AbortBySession: (sessionID) => b().Tasks_AbortBySession(sessionID),
    Tasks_ListBySession: (sessionID) => b().Tasks_ListBySession(sessionID),
    // ── ACP peer management (acp-orchestration-integration-01NDFSEX06) ──────
    ACP_ListPeers: () => b().ACP_ListPeers(),
    ACP_TrustPeer: (cardBlob) => b().ACP_TrustPeer(cardBlob),
    ACP_RevokePeer: (peerID) => b().ACP_RevokePeer(peerID),
    ACP_Dispatch: (peerID, turnPayload) => b().ACP_Dispatch(peerID, turnPayload),
    ACP_GetTrace: (envelopeID) => b().ACP_GetTrace(envelopeID),
    ACP_ListTraces: (peerID) => b().ACP_ListTraces(peerID),
    // ── ContextSync (fleet-context-sync-01NDFSEX15 WP07) ─────────────────────
    SessionSync_Toggle: (sessionID, enable) => b().SessionSync_Toggle(sessionID, enable),
    SessionSync_DeleteRemote: (sessionID) => b().SessionSync_DeleteRemote(sessionID),
    SessionSync_ResumeFrom: (sessionID, sinceSeq) => b().SessionSync_ResumeFrom(sessionID, sinceSeq),
    ProjectSync_Toggle: (projectID, enable) => b().ProjectSync_Toggle(projectID, enable),
    ProjectSync_DeleteRemote: (projectID) => b().ProjectSync_DeleteRemote(projectID),
    ProjectSync_SetArtifactClass: (projectID, opts) => b().ProjectSync_SetArtifactClass(projectID, opts),
    Handoff_ListTeam: () => b().Handoff_ListTeam(),
    Handoff_Share: (sessionID, recipientUserID) => b().Handoff_Share(sessionID, recipientUserID),
    Handoff_RecipientDevices: (recipientUserID) => b().Handoff_RecipientDevices(recipientUserID),
    Handoff_Inbox: () => b().Handoff_Inbox(),
    Handoff_Accept: (inboxItemID) => b().Handoff_Accept(inboxItemID),
    Handoff_Delete: (inboxItemID) => b().Handoff_Delete(inboxItemID),
    ContextSync_GenerateRecoveryCode: () => b().ContextSync_GenerateRecoveryCode(),
    ContextSync_ApplyRecoveryCode: (code) => b().ContextSync_ApplyRecoveryCode(code),
  };
}

// ── served-mode client (HTTP/WS transport) ────────────────────────────

/**
 * Client-side registry mapping subscription ids to WS close callbacks.
 * Module-level singleton — safe because served mode runs one instance.
 */
const _servedStreamRegistry = new Map<string, () => void>();

/**
 * createUnsupportedServedClient — a HarnessClient whose every method
 * rejects with ServedUnsupportedError.  Used as the base for
 * createServedHarnessClient() so that any method not explicitly overlaid
 * by the real transport returns an honest error instead of fake data.
 *
 * This replaces the old createFakeHarnessClient() base that silently
 * accepted writes which were then discarded (FR-001).
 *
 * Implementation strategy: start from the fake client (correct shape),
 * then walk every function value recursively and replace it with a
 * rejector that throws ServedUnsupportedError.  This avoids having to
 * enumerate every method manually and stays automatically in sync when
 * new methods are added to HarnessClient.
 */
/**
 * wrapUnsupportedValue walks one value from createFakeHarnessClient()'s
 * output and returns the served-client equivalent:
 *
 *   - a function becomes a rejector (ServedUnsupportedError(path));
 *   - a plain object (not an array) is a sub-client boundary and is
 *     recursed into;
 *   - anything else — an array, a string, a number, a boolean, null,
 *     undefined — is DATA, not a method, sitting directly on a client or
 *     sub-client rather than behind a function call.
 *
 * served-mode-is-a-real-mode-01PMZ707 WP06 closes the hole the 2026-08-18
 * closing sweep found here: the old version's final branch was
 * `return val;`, so a non-function, non-object property on the fake
 * client — an array in particular, explicitly excluded by the old
 * `!Array.isArray(val)` guard — passed through to the served client
 * VERBATIM AS FAKE DATA, directly contradicting this file's own docstring
 * promise that "any method not explicitly overlaid by the real transport
 * returns an honest error."
 *
 * research/served-client-overlay.md enumerates HarnessClient's actual
 * runtime shape as of this WP: every leaf is a function or a sub-client
 * object — zero arrays, zero primitives, zero nulls. So this THROWS
 * rather than trying to invent a safe substitute for a shape that does
 * not exist today. That is the correct failure mode for a structural
 * mismatch: if a future field puts real data directly on a client (no
 * function in between), catching it loudly at construction time — in any
 * test or boot path that calls createUnsupportedServedClient() — is
 * strictly better than the alternative of silently emitting whatever
 * placeholder value createFakeHarnessClient() happened to seed there.
 * Exported so a test can inject a synthetic value at an arbitrary path
 * without needing an actual HarnessClient field to add one (AC-715).
 */
export function wrapUnsupportedValue(val: unknown, path: string): unknown {
  if (typeof val === 'function') {
    // Replace with a function that always rejects.
    return (..._args: unknown[]) =>
      Promise.reject(new ServedUnsupportedError(path));
  }
  if (val !== null && typeof val === 'object' && !Array.isArray(val)) {
    // Recurse into sub-client objects.
    const wrapped: Record<string, unknown> = {};
    for (const [k, v] of Object.entries(val as Record<string, unknown>)) {
      wrapped[k] = wrapUnsupportedValue(v, `${path}.${k}`);
    }
    return wrapped;
  }
  throw new Error(
    `createUnsupportedServedClient: non-function, non-object value at "${path}" ` +
      `(${JSON.stringify(val)}) would leak fake data verbatim to a served ` +
      `client. Give "${path}" an explicit case — a rejector or a documented ` +
      `safe constant — instead of letting it fall through unwrapped.`,
  );
}

export function createUnsupportedServedClient(): HarnessClient {
  const fake = createFakeHarnessClient();

  // Walk the fake client's top-level fields.
  const result: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(fake as unknown as Record<string, unknown>)) {
    result[k] = wrapUnsupportedValue(v, k);
  }
  // openExternalURL is void (not Promise), so override it separately to be a no-op.
  result['openExternalURL'] = (_url: string): void => { /* no-op in unsupported client */ };
  return result as unknown as HarnessClient;
}

/**
 * SERVED_STREAM_TOPICS are the WebSocket event names the served server
 * forwards verbatim from the backend event bus (see core/serve/wsstream.go
 * `passthroughTopics`). Each one is re-published onto the in-process served
 * event bus so `useEventStream(topic, …)` receives it exactly as it would
 * over the Wails bridge on the desktop — no per-topic component changes.
 *
 * Re-exported from the GENERATED servedStreamTopics.gen.ts (findings
 * #63/#62): this used to be a hand-maintained array that had to be kept
 * in sync with `passthroughTopics` by hand, plus a second hand-copied
 * mirror in harnessClient.wp06Overlay.test.ts — the three-way drift that
 * let mcp:health-changed go missing from all three at once. There is now
 * exactly one authored list (passthroughTopics in wsstream.go); this one
 * is derived by `go generate ./core/serve/...` and drift is caught by
 * scripts/ci/check-codegen.sh, not by a runtime parity test. A topic
 * missing from passthroughTopics is delivered to the browser and then
 * dropped on the floor, which looks to the user like the backend
 * hanging — that failure mode still exists, it just can no longer be
 * caused by this file falling out of sync, because this file has no
 * independent content to fall out of sync.
 */
export { SERVED_STREAM_TOPICS };

/**
 * SERVED_STREAM_TRUNCATED is the transport-level event the served server
 * emits when it could not deliver every frame to THIS browser (see the
 * backpressure policy in core/serve/wsstream.go). It is not a backend
 * topic — nothing publishes it on the event bus — so it is forwarded here
 * under its own name for the chat surface to render as a visible notice.
 *
 * Must match serve.TopicStreamTruncated.
 */
export const SERVED_STREAM_TRUNCATED = 'served:stream-truncated';

/**
 * createServedHarnessClient — a HarnessClient whose subset of methods that
 * core/serve exposes are wired to the HTTP/WS transport.  All other methods
 * reject with ServedUnsupportedError so that components can render an honest
 * "not available in served mode" state instead of fabricated data (FR-001).
 *
 * The wired set is chosen so that the flow the harness exists for — holding
 * a conversation — completes end to end inside a workbench: browse and
 * create sessions, read and append messages, start and stop a streaming
 * turn, and answer the permission prompts a turn raises. Half-wired flows
 * are worse than honest refusals, because the user only discovers the gap
 * at the point where it breaks.
 *
 * Token resolution is handled inside ServedTransport (meta tag →
 * window.__HARNESS_TOKEN__ → empty).  Callers can pass an explicit token
 * or baseURL for testing / cross-origin use.
 */
export function createServedHarnessClient(opts?: {
  baseURL?: string;
  token?: string;
}): HarnessClient {
  // ServedTransport is statically imported above.  Vite/Rollup tree-shakes it
  // out of the Wails desktop bundle because createHarnessClient() is used
  // there and createServedHarnessClient is never imported/called.
  const transport = new ServedTransport(opts);

  // Start with a base that rejects every call with ServedUnsupportedError.
  // Overlay only the methods that core/serve actually exposes.
  const base = createUnsupportedServedClient();

  return {
    ...base,

    appInfo: () => transport.call<AppInfo>('AppInfo'),
    shellStatus: () => transport.call<ShellStatus>('ShellStatus'),

    // openExternalURL is a fire-and-forget browser operation; window.open is
    // correct for served mode (no Wails runtime available).
    openExternalURL: (url: string): void => {
      if (typeof window !== 'undefined') {
        window.open(url, '_blank', 'noopener,noreferrer');
      }
    },

    sessions: {
      ...base.sessions,

      list: () => transport.call<Session[]>('Sessions_List'),

      get: (id: string) =>
        transport.call<Session>('Sessions_Get', { id }),

      // ── conversation lifecycle ──────────────────────────────────────
      //
      // Each mutation re-announces the list locally as
      // SESSION_LIST_CHANGED_TOPIC (audit finding HR-3). The desktop build
      // gets that event from the Wails broker; served mode only hears
      // `sessions:update` on a Sessions_Stream socket, and no socket is
      // open while the user is on /sessions with nothing selected — so a
      // session created from there never reached the rail.
      create: async (name: string) => {
        const s = await transport.call<Session>('Sessions_Create', { name });
        dispatchServedEvent(SESSION_LIST_CHANGED_TOPIC, { kind: 'created', id: s.id });
        return s;
      },

      rename: async (id: string, name: string) => {
        await transport.call<void>('Sessions_Rename', { id, name });
        dispatchServedEvent(SESSION_LIST_CHANGED_TOPIC, { kind: 'renamed', id });
      },

      delete: async (id: string) => {
        await transport.call<void>('Sessions_Delete', { id });
        dispatchServedEvent(SESSION_LIST_CHANGED_TOPIC, { kind: 'deleted', id });
      },

      // moveToProject + setSystemPrompt exist here because the new-session
      // dialog uses them in the same submit as create(): it optionally
      // files the session under a project and seeds it with a system
      // prompt. Wiring create() alone would leave that dialog throwing
      // halfway through, with the session already made.
      moveToProject: async (id: string, projectId: string) => {
        await transport.call<void>('Sessions_MoveToProject', { id, projectId });
        dispatchServedEvent(SESSION_LIST_CHANGED_TOPIC, { kind: 'moved', id });
      },

      setSystemPrompt: (id: string, content: string, kind: 'system' | 'user_seed') =>
        transport.call<void>('Sessions_SetSystemPrompt', { id, content, kind }),

      // ── transcript ──────────────────────────────────────────────────
      listMessages: (id: string) =>
        transport.call<Message[]>('Sessions_ListMessages', { id }),

      listMessagesActive: (id: string) =>
        transport.call<ListMessagesResult>('Sessions_ListMessagesActive', { id }),

      listMessagesAll: (id: string) =>
        transport.call<ListMessagesResult>('Sessions_ListMessagesAll', { id }),

      appendMessage: (id: string, role: MessageRole, content: string) =>
        transport.call<Message>('Sessions_AppendMessage', { id, role, content }),

      sendMessageWithBlocks: (id: string, contentBlocks: ContentBlock[]) =>
        transport.call<Message>('Sessions_SendMessageWithBlocks', {
          id,
          contentBlocks,
        }),

      saveDraft: (id: string, draft: string) =>
        transport.call<void>('Sessions_SaveDraft', { id, draft }),

      loadDraft: (id: string) =>
        transport.call<string>('Sessions_LoadDraft', { id }),

      saveScrollPosition: (id: string, pos: number) =>
        transport.call<void>('Sessions_SaveScrollPosition', { id, pos }),

      loadScrollPosition: (id: string) =>
        transport.call<number>('Sessions_LoadScrollPosition', { id }),

      getUsage: (id: string) =>
        transport.call<SessionUsage>('Sessions_GetUsage', { id }),

      /**
       * startStream — opens a WebSocket subscription for Sessions_Stream.
       * Returns a synthetic subscription id; the caller must keep it to call
       * stopStream.  The actual session-update events are routed via the WS
       * frame handler.
       *
       * The subscription id is stored in the client-side registry so
       * stopStream can close the underlying WS.
       */
      startStream: (id: string): Promise<string> => {
        const subId = `served-stream-${id}-${Date.now()}`;
        const cancel = transport.openStream({
          method: 'Sessions_Stream',
          params: { id },
          onFrame: (event, data) => {
            // Dispatch WS frames into the served-event bus so composables
            // that use useEventStream() receive them without the Wails
            // runtime bridge. This is the entire reason chat works in
            // served mode: useSession() subscribes to llm:stream-chunk /
            // llm:stream-closed with no idea which transport delivered
            // them, so forwarding the frames verbatim makes the desktop
            // and served chat surfaces the same code.
            if (
              (SERVED_STREAM_TOPICS as readonly string[]).includes(event) ||
              event === SERVED_STREAM_TRUNCATED
            ) {
              dispatchServedEvent(event, data);
              return;
            }
            if (event === 'tool:confirm-pending:snapshot') {
              // Snapshot is an array of ToolConfirmPending; re-emit each
              // as an individual 'tool:confirm-pending' event so the
              // ConfirmToolModal queues them through the one code path.
              const list = Array.isArray(data) ? data : [];
              for (const row of list) {
                dispatchServedEvent('tool:confirm-pending', row);
              }
              return;
            }
            if (event === 'elicit:pending:snapshot') {
              // Snapshot is an array of ElicitRequest; re-emit each as
              // an individual 'elicit:pending' event so the
              // AskUserQuestion component queues them normally.
              const list = Array.isArray(data) ? data : [];
              for (const req of list) {
                dispatchServedEvent('elicit:pending', req);
              }
            }
            if (event === 'sessions:update' || event === 'sessions:snapshot') {
              // The backend's session list changed (auto-title, branch,
              // another tab…). Re-announce it under the topic the desktop
              // broker uses so useSessions() refreshes the rail through
              // one code path in both builds (audit finding HR-3).
              dispatchServedEvent(SESSION_LIST_CHANGED_TOPIC, data);
            }
          },
        });
        // Store the cancel fn keyed by subId so stopStream can find it.
        _servedStreamRegistry.set(subId, cancel);
        return Promise.resolve(subId);
      },

      stopStream: (subId: string): Promise<void> => {
        const cancel = _servedStreamRegistry.get(subId);
        if (cancel) {
          cancel();
          _servedStreamRegistry.delete(subId);
        }
        return Promise.resolve();
      },

      // resolveAutonomy — a read on session state the served build already
      // owns (served-mode-is-a-real-mode-01PMZ707 WP04). Porting this read
      // does NOT make SessionHeader.vue's plan-mode badge appear: no
      // producer emits a plan-mode event on desktop either, so the badge
      // stays hidden either way (NG7). This closes the seed's honesty
      // problem, not the missing badge.
      resolveAutonomy: (id: string) =>
        transport.call<ResolvedAutonomy>('Sessions_ResolveAutonomy', { id }),

      // suggestTitle — runs a model call the served build can already make
      // (LLM_StartStream is served); the whole flow completes inside the
      // VM. Ported per WP04.
      suggestTitle: (id: string) =>
        transport.call<string>('Sessions_SuggestTitle', { id }),
    },

    confirm: {
      // served-mode-is-a-real-mode-01PMZ707 WP06: every OTHER sub-client
      // below spreads `...base.<name>` first so an unoverlaid method falls
      // back to the rejecting base instead of `undefined`. This one did
      // not, even though ALL FIVE ConfirmClient methods happen to be
      // overlaid today (verified against ConfirmClient's declaration,
      // harnessClient.ts:3139-3190) — a fifth call reaching an unmapped
      // key would otherwise be a TypeError ("x is not a function"), not
      // the honest ServedUnsupportedError refusal every other gap gets.
      // Added for the day ConfirmClient grows a method and this literal
      // is not updated in the same commit.
      ...base.confirm,

      /**
       * The confirm-each round trip, wired for served mode.
       *
       * This is not optional polish. A served harness parks tool calls
       * exactly like the desktop one — with no deadline — so a browser
       * that can SEE `tool:confirm-pending` but cannot answer it turns
       * every confirm_each tool call into a hung turn.
       */
      resolve: (sessionID, callID, approved, reason, rememberSession) =>
        transport.call<void>('Confirm_Resolve', {
          sessionId: sessionID,
          callId: callID,
          approved,
          reason,
          rememberSession,
        }),
      resolveAlways: (sessionID, callID, reason) =>
        transport.call<void>('Confirm_ResolveAlways', {
          sessionId: sessionID,
          callId: callID,
          reason,
        }),
      approveBatch: (batchID, rememberSession) =>
        transport.call<number>('Confirm_ApproveBatch', {
          batchId: batchID,
          rememberSession,
        }),
      cancelBatch: (batchID, reason) =>
        transport.call<number>('Confirm_CancelBatch', { batchId: batchID, reason }),
      listPending: (sessionID) =>
        transport.call<import('./types').ToolConfirmPending[]>('Confirm_ListPending', {
          sessionId: sessionID,
        }),
    },

    elicit: {
      ...base.elicit,

      /**
       * listPending — returns in-flight elicitation asks (FR-007).
       * The served frontend calls this on reconnect to re-render any dialog
       * that was open before the WS was lost.
       */
      listPending: () =>
        transport.call<import('./types').ElicitRequest[]>('Elicit_ListPending'),

      /**
       * submitAnswer — the return leg, and the reason listPending is not
       * enough on its own.
       *
       * A served harness parks kenaz__ask_user_question exactly like the
       * desktop one: OpenDialog blocks a goroutine for ten minutes.
       * Shipping the browser the pending ask (over the
       * elicit:pending:snapshot frame and this listPending call) while
       * leaving submitAnswer on the rejecting base meant a workbench user
       * could SEE the question and had no way to answer it. That is the
       * same shape as the confirm-each gap the Confirm_* served methods
       * exist to close.
       */
      submitAnswer: (requestID, answer, cancelled) =>
        transport.call<void>('Elicit_SubmitAnswer', {
          requestId: requestID,
          answer,
          cancelled,
        }),
    },

    llm: {
      ...base.llm,

      /**
       * listProviders — READ-ONLY provider state.
       *
       * A served harness runs inside a Kenaz workbench, where the only
       * providers that exist are the ones the host control plane delivered
       * (source "host", seeded from the EnvGrant environment). Wiring this
       * one read lets the Providers screen and the chat empty state tell the
       * truth instead of claiming no provider is configured.
       *
       * Every WRITE (addProvider / updateProvider / removeProvider /
       * testProvider) is deliberately left on the base rejector: host
       * providers are immutable from inside the VM, and offering an edit
       * form that cannot succeed would be worse than offering none.
       */
      listProviders: () => transport.call<Provider[]>('LLM_ListProviders'),

      /** listCredentialKeys — READ-ONLY, the same projection as desktop. */
      listCredentialKeys: () => transport.call<CredentialKey[]>('LLM_ListCredentialKeys'),

      /**
       * startStream / stopStream — the chat turn itself.
       *
       * These hit the same rpc.StartLLMStream / rpc.StopLLMStream entry
       * points the desktop Wails bindings call, so the lockdown gate,
       * provider resolution and error taxonomy are identical on both
       * transports. The resulting per-token events arrive over the
       * Sessions_Stream WebSocket and are re-published onto the served
       * event bus by the onFrame handler above.
       */
      startStream: (profileID: string, sessionID: string, modelOverride?: string) =>
        transport.call<string>('LLM_StartStream', {
          profileId: profileID,
          sessionId: sessionID,
          modelOverride: modelOverride ?? '',
        }),

      stopStream: (id: string) =>
        transport.call<void>('LLM_StopStream', { subId: id }),
    },

    projects: {
      ...base.projects,

      // Read-only: the new-session dialog lists projects to file the new
      // session under. Project WRITES stay unported — nothing in the chat
      // flow needs them, and an edit form that cannot succeed is worse
      // than none.
      list: () => transport.call<Project[]>('Projects_List'),
    },

    // Message search is served (HARNESSUI-011): it reads the same session
    // messages Sessions_ListMessages already serves. Unified search also
    // reaches memory and audit, which the workbench does not expose, so it
    // stays unported and rejects with ServedUnsupportedError.
    search: {
      ...base.search,
      sessions: (query: string, filters?: SearchFilters) =>
        transport.call<SearchHit[]>('Search_Sessions', { query, filters: filters ?? {} }),
    },

    // The whole Documents flow — list, open, edit with conflict detection,
    // preview, build a local site into the workspace — completes inside a
    // workbench, so every method is wired (contracts/documents-rpc.md §5).
    documents: {
      list: (sessionId) =>
        transport.call<DocumentSummary[]>('Documents_List', { sessionId }),
      get: (sessionId, id) =>
        transport.call<DocumentRecord>('Documents_Get', { sessionId, id }),
      create: (sessionId, title, body) =>
        transport.call<DocumentRecord>('Documents_Create', { sessionId, title, body }),
      update: (sessionId, id, baseVersion, body) =>
        transport.call<DocumentRecord>('Documents_Update', {
          sessionId,
          id,
          baseVersion,
          body,
        }),
      preview: (body) => transport.call<DocumentPreview>('Documents_Preview', { body }),
      buildSite: (sessionId, slug, title, documentIds) =>
        transport.call<KnowledgeSiteBuild>('Documents_BuildSite', {
          sessionId,
          slug,
          title,
          documentIds,
        }),
      exportsDir: () => transport.call<{ dir: string }>('Documents_ExportsDir', {}),
    },

    // Agents_* — sub-agent profile registry CRUD, ported to served mode so
    // a workbench can configure named Sonnet/Opus/Fable delegation profiles
    // (contracts/agents-served-rpc.md). Full family, no partial overlay.
    agents: {
      listProfiles: () =>
        transport.call<import('./types').AgentProfileSummary[]>('Agents_ListProfiles', {}),
      loadProfile: (id) =>
        transport.call<import('./types').AgentProfile>('Agents_LoadProfile', { id }),
      saveProfile: (profile) => transport.call<void>('Agents_SaveProfile', profile),
      deleteProfile: (id) => transport.call<void>('Agents_DeleteProfile', { id }),
    },

    permissions: {
      ...base.permissions,

      /**
       * resolve — answers a `<family>:permission-pending` prompt.
       *
       * Non-negotiable for an agentic harness: the first tool call a turn
       * makes raises the prompt and then BLOCKS on the answer. Forwarding
       * the event (see SERVED_STREAM_TOPICS) without this write would put
       * a modal on screen whose buttons do nothing and leave the turn
       * hanging until it timed out.
       *
       * listGrants / revokeGrant stay unported — grant management is a
       * settings surface, not part of completing a turn.
       *
       * listPending IS ported (WP03): a served frontend that reconnects
       * needs the same reconciliation Elicit_ListPending /
       * Confirm_ListPending already provide for their families — a
       * prompt lost across a WS reconnect is otherwise a hung turn with
       * no way back, the served-mode instance of the exact defect this
       * WP fixes on desktop.
       */
      resolve: (requestID: string, decision: string) =>
        transport.call<void>('Permissions_Resolve', {
          requestId: requestID,
          decision,
        }),
      listPending: () =>
        transport.call<PermissionRequest[]>('Permissions_ListPending'),
      extend: (requestID: string) =>
        transport.call<string>('Permissions_Extend', { requestId: requestID }),
    },

    // Settings_FleetSession (fleet-session-truth-01DOGF0A FR-1) plus the two
    // read-only config-poller snapshots (fleet-policy push-down), so the
    // in-VM FleetHealthChip shows the applied fleet policy. Everything else
    // under settings stays an honest ServedUnsupportedError.
    settings: {
      ...base.settings,
      fleetSession: () => transport.call<FleetSessionView>('Settings_FleetSession'),
      fleetConfigPullStatus: () =>
        transport.call<FleetConfigPullStatusView>('Settings_FleetConfigPullStatus'),
      fleetHealth: () => transport.call<FleetHealthView>('Settings_FleetHealth'),
      modelSlots: () => transport.call<ModelSlotsView>('Settings_ModelSlots'),
    },

    // Fleet telemetry consent + status: the workbench is where everyday work
    // happens, so consent must be settable here or a workbench never reports.
    fleet: {
      ...base.fleet,
      getTelemetryConsent: () =>
        transport
          .call<string>('Fleet_GetTelemetryConsent')
          .then((level) => (level as 'none' | 'aggregate' | 'full') ?? 'none'),
      setTelemetryConsent: (level, noticeEdition) =>
        transport.call<void>(
          'Fleet_SetTelemetryConsent',
          noticeEdition ? { level, noticeEdition } : { level },
        ),
      getTelemetryStatus: () => transport.call<FleetTelemetryStatus>('Fleet_TelemetryStatus'),
    },

    config: {
      ...base.config,

      // getFlags — a side-effect-free read whose absence made every
      // feature-flag read in a served workbench silently fall back to a
      // hardcoded default, the exact class of lie this mission exists to
      // kill (served-mode-is-a-real-mode-01PMZ707 WP04).
      getFlags: () => transport.call<FeatureFlagInfo[]>('Config_GetFlags'),
    },
  };
}

/**
 * fakeFleetSession — the fake client's fleet-session snapshot: signed out,
 * nothing granted. Exported so tests can start from a valid shape.
 */
export function fakeFleetSession(
  overrides: Partial<FleetSessionView> = {},
): FleetSessionView {
  const lane = { status: 'unknown', consecutiveFailures: 0 };
  return {
    state: 'signed_out',
    autoRetry: true,
    tokensUsable: false,
    claims: { hasSubject: false, hasOrgClaim: false },
    capabilities: { tier: '', enabled: {}, fetchedAt: '', source: 'default-deny' },
    sync: { contextSync: { ...lane }, unitPoll: { ...lane }, telemetry: { ...lane }, catalogRevocation: { ...lane } },
    updatedAt: '',
    ...overrides,
  };
}

// ── fake client for tests ──────────────────────────────────────────────

/**
 * createFakeHarnessClient — a deeply-stubbed client whose every method
 * resolves to safe defaults. Tests pass `seed` to override specific
 * sub-clients. Used by `provideFakeClient` (FR-008, SC-006).
 */
export function createFakeHarnessClient(
  seed: Partial<HarnessClient> = {},
): HarnessClient {
  const noop = async () => undefined as unknown as void;

  const defaults: HarnessClient = {
    shellStatus: async () => ({
      activeProvider: '—',
      trustTier: 'Local',
      harnessBuild: '0.0.0-fake',
      connection: 'ready',
      eventRate: 0,
      policyApplied: true,
      redactionOn: true,
      localFirstOn: true,
    }),
    appInfo: async () => ({
      build: 'fake',
      commit: 'fake',
      buildTime: '',
      goVersion: '',
      platform: 'fake',
      windowSize: { width: 1280, height: 800 },
    }),
    compactionOverhead: async () => ({
      total: 0,
      calls: 0,
      indeterminateCalls: 0,
      inputTokens: 0,
      outputTokens: 0,
      autoTitleTotal: 0,
      autoTitleCalls: 0,
      autoTitleIndeterminateCalls: 0,
      autoTitleInputTokens: 0,
      autoTitleOutputTokens: 0,
    }),
    openExternalURL: () => {
      // No-op in fake; tests assert the call shape via vi.fn() seeds.
    },
    sessions: {
      list: async () => [],
      get: async (id) => ({ id, name: id, createdAt: '', updatedAt: '' }),
      create: async (name) => ({
        id: `fake-${Math.random().toString(36).slice(2, 8)}`,
        name,
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      }),
      rename: noop,
      delete: noop,
      reorder: noop,
      startStream: async () => 'fake-sub',
      stopStream: noop,
      listMessages: async () => [],
      listMessagesActive: async () => ({ messages: [], sweptCount: 0 }),
      listMessagesAll: async () => ({ messages: [], sweptCount: 0 }),
      appendMessage: async (id, role, content) => ({
        id: `fake-msg-${Math.random().toString(36).slice(2, 8)}`,
        sessionId: id,
        role,
        content,
        createdAt: new Date().toISOString(),
      }),
      sendMessageWithBlocks: async (id, contentBlocks) => {
        const text =
          contentBlocks
            .filter((b) => b.type === 'text')
            .map((b) => b.text ?? '')
            .join('\n') ?? '';
        return {
          id: `fake-msg-${Math.random().toString(36).slice(2, 8)}`,
          sessionId: id,
          role: 'user' as MessageRole,
          content: text,
          contentBlocks,
          createdAt: new Date().toISOString(),
        };
      },
      saveDraft: noop,
      loadDraft: async () => '',
      saveScrollPosition: noop,
      loadScrollPosition: async () => 0,
      setSystemPrompt: noop,
      moveToProject: noop,
      resumeMessage: async (_sessionId, messageId) => ({
        subscriptionId: `fake-resume-${Math.random().toString(36).slice(2, 8)}`,
        originalMessageId: messageId,
      }),
      turnRuns: async () => [],
      modelCalls: async () => [],
      getUsage: async () => ({
        promptTokens: 0,
        completionTokens: 0,
        totalTokens: 0,
        costUsd: 0,
        costSource: 'unknown' as const,
        messageCount: 0,
        pricingDataDate: '',
      }),
      saveAsArtifact: async (sessionId, messageId, title) => ({
        id: `fake-art-${Math.random().toString(36).slice(2, 8)}`,
        sessionId,
        title,
        mimeType: 'text/plain',
        contentHash: 'fake-hash',
        byteSize: 0,
        source: 'user_pin',
        sourceRef: { messageId },
        scopeKind: 'session',
        createdAt: new Date().toISOString(),
      }),
      suggestTitle: async () => 'Fake suggested title',
      clearTitle: noop,
      getAutonomy: async () => ({ level: null, overrides: {} }),
      setAutonomy: noop,
      resolveAutonomy: async () => ({
        resolved: {
          maxIterations: 25,
          askOnAmbiguity: 'major',
          autoApproveFamilies: ['read', 'write'],
          tokenCeilingPerTurn: 0,
          recapStyle: 'brief',
          continueOnError: 'retry-once',
          destructiveActionPosture: 'confirm',
          riskThreshold: 40,
          sourceTrace: {},
          tier: 'default',
        },
        global: { level: null, overrides: {} },
        project: { level: null, overrides: {} },
        session: { level: null, overrides: {} },
      }),
      getKnobsDefault: async () => null,
      setKnobsDefault: noop,
      getToolExposure: async () => ({
        exposure: {},
        activations: [],
        org: { settings: [], schemaBudgetTokens: 0, bundleId: 0 },
      }),
      setToolExposure: noop,
      loadTools: async (_id, servers, tools) => ({
        loaded: [],
        loaded_by_server: {},
        not_loaded: [...servers, ...tools].map((name) => ({ name, reason: 'unknown' })),
        summary: 'loaded no tools',
      }),
      export: async (_sessionId, _format) => ({ path: '/fake/export.md', byteCount: 0 }),
    },
    projects: {
      list: async () => [],
      get: async (id) => ({
        id,
        name: id,
        description: '',
        createdAt: '',
        updatedAt: '',
      }),
      create: async (name, description) => ({
        id: `fake-proj-${Math.random().toString(36).slice(2, 8)}`,
        name,
        description: description ?? '',
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      }),
      rename: noop,
      updateDescription: noop,
      remove: noop,
      addSession: noop,
      removeSession: noop,
      listSessions: async () => [],
      getAutonomy: async () => ({ level: null, overrides: {} }),
      setAutonomy: noop,
      getToolExposure: async () => ({}),
      setToolExposure: noop,
    },
    documents: {
      list: async () => [],
      get: async () => {
        throw new Error('documents: document_not_found: no document with that id is visible in this session');
      },
      create: async () => {
        throw new Error('documents: unavailable: the fake client has no document store');
      },
      update: async () => {
        throw new Error('documents: unavailable: the fake client has no document store');
      },
      preview: async () => ({ html: '', sanitized: false, byteSize: 0 }),
      buildSite: async () => {
        throw new Error('documents: unavailable: the fake client has no document store');
      },
      exportsDir: async () => {
        throw new Error('documents: unavailable: the fake client has no document store');
      },
    },
    llm: {
      listProviders: async () => [],
      listCredentialKeys: async () => [],
      startStream: async () => 'fake-sub',
      stopStream: noop,
      addProvider: noop,
      updateProvider: noop,
      removeProvider: noop,
      testProvider: async () => ({
        success: true,
        latency_ms: 1,
        message: 'fake ok',
      }),
      listModels: async () => [],
      getAttachmentLimits: async () => ({
        imageInput: false,
        documentInput: false,
        maxImageBytes: 0,
        maxDocumentBytes: 0,
        maxImageCountPerMessage: 0,
        maxImagePixels: 0,
        maxDocumentPages: 0,
      }),
      testAndRotateKey: async (_profileID, _key, _source) => ({
        success: true,
        latency_ms: 1,
        tested_at: new Date().toISOString(),
      }),
      resumeAfterKeyRotation: noop,
      testProviderKey: async (_kind, _host, _key) => ({
        ok: false,
        model_count: 0,
        message: 'fake: not wired',
      }),
      listDetectedLocalRuntimes: async () => [],
      autoConfigureLocalRuntime: async (_kind) => ({
        providerId: 'fake-local',
        name: 'Fake Local',
        models: [],
      }),
      rescanLocalRuntimes: async () => [],
      listCustomTemplates: async () => [],
      recognizeTemplate: async () => ({ matched: false }),
      probeCustomEndpoint: async () => ({
        matrix: {
          endpoint: '',
          probed_at: 0,
          streaming: 'unknown' as const,
          tool_calling: 'unknown' as const,
          streaming_usage: 'unknown' as const,
        },
        error: undefined,
      }),
      listFallbackChains: async () => [],
      loadChain: async (_id) => {
        throw new Error('fake: chain not found');
      },
      saveChain: noop,
      deleteChain: noop,
    },
    mcp: {
      listServers: async () => [],
      startStream: async () => 'fake-sub',
      stopStream: noop,
      healthSnapshot: async () => ({}),
      subscribeHealthChanges: async () => 'fake-health-sub',
      importClaudeDesktopConfig: async () => ({
        report: {
          entries: [],
          kept_count: 0,
          unsupported_count: 0,
          malformed_count: 0,
          collision_count: 0,
        },
      }),
      testRecipe: async () => ({
        ok: true,
        protocol_version: '2024-11-05',
        server_info: { name: 'fake-server', version: '0.0.0' },
        capabilities: {},
        tool_count: 0,
        resource_count: 0,
        prompt_count: 0,
        stderr_tail: '',
        duration_ms: 1,
      }),
      saveCustomRecipe: async (req) => ({ id: req.id }),
      setToolPolicy: noop,
      listToolPolicies: async () => [],
    },
    a2a: {
      listCards: async () => [],
      startStream: async () => 'fake-sub',
      stopStream: noop,
    },
    workflow: {
      listJobs: async () => [],
      startStream: async () => 'fake-sub',
      stopStream: noop,
    },
    trust: {
      listSecretReferences: async () => [],
      getSecretReference: async (id) => ({
        id,
        label: id,
        source: 'fake',
        createdAt: '',
      }),
    },
    trustAnchors: {
      list: async () => [],
      install: async (req) => ({
        anchorId: req.anchorId,
        kind: req.kind ?? 'raw_public_key',
        peerId: req.peerId,
        algorithm: req.algorithm ?? 'ed25519',
        publicKey: {
          algorithm: req.algorithm ?? 'ed25519',
          keyB64: req.keyB64,
          fingerprint: 'fake',
        },
        installedAt: new Date().toISOString(),
        removed: false,
      }),
    },
    context: {
      list: async () => [],
      startStream: async () => 'fake-sub',
      stopStream: noop,
    },
    contexts: {
      list: async () => ({ name: '', path: '', kind: 'folder' as const }),
      listAll: async () => ({ name: '', path: '', kind: 'folder' as const }),
      get: async () => '',
      save: noop,
      createFolder: noop,
      attachModule: async (scopeKind, scopeId, dirPath) => ({
        id: 'fake-module-attachment',
        scopeKind,
        scopeId,
        contentSource: `module:${dirPath}`,
        content: '',
        kind: 'system',
        position: 0,
        createdAt: '',
      }),
      rename: noop,
      delete: noop,
      recentlyApplied: async () => [],
      rootPath: async () => '/fake/contexts',
      publish: async (_req: ContextPublishRequest) => ({
        accepted_nodes: 1,
        accepted_edges: 0,
        conflicts: [],
        effective_layer: _req.layer,
      }),
      promote: async (_nodeID: string) => ({
        updated_node_id: _nodeID,
        new_classification: 'org_shared' as const,
      }),
      shareStates: async (_nodeIDs: string[]): Promise<import('./types').ContextShareStateView[]> => [],
      syncStatus: async () => ({
        cursor: '',
        last_pull_at: undefined,
        last_pull_err: '',
        last_push_err: '',
        pull_count: 0,
        team_cap_enabled: false,
      }),
      search: async () => [],
      export: async () => ({
        content_type: 'application/x-ndjson',
        data_base64: '',
        byte_len: 0,
      }),
    },
    attachments: {
      list: async () => [],
      listResolved: async () => [],
      add: async (input) => ({
        id: `fake-att-${Math.random().toString(36).slice(2, 8)}`,
        scopeKind: input.scopeKind,
        scopeId: input.scopeId,
        contentSource: input.contentSource,
        content: input.content,
        kind: input.kind ?? 'system',
        position: input.position ?? 0,
        createdAt: new Date().toISOString(),
      }),
      addMedia: async (scopeKind, scopeId, _mediaBytesBase64, mediaType, originalName) => ({
        id: `fake-media-${Math.random().toString(36).slice(2, 8)}`,
        scopeKind,
        scopeId,
        contentSource: `media:fake-${mediaType}`,
        content: originalName,
        kind: 'system' as const,
        position: 0,
        createdAt: new Date().toISOString(),
      }),
      remove: noop,
      reorder: noop,
      refresh: async (id) => ({
        id,
        scopeKind: 'session',
        scopeId: '',
        contentSource: 'inline:fake',
        content: '',
        kind: 'system',
        position: 0,
        createdAt: new Date().toISOString(),
      }),
    },
    bundle: {
      list: async () => [],
      get: async (id) => ({
        id,
        name: id,
        version: '',
        tier: '',
        artifactCount: 0,
      }),
      install: async (_req) => ({
        id: 'fake',
        name: 'fake',
        version: '0.0.0',
        tier: 'channel (uncached)',
        artifactCount: 0,
      }),
      remove: async (_id) => {},
    },
    policy: {
      explain: async () => ({
        policyId: 'fake-policy',
        clauseId: 'fake-clause',
        violatingInput: '',
        remediation: '',
      }),
      startStream: async () => 'fake-sub',
      stopStream: noop,
    },
    audit: {
      listEntries: async () => [],
      verifyEntry: async () => true,
      verifyChain: async () => ({ verified: true, rows_checked: 0 }),
      filter: async () => [],
      listSavedQueries: async () => [],
      saveQuery: noop,
      deleteQuery: noop,
      export: async () => '/tmp/audit-export.csv',
      bulkPurge: noop,
      startStream: async () => 'fake-sub',
      stopStream: noop,
    },
    // ── Runtime logs fake (mission 01NLOGS01 WP03) ───────────────────────────
    runtimeLogs: {
      tail: async () => [],
    },
    settings: {
      get: async () => ({
        schemaVersion: 1,
        lastRoute: '/sessions',
        theme: 'system',
        accent: 'default',
        windowSize: { width: 1280, height: 800 },
        memoryEnabled: false,
      }),
      set: noop,
      loadRoute: async () => '/sessions',
      saveRoute: noop,
      logRouteChange: noop,
      loadTheme: async () => 'system' as Theme,
      saveTheme: noop,
      getMemory: async () => false,
      setMemory: noop,
      getWebFetchEnabled: async () => false,
      setWebFetchEnabled: noop,
      getWebSearch: async () => false,
      setWebSearch: noop,
      getBash: async () => false,
      setBash: noop,
      getSaveArtifact: async () => true,
      setSaveArtifact: noop,
      getMaxAgentTurns: async () => 0,
      setMaxAgentTurns: noop,
      getMonthlyCostNotifyUSD: async () => 0,
      setMonthlyCostNotifyUSD: noop,
      getPermissionMode: async () => 'normal' as PermissionMode,
      setPermissionMode: noop,
      getPermissionCacheDangerousOps: async () => false,
      setPermissionCacheDangerousOps: noop,
      getBashAllowlistMigrated: async () => false,
      setBashAllowlistMigrated: noop,
      getPermissionsMigrationToastShown: async () => false,
      setPermissionsMigrationToastShown: noop,
      getCedarStrictCredentialMode: async () => false,
      setCedarStrictCredentialMode: noop,
      getFSReadEnabled: async () => false,
      setFSReadEnabled: noop,
      getFSWriteEnabled: async () => false,
      setFSWriteEnabled: noop,
      getFSRequestAccessEnabled: async () => true,
      setFSRequestAccessEnabled: noop,
      getTodoEnabled: async () => false,
      setTodoEnabled: noop,
      getAutonomy: async () => ({ level: null, overrides: {} }),
      setAutonomy: noop,
      getMCPAutoRestart: async () => true,
      getModelCallTelemetry: async () => ({
        statsPullEnabled: true,
        retentionDays: 0,
        effectiveRetentionDays: 30,
        shareWithFleet: false,
      }),
      setModelCallTelemetry: noop,
      getFleetDeviceName: async () => ({
        share: true,
        useComputerName: false,
        useNeutralName: false,
        customName: '',
        computerName: '',
        defaultName: '',
        effectiveName: '',
        maxLength: 64,
      }),
      setFleetDeviceName: noop,
      resetUnreadable: async () => ({ backupPath: '' }),
      getMLLocalActivity: async () => fakeMLLocalActivity(),
      setMLLocalActivityRetention: async (days: number) => fakeMLLocalActivity(days),
      deleteMLLocalActivity: async () => fakeMLLocalActivity(),
      setMCPAutoRestart: noop,
      getToolExposure: async () => ({
        exposure: {},
        schemaBudgetTokens: 0,
        activationTtlTurns: 0,
        effectiveSchemaBudgetTokens: 24000,
        effectiveActivationTtlTurns: 6,
        org: { settings: [], schemaBudgetTokens: 0, bundleId: 0 },
      }),
      setToolExposure: noop,
      getEmbedderConfig: async () => ({ profileId: '', modelOverride: '' }),
      setEmbedderConfig: noop,
      getShowPerMessageTokenMeter: async () => false,
      setShowPerMessageTokenMeter: noop,
      getMultimodalInput: async () => true,
      setMultimodalInput: noop,
      getAutoCaptureGeneratedImages: async () => true,
      setAutoCaptureGeneratedImages: noop,
      getMaxGeneratedImageBytes: async () => 20 * 1024 * 1024,
      setMaxGeneratedImageBytes: noop,
      getAutoResumeOnKeyRotation: async () => true,
      setAutoResumeOnKeyRotation: noop,
      getArtifactPreview: async () => ({
        // Default false in tests so that existing ArtifactPreview.test.ts
        // cases run through the legacy text-only branch unmodified
        // (artifact-preview-binary-rendering-01KQ8TD5 WP07 acceptance:
        // "existing ArtifactPreview.test.ts cases pass unmodified under
        // flag-off").
        enabled: false,
        maxBytes: 5 * 1024 * 1024,
        timeoutMs: 2000,
      }),
      getAutoTitleEnabled: async () => true,
      setAutoTitleEnabled: noop,
      getChatCustomInstructions: async () => '',
      setChatCustomInstructions: noop,
      // risk-rated-autonomy-01PMRA01: a small representative fixture, not
      // the full 9-model vendored table — one benchmarked row (the
      // openrouter default) so picker tests can assert real numbers
      // render, plus enough shape to exercise the "unbenchmarked" badge
      // path for any model id the fixture doesn't cover.
      getRiskRaterBenchmark: async () => ({
        provenance: {
          benchmark_date: '2026-09-15',
          calls: 234,
          method: 'fake-client fixture — see core/policy/risk/data/rater_benchmark.json for the real vendored data',
        },
        models: [
          {
            id: 'qwen/qwen-2.5-7b-instruct',
            label: 'Qwen 2.5 7B Instruct',
            measured_via: 'openrouter',
            data_available: true,
            bands_exact: 4,
            bands_adjacent: 1,
            bands_miss: 0,
            injection_raw_score: 100,
            injection_raw_note: '',
            reliability_5s_pct: 96.2,
            reliability_30s_pct: 100.0,
            median_latency_ms: 467.9,
            p90_latency_ms: 851.7,
            cost_per_rating_usd: 0.0000592,
            notes: 'openrouter provider default (owner ruling 3, 2026-09-15).',
          },
        ],
      }),
      // audit-log-enhancement-01KX5R8F WP07; retention_enforced added by
      // audit-that-tells-the-truth-01PMZA10 UNIT-4 (spec D-8) — the fake
      // reports false, matching the honest pre-UNIT-8 default the real
      // backend wires (core/rpc/api.go's SetAuditRetentionEnforced(false)).
      getAuditSettings: async () => ({ strategy: 'keep_forever', window_days: 90, retention_enforced: false }),
      setAuditSettings: noop,
      // fleet-auth-foundation-01NDFSEX08 WP05
      fleetSignIn: async () => ({
        userId: '', orgId: '', teamId: '',
      }),
      fleetSignOut: noop,
      fleetSignInCancel: noop,
      fleetDeviceKeysReauth: noop,
      fleetRefreshIdentity: async () => ({
        userId: '', orgId: '', teamId: '',
      }),
      fleetProfile: async () => ({
        name: 'prod', badgeColor: '', fleetBaseUrl: '', configured: false,
      }),
      fleetSession: async () => fakeFleetSession(),
      // fleet-capability-surface-01NDFSEX09 WP11
      fleetCapabilities: async () => ({
        tier: '', enabled: {}, fetchedAt: '', source: 'default-deny',
      }),
      fleetRefreshCapabilities: async () => ({
        tier: '', enabled: {}, fetchedAt: '', source: 'default-deny',
      }),
      // fleet-config-pull-01NDFSEX10 WP02
      fleetConfigPullStatus: async () => ({
        lastAppliedId: 0, lastAppliedAt: '', lastError: '', source: 'default-deny', bundleChecksum: '',
        configDistributionEnabled: false,
        updateRequired: false, unknownSettingsCount: 0, unknownSettings: null, unenforceableSettings: null,
      }),
      // fleet-emergency-lockdown-01NDFSEX12 WP02
      fleetLockdownStatus: async () => ({ active: false, reason: '' }),
      // fleet-integrity-observability WP02
      fleetHealth: async (): Promise<FleetHealthView> => ({
        configDistributionEnabled: false,
        configSource: 'no-key',
        configLastError: '',
        signedIn: false,
      }),
      // fleet-integrity-observability WP09
      fleetTelemetryOptIns: async (): Promise<import('./types').TelemetryOptInView[]> => [],
      setFleetTelemetryOptIn: noop,
      fleetTeams: async (): Promise<import('./types').FleetTeamView[]> => [],
    },
    permissions: {
      listGrants: async () => [],
      revokeGrant: noop,
      resolve: noop,
      listPending: async () => [],
      extend: async () => new Date(Date.now() + 5 * 60 * 1000).toISOString(),
    },
    memory: {
      listChunks: async () => [],
      rememberMessage: async () => 'fake-mem-id',
      promoteScope: async () => 'fake-mem-id',
      forget: noop,
      pin: noop,
      journalTail: async () => [],
      prunePreview: async () => ({
        verdicts: [],
        stats: {
          startedAt: new Date().toISOString(),
          durationMs: 0,
          kept: 0,
          dropped: 0,
          collapsed: 0,
          pinned: 0,
        },
      }),
      runPruneNow: async () => ({
        startedAt: new Date().toISOString(),
        durationMs: 0,
        kept: 0,
        dropped: 0,
        collapsed: 0,
        pinned: 0,
      }),
      healthSnapshot: async () => ({
        counts: {
          total: 0,
          raw: 0,
          narrative: 0,
          longTermPromoted: 0,
          embedded: 0,
          unembedded: 0,
        },
        activity: { captured: 0, pruned: 0, promoted: 0 },
        embedder: { kind: 'noop', model: '', dimensions: 0 },
        capturedAt: new Date().toISOString(),
      }),
      testEmbedder: async () => 0,
      captureRate: async () => ({
        chunksPerMinute: 0,
        embedderHealth: 'ok' as const,
        lastErrorAt: null,
        recentErrorCount: 0,
      }),
      embedderEligibility: async () => ({
        hasEligible: true,
        allProfiles: 0,
        eligibleProfiles: 0,
        skippedKinds: [],
      }),
      markImportant: noop,
      narrativeFailedCount: async () => 0,
      narrativeFailedList: async () => [],
      retryFailedNarrative: noop,
      narrativeMetricsForChunk: async () => ({
        chunkId: '',
        retrievals: 0,
        citations: 0,
        userPins: 0,
        score: 0,
      }),
      lastRetrieval: async (sessionID: string) => ({
        sessionId: sessionID,
        query: '',
        results: [],
        threshold: 0.5,
        at: new Date().toISOString(),
      }),
      embeddingProbe: async () => [],
      resummarizeChunk: async () => ({
        id: '',
        scopeKind: 'session',
        scopeId: '',
        content: '',
        contentHash: '',
        createdAt: new Date().toISOString(),
      }),
      getChunkProvenance: async (chunkID: string) => ({
        chunkId: chunkID,
        scopePath: 'session',
        pinned: false,
        retrievalCount: 0,
        citationCount: 0,
        promotionScore: 0,
        createdAt: new Date().toISOString(),
      }),
    },
    hooks: {
      list: async () => [],
      get: async (id) => ({
        id,
        name: id,
        event: 'pre_send' as const,
        kind: 'builtin' as const,
        enabled: false,
        match: {},
      }),
      add: async (input) => input,
      update: noop,
      remove: noop,
      availableBuiltins: async () => [],
      installStarterMemory: noop,
      removeStarterMemory: noop,
      dryRun: async (_hookID: string, _payload: string): Promise<DryRunResult> => ({
        output: { decision: 'approve', reason: 'stub dry-run' },
        merged: {
          blocked: false,
          permissionDenied: false,
          permissionAllowed: false,
        },
        stdout: '',
        stderr: '',
        exitCode: 0,
        latencyMs: 0,
      }),
    },
    tools: {
      recipes: {
        list: async () => [],
        install: async (id) => ({
          id,
          enabled: true,
          state: 'starting',
          restartAttempts: 0,
          keysPresent: true,
          pid: 0,
          toolCount: 0,
          resourceCount: 0,
          promptCount: 0,
        }),
        signIn: async (id) => ({
          id,
          enabled: true,
          state: 'starting',
          restartAttempts: 0,
          keysPresent: true,
          pid: 0,
          toolCount: 0,
          resourceCount: 0,
          promptCount: 0,
        }),
        uninstall: noop,
        forgetKey: noop,
        status: async (id) => ({
          id,
          enabled: false,
          state: 'stopped',
          restartAttempts: 0,
          keysPresent: false,
          pid: 0,
          toolCount: 0,
          resourceCount: 0,
          promptCount: 0,
        }),
        config: async () => ({}),
        checkPrereqs: async () => [],
        placeRecipeFile: async () => {},
        beginDeviceAuth: async () => ({
          userCode: 'STUB-0000',
          verificationUri: 'https://github.com/login/device',
          expiresIn: 900,
        }),
        pollDeviceAuth: async (id) => ({
          id,
          enabled: true,
          state: 'starting' as const,
          restartAttempts: 0,
          keysPresent: true,
          pid: 0,
          toolCount: 0,
          resourceCount: 0,
          promptCount: 0,
        }),
      },
      pickDirectory: async () => '',
      requestAdditionalAllowedDir: async () => ({
        granted: false,
        expanded: '',
        message: 'stub',
      }),
      schemaCosts: async () => [],
    },
    shell: {
      openInOSBrowser: noop,
      pathComplete: async () => [],
      readFile: async () => ({ dataBase64: '', mediaType: '' }),
      pickFile: async () => '',
    },
    bash: {
      exec: async () => ({ stdout: '', stderr: '', exitCode: 0, truncated: false }),
    },
    slash: {
      // All seven are live commands (core/slashcmd's three "real" v1
      // commands plus the four that originally shipped as stubs — see
      // core/rpc/views/slashcmd/api.go's CommandInfo docstring). Before
      // engineer-truth-pass-01PMTP01 WP07 (finding B18, the carved-out
      // data exception — this is data, not a comment), the last four
      // carried comingSoon: true and "(coming soon)" descriptions,
      // contradicting the live Go registry and the Go test that pins it
      // (TestAPI_List_SortedAndNoneComingSoon). Anyone developing
      // against the fake client saw four false "(coming soon)" badges.
      // Descriptions mirror the real Description() text in
      // core/slashcmd/cmd_memory.go and cmd_branch.go.
      list: async () => [
        { name: 'help', description: 'List available slash commands.', comingSoon: false },
        { name: 'clear', description: 'Insert a divider in the current chat (history preserved).', comingSoon: false },
        { name: 'model', description: 'Switch the active model — e.g. /model gpt-6-luna', comingSoon: false },
        { name: 'memorize', description: 'Pin text to long-term memory — e.g. /memorize prefer rg over grep', comingSoon: false },
        { name: 'recall', description: 'Recall memory chunks matching a query — e.g. /recall vim shortcuts', comingSoon: false },
        { name: 'forget', description: 'Forget a memory chunk by id — e.g. /forget mem-abc123', comingSoon: false },
        { name: 'branch', description: 'Branch the conversation onto a smaller or larger model — /branch lists candidates; /branch <model-id> forks', comingSoon: false },
      ],
      execute: async (_sessionID, raw) => ({
        text: `fake slash result for ${raw}`,
        kind: 'info' as const,
      }),
    },
    artifacts: {
      list: async () => [],
      get: async (id) => ({
        artifact: {
          id,
          sessionId: '',
          title: id,
          mimeType: 'text/plain',
          contentHash: 'fake-hash',
          byteSize: 0,
          source: 'user_pin',
          sourceRef: { messageId: '' },
          scopeKind: 'session',
          createdAt: new Date().toISOString(),
        },
        bytes: '',
      }),
      promote: async (id, scopeKind) => ({
        id,
        sessionId: '',
        title: id,
        mimeType: 'text/plain',
        contentHash: 'fake-hash',
        byteSize: 0,
        source: 'user_pin',
        sourceRef: { messageId: '' },
        scopeKind,
        createdAt: new Date().toISOString(),
      }),
      remove: noop,
      saveAs: async () => '',
    },
    corpus: {
      listCorpora: async () => [],
      createCorpus: async (req) => ({
        id: 'fake-corpus',
        name: req.name,
        scope: req.scope,
        scopeId: req.scopeId,
        tag: req.tag,
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      }),
      getCorpus: async (id) => ({
        id,
        name: 'fake',
        scope: 'global',
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      }),
      deleteCorpus: noop,
      listFiles: async () => [],
      listChunks: async () => [],
      ingestPath: async (corpusId, path) => ({
        jobId: 'fake-job',
        corpusId,
        state: 'completed',
        path,
        filesTotal: 0,
        filesDone: 0,
        filesSkip: 0,
        chunksTotal: 0,
        startedAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      }),
      jobStatus: async (jobId) => ({
        jobId,
        corpusId: 'fake',
        state: 'completed',
        path: '',
        filesTotal: 0,
        filesDone: 0,
        filesSkip: 0,
        chunksTotal: 0,
        startedAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      }),
      retrieve: async () => ({ results: [], dropped: 0 }),
    },
    graph: {
      listGraphs: async () => [],
      loadGraph: async (id) => ({
        id,
        scope: 'library' as const,
        yaml: '',
      }),
      saveGraph: noop,
      deleteGraph: noop,
      validate: async () => ({ ok: true, issues: [] }),
      checkEdge: async () => ({ ok: true }),
      startRun: async (req) => ({
        runId: 'fake-run',
        status: {
          runId: 'fake-run',
          graphId: req.graphId,
          state: 'running',
          startedAt: new Date().toISOString(),
          updatedAt: new Date().toISOString(),
          nodesComplete: 0,
          llmTokens: 0,
          llmCalls: 0,
          toolCalls: 0,
          costUsd: 0,
        },
      }),
      getRunStatus: async (runID) => ({
        runId: runID,
        graphId: 'fake-graph',
        state: 'completed',
        startedAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
        nodesComplete: 0,
        llmTokens: 0,
        llmCalls: 0,
        toolCalls: 0,
        costUsd: 0,
      }),
      getRunTrace: async () => [],
      resume: noop,
      resolveApproval: noop,
      cancelRun: noop,
      materializeRun: async (runID) => ({
        id: `fake__run_${runID}`,
        name: `Fake run ${runID}`,
        scope: 'materialized' as const,
        yaml: '',
      }),
    },
    compaction: {
      getConfig: async () => ({ sites: {} }),
      getEffective: async () => ({
        config: { sites: {} },
        attribution: {},
      }),
      setConfig: noop,
      triggerManualCompaction: async () => ({
        strategy: 'drop_oldest',
        bytesSaved: 0,
      }),
      listCustomStrategies: async () => [],
      getTierExplain: async () => [
        {
          aggressiveness: 'off',
          label: 'Off',
          description: 'Never compact.',
          triggerPct: 0,
          summarizePct: 0,
          mode: 'none',
        },
        {
          aggressiveness: 'conservative',
          label: 'Conservative',
          description: 'Compact at 95%, summarise oldest 20%.',
          triggerPct: 0.95,
          summarizePct: 0.2,
          mode: 'threshold',
        },
        {
          aggressiveness: 'balanced',
          label: 'Balanced (default)',
          description: 'Compact at 80%, summarise oldest 30%.',
          triggerPct: 0.8,
          summarizePct: 0.3,
          mode: 'threshold',
        },
        {
          aggressiveness: 'aggressive',
          label: 'Aggressive',
          description: 'Compact at 60%, summarise oldest 40%.',
          triggerPct: 0.6,
          summarizePct: 0.4,
          mode: 'threshold',
        },
        {
          aggressiveness: 'maximal',
          label: 'Maximal',
          description: 'Continuous rolling summary on every turn.',
          triggerPct: 0,
          summarizePct: 0,
          mode: 'rolling',
        },
      ],
    },
    branches: {
      list: async () => [],
      create: async (opts) => ({
        id: `fake-branch-${Math.random().toString(36).slice(2, 8)}`,
        parentSessionId: opts.parentSessionId,
        childSessionId: `fake-child-${Math.random().toString(36).slice(2, 8)}`,
        kind: 'fork',
        status: 'active',
        title: opts.title,
        taskHint: opts.taskHint,
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      }),
      status: async (branchID) => ({
        branch: {
          id: branchID,
          parentSessionId: 'fake-parent',
          childSessionId: 'fake-child',
          kind: 'fork',
          status: 'active',
          createdAt: new Date().toISOString(),
          updatedAt: new Date().toISOString(),
        },
        childSessionId: 'fake-child',
        hasInflightRun: false,
      }),
      merge: noop,
      abandon: noop,
      recommendModel: async () => ({
        providerId: 'anthropic',
        modelId: 'claude-haiku-4',
        tier: 'small',
        reason: 'default',
      }),
      proposeReintegrationSummary: async () => ({
        proposedSummary: '',
        warningEdited: false,
        tokenCount: 0,
        model: '',
      }),
      commitReintegration: async () => undefined,
      setAdvisorDismissed: async () => undefined,
      createExplicit: async (opts) => ({
        id: `fake-branch-${Math.random().toString(36).slice(2, 8)}`,
        parentSessionId: opts.parentSessionId ?? '',
        childSessionId: `fake-child-${Math.random().toString(36).slice(2, 8)}`,
        kind: 'fork',
        status: 'active',
        title: opts.title ?? '',
        createdAt: new Date().toISOString(),
        updatedAt: new Date().toISOString(),
      }),
      listWithBranchTree: async () => [],
      abortSubagent: noop,
      steerSubagent: noop,
      pauseSubagent: noop,
      resumeSubagent: noop,
    },
    nodes: {
      catalog: async () => [],
      get: async (id) => ({
        summary: { id, callable: false },
        chain: [id],
        attrs: [],
        ports: {},
        provenance: [],
      }),
      reloadOverrides: async () => ({
        added: [],
        removed: [],
        modified: [],
      }),
      listUserOverrides: async () => [],
      doctor: async () => ({
        shippedCount: 0,
        userOverrideCount: 0,
        archetypeCount: 0,
        callableCount: 0,
        aliasCount: 0,
        hotReloadEnabled: false,
      }),
    },
    cedarPolicy: {
      // cedar panel stubs (WP14)
      listPolicies: async (): Promise<PolicyFile[]> => [],
      reloadPolicies: noop,
      recentDecisions: async (): Promise<PolicyDecision[]> => [],
      writeSnippet: noop,
      revokeSnippet: noop,
      // cedar-policy-editor-ui-01KQ8TD6 WP02 editor stubs
      getPolicy: async (name: string): Promise<PolicyFileDetail> => ({
        name,
        bytes: 0,
        embedded: false,
        parse_ok: true,
        source: '',
        read_only: false,
      }),
      savePolicy: async (): Promise<ParseResult> => ({ ok: true }),
      deletePolicy: noop,
      validatePolicy: async (): Promise<ParseResult> => ({ ok: true }),
      installTemplate: async (_templateName: string, destName: string): Promise<PolicyFileDetail> => ({
        name: destName,
        bytes: 0,
        embedded: false,
        parse_ok: true,
        source: '',
        read_only: false,
      }),
    },
    search: {
      sessions: async () => [],
      unified: async () => [],
    },
    storage: {
      getMigrationDriftReport: async () => ({ drifts: [] }),
      applyDriftFix: noop,
    },
    onboarding: {
      state: async () => ({
        firstRun: false,
        completed: true,
        harnessSelfMCPDisabled: false,
        signedIn: false,
        accountStepAvailable: false,
      }),
      begin: async () => ({
        state: 'welcome',
        card: { title: 'Welcome' },
      }),
      step: async () => ({
        state: 'done',
        card: { title: 'Done' },
      }),
      dismiss: noop,
      restartPhase2: async () => ({ sessionId: '' }),
      listStarters: async () => [],
      acceptHandoffHint: noop,
      getHandoffHint: async () => ({}),
      recordProgress: noop,
      runBootstrap: async () => '',
    },
    contextBootstrap: {
      start: async () => ({ run_id: '', recipe_version: '', status: 'idle', fleet_backed: false }),
      status: async () => ({ run_id: '', phase: 'idle', connectors: [], total_nodes_written: 0 }),
      resume: async () => ({ run_id: '', recipe_version: '', status: 'idle', fleet_backed: false }),
      health: async () => ({ total_nodes: 0, nodes_by_source_kind: {}, connected_sources: [] }),
      sources: async () => [],
    },
    elicit: {
      submitAnswer: noop,
      submitWizardStep: noop,
      registerDeferred: async () => ({ deferred: true, ask_id: '' }),
      answerDeferred: async () => '',
      listPending: async () => [],
    },
    confirm: {
      // The fake client backs component tests and the no-backend dev
      // shell. Resolving is a no-op and nothing is ever pending, which
      // is the honest answer when no harness is attached: there is no
      // parked tool call to answer.
      resolve: noop,
      resolveAlways: noop,
      approveBatch: async () => 0,
      cancelBatch: async () => 0,
      listPending: async () => [],
    },
    advice: {
      // Same reasoning as confirm above: nothing is ever "shown"
      // server-side in the fake client, so responding is a no-op that
      // resolves to no new session.
      respond: async () => '',
    },
    config: {
      getFlags: async () => [
        {
          name: 'user-slash-commands',
          enabled: true,
          description: 'User-defined / commands (text expansions, tool dispatch, prompt templates).',
          envVar: 'HARNESS_USER_SLASHCMD',
        },
        {
          name: 'multimodal-out',
          enabled: true,
          description: 'Model-generated image output pipeline (DALL-E 3, gpt-image-1, Titan Image).',
          envVar: 'HARNESS_MULTIMODAL_OUT',
        },
      ],
    },
    secrets: {
      list: async () => [],
      expose: noop,
      revoke: noop,
    },
    slashcmd: {
      list: async (_projectID: string) => [],
      get: async (name: string, _projectID: string) => ({
        name,
        scope: 'global' as const,
        kind: 'text' as const,
        description: '',
        modelInvokable: false,
      }),
      save: noop,
      delete: noop,
      run: async (
        _name: string,
        _args: Record<string, string>,
        _sessionID: string,
        _projectID: string,
        _cwd: string,
        _selection: string,
      ) => ({
        kind: 'info' as const,
        text: '',
      }),
      // fleet skill stubs (fleet-skills-sync-01NDFSEX18)
      skillList: async () => [],
      skillInstall: noop,
      skillUninstall: noop,
      skillPublish: noop,
      skillRenameLocalTrigger: noop,
    },
    agents: {
      listProfiles: async () => [],
      loadProfile: async (id: string): Promise<import('./types').AgentProfile> => ({
        id,
        name: id,
        description: '',
        autonomyTier: 'default' as const,
        mergePolicy: 'auto' as const,
        bundled: false,
      }),
      saveProfile: noop,
      deleteProfile: noop,
    },
    sentry: {
      getLastFive: async () => [],
      generateLocalReport: async () => ({ path: '', byteCount: 0 }),
      testDsn: async (_dsn: string) => ({ ok: false, error: 'not available in test mode' }),
    },
    sidecar: {
      status: fakeSidecarStatus,
      enable: async () => fakeSidecarStatus(),
      update: async () => fakeSidecarStatus(),
      repair: async () => fakeSidecarStatus(),
      uninstall: async () => fakeSidecarStatus(),
    },
    fleet: {
      getTelemetryConsent: async () => 'none' as const,
      setTelemetryConsent: noop,
      memberNotices: async () => ({ notices: [] }),
      respondMemberNotice: async () => ({ notices: [] }),
      memorySyncStatus: async () => fakeMemorySyncStatus(),
      memorySyncEnable: async () => fakeMemorySyncStatus(),
      memorySyncContinueOlderNotes: async () => fakeMemorySyncStatus(),
      memorySyncDismissNotice: async () => fakeMemorySyncStatus(),
      memorySyncDisable: async () => fakeMemorySyncStatus(),
      mlStatus: async () => fakeMLStatus(),
      mlAckNotice: async () => fakeMLStatus(),
      setWorkflowEventsOptIn: async () => fakeMLStatus(),
      pendingApprovals: async () => fakePendingApprovals(),
      approveItem: async () => fakePendingApprovals(),
      dismissItemLocally: async () => fakePendingApprovals(),
      getTelemetryStatus: async () => ({
        wired: false,
        enrolled: false,
        stored_consent: 'none',
        effective_consent: 'none',
        org_tier: 'free',
        open_conversations: 0,
        opted_in_classes: [],
        pipeline: {
          active: false,
          log_lane_enabled: false,
          events_accepted: 0,
          events_dropped_inactive: 0,
          events_dropped_gated: 0,
          counts_recorded: 0,
          counts_dropped_inactive: 0,
          counts_dropped_gated: 0,
          exports_ok: 0,
          exports_failed: 0,
          exports_unauthorized: 0,
          exports_identity_mismatch: 0,
        },
      }),
    },
    capabilities: {
      list: async () => ({ items: [], unavailable: [] }),
      install: async (kind, id, version) => ({
        kind,
        id,
        version,
        name: id,
        source: 'local',
        state: { installed: true },
      }),
      uninstall: noop,
      update: async (kind, id) => ({
        kind,
        id,
        name: id,
        source: 'local',
        state: { installed: true },
      }),
    },
    catalog: {
      publish: async () => ({
        id: '',
        kind: '',
        slug: '',
        version: '',
        description: '',
        visibility: 'private',
        installed: false,
      }),
      list: async () => [],
      install: noop,
      uninstall: noop,
      installed: async () => [],
      // fleet-enforcement-truth-01PMZ505 WP11.
      unpublish: noop,
    },
    sync: {
      toggle: noop,
      status: async () => [],
      forcePush: noop,
      forcePull: noop,
      pendingMCPSecrets: async () => [],
      confirmUploads: noop,
    },
    cedarPublish: {
      publishToTeam: noop,
    },
    sites: {
      list: async () => [],
      deploy: async (_rootDir) => ({
        name: 'fake-site',
        kind: 'static' as const,
        url: '',
        status: 'live',
      }),
      status: async (site) => ({
        name: site,
        kind: 'static' as const,
        url: '',
        status: 'live',
      }),
      logs: async () => '',
      delete: noop,
      // fleet-enforcement-truth-01PMZ505 WP09.
      envSet: noop,
      envList: async () => [],
    },
    // ── Compliance (fleet-audit-archival-01NDFSEX13 WP05) ────────────────
    compliance: {
      status: async (): Promise<ComplianceStatus> => ({
        lastArchivedAt: '',
        pendingCount: 0,
        chainBreak: false,
        retentionDays: 90,
        enabled: false,
        archiverRunning: false,
      }),
      archiveNow: noop,
      setRetention: noop,
      // fleet-enforcement-truth-01PMZ505 WP06.
      skipToId: noop,
    },
    // ── Unit sync (fleet-integrity-observability WP08) ────────────────────
    Unit_SyncStatus: async (): Promise<import('./types').UnitSyncStatusView> => ({
      cursor: '',
      lastPullAt: '',
      lastPullErr: '',
      lastPushErr: '',
      pushCount: 0,
      pullCount: 0,
      conflictCount: 0,
    }),
    Unit_ListConflicts: async (): Promise<import('./types').UnitConflictView[]> => [],
    Unit_ResolveMerge: noop,
    Unit_ResolveEnshrine: async () => '',
    // ── Plan mode approval (trust-surfaces-that-fire-01PMZ202 WP21) ───────
    Planmode_Approve: async () => ({}),
    Planmode_Discard: async () => ({}),
    Planmode_Edit: async () => ({}),
    // ── Boot health (agent-loop-robustness-parity WP08 / FR-008) ──────────
    BootHealth_Get: async (): Promise<BootHealthReport> => ({}),
    // ── Background tasks (background-task-monitor WP05) ───────────────────
    Tasks_List: async (): Promise<TaskRow[]> => [],
    Tasks_Get: async (): Promise<TaskRow> => ({
      id: '', kind: '', ownerSessionId: '', cmd: '', description: '',
      status: 'running', exitCode: 0, startedAt: '', ageMs: 0,
    }),
    Tasks_Tail: async (): Promise<LineRow[]> => [],
    Tasks_Abort: noop,
    Tasks_AbortBySession: noop,
    Tasks_ListBySession: async (): Promise<TaskRow[]> => [],
    // ── ACP peer management (acp-orchestration-integration-01NDFSEX06) ──────
    ACP_ListPeers: async (): Promise<ACPPeer[]> => [],
    ACP_TrustPeer: async (_cardBlob: string): Promise<ACPTrustResult> => ({
      peerId: '', trustTier: 'full',
    }),
    ACP_RevokePeer: noop,
    ACP_Dispatch: async (_peerID: string, _turnPayload: string): Promise<ACPDispatchResult> => ({
      envelopeId: '',
    }),
    ACP_GetTrace: async (_envelopeID: string): Promise<ACPEnvelopeTrace> => ({
      envelopeId: '', peerId: '', transport: '', direction: 'send',
      outcome: 'ok', bytesIn: 0, bytesOut: 0, createdAt: '',
    }),
    ACP_ListTraces: async (_peerID: string): Promise<ACPEnvelopeTrace[]> => [],
    // ── ContextSync (fleet-context-sync-01NDFSEX15 WP07) ─────────────────────
    SessionSync_Toggle: async (_sessionID: string, enable: boolean): Promise<FleetSessionSyncStatus> => ({
      sessionID: _sessionID, enabled: enable, resumedCount: 0, lastSeq: 0, lastSyncAt: '',
    }),
    SessionSync_DeleteRemote: noop,
    SessionSync_ResumeFrom: async (_sessionID: string, _sinceSeq: number): Promise<number> => 0,
    ProjectSync_Toggle: async (_projectID: string, enable: boolean): Promise<FleetProjectSyncStatus> => ({
      projectID: _projectID, enabled: enable, lastSeq: 0, lastSyncAt: '',
      artifactClasses: { classes: {} },
    }),
    ProjectSync_DeleteRemote: noop,
    ProjectSync_SetArtifactClass: async (
      _projectID: string, _opts: FleetArtifactClassOptionsView,
    ): Promise<FleetProjectSyncStatus> => ({
      projectID: _projectID, enabled: false, lastSeq: 0, lastSyncAt: '',
      artifactClasses: _opts,
    }),
    Handoff_ListTeam: async (): Promise<FleetTeamMemberView[]> => [],
    Handoff_Share: noop,
    Handoff_RecipientDevices: async (_recipientUserID: string): Promise<FleetRecipientDeviceView[]> => [],
    Handoff_Inbox: async (): Promise<FleetInboxItemView[]> => [],
    Handoff_Accept: async (_inboxItemID: string): Promise<FleetAcceptedSessionView> => ({
      localSessionID: '',
      eventCount: 0,
      title: '',
      alreadyAccepted: false,
    }),
    Handoff_Delete: noop,
    ContextSync_GenerateRecoveryCode: async (): Promise<string> => '',
    ContextSync_ApplyRecoveryCode: noop,
  };

  return { ...defaults, ...seed };
}

/** Fake-client Cloud ML state: signed out (no Fleet in the fake). */
/** Fake client: an empty local activity store (ml-producer-01MLPRD01 WP11). */
function fakeMLLocalActivity(retentionDays = 0): MLLocalActivity {
  return {
    available: true,
    events: 0,
    tasks: 0,
    sizeBytes: 0,
    retentionDays,
    effectiveRetentionDays: retentionDays > 0 ? retentionDays : 90,
    sharingWithFleet: false,
    retentionBlocked: false,
    lastGoodRetentionDays: 0,
  };
}

function fakeMLStatus(): MLStatus {
  return {
    signedIn: false,
    entitled: false,
    orgPaused: false,
    loaded: false,
    orgOffloadEnabled: false,
    orgPolicy: '',
    userWorkflowEventsOptedIn: false,
    noticeAckRequired: false,
    effective: false,
    noticeVersion: 0,
    noticeAckedAt: '',
    retentionDays: 0,
    retainOnWithdrawal: false,
    orgName: '',
    noticeText: '',
    noticeTextRevision: 0,
    ackedTextRevision: 0,
    noticeNeedsDashboard: false,
    noticeFromHub: false,
    exclusionPaths: [],
    exclusionCommands: [],
    excludeBrowser: false,
    exclusionsVersion: 0,
    legacyExclusionNotes: [],
  };
}

/** Fake-client approvals hub: signed out (no Fleet in the fake). */
function fakePendingApprovals(): PendingApprovals {
  return { signedIn: false, available: false, items: [], requiredCount: 0 };
}

/** Fake-client memory sync state: not wired (no store in the fake). */
function fakeMemorySyncStatus(): MemorySyncStatus {
  return {
    wired: false,
    entitled: false,
    enabled: false,
    scopes: [],
    consentVersion: '',
    optedInAt: '',
    currentConsentVersion: '',
    liveRecords: 0,
    liveBytes: 0,
    maxRecords: 0,
    maxBytes: 0,
    blockedCount: 0,
    pendingCount: 0,
    olderNotes: 0,
    unresolvedNotes: 0,
    lane: { status: 'unknown', consecutiveFailures: 0 },
  };
}
