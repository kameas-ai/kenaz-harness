<script setup lang="ts">
import { ref, computed, onMounted } from 'vue';
import { useHarnessClient } from '@/lib/harnessClientContext';
import { useEventStream } from '@/lib/useEventStream';
import type {
  BootstrapSource,
  ContextBootstrapRunStatus,
  ContextConnectorProgress,
} from '@/lib/harnessClient';

/**
 * BootstrapStep — the onboarding context-bootstrap step
 * (context-bootstrap-harness-integration WP07a).
 *
 * Flow:
 *   1. Interview: the user picks which connectors to learn from. The list
 *      is the connectors a run could actually read
 *      (contextBootstrap.sources(): recipe connectors whose MCP server is
 *      running), and NOTHING is ticked to begin with: consent is an
 *      affirmative act, never a pre-ticked box (GDPR Art. 7, Recital 32;
 *      HARNESSUI-016). With nothing connected the step says so instead of
 *      listing tools the user never connected.
 *   2. Run: "Start" calls onboarding.runBootstrap(consented), which kicks the
 *      engine and marks the bootstrap_run milestone when it finishes.
 *   3. Live progress: per-connector counts + phase, driven by the
 *      "contextbootstrap:progress" EventsEmit stream.
 *
 * Emits `done` with the run id when the run finishes.
 */

const emit = defineEmits<{
  (e: 'done', runID: string): void;
}>();

const client = useHarnessClient();

const sources = ref<BootstrapSource[]>([]);
const loading = ref(true);
const loadError = ref<string | null>(null);

onMounted(async () => {
  try {
    sources.value = await client.contextBootstrap.sources();
  } catch (e: unknown) {
    loadError.value = e instanceof Error ? e.message : String(e);
  } finally {
    loading.value = false;
  }
});

// Interview: which connectors the user consents to. Default: none.
const selected = ref<Set<string>>(new Set());

function toggle(id: string): void {
  const next = new Set(selected.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  selected.value = next;
}

const consented = computed<string[]>(() =>
  sources.value.map((s) => s.id).filter((id) => selected.value.has(id)),
);

// Live run status from the progress stream.
const status = ref<ContextBootstrapRunStatus | null>(null);
useEventStream<ContextBootstrapRunStatus>('contextbootstrap:progress', (s) => {
  status.value = s;
});

const running = ref(false);
const error = ref<string | null>(null);

const connectors = computed<ContextConnectorProgress[]>(() => status.value?.connectors ?? []);
const phase = computed<string>(() => status.value?.phase ?? 'idle');
const totalNodes = computed<number>(() => status.value?.total_nodes_written ?? 0);
const finished = computed<boolean>(() => phase.value === 'done' || phase.value === 'failed');

async function start(): Promise<void> {
  if (running.value || consented.value.length === 0) return;
  running.value = true;
  error.value = null;
  try {
    const runID = await client.onboarding.runBootstrap(consented.value);
    emit('done', runID);
  } catch (e: unknown) {
    error.value = e instanceof Error ? e.message : String(e);
  } finally {
    running.value = false;
  }
}
</script>

<template>
  <div class="flex flex-col gap-3" data-testid="bootstrap-step">
    <div class="flex flex-col gap-1">
      <span class="font-ui text-sm font-medium text-ink">Learn from your tools</span>
      <span class="font-ui text-xs text-ink-muted">
        Tick the connected tools the harness may read to build your context. Nothing is read unless you tick it.
      </span>
    </div>

    <p v-if="loading" class="font-ui text-xs text-ink-muted" data-testid="bootstrap-sources-loading">
      Checking which tools are connected…
    </p>
    <p
      v-else-if="loadError"
      class="font-ui text-xs text-signal-warn-text"
      data-testid="bootstrap-sources-error"
    >
      Could not list your connected tools: {{ loadError }}
    </p>
    <p
      v-else-if="sources.length === 0"
      class="font-ui text-xs text-ink-muted"
      data-testid="bootstrap-sources-empty"
    >
      No tools are connected yet, so there is nothing to learn from. Connect a tool in Capabilities first, or skip this step.
    </p>
    <ul v-else class="flex flex-col gap-1">
      <li
        v-for="src in sources"
        :key="src.id"
        class="flex items-center gap-2"
      >
        <input
          :id="`bootstrap-src-${src.id}`"
          type="checkbox"
          :checked="selected.has(src.id)"
          :disabled="running"
          :data-testid="`bootstrap-src-${src.id}`"
          @change="toggle(src.id)"
        />
        <label :for="`bootstrap-src-${src.id}`" class="font-ui text-sm text-ink">{{ src.label }}</label>
      </li>
    </ul>

    <div v-if="!running && !status && sources.length > 0">
      <button
        type="button"
        class="font-ui text-sm px-3 py-1.5 rounded-sm bg-accent text-surface-0 disabled:opacity-50"
        :disabled="consented.length === 0"
        data-testid="bootstrap-start"
        @click="start"
      >
        Start
      </button>
    </div>

    <!-- Starting indicator: shown after clicking Start but before the first
         progress event arrives (can be 10–30 s while the engine warms up). -->
    <p
      v-if="running && !status"
      class="font-ui text-xs text-ink-muted"
      data-testid="bootstrap-starting"
    >
      Starting…
    </p>

    <p v-if="error" class="font-ui text-xs text-signal-warn-text" data-testid="bootstrap-error">
      {{ error }}
    </p>

    <!-- Live run progress -->
    <div v-if="status" class="flex flex-col gap-2" data-testid="bootstrap-progress">
      <div class="flex items-center justify-between">
        <span class="font-ui text-xs text-ink-muted">Phase: {{ phase }}</span>
        <span class="font-ui text-xs text-ink-muted">{{ totalNodes }} nodes</span>
      </div>
      <p
        v-if="status.sharing_skipped"
        class="font-ui text-xs text-ink-muted"
        data-testid="bootstrap-sharing-skipped"
      >
        Saved on this device only. To share an entry with your team, open it in Knowledge › Curated and choose Share.
      </p>
      <ul class="flex flex-col gap-0.5">
        <li
          v-for="c in connectors"
          :key="c.connector_id"
          class="flex items-center justify-between font-ui text-xs"
          :data-testid="`bootstrap-connector-${c.connector_id}`"
        >
          <span class="text-ink">{{ c.label || c.connector_id }}</span>
          <span class="text-ink-muted tabular-nums">
            {{ c.status }} · {{ c.nodes_extracted }} nodes
          </span>
        </li>
      </ul>
      <p v-if="finished" class="font-ui text-xs text-ink-muted" data-testid="bootstrap-finished">
        {{ phase === 'failed' ? 'Run failed.' : 'Done.' }}
      </p>
    </div>
  </div>
</template>
