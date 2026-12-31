/**
 * scheduledChatClient — typed bridge to the ScheduledChat_* Wails bindings.
 *
 * Mission: scheduled-chat-runs-01KX5R8B (WP05).
 *
 * All types mirror core/rpc/views/scheduledchat/api.go exactly;
 * consumers do NOT import from Go directly (DIRECTIVE_001).
 */

// ── wire types ────────────────────────────────────────────────────────────

import { ServedUnsupportedError } from './errors';
export interface ScheduledChatEntry {
  id: string;
  name: string;
  promptTemplate: string;
  cron: string;
  timezone?: string;
  model?: string;
  outputSink: string;
  enabled: boolean;
  createdAt: string; // ISO 8601
  updatedAt: string; // ISO 8601
  /**
   * One-shot schedules (model-scheduled-jobs-01PMSJ01 WP08, FR-006).
   * "cron" (the default, backward-compatible with every row created
   * before this field existed) or "once". Always populated on the real
   * wire response; optional here (rather than required) so existing
   * fixtures/tests written before this field existed do not all need
   * updating — treat a missing value as "cron".
   */
  triggerKind?: 'cron' | 'once';
  /** Fire time for a triggerKind "once" row (ISO 8601, UTC). Absent for "cron". */
  runAt?: string;
  /**
   * Tool-name allowlist the schedule's runs are contained to (Go
   * ChatRunEntry.ToolAllowlist); absent or empty = not contained.
   */
  toolAllowlist?: string[];
  /**
   * The newest persisted run outcome; absent when the schedule has never
   * run.
   */
  lastRun?: ScheduledChatRunSummary;
  /**
   * Context policy of the schedule's conversation (sessions/0349). Always
   * populated on the real wire response (defaults 20000 / 2 / ""); optional
   * here so fixtures written before the fields existed keep compiling.
   * Before a fire whose conversation is over `contextBudgetTokens`, older
   * runs are summarised; `keepRecentRuns` stay verbatim; `memoryFocus` is
   * what the summary must remember.
   */
  contextBudgetTokens?: number;
  keepRecentRuns?: number;
  memoryFocus?: string;
}

/** Context-policy defaults and bounds — mirror core/scheduler/chat_store.go. */
export const CONTEXT_BUDGET_DEFAULT = 20000;
export const CONTEXT_BUDGET_MIN = 4000;
/** Ceiling when the model's context window is unknown. */
export const CONTEXT_BUDGET_MAX = 2_000_000;
export const KEEP_RECENT_RUNS_DEFAULT = 2;
export const KEEP_RECENT_RUNS_MAX = 10;
export const MEMORY_FOCUS_MAX_CHARS = 2000;

/** What "active default" resolves to for a schedule with no model override. */
export interface ScheduledChatDefaultModel {
  profileId: string;
  model: string;
  /** That model's context window — the context budget's ceiling. Absent when unknown. */
  maxContextTokens?: number;
}

export interface ScheduledChatRunSummary {
  id: string;
  chatRunId: string;
  sessionId?: string;
  /**
   * 'skipped': the fire did not run, and `error` says why: the schedule's
   * conversation still had a turn in progress, or the app was closing
   * before the run started (a one-shot then runs the next time the app
   * starts; a recurring schedule at its next scheduled time).
   */
  status: 'completed' | 'failed' | 'running' | 'skipped';
  startedAt: string; // ISO 8601
  endedAt?: string;  // ISO 8601
  outputSnippet?: string;
  error?: string;
  /** Model the run was dispatched with; absent when unknown. */
  model?: string;
  /** Run cost in USD; absent/0 when unknown or free. Includes compactionCostUsd. */
  costUsd?: number;
  /**
   * Set when the fire first summarised older runs to fit the schedule's
   * context budget: what that cost (0 = price unknown). Absent otherwise.
   */
  compactionCostUsd?: number;
}

export interface ScheduledChatCreateInput {
  name: string;
  promptTemplate: string;
  /** Required when triggerKind is "cron" (the default); ignored for "once". */
  cron: string;
  timezone?: string;
  model?: string;
  outputSink?: string;
  enabled: boolean;
  /** "cron" (default) or "once" (model-scheduled-jobs-01PMSJ01 WP08). */
  triggerKind?: 'cron' | 'once';
  /** Required (ISO 8601) when triggerKind is "once"; ignored for "cron". */
  runAt?: string;
  /** Context policy; absent fields take the defaults. */
  contextBudgetTokens?: number;
  keepRecentRuns?: number;
  memoryFocus?: string;
}

