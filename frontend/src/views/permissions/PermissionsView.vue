<script setup lang="ts">
/**
 * PermissionsView — top-level page hosting the four family permission
 * panels (Bash, Filesystem, Credentials, Tools) under a tab strip.
 *
 * The route is `/permissions/:family?` so deep links can target a
 * specific family (e.g. `/permissions/fs`). When :family is missing or
 * unknown the view defaults to "bash".
 */

import type { Component } from 'vue';
import { PERMISSION_FAMILY_ICONS, AlertTriangle } from '@/shell/icons';
import { computed, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import SettingsShell from '@/views/settings/SettingsShell.vue';
import NotAvailableInServedMode from '@/components/ui/NotAvailableInServedMode.vue';
import { servedUnavailable } from '@/lib/servedCapabilities';
import PermissionDialsPanel from '@/components/settings/PermissionDialsPanel.vue';
import PolicyDefaultSetting from '@/components/permissions/PolicyDefaultSetting.vue';
import BashPermissionsPanel from '@/views/settings/BashPermissionsPanel.vue';
import FilesystemPermissionsPanel from '@/views/settings/FilesystemPermissionsPanel.vue';
import CredentialPermissionsPanel from '@/views/settings/CredentialPermissionsPanel.vue';
import ToolPermissionsPanel from '@/views/settings/ToolPermissionsPanel.vue';
import BlockedPermissionRequestsPanel from '@/views/settings/BlockedPermissionRequestsPanel.vue';

type Family = 'bash' | 'fs' | 'credential' | 'tool' | 'blocked';

const TABS: ReadonlyArray<{ id: Family; label: string; icon: Component }> = [
  { id: 'bash', label: 'Bash', icon: PERMISSION_FAMILY_ICONS.bash },
  { id: 'fs', label: 'Filesystem', icon: PERMISSION_FAMILY_ICONS.fs },
  { id: 'credential', label: 'Credentials', icon: PERMISSION_FAMILY_ICONS.credential },
  { id: 'tool', label: 'Tools', icon: PERMISSION_FAMILY_ICONS.tool },
  // model-scheduled-jobs-01PMSJ01 WP07: pending blocked_permission_requests
  // (denied filesystem writes/reads, including unattended scheduled runs
  // that had nobody to ask) — distinct from the "Allow always" grant lists
  // the other four tabs show.
  { id: 'blocked', label: 'Blocked', icon: AlertTriangle },
];

const route = useRoute();
const router = useRouter();

function isFamily(s: string): s is Family {
  return s === 'bash' || s === 'fs' || s === 'credential' || s === 'tool' || s === 'blocked';
}

const activeFamily = computed<Family>(() => {
  const raw = route.params.family;
  const v = typeof raw === 'string' ? raw : '';
  return isFamily(v) ? v : 'bash';
});

function selectTab(f: Family) {
  if (f === activeFamily.value) return;
  void router.replace(`/permissions/${f}`);
}

// Normalise a missing or unknown :family slug to the canonical /bash
// path so the URL always reflects the rendered tab. Guard the redirect
// to ONLY fire while we're still on the permissions route — without
// this guard, navigating away (e.g. to /settings) would clear
// route.params.family and the watch would shove the user right back
// into /permissions/bash.
watch(
  () => [route.name, route.params.family] as const,
  ([name, raw]) => {
    if (name !== 'permissions') return;
    const v = typeof raw === 'string' ? raw : '';
    if (!isFamily(v)) {
      void router.replace('/permissions/bash');
    }
  },
  { immediate: true },
);

// In the workbench the grant lists, dials and blocked-request queue have
// no served RPCs; say so once instead of showing raw transport errors in
// every panel (HARNESSUI-018).
const servedReason = servedUnavailable('nav.permissions');
</script>

<template>
  <SettingsShell
    v-if="servedReason"
    data-testid="permissions-view"
    number="06"
    section="SETTINGS"
    title="Permissions"
  >
    <NotAvailableInServedMode feature="Permissions" :reason="servedReason" />
  </SettingsShell>
  <SettingsShell
    v-else
    data-testid="permissions-view"
    number="06"
    section="SETTINGS"
    title="Permissions"
    subtitle="Saved “Allow always” grants for bash, filesystem, credentials, and tools. Revoke a row to re-prompt the next time the harness sees that resource."
  >
    <div class="px-6 pt-4 pb-2 border-b border-border-muted">
      <!-- Launch spec L09: the host policy default. -->
      <PolicyDefaultSetting class="mb-4" />
      <PermissionDialsPanel />
    </div>

    <div class="px-6 pt-4">
      <div
        class="flex items-center gap-1 border-b border-border-muted"
        role="tablist"
        aria-label="Permission families"
        data-testid="permissions-tablist"
      >
        <button
          v-for="tab in TABS"
          :key="tab.id"
          type="button"
          role="tab"
          :aria-selected="activeFamily === tab.id"
          :class="[
            'px-3 py-2 -mb-px font-ui text-caption uppercase tracking-eyebrow border-b-2 transition-colors',
            activeFamily === tab.id
              ? 'border-accent text-accent-text'
              : 'border-transparent text-ink-muted hover:text-ink',
          ]"
          :data-testid="`permissions-tab-${tab.id}`"
          @click="selectTab(tab.id)"
        >
          <component :is="tab.icon" class="mr-1 inline-block align-[-1px]" :size="12" aria-hidden="true" />
          {{ tab.label }}
        </button>
      </div>
      <div class="mt-4" role="tabpanel">
        <BashPermissionsPanel v-if="activeFamily === 'bash'" />
        <FilesystemPermissionsPanel v-else-if="activeFamily === 'fs'" />
        <CredentialPermissionsPanel v-else-if="activeFamily === 'credential'" />
        <ToolPermissionsPanel v-else-if="activeFamily === 'tool'" />
        <BlockedPermissionRequestsPanel v-else-if="activeFamily === 'blocked'" />
      </div>
    </div>
  </SettingsShell>
</template>
