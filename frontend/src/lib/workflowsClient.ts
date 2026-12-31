/**
 * workflowsClient — minimal direct-bridge accessor for the v0.3.0-beta
 * workflows surface (mission workflows-01KQ8TDG).
 *
 * NOT folded into the main HarnessClient yet because the full editor /
 * inputs / history / typed-error envelope arrives in WP07–WP10. Until
 * then the WorkflowsView talks to the bridge directly through this
 * tiny shim — `wails generate module` will collapse this into the
 * generated client when the rest of the surface lands.
 *
 * The shape mirrors `core/rpc/views/workflows.{Summary,Workflow,RunResult}`
 * exactly; see that file for the source of truth.
 */

import type { InjectionKey } from 'vue';
import { ServedUnsupportedError } from './errors';

/**
 * WorkflowsClientKey — lets a component outside WorkflowsView (the
 * "Add capability" surface's workflow plugin, install-framework-01DOGF0B
 * WP05) receive an injected WorkflowsClient; production falls back to
 * createWorkflowsClient().
 */
export const WorkflowsClientKey: InjectionKey<WorkflowsClient> = Symbol.for(
  'kenaz.workflowsClient',
) as InjectionKey<WorkflowsClient>;

export interface WorkflowsSummary {
  id: string;
  name: string;
  description?: string;
  version: number;
  stepCount: number;
  source: string;
  /**
   * Required by the user's org (bundle mandated_items): read-only — the
   * backend refuses Save / Delete / ScheduleSet / ScheduleClear
   * (skill-library-01SKLIB01; ledger 2026-10-06 item 4).
   */
  orgManaged?: boolean;
}

export interface WorkflowsInput {
  name: string;
  kind: string;
  required?: boolean;
  default?: string;
  options?: string[];
}

/**
 * One step on the wire. Mirrors `workflowsview.Step` — a SUBSET of the
 * Go `workflows.Step`, which matters because the structured save path
 * reconstructs a workflow from exactly these fields.
 *
 * `inputsFrom` is the DAG: the names of the steps this one depends on.
 * It is what the shared canvas draws as edges
 * (visual-graph-authoring-01PMUX01 WP06).
 */
export interface WorkflowsStep {
  name: string;
  kind: string;
  /** Names of the steps that must run before this one. */
  inputsFrom?: string[];
  userPrompt?: string;
  cmd?: string;
  args?: string[];
  /** http_request */
  method?: string;
  /** http_request / web_fetch / web_scrape */
  url?: string;
  /** web_scrape: "" | css | llm */
  mode?: string;
}

export interface WorkflowsWorkflow {
  id: string;
  name: string;
  description?: string;
  version: number;
  inputs?: WorkflowsInput[];
  steps: WorkflowsStep[];
}

export interface WorkflowsStepRun {
  name: string;
  kind: string;
  status: string;
  output?: string;
  error?: string;
}

export interface WorkflowsRunResult {
  runId: string;
  workflowId: string;
  status: string;
  steps: WorkflowsStepRun[];
  error?: string;
}

/**
 * WorkflowsSaveInput — exactly one of `yaml` or `workflow` must be set.
 * `yaml` routes through ImportYAML on the backend (fresh id); `workflow`
 * is a structured update keyed by the supplied id.
 */
export interface WorkflowsSaveInput {
  yaml?: string;
  workflow?: WorkflowsWorkflow;
}

export interface WorkflowsSaveOutput {
  id: string;
  name: string;
  version: number;
  hash: string;
  yaml: string;
  createdAt: string;
  updatedAt: string;
}

// --- WP03 Catalog types ---

/** CatalogEntry is one card in the catalog grid. */
export interface WorkflowsCatalogEntry {
  id: string;
  name: string;
  description?: string;
  source: string;
  version: string;
  icon?: string;
  requiresCedarGrants?: string[];
  requiresCredentials?: string[];
  estimatedCostUSD: number;
  installStatus: string; // "not_installed" | "installed" | "installed_outdated"
}

/** CatalogPreview is returned by catalog.get() — full YAML + entry metadata. */
export interface WorkflowsCatalogPreview {
  entry: WorkflowsCatalogEntry;
  yamlSource: string;
}

/** CatalogInstallResult is returned by catalog.install(). */
export interface WorkflowsCatalogInstallResult {
  workflowId: string;
  scheduled: boolean;
  missingCredentials?: string[];
}

/**
 * WorkflowsCatalogClient groups the WP03 catalog methods. `list()` was
 * removed by install-framework-01DOGF0B WP05: the shipped templates are
 * listed by the "Add capability" surface (Capability_List); what remains
 * is the workflow detail plugin's preview + install.
 */
export interface WorkflowsCatalogClient {
  get(id: string): Promise<WorkflowsCatalogPreview>;
  install(id: string): Promise<WorkflowsCatalogInstallResult>;
}

// --- WP02 schedule types (workflows-agentic-01KW2D3X) ---

export interface WorkflowsScheduleSetInput {
  workflowId: string;
  cron: string;
  timezone?: string;
}

