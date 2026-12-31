<script setup lang="ts">
/**
 * FleetHealthChip — persistent fleet health indicator in the LegendBar.
 *
 * Shows a small labeled chip with the config source and, when non-empty,
 * the last error as a tooltip. The chip is hidden when fleet is not
 * configured in this build (configDistributionEnabled=false) so OSS users
 * don't see a fleet indicator that has no meaning for them.
 *
 * States displayed (configSource from Settings_FleetHealth):
 *   fleet          — the server's latest signed bundle is applied, or it
 *                    confirmed the cached one is current (green)
 *   cache          — a bundle restored from disk this launch that the server
 *                    has not yet revalidated (yellow)
 *   default-deny   — no bundle is in force. FleetHealth.configDenyReason
 *                    says why, and the label carries it: "fetch failing"
 *                    (the fleet server was unreachable or answered with an
 *                    error — warn), "bundle rejected" (warn), "not signed in"
 *                    (no session now), "checking" (a poll is under way: the
 *                    first since start, or the one a sign-in woke), "poller off";
 *                    plain "default-deny" when polls ran cleanly with
 *                    nothing applied, or the backend predates the field
 *                    (muted otherwise)
 *   unknown-key    — latest bundle signed with a key this build never pinned;
 *                    the install must update (warn)
 *   paused         — a Kameas-staff "pause paid features" hold is on the org
 *                    (kenaz-fleet PR 206); the last applied bundle stays in
 *                    force. Overrides the config source (warn), never upsell.
 * "no-key" never renders: the chip is hidden whenever distribution is off,
 * which is exactly when FleetHealth reports it.
 *
 * (fleet-integrity-observability WP10 / FR-010)
 *
 * Freshness: fleetHealth is read once per fleet:session-changed snapshot
 * (the fleetSession store also re-reads on window focus, which lands here
 * through the same watch) and every 60s while mounted, for applies that
 * change no session field.
 */
import { ref, onMounted, onBeforeUnmount, computed, watch } from 'vue';
import { useHarnessClient } from '@/lib/useHarnessAPI';
import type { FleetConfigDenyReason, FleetHealthView } from '@/lib/types';
import { useFleetSession } from '@/lib/fleetSession';
import { ORG_PAUSED_TITLE, orgPausedCategoryLine } from '@/lib/orgPausedCopy';

const client = useHarnessClient();
const { orgPaused, pausedCategory, session } = useFleetSession(client);

const health = ref<FleetHealthView | null>(null);

/** Re-read interval while mounted (backstop for event-less applies). */
const FLEET_HEALTH_REFRESH_MS = 60_000;

let readSeq = 0;
async function refreshHealth(): Promise<void> {
  const mySeq = ++readSeq;
  try {
    const v = await client.settings.fleetHealth();
    if (mySeq === readSeq) health.value = v;
  } catch {
    // Best-effort — keep the last answer (or stay hidden if there is none).
  }
}

// Every pushed fleet-session snapshot is a fleet transition worth a re-read.
watch(session, () => void refreshHealth());

let interval: ReturnType<typeof setInterval> | null = null;

onMounted(() => {
  void refreshHealth();
  interval = setInterval(() => void refreshHealth(), FLEET_HEALTH_REFRESH_MS);
});

onBeforeUnmount(() => {
  if (interval) clearInterval(interval);
  interval = null;
});

// Chip is visible only when the binary has a signing key wired.
const visible = computed(() =>
  health.value !== null && health.value.configDistributionEnabled,
);

const isDefaultDeny = (src: string) => src === 'default-deny' || src === 'default-deny-degraded';

// Why no bundle is in force (default-deny only; "" from older backends).
const denyReason = computed<FleetConfigDenyReason>(() =>
  isDefaultDeny(health.value?.configSource ?? '') ? (health.value?.configDenyReason ?? '') : '',
);

// Short suffix the label carries for each deny reason.
const DENY_REASON_LABEL: Record<FleetConfigDenyReason, string> = {
  '': '',
  'none-applied': '',
  'fetch-failed': 'fetch failing',
  'bundle-rejected': 'bundle rejected',
  'signed-out': 'not signed in',
  checking: 'checking',
  'poller-not-running': 'poller off',
};

