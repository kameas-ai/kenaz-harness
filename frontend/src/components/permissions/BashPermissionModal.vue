<script setup lang="ts">
/**
 * BashPermissionModal — permission modal for bash command requests.
 *
 * Subscribes to `bash:permission-pending` via useEventStream.
 * Queues up to 5 pending requests; overflow auto-denies with a toast
 * (lib/permissionOverflow.ts).
 *
 * Dangerous-tier ops disable "Allow always" unless the user has
 * enabled Settings.PermissionCacheDangerousOps.
 *
 * Reconciles against Permissions_ListPending on mount (WP03) — a
 * reload does not un-park the goroutine backing a bash prompt, only
 * the frontend's memory of it. See usePermissionReconcile's doc
 * comment for the full contract.
 */

import { computed, onMounted, ref } from 'vue';
import BasePermissionModal from './BasePermissionModal.vue';
import { useEventStream } from '@/lib/useEventStream';
import { useHarnessClient } from '@/lib/harnessClientContext';
import { usePermissionReconcile } from '@/lib/usePermissionReconcile';
import { denyOverflow } from '@/lib/permissionOverflow';
import type { PermissionRequest } from '@/lib/types';

const MAX_QUEUE = 5;

const client = useHarnessClient();
const queue = ref<PermissionRequest[]>([]);
const cacheDangerousOps = ref(false);

const reconcile = usePermissionReconcile(client, 'bash', queue, MAX_QUEUE);
onMounted(() => {
  void reconcile();
});

// Load the dangerous-ops override flag on mount
void client.settings.getPermissionCacheDangerousOps().then((v) => {
  cacheDangerousOps.value = v;
}).catch(() => {});

useEventStream<PermissionRequest>('bash:permission-pending', (payload) => {
  if (!payload || !payload.request_id) return;
  if (queue.value.some((q) => q.request_id === payload.request_id)) return;
  if (queue.value.length >= MAX_QUEUE) {
    // Overflow: auto-deny
    denyOverflow(client, payload);
    return;
  }
  queue.value = [...queue.value, payload];
});

const head = computed<PermissionRequest | null>(() => queue.value[0] ?? null);

// A command name the policy file cannot carry (control characters,
// invalid UTF-8, a reserved id) is never saved by the backend, so the
// button is disabled rather than quietly behaving as "Allow once".
const allowAlwaysUnavailable = computed(
  () => head.value?.surface?.bash?.allow_always_unavailable === true,
);

// A chained command (`a; b`, `a | b`, `$(…)`) runs more than the one
// command a saved grant would name, so the backend writes no grant for it.
const chained = computed(() => head.value?.surface?.bash?.chained === true);

const allowAlwaysEnabled = computed(() => {
  // The label already says "unavailable for chained commands"; the
  // button must be disabled to match (HARNESSUI-007). The backend writes
  // no grant for a chained line, so an enabled button would act as
  // "Allow once" under an "Allow always" label.
  if (chained.value) return false;
  if (allowAlwaysUnavailable.value) return false;
  if (!head.value?.dangerous_tier) return true;
  return cacheDangerousOps.value;
});

const allowAlwaysLabel = computed(() => {
  if (chained.value) {
    return 'Allow always (unavailable for chained commands)';
  }
  if (allowAlwaysUnavailable.value) {
    return 'Allow always (unavailable for this command name)';
  }
  if (head.value?.dangerous_tier && !cacheDangerousOps.value) {
    return 'Allow always (disabled for dangerous ops)';
  }
  return 'Allow always';
});

const allowAlwaysDisabledTitle = computed(() => {
  if (chained.value) {
    return 'A permanent rule covers one command. This line runs several, so it can only be allowed once.';
  }
  return allowAlwaysUnavailable.value
    ? 'This command name cannot be saved as a permanent rule. Allow once instead.'
    : undefined;
});

function onResolved(requestID: string) {
  queue.value = queue.value.filter((q) => q.request_id !== requestID);
}

defineExpose({ queue, reconcile });
</script>

<template>
  <BasePermissionModal
    family-icon="bash"
    family-label="Bash command"
    :request="head"
    :queue-length="queue.length"
    :allow-always-enabled="allowAlwaysEnabled"
    :allow-always-label="allowAlwaysLabel"
    :allow-always-disabled-title="allowAlwaysDisabledTitle"
    data-testid="bash-permission-modal"
    @resolved="onResolved"
  />
</template>