export interface WorkflowsScheduleEntry {
  workflowId: string;
  cron: string;
  timezone?: string;
  enabled: boolean;
}

export interface WorkflowsRunSummary {
  runId: string;
  workflowId: string;
  status: string; // completed | failed | running
  startedAt: string; // ISO
  endedAt?: string; // ISO
  error?: string;
  scheduled: boolean;
}

export interface WorkflowsClient {
  list(): Promise<WorkflowsSummary[]>;
  get(id: string): Promise<WorkflowsWorkflow>;
  run(id: string, inputs: Record<string, string>): Promise<WorkflowsRunResult>;
  /** WP07: persist a user workflow (yaml import or structured update). */
  save(input: WorkflowsSaveInput): Promise<WorkflowsSaveOutput>;
  /** WP07: delete a stored workflow by id. */
  remove(id: string): Promise<void>;
  /** WP03: catalog sub-client. */
  catalog: WorkflowsCatalogClient;

  // ── Scheduler methods (workflows-agentic-01KW2D3X WP02) ─────────────
  scheduleSet(input: WorkflowsScheduleSetInput): Promise<void>;
  scheduleClear(workflowId: string): Promise<void>;
  scheduleList(): Promise<WorkflowsScheduleEntry[]>;
  runNow(workflowId: string): Promise<WorkflowsRunSummary>;

  // ── Scheduled-inbox methods (workflow-extensions-01KW2D3Y WP01) ─────
  scheduleRunHistory(workflowId: string, limit: number): Promise<WorkflowsRunSummary[]>;
  /** Returns ISO timestamp string or empty string if no schedule. */
  scheduleNextFire(workflowId: string): Promise<string>;
  cancelRun(runId: string): Promise<void>;

  // ── Input-kind pickers (automation-actually-runs-01PMZ404 UNIT-14) ──
  /** Options for an `artifact_ref` input. Narrow projection of Artifact. */
  listArtifactOptions(): Promise<WorkflowsArtifactOption[]>;
  /** Options for a `project_ref` input. Narrow projection of Project. */
  listProjectOptions(): Promise<WorkflowsProjectOption[]>;
  /**
   * Options for a `file` input. Opens the OS-native file picker (the
   * same Shell_PickFile binding FileQuestion.vue uses for the
   * ask-user-question tool) and resolves to the selected absolute path,
   * or '' on cancel. The workflow input's value is the path string; a
   * step that reads the file's bytes does so itself at run time.
   */
  pickFile(): Promise<string>;
}

/** Narrow projection of artifacts.Artifact for the artifact_ref picker. */
export interface WorkflowsArtifactOption {
  id: string;
  title: string;
}

/** Narrow projection of projects.Project for the project_ref picker. */
export interface WorkflowsProjectOption {
  id: string;
  name: string;
}

interface BridgeShape {
  Workflows_List: () => Promise<WorkflowsSummary[]>;
  Workflows_Get: (id: string) => Promise<WorkflowsWorkflow>;
  Workflows_Run: (
    id: string,
    inputs: Record<string, string>,
  ) => Promise<WorkflowsRunResult>;
  Workflows_Save: (input: WorkflowsSaveInput) => Promise<WorkflowsSaveOutput>;
  Workflows_Delete: (id: string) => Promise<void>;
  Workflows_CatalogGet: (id: string) => Promise<WorkflowsCatalogPreview>;
  Workflows_CatalogInstall: (id: string) => Promise<WorkflowsCatalogInstallResult>;
  // Scheduler (workflows-agentic-01KW2D3X WP02)
  Workflows_ScheduleSet: (input: WorkflowsScheduleSetInput) => Promise<void>;
  Workflows_ScheduleClear: (workflowId: string) => Promise<void>;
  Workflows_ScheduleList: () => Promise<WorkflowsScheduleEntry[]>;
  Workflows_RunNow: (workflowId: string) => Promise<WorkflowsRunSummary>;
  // Scheduled-inbox (workflow-extensions-01KW2D3Y WP01)
  Workflows_ScheduleRunHistory: (workflowId: string, limit: number) => Promise<WorkflowsRunSummary[]>;
  Workflows_ScheduleNextFire: (workflowId: string) => Promise<string>;
  Workflows_CancelRun: (runId: string) => Promise<void>;
  // Shared bindings this shim reaches into directly for the four input
  // pickers (UNIT-14) — narrow argument/return shapes only; the full
  // Artifact / Project types live in the generated wailsjs models this
  // file deliberately does not import (see the file header: this shim
  // predates the full HarnessClient integration).
  Artifacts_List: (filter: { sessionId?: string; projectId?: string; mimeTypePrefix?: string; source?: string; scopeKind?: string }) =>
    Promise<Array<{ id: string; title: string }>>;
  Projects_List: () => Promise<Array<{ id: string; name: string }>>;
  Shell_PickFile: (title: string, defaultPath: string, filters: string[]) => Promise<string>;
}