// Tooltip sentence for each deny reason. Every clause names something the
// backend checked (core/rpc/views/settings/fleet.go configDenyReason).
const DENY_REASON_TEXT: Record<FleetConfigDenyReason, string> = {
  '':
    'no fleet config bundle is in force on this device (none has been applied, or the config poller is not running)',
  'none-applied': 'no fleet config bundle has been applied on this device',
  'fetch-failed':
    'the last attempt to fetch this device\'s config bundle from the fleet server failed (the server could not be reached or answered with an error; the last error says which), so no bundle is in force and the poller retries automatically',
  'bundle-rejected':
    'a config bundle was rejected (it failed verification, was malformed or too large, or a cached copy did not re-apply cleanly), so nothing from it is in force',
  'signed-out': 'there is no fleet session on this device, so no config bundle is fetched',
  checking: 'a config check is under way and has not finished yet, so no bundle is in force',
  'poller-not-running': 'the fleet config poller is not running, so no bundle is in force',
};

// Color class based on configSource.
const chipClass = computed(() => {
  if (orgPaused.value) return 'text-signal-warn border-signal-warn/30 bg-signal-warn/10';
  const src = health.value?.configSource ?? '';
  if (src === 'fleet') return 'text-signal-ok border-signal-ok/30 bg-signal-ok/10';
  if (src.startsWith('stale') || src === 'cache' || src === 'unknown-key')
    return 'text-signal-warn border-signal-warn/30 bg-signal-warn/10';
  if (denyReason.value === 'fetch-failed' || denyReason.value === 'bundle-rejected')
    return 'text-signal-warn border-signal-warn/30 bg-signal-warn/10';
  return 'text-ink-muted border-border-muted';
});

// Short label for the chip.
const label = computed(() => {
  if (orgPaused.value) return 'paused by org';
  const src = health.value?.configSource ?? '';
  if (src === 'fleet') return 'fleet';
  if (src === 'stale-cache' || src === 'cache') return 'cached';
  if (isDefaultDeny(src)) {
    const why = DENY_REASON_LABEL[denyReason.value] ?? '';
    return why ? `default-deny — ${why}` : 'default-deny';
  }
  if (src === 'unknown-key') return 'unknown key — update';
  return src || 'fleet?';
});

// What each state means, in words.
const stateDescription = computed(() => {
  const src = health.value?.configSource ?? '';
  if (src === 'fleet')
    return "Fleet: live — your fleet server's latest signed config bundle is in force.";
  if (src === 'stale-cache' || src === 'cache')
    return 'Fleet: cached — the last verified bundle is in force; the fleet server has not confirmed it is current since this launch.';
  if (isDefaultDeny(src)) {
    const why = DENY_REASON_TEXT[denyReason.value] ?? DENY_REASON_TEXT[''];
    return `Fleet: default-deny — ${why}; fleet-gated features stay off.`;
  }
  if (src === 'unknown-key')
    return 'Fleet: the latest bundle was signed with a key this build does not trust — update the app.';
  return `Fleet: ${label.value}`;
});

// What is in force: bundle id, when it was applied, and the fleet rules
// (fleet-policy push-down). Empty when the backend predates those fields.
const appliedLine = computed(() => {
  const h = health.value;
  if (!h || !h.lastAppliedId) return '';
  const when = h.lastAppliedAt ? ` at ${h.lastAppliedAt}` : '';
  const rules = h.fleetCedarRules?.length ?? 0;
  const parts: string[] = [];
  if (rules > 0) parts.push(`${rules} fleet Cedar rule${rules === 1 ? '' : 's'}`);
  if (h.mcpAllowlistActive) parts.push('fleet MCP allow-list');
  const active =
    h.fleetRulesActive === undefined
      ? ''
      : parts.length > 0
        ? ` In force: ${parts.join(', ')}.`
        : ' No fleet rules in force.';
  return ` Bundle #${h.lastAppliedId} applied${when}.${active}`;
});

// Tooltip text.
const tooltip = computed(() => {
  if (orgPaused.value) return `${ORG_PAUSED_TITLE}. ${orgPausedCategoryLine(pausedCategory.value)}`;
  const base = stateDescription.value + appliedLine.value;
  const err = health.value?.configLastError;
  // "signed-out": any error left over is from an earlier poll, not why
  // nothing is in force now.
  if (err && denyReason.value !== 'signed-out') return `${base} Last error: ${err}`;
  return base;
});
</script>

<template>
  <span
    v-if="visible"
    class="text-eyebrow px-1.5 py-0.5 rounded border min-w-0 truncate"
    :class="chipClass"
    :title="tooltip"
    data-testid="fleet-health-chip"
  >fleet: {{ label }}</span>
</template>
