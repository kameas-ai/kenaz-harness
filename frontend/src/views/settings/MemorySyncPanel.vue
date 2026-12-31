<script setup lang="ts">
/**
 * MemorySyncPanel — Settings → Sync → "Learned memory across devices"
 * (memory-sync-01MEMSY01 WP08, Fleet contract H9).
 *
 * Opt-in sync of learned memory (global + long-term scopes) between the
 * user's own devices. Synced notes are server-readable (encrypted in
 * transit and at rest, not end-to-end); the disclosure says who can read
 * them. The whole section is hidden unless the
 * memory_sync capability is present; it is off until the user accepts the
 * disclosure. Disabling keeps Fleet's copy unless the user also asks to
 * delete it, which needs the literal confirmation "forget-all".
 *
 * Org control (owner rule 2026-12-08): when Fleet says the org sets memory
 * sync (status.orgControlled), the member has no say. The turn-on flow and
 * the off switch are hidden and the panel says the organization sets it; the
 * device follows Fleet. An erase the member already asked for still finishes
 * (a data right), and the panel says so while it is pending.
 */
import { computed, onMounted, ref } from 'vue';
import { useHarnessClient } from '@/lib/useHarnessAPI';
import type { MemorySyncStatus } from '@/lib/types';
import OrgPausedBanner from '@/components/ui/OrgPausedBanner.vue';
import MemoryAccessNotice from '@/views/settings/MemoryAccessNotice.vue';
import { MEMORY_SYNC_DISCLOSURE_POINTS } from '@/views/settings/memorySyncDisclosure';

const client = useHarnessClient();

const status = ref<MemorySyncStatus | null>(null);
const busy = ref(false);
const errorMsg = ref('');
const consentChecked = ref(false);
const scopeLongTerm = ref(true);
const scopeGlobal = ref(true);
const confirmingDisable = ref(false);
const deleteFromFleet = ref(false);
const confirmText = ref('');
const eraseConfirmText = ref('');

async function refresh() {
  try {
    status.value = await client.fleet.memorySyncStatus();
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  }
}

onMounted(refresh);

// A staff org pause (kenaz-fleet PR 206) withholds memory_sync, but the panel
// stays visible: it shows the paused state and keeps the data-rights
// actions (turn off, delete from Fleet) — forget-all stays open while paused.
const paused = computed(() => !!status.value?.orgPaused);
const orgControlled = computed(() => !!status.value?.orgControlled);
const visible = computed(
  () => !!status.value?.wired && (!!status.value?.entitled || paused.value),
);
const chosenScopes = computed(() => {
  const out: string[] = [];
  if (scopeLongTerm.value) out.push('long_term');
  if (scopeGlobal.value) out.push('global');
  return out;
});
const canEnable = computed(
  () => consentChecked.value && chosenScopes.value.length > 0 && !busy.value,
);
const canConfirmDisable = computed(
  () => !busy.value && (!deleteFromFleet.value || confirmText.value === 'forget-all'),
);

function scopeLabel(s: string): string {
  return s === 'long_term' ? 'Long-term' : s === 'global' ? 'Global' : s;
}

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MiB`;
}

const laneLine = computed<string>(() => {
  const l = status.value?.lane;
  if (!l) return '';
  switch (l.status) {
    case 'ok':
      return 'Syncing normally.';
    case 'degraded':
      if (l.reason === 'clock_in_future')
        return "Paused — this computer's clock is ahead of Fleet. Fix the system clock to resume.";
      if (l.reason === 'rate_limited') return 'Fleet asked us to slow down; retrying shortly.';
      return `Not syncing right now (${l.reason ?? 'error'}); retrying automatically.`;
    case 'off':
      if (l.reason === 'org_paused') return ''; // the paused banner speaks for it
      if (l.reason === 'signed_out') return 'Sign in to Fleet to sync.';
      if (l.reason === 'disabled_on_fleet') return 'Turned off from another device.';
      return '';
    default:
      return 'Waiting for the first sync.';
  }
});

async function enable() {
  if (!canEnable.value || !status.value) return;
  busy.value = true;
  errorMsg.value = '';
  try {
    status.value = await client.fleet.memorySyncEnable(
      chosenScopes.value,
      status.value.currentConsentVersion,
    );
    consentChecked.value = false;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    busy.value = false;
  }
}

// Wording from legal D164. The singular form only adjusts the grammar.
const olderNotesLine = computed<string>(() => {
  const n = status.value?.olderNotes ?? 0;
  const account = status.value?.olderNotesAccount ?? 'this account';
  return n === 1
    ? `1 older note on this device will sync to ${account}. If it isn't yours, turn off memory sync before continuing.`
    : `${n} older notes on this device will sync to ${account}. If they aren't yours, turn off memory sync before continuing.`;
});