function bridge(): BridgeShape {
  const b =
    typeof window !== 'undefined' && (window as unknown as { go?: { rpc?: { Bindings?: unknown } } }).go?.rpc?.Bindings
      ? ((window as unknown as { go: { rpc: { Bindings: BridgeShape } } }).go.rpc.Bindings)
      : undefined;
  if (!b) {
    // No Wails bridge means the served (workbench) build. Throw the same
    // typed error the served client uses, so views can show the
    // NotAvailableInServedMode boundary instead of a raw bridge message
    // (HARNESSUI-018).
    throw new ServedUnsupportedError('Workflows_*');
  }
  return b;
}

export function createWorkflowsClient(): WorkflowsClient {
  return {
    list: () => bridge().Workflows_List(),
    get: (id) => bridge().Workflows_Get(id),
    run: (id, inputs) => bridge().Workflows_Run(id, inputs),
    save: (input) => bridge().Workflows_Save(input),
    remove: (id) => bridge().Workflows_Delete(id),
    catalog: {
      get: (id) => bridge().Workflows_CatalogGet(id),
      install: (id) => bridge().Workflows_CatalogInstall(id),
    },
    scheduleSet: (input) => bridge().Workflows_ScheduleSet(input),
    scheduleClear: (workflowId) => bridge().Workflows_ScheduleClear(workflowId),
    scheduleList: () => bridge().Workflows_ScheduleList(),
    runNow: (workflowId) => bridge().Workflows_RunNow(workflowId),
    scheduleRunHistory: (workflowId, limit) =>
      bridge().Workflows_ScheduleRunHistory(workflowId, limit),
    scheduleNextFire: (workflowId) => bridge().Workflows_ScheduleNextFire(workflowId),
    cancelRun: (runId) => bridge().Workflows_CancelRun(runId),
    listArtifactOptions: async () => {
      const rows = await bridge().Artifacts_List({});
      return rows.map((a) => ({ id: a.id, title: a.title }));
    },
    listProjectOptions: async () => {
      const rows = await bridge().Projects_List();
      return rows.map((p) => ({ id: p.id, name: p.name }));
    },
    pickFile: () => bridge().Shell_PickFile('Choose a file', '', []),
  };
}

/**
 * createFakeWorkflowsClient — a stub used by WorkflowsView tests that
 * cannot reach the live Wails bridge. seed lets a test override
 * individual methods; everything else returns an empty / no-op.
 */
export function createFakeWorkflowsClient(
  seed: Partial<WorkflowsClient> = {},
  catalogSeed: Partial<WorkflowsCatalogClient> = {},
): WorkflowsClient {
  return {
    list: seed.list ?? (() => Promise.resolve([])),
    get:
      seed.get ??
      ((id) =>
        Promise.resolve({
          id,
          name: '',
          version: 0,
          steps: [],
        })),
    run:
      seed.run ??
      ((id) =>
        Promise.resolve({
          runId: 'run-stub',
          workflowId: id,
          status: 'completed',
          steps: [],
        })),
    save:
      seed.save ??
      ((input) =>
        Promise.resolve({
          id: input.workflow?.id ?? 'wf-stub',
          name: input.workflow?.name ?? '',
          version: 1,
          hash: 'stub-hash',
          yaml: input.yaml ?? '',
          createdAt: '1970-01-01T00:00:00.000Z',
          updatedAt: '1970-01-01T00:00:00.000Z',
        })),
    remove: seed.remove ?? (() => Promise.resolve()),
    catalog: {
      get:
        catalogSeed.get ??
        ((id) =>
          Promise.resolve({
            entry: {
              id,
              name: '',
              source: 'builtin',
              version: 'v1',
              estimatedCostUSD: 0,
              installStatus: 'not_installed',
            },
            yamlSource: '',
          })),
      install:
        catalogSeed.install ??
        ((id) =>
          Promise.resolve({
            workflowId: id,
            scheduled: false,
          })),
    },
    // Scheduler stubs
    scheduleSet: seed.scheduleSet ?? (() => Promise.resolve()),
    scheduleClear: seed.scheduleClear ?? (() => Promise.resolve()),
    scheduleList: seed.scheduleList ?? (() => Promise.resolve([])),
    runNow:
      seed.runNow ??
      ((workflowId) =>
        Promise.resolve({
          runId: 'run-now-stub',
          workflowId,
          status: 'completed',
          startedAt: new Date().toISOString(),
          scheduled: false,
        })),
    // Scheduled-inbox stubs
    scheduleRunHistory: seed.scheduleRunHistory ?? (() => Promise.resolve([])),
    scheduleNextFire: seed.scheduleNextFire ?? (() => Promise.resolve('')),
    cancelRun: seed.cancelRun ?? (() => Promise.resolve()),
    // Input-kind picker stubs (UNIT-14)
    listArtifactOptions: seed.listArtifactOptions ?? (() => Promise.resolve([])),
    listProjectOptions: seed.listProjectOptions ?? (() => Promise.resolve([])),
    pickFile: seed.pickFile ?? (() => Promise.resolve('')),
  };
}
