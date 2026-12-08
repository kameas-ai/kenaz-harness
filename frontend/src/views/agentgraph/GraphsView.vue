<script setup lang="ts">
/**
 * GraphsView — Bundle A WP06 landing page for the agent-graph
 * subsystem. Lists every graph (bundled library + user-saved), lets
 * the user open the editor for an existing graph, and surfaces a
 * "Run" button that fires Graph.startRun and routes to the RunView.
 */
import { onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';
import SettingsShell from '@/views/settings/SettingsShell.vue';
import { useHarnessClient } from '@/lib/useHarnessAPI';
import { servedUnavailable } from '@/lib/servedCapabilities';
import NotAvailableInServedMode from '@/components/ui/NotAvailableInServedMode.vue';
import type { GraphInfo } from '@/lib/types';
import { SPEC_PROVENANCE_MODEL_AUTHORED } from '@/lib/canvas/graphAdapter';

// served-mode-is-a-real-mode-01PMZ707 WP03, spec.md §2/§5.3 (D-701): graph
// authoring/execution are genuinely unrouted in served mode (no Graph_*
// entry in core/serve/methods.go, no dispatch case — verified, not a gap
// pending a port) and routing them in would be new capability work, not a
// parity fix. This is an honest refusal, not a deferred one.
//
// Audit findings HR-4/HR-5: the decision now comes from the one served
// capability map (lib/servedCapabilities.ts) that also marks the nav, and
// it gates newGraph() too — a NEW GRAPH reachable in served mode would
// open an editor whose save hits an unrouted Graph_* RPC.
const graphsUnavailable = servedUnavailable('graphs');

/**
 * UNIT-6: the canvas is the review step. An unreviewed row is one
 * the backend's graph_run_unreviewed_forbid.cedar will refuse to
 * start (UNIT-4/UNIT-5) — the Run button reflects that here so the UI
 * is honest about a control the backend already enforces, not the
 * control itself (spec §0.4).
 */
function isUnreviewed(g: GraphInfo): boolean {
  return g.specProvenance === SPEC_PROVENANCE_MODEL_AUTHORED;
}

const client = useHarnessClient();
const router = useRouter();

const graphs = ref<readonly GraphInfo[]>([]);
const loading = ref(false);
const error = ref<string | null>(null);
const runError = ref<string | null>(null);

async function refresh() {
  loading.value = true;
  error.value = null;
  try {
    graphs.value = await client.graph.listGraphs('');
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err);
    graphs.value = [];
  } finally {
    loading.value = false;
  }
}

async function runGraph(g: GraphInfo) {
  if (g.invalid || isUnreviewed(g)) return;
  runError.value = null;
  try {
    const resp = await client.graph.startRun({ graphId: g.id });
    void router.push({ name: 'graph-run', params: { runId: resp.runId } });
  } catch (err) {
    runError.value = err instanceof Error ? err.message : String(err);
  }
}

function openEditor(g: GraphInfo) {
  void router.push({ name: 'graph-editor', params: { id: g.id } });
}

function newGraph() {
  if (graphsUnavailable) return;
  void router.push({ name: 'graph-editor', params: { id: '__new__' } });
}

async function remove(g: GraphInfo) {
  if (g.scope !== 'user') return;
  if (
    typeof window !== 'undefined' &&
    typeof window.confirm === 'function' &&
    !window.confirm(`Delete user graph "${g.id}"?`)
  ) {
    return;
  }
  try {
    await client.graph.deleteGraph(g.id);
    await refresh();
  } catch (err) {
    error.value = err instanceof Error ? err.message : String(err);
  }
}

onMounted(() => {
  void refresh();
});

defineExpose({ refresh });
</script>