// Org control: the member can't turn sync off, but erasing their notes from
// Fleet stays available (a data right). The backend sends no opt-out; sync
// follows the organization again once the erase has finished.
const orgEraseConfirmText = ref('');
const canOrgErase = computed(() => !busy.value && orgEraseConfirmText.value === 'forget-all');

async function runOrgErase() {
  if (!canOrgErase.value) return;
  busy.value = true;
  errorMsg.value = '';
  try {
    status.value = await client.fleet.memorySyncDisable(true, 'forget-all');
    orgEraseConfirmText.value = '';
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
    await refresh();
  } finally {
    busy.value = false;
  }
}

async function runInheritedErase() {
  busy.value = true;
  errorMsg.value = '';
  try {
    status.value = await client.fleet.memorySyncDisable(true, eraseConfirmText.value);
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
    await refresh(); // the backend may have moved on: sync can be off by now
  } finally {
    busy.value = false;
  }
}

async function dismissNotice(notice: 'inherited_erase' | 'inherited_opt_out' | 'disclosure_update') {
  busy.value = true;
  errorMsg.value = '';
  try {
    status.value = await client.fleet.memorySyncDismissNotice(notice);
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    busy.value = false;
  }
}

// The corrected disclosure (v0.106.2) only shows while sync is off, so members
// who turned sync on under the earlier text get it once here. Informational:
// acknowledging it records an ack for this account, which is also sent to
// Fleet as a re-acknowledgement; it changes nothing about sync.
const showDisclosureUpdate = computed(
  () => !!status.value?.enabled && !status.value?.disclosureAcked,
);

async function continueOlderNotes() {
  busy.value = true;
  errorMsg.value = '';
  try {
    status.value = await client.fleet.memorySyncContinueOlderNotes();
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
  } finally {
    busy.value = false;
  }
}

function startDisable() {
  confirmingDisable.value = true;
  deleteFromFleet.value = false;
  confirmText.value = '';
}