export interface ScheduledChatUpdateInput {
  id: string;
  name: string;
  promptTemplate: string;
  cron: string;
  timezone?: string;
  model?: string;
  outputSink?: string;
  enabled: boolean;
  triggerKind?: 'cron' | 'once';
  runAt?: string;
  /** Context policy; absent fields keep the schedule's current values. */
  contextBudgetTokens?: number;
  keepRecentRuns?: number;
  memoryFocus?: string;
}

// ── client interface ──────────────────────────────────────────────────────

export interface ScheduledChatClient {
  create(input: ScheduledChatCreateInput): Promise<ScheduledChatEntry>;
  update(input: ScheduledChatUpdateInput): Promise<ScheduledChatEntry>;
  remove(id: string): Promise<void>;
  list(): Promise<ScheduledChatEntry[]>;
  get(id: string): Promise<ScheduledChatEntry>;
  runNow(id: string): Promise<ScheduledChatRunSummary>;
  history(id: string, limit: number): Promise<ScheduledChatRunSummary[]>;
  setEnabled(id: string, enabled: boolean): Promise<void>;
  defaultModel(): Promise<ScheduledChatDefaultModel>;
}

// ── bridge helper ─────────────────────────────────────────────────────────

// eslint-disable-next-line @typescript-eslint/no-explicit-any
function bridge(): any {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const b = (window as any)?.go?.rpc?.Bindings;
  if (!b) {
    // No Wails bridge means the served (workbench) build. Throw the same
    // typed error the served client uses, so views can show the
    // NotAvailableInServedMode boundary instead of a raw bridge message
    // (HARNESSUI-018).
    throw new ServedUnsupportedError('ScheduledChats_*');
  }
  return b;
}

// ── production client ─────────────────────────────────────────────────────

export function createScheduledChatClient(): ScheduledChatClient {
  return {
    create: (input) => bridge().ScheduledChat_Create(input),
    update: (input) => bridge().ScheduledChat_Update(input),
    remove: (id) => bridge().ScheduledChat_Delete(id),
    list: () => bridge().ScheduledChat_List(),
    get: (id) => bridge().ScheduledChat_Get(id),
    runNow: (id) => bridge().ScheduledChat_RunNow(id),
    history: (id, limit) => bridge().ScheduledChat_History(id, limit),
    setEnabled: (id, enabled) => bridge().ScheduledChat_SetEnabled(id, enabled),
    defaultModel: () => bridge().ScheduledChat_DefaultModel(),
  };
}

// ── test stub ─────────────────────────────────────────────────────────────

/**
 * createFakeScheduledChatClient — a stub for Vitest components tests that
 * cannot reach the live Wails bridge. seed overrides individual methods;
 * everything else returns safe empty/no-op responses.
 */
export function createFakeScheduledChatClient(
  seed: Partial<ScheduledChatClient> = {},
): ScheduledChatClient {
  const stub: ScheduledChatEntry = {
    id: 'stub-id',
    name: '',
    promptTemplate: '',
    cron: '0 9 * * *',
    outputSink: 'banner',
    enabled: true,
    createdAt: '1970-01-01T00:00:00Z',
    updatedAt: '1970-01-01T00:00:00Z',
    triggerKind: 'cron',
  };
  return {
    create: seed.create ?? ((input) => Promise.resolve({ ...stub, ...input, id: 'new-id' })),
    update: seed.update ?? ((input) => Promise.resolve({ ...stub, ...input })),
    remove: seed.remove ?? (() => Promise.resolve()),
    list: seed.list ?? (() => Promise.resolve([])),
    get: seed.get ?? ((id) => Promise.resolve({ ...stub, id })),
    runNow:
      seed.runNow ??
      ((id) =>
        Promise.resolve({
          id: 'hist-stub',
          chatRunId: id,
          status: 'completed',
          startedAt: new Date().toISOString(),
        })),
    history: seed.history ?? (() => Promise.resolve([])),
    setEnabled: seed.setEnabled ?? (() => Promise.resolve()),
    defaultModel:
      seed.defaultModel ?? (() => Promise.resolve({ profileId: '', model: '' })),
  };
}