<template>
  <NotAvailableInServedMode
    v-if="graphsUnavailable"
    feature="Agent graphs"
    reason="Graph authoring and execution run through Graph_* RPCs that are not routed in served mode — porting them would put graph authoring and execution behind the shared workbench token, which the served build's confinement model does not support yet."
  />
  <!-- agentgraph-settings-linkage-01DOGF0D WP05 (FR-4): the library is a
       Settings › Authoring panel. It stays its own route (/agentgraph, name
       `graphs`) and renders the Settings hub shell around itself, like
       Permissions and Policy, so deep links, the palette action and the
       editor's back navigation are unchanged. -->
  <SettingsShell
    v-else
    data-testid="graphs-view"
    number="06"
    section="SETTINGS"
    title="Agent graphs"
    subtitle="Library of compute / control / state graphs the kernel runs against a session. Bundled graphs are read-only; user graphs persist under DataDir. To see what a chat turn actually ran, use “View run graph” under that turn."
  >
    <template #head-trailing>
      <button
        type="button"
        class="rounded-sm border border-accent bg-surface-2 px-3 py-1 font-ui text-small uppercase tracking-eyebrow text-accent-text"
        data-testid="graphs-new"
        :disabled="!!graphsUnavailable"
        @click="newGraph"
      >
        New graph
      </button>
    </template>

    <div class="px-6 py-4 max-w-4xl">
      <div
        v-if="error"
        class="mb-3 rounded-md border border-signal-danger bg-surface-1 px-3 py-2 font-ui text-small text-signal-danger"
        role="alert"
      >
        {{ error }}
      </div>
      <div
        v-if="runError"
        class="mb-3 rounded-md border border-signal-danger bg-surface-1 px-3 py-2 font-ui text-small text-signal-danger"
        role="alert"
      >
        {{ runError }}
      </div>

      <div v-if="loading" class="font-ui text-small text-ink-muted">
        Loading graphs…
      </div>

      <div
        v-else-if="graphs.length === 0"
        class="rounded-md border border-border-muted bg-surface-1 px-4 py-6 font-ui text-ui text-ink-muted"
        data-testid="graphs-empty"
      >
        No graphs available.
      </div>

      <ul v-else class="space-y-2" data-testid="graphs-list">
        <li
          v-for="g in graphs"
          :key="`${g.scope}:${g.id}`"
          class="rounded-md border border-border-muted bg-surface-1 px-4 py-3"
          :data-testid="`graph-row-${g.id}`"
        >
          <div class="flex items-baseline justify-between gap-3">
            <div>
              <div class="flex items-center gap-2">
                <button
                  type="button"
                  class="font-ui text-body font-semibold text-ink hover:underline"
                  @click="openEditor(g)"
                >
                  {{ g.name || g.id }}
                </button>
                <span
                  class="rounded-sm border border-border-muted px-2 py-0 font-ui text-eyebrow uppercase tracking-eyebrow text-ink-subtle"
                >
                  {{ g.scope }}
                </span>
                <span
                  v-if="g.invalid"
                  class="rounded-sm border border-signal-danger px-2 py-0 font-ui text-eyebrow uppercase tracking-eyebrow text-signal-danger"
                  :data-testid="`graph-invalid-${g.id}`"
                  :title="g.invalidReason"
                >
                  invalid
                </span>
                <span
                  v-if="isUnreviewed(g)"
                  class="rounded-sm border border-signal-warn px-2 py-0 font-ui text-eyebrow uppercase tracking-eyebrow text-signal-warn"
                  :data-testid="`graph-unreviewed-${g.id}`"
                  title="Drafted by the assistant; not yet reviewed"
                >
                  unreviewed
                </span>
              </div>
              <div
                v-if="g.description"
                class="mt-1 font-ui text-small text-ink-muted"
              >
                {{ g.description }}
              </div>
              <div
                v-if="g.invalid"
                class="mt-1 font-ui text-caption text-signal-danger"
                :data-testid="`graph-invalid-reason-${g.id}`"
              >
                {{ g.invalidReason || 'This graph does not pass validation and cannot run.' }}
              </div>
              <div
                v-else-if="isUnreviewed(g)"
                class="mt-1 font-ui text-caption text-signal-warn"
                :data-testid="`graph-unreviewed-reason-${g.id}`"
              >
                Drafted by the assistant — open it and save to mark it reviewed before it can run.
              </div>
            </div>
            <div class="flex shrink-0 items-center gap-2">
              <button
                type="button"
                class="rounded-sm border border-accent px-2 py-1 font-ui text-caption uppercase tracking-eyebrow text-accent-text hover:bg-surface-2 disabled:cursor-not-allowed disabled:opacity-40"
                :data-testid="`graph-run-${g.id}`"
                :disabled="g.invalid || isUnreviewed(g)"
                :title="
                  g.invalid
                    ? (g.invalidReason || 'Invalid graph')
                    : isUnreviewed(g)
                      ? 'Unreviewed draft — open and save to review before running'
                      : undefined
                "
                @click="runGraph(g)"
              >
                Run
              </button>
              <button
                v-if="g.scope === 'user'"
                type="button"
                class="rounded-sm border border-border-muted px-2 py-1 font-ui text-caption uppercase tracking-eyebrow text-signal-danger hover:bg-surface-2"
                :data-testid="`graph-delete-${g.id}`"
                @click="remove(g)"
              >
                Delete
              </button>
            </div>
          </div>
        </li>
      </ul>
    </div>
  </SettingsShell>
</template>
