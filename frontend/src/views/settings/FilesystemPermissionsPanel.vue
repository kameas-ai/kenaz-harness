<script setup lang="ts">
/**
 * FilesystemPermissionsPanel — Settings panel for filesystem grants.
 */

import { PERMISSION_FAMILY_ICONS } from '@/shell/icons';
import { ref } from 'vue';
import PermissionList from '@/components/permissions/PermissionList.vue';
import { useHarnessClient } from '@/lib/harnessClientContext';
import type { PermissionGrant } from '@/lib/types';

const client = useHarnessClient();
const listRef = ref<InstanceType<typeof PermissionList> | null>(null);
const resetting = ref(false);
const resetError = ref<string | null>(null);

async function resetAll() {
  if (!window.confirm('Revoke ALL filesystem grants? This will re-prompt on future filesystem operations.')) {
    return;
  }
  resetting.value = true;
  resetError.value = null;
  try {
    const all: PermissionGrant[] = await client.permissions.listGrants('fs');
    for (const g of all) {
      await client.permissions.revokeGrant(g.id);
    }
    await listRef.value?.refresh();
  } catch (err) {
    resetError.value = err instanceof Error ? err.message : String(err);
  } finally {
    resetting.value = false;
  }
}
</script>

<template>
  <section data-testid="filesystem-permissions-panel">
    <div class="flex items-center justify-between">
      <h2 class="font-ui text-caption uppercase tracking-eyebrow text-ink-subtle">
        <component :is="PERMISSION_FAMILY_ICONS.fs" :size="14" class="inline-block mr-1.5 align-[-2px]" aria-hidden="true" />Filesystem permissions
      </h2>
      <button
        type="button"
        class="rounded-sm border border-signal-danger px-2 py-1 font-ui text-caption uppercase tracking-eyebrow text-signal-danger hover:bg-signal-danger hover:text-white disabled:opacity-50 transition-colors"
        :disabled="resetting"
        data-testid="filesystem-permissions-reset-all"
        @click="resetAll"
      >
        Reset all
      </button>
    </div>
    <p class="mt-1 font-ui text-caption text-ink-subtle">
      Saved "Allow always" grants for filesystem operations. Revoking re-prompts on next call.
    </p>
    <div
      v-if="resetError"
      class="mt-2 rounded-sm border border-signal-danger bg-surface-1 px-3 py-2 font-ui text-small text-signal-danger"
      role="alert"
    >
      {{ resetError }}
    </div>
    <div class="mt-2">
      <PermissionList ref="listRef" family="fs" />
    </div>
  </section>
</template>