async function confirmDisable() {
  if (!canConfirmDisable.value) return;
  busy.value = true;
  errorMsg.value = '';
  try {
    status.value = await client.fleet.memorySyncDisable(
      deleteFromFleet.value,
      deleteFromFleet.value ? confirmText.value : '',
    );
    confirmingDisable.value = false;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : String(err);
    await refresh(); // the backend may have moved on: sync can be off by now
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <section v-if="visible && status" class="space-y-3" data-testid="memory-sync-panel">
    <h2 class="font-ui text-caption uppercase tracking-eyebrow text-ink-subtle">
      Learned memory across devices
    </h2>

    <OrgPausedBanner v-if="paused" force :category="status.pausedCategory" />

    <!-- The memory-access notice (legal D168(2)). Renders nothing until Fleet
         serves a text; while it is unread, uploads wait on this device. -->
    <p v-if="status.noticeHold" class="text-small text-signal-warn" data-testid="memory-sync-notice-hold">
      Uploads are waiting. Your notes stay on this device until then.
    </p>
    <MemoryAccessNotice @changed="refresh" />

    <p v-if="status.localErasePending" class="text-small text-signal-warn" data-testid="memory-sync-local-erase-pending">
      Your notes were erased from Kameas Fleet but not yet from this device. It will keep trying.
    </p>

    <!-- Org control: the organization sets memory sync; no member switch. -->
    <p v-if="orgControlled" class="text-small" data-testid="memory-sync-org-controlled">
      {{ status.enabled ? 'Memory sync is on, set by your organization.' : 'Memory sync is off, set by your organization.' }}
    </p>
    <p
      v-if="orgControlled && status.forgetAllPending"
      class="text-small text-signal-warn"
      data-testid="memory-sync-org-erase-pending"
    >
      Erasing your notes from Kameas Fleet. Sync follows your organization's setting once that's done.
    </p>

    <!-- Org control: erase-only (no turn-off). A data right; sync follows the
         organization again once the erase has finished. -->
    <div
      v-if="orgControlled && !status.forgetAllPending && !status.localErasePending && !status.inheritedErase"
      class="space-y-2 rounded-sm border border-border-muted p-3 text-small"
      data-testid="memory-sync-org-erase"
    >
      <p>
        Erase all my memory notes from Kameas Fleet, this device and my other devices when they
        next sync. Notes you made while signed out stay. Your organization's memory sync setting
        doesn't change.
      </p>
      <label for="memory-sync-org-erase-confirm" class="block text-ink-muted">
        Type <code>forget-all</code> to confirm.
      </label>
      <input
        id="memory-sync-org-erase-confirm"
        v-model="orgEraseConfirmText"
        type="text"
        autocomplete="off"
        class="w-48 rounded-sm border border-border-muted bg-surface-1 px-2 py-1 font-mono"
        data-testid="memory-sync-org-erase-confirm-text"
      />
      <div>
        <button
          type="button"
          class="px-3 py-1.5 rounded-sm border border-border-muted text-caption uppercase tracking-eyebrow hover:bg-surface-2 disabled:opacity-50 disabled:cursor-not-allowed"
          :disabled="!canOrgErase"
          data-testid="memory-sync-org-erase-run"
          @click="runOrgErase"
        >
          Erase my notes
        </button>
      </div>
    </div>

    <!-- Requests an earlier version left unfinished. Wording from legal. -->
    <div
      v-if="status.inheritedOptOut && !orgControlled"
      class="space-y-2 rounded-sm border border-border-muted p-3 text-small"
      data-testid="memory-sync-inherited-opt-out"
    >
      <p>Memory sync was turned off by an earlier request that hadn't finished. You can turn it back on here.</p>
      <button
        type="button"
        class="px-3 py-1.5 text-caption uppercase tracking-eyebrow text-ink-subtle hover:text-accent-text"
        :disabled="busy"
        data-testid="memory-sync-inherited-opt-out-dismiss"
        @click="dismissNotice('inherited_opt_out')"
      >
        Dismiss
      </button>
    </div>
    <div
      v-if="status.inheritedErase"
      class="space-y-2 rounded-sm border border-border-muted p-3 text-small"
      data-testid="memory-sync-inherited-erase"
    >
      <p>
        An earlier request to erase your notes didn't finish. If you still want that, run it again.
        It erases your notes from Kameas Fleet and this device.
      </p>
      <p v-if="status.enabled" data-testid="memory-sync-erase-warning">
        Turning this off stops syncing on all your devices.
      </p>
      <label for="memory-sync-erase-confirm" class="block text-ink-muted">
        Type <code>forget-all</code> to confirm.
      </label>
      <input
        id="memory-sync-erase-confirm"
        v-model="eraseConfirmText"
        type="text"
        autocomplete="off"
        class="w-48 rounded-sm border border-border-muted bg-surface-1 px-2 py-1 font-mono"
        data-testid="memory-sync-erase-confirm-text"
      />
      <div class="flex gap-2">
        <button
          type="button"
          class="px-3 py-1.5 rounded-sm border border-border-muted text-caption uppercase tracking-eyebrow hover:bg-surface-2"
          :disabled="busy || eraseConfirmText !== 'forget-all'"
          data-testid="memory-sync-erase-run"
          @click="runInheritedErase"
        >
          Erase
        </button>
        <button
          type="button"
          class="px-3 py-1.5 text-caption uppercase tracking-eyebrow text-ink-subtle hover:text-accent-text"
          :disabled="busy"
          data-testid="memory-sync-inherited-erase-dismiss"
          @click="dismissNotice('inherited_erase')"
        >
          Dismiss
        </button>
      </div>
    </div>

    <!-- Off: disclosure + scope choice + consent. Turning sync ON is a paid
         action, so it is not offered while paused. -->
    <div v-if="!status.enabled && !paused && !orgControlled" class="space-y-3" data-testid="memory-sync-off">
      <div class="text-small text-ink-muted space-y-1.5" data-testid="memory-sync-disclosure">
        <p>
          When on, the memories this harness has learned in the scopes you pick are copied to
          Fleet and to your other signed-in devices, so they follow you.
        </p>
        <ul class="list-disc pl-5 space-y-0.5">
          <li
            v-for="point in MEMORY_SYNC_DISCLOSURE_POINTS"
            :key="point.id"
            :data-testid="`memory-sync-disclosure-${point.id}`"
          >
            {{ point.text }}
          </li>
          <li>Session memory never leaves this device. Project memory does not sync yet.</li>
          <li>
            Memory text, titles, pins and file paths are sent; embeddings are not (each device
            builds its own). Anything that looks like a credential is refused and stays local.
          </li>
          <li>
            Turning this off keeps Fleet's copy. To erase your notes from Fleet and this device, do
            that here first, or turn sync back on later to do it.
          </li>
        </ul>
      </div>
      <fieldset class="flex gap-4 text-small" data-testid="memory-sync-scopes">
        <legend class="sr-only">Scopes to sync</legend>
        <label class="flex items-center gap-1.5">
          <input v-model="scopeLongTerm" type="checkbox" data-testid="memory-sync-scope-long_term" />
          Long-term
        </label>
        <label class="flex items-center gap-1.5">
          <input v-model="scopeGlobal" type="checkbox" data-testid="memory-sync-scope-global" />
          Global
        </label>
      </fieldset>
      <label class="flex items-start gap-2 text-small">
        <input v-model="consentChecked" type="checkbox" data-testid="memory-sync-consent" />
        <span>I understand what syncs and want to turn this on.</span>
      </label>
      <button
        type="button"
        class="px-3 py-1.5 rounded-sm border border-border-muted text-caption uppercase tracking-eyebrow hover:bg-surface-2 disabled:opacity-50 disabled:cursor-not-allowed"
        :disabled="!canEnable"
        data-testid="memory-sync-enable"
        @click="enable"
      >
        Turn on memory sync
      </button>
    </div>

    <!-- On: readout + disable (the disable / delete-from-Fleet path stays
         enabled while paused). -->
    <div v-else-if="status.enabled" class="space-y-2 text-small" data-testid="memory-sync-on">
      <div
        v-if="showDisclosureUpdate"
        class="space-y-2 rounded-sm border border-border-muted p-3"
        data-testid="memory-sync-disclosure-update"
      >
        <h3 class="font-medium">What changed about memory sync</h3>
        <ul class="list-disc pl-5 space-y-0.5 text-ink-muted">
          <li
            v-for="point in MEMORY_SYNC_DISCLOSURE_POINTS"
            :key="point.id"
            :data-testid="`memory-sync-disclosure-update-${point.id}`"
          >
            {{ point.text }}
          </li>
        </ul>
        <p v-if="!orgControlled" class="text-ink-muted">You can turn sync off at any time below.</p>
        <button
          type="button"
          class="px-3 py-1.5 rounded-sm border border-border-muted text-caption uppercase tracking-eyebrow hover:bg-surface-2 disabled:opacity-50 disabled:cursor-not-allowed"
          :disabled="busy"
          data-testid="memory-sync-disclosure-update-ack"
          @click="dismissNotice('disclosure_update')"
        >
          I have read this
        </button>
      </div>
      <p data-testid="memory-sync-scopes-on">
        Syncing: {{ status.scopes.map(scopeLabel).join(', ') || '—' }}
      </p>
      <p v-if="!paused" class="text-ink-muted" data-testid="memory-sync-usage">
        On Fleet: {{ status.liveRecords }} of {{ status.maxRecords }} memories,
        {{ formatBytes(status.liveBytes) }} of {{ formatBytes(status.maxBytes) }}.
        <span v-if="status.pendingCount > 0">{{ status.pendingCount }} waiting to sync.</span>
      </p>
      <p
        v-if="status.blockedCount > 0"
        class="text-signal-warn"
        data-testid="memory-sync-blocked"
      >
        {{ status.blockedCount }} {{ status.blockedCount === 1 ? 'memory stays' : 'memories stay' }}
        on this device only — Fleet refused {{ status.blockedCount === 1 ? 'it' : 'them' }}
        (for example, content that looks like a credential). They are marked in Learned.
      </p>
      <div
        v-if="status.olderNotes > 0"
        class="space-y-2 rounded-sm border border-border-muted p-3"
        data-testid="memory-sync-older-notes"
      >
        <p>{{ olderNotesLine }}</p>
        <button
          type="button"
          class="px-3 py-1.5 rounded-sm border border-border-muted text-caption uppercase tracking-eyebrow hover:bg-surface-2"
          :disabled="busy"
          data-testid="memory-sync-older-notes-continue"
          @click="continueOlderNotes"
        >
          Continue
        </button>
      </div>
      <p v-if="laneLine" class="text-ink-muted" data-testid="memory-sync-lane">{{ laneLine }}</p>
      <p v-if="status.fleetError" class="text-ink-muted" data-testid="memory-sync-fleet-error">
        Could not read Fleet settings: {{ status.fleetError }}
      </p>

      <button
        v-if="!confirmingDisable && !orgControlled"
        type="button"
        class="px-3 py-1.5 rounded-sm border border-border-muted text-caption uppercase tracking-eyebrow hover:bg-surface-2"
        data-testid="memory-sync-disable"
        @click="startDisable"
      >
        Turn off memory sync
      </button>
      <div
        v-else-if="!orgControlled"
        class="space-y-2 rounded-sm border border-border-muted p-3"
        data-testid="memory-sync-disable-confirm"
      >
        <p>
          Turning this off stops syncing on all your devices. Fleet keeps its copy unless you also
          erase your notes.
        </p>
        <label class="flex items-center gap-2">
          <input v-model="deleteFromFleet" type="checkbox" data-testid="memory-sync-delete-fleet" />
          Also erase all my memory notes, from Kameas Fleet, this device and my other devices when
          they next sync. Notes you made while signed out stay.
        </label>
        <div v-if="deleteFromFleet" class="space-y-1">
          <label for="memory-sync-confirm" class="block text-ink-muted">
            Type <code>forget-all</code> to confirm.
          </label>
          <input
            id="memory-sync-confirm"
            v-model="confirmText"
            type="text"
            autocomplete="off"
            class="w-48 rounded-sm border border-border-muted bg-surface-1 px-2 py-1 font-mono"
            data-testid="memory-sync-confirm-text"
          />
        </div>
        <div class="flex gap-2">
          <button
            type="button"
            class="px-3 py-1.5 rounded-sm border border-border-muted text-caption uppercase tracking-eyebrow hover:bg-surface-2 disabled:opacity-50 disabled:cursor-not-allowed"
            :disabled="!canConfirmDisable"
            data-testid="memory-sync-disable-confirm-button"
            @click="confirmDisable"
          >
            {{ deleteFromFleet ? 'Turn off and erase' : 'Turn off' }}
          </button>
          <button
            type="button"
            class="px-3 py-1.5 text-caption uppercase tracking-eyebrow text-ink-subtle hover:text-accent-text"
            data-testid="memory-sync-disable-cancel"
            @click="confirmingDisable = false"
          >
            Cancel
          </button>
        </div>
      </div>
    </div>

    <p class="text-small text-ink-muted" data-testid="memory-sync-signed-out-note">
      Notes you make while signed out stay on this device and don't sync.
    </p>
    <p
      v-if="(status.unresolvedNotes ?? 0) > 0"
      class="text-small text-ink-muted"
      data-testid="memory-sync-unresolved"
    >
      {{ status.unresolvedNotes }} {{ status.unresolvedNotes === 1 ? 'note stays' : 'notes stay' }} on this device only.
    </p>

    <p v-if="errorMsg" class="text-small text-signal-danger" data-testid="memory-sync-error">{{ errorMsg }}</p>
  </section>
</template>
