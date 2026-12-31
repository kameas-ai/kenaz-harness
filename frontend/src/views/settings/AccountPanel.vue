<script setup lang="ts">
/**
 * AccountPanel — Fleet identity + sign-in panel for Settings → Account.
 *
 * fleet-session-truth-01DOGF0A WP04: renders the shared fleet session store
 * (lib/fleetSession.ts) instead of its own fleetSignedIn() +
 * fleetRefreshIdentity() reads. Before this it was one of three surfaces
 * with its own answer: during the 2026-10-04 dogfood it showed the user
 * signed in while the UserMenu popover, reading its own copy, said signed
 * out (F5).
 *
 * Render states (from the snapshot):
 *   1. disabled (HARNESS_FLEET_DISABLED=1): banner only, no sign-in CTA.
 *   2. signed_out / signing_in / unknown: "Sign in to fleet" (or "Waiting
 *      for browser…") + explainer + env badge if not prod.
 *   3. signed_in / degraded: identity card + Refresh / Sign out; degraded
 *      adds the reason, and for not-provisioned the "Finish signup" link.
 *
 * Errors from an action the user just took (sign-in, refresh) are kept
 * locally and humanized; everything about the SESSION comes from the store.
 *
 * OSS-first contract: this component is INVISIBLE to the user until they
 * open Settings → Account. No fleet affordances appear anywhere else in
 * the UI when the user is signed out.
 */
import { computed, onMounted, ref, watch } from 'vue';
import { useHarnessClient } from '@/lib/useHarnessAPI';
import { refreshFeatureFlags } from '@/lib/featureFlags';
import { isUserNotProvisionedError } from '@/lib/errors';
import {
  describeFleetReason,
  formatRoles,
  isSignInCancelled,
  useFleetSession,
} from '@/lib/fleetSession';
import OrgPausedBanner from '@/components/ui/OrgPausedBanner.vue';
import TeamTreeList from '@/components/fleet/TeamTreeList.vue';
import FleetDeviceNameNotice from '@/components/fleet/FleetDeviceNameNotice.vue';
import { useFleetTeams } from '@/lib/fleetTeams';
import { fleetBundleNotices } from '@/lib/fleetBundleCompat';
import type { FleetConfigPullStatusView } from '@/lib/types';

const client = useHarnessClient();
const fleet = useFleetSession(client);

// ── organization settings this build can't fully apply ──────────────────
// signed-bundle-bytes-01SBBYT01 WP03: newer settings this build doesn't
// recognise, rules it is too old to enforce, and "update required" (406).
const pullStatus = ref<FleetConfigPullStatusView | null>(null);
async function loadPullStatus() {
  try {
    const fn = client.settings?.fleetConfigPullStatus;
    pullStatus.value = typeof fn === 'function' ? await fn.call(client.settings) : null;
  } catch {
    // Not wired (fleet disabled / served build): show nothing.
    pullStatus.value = null;
  }
}
const bundleNotices = computed(() => fleetBundleNotices(pullStatus.value));

// ── state ────────────────────────────────────────────────────────────────

const loading = ref(false);
/** Humanized error from the user's last action in this panel. */
const actionError = ref('');
/** The last action failed with ErrUserNotProvisioned (link target below). */
const actionSignupRequired = ref(false);

// ── computed ──────────────────────────────────────────────────────────────

const state = fleet.state;
const fleetDisabled = computed(() => state.value === 'disabled');
/** signed_in OR degraded — tokens are usable (FR-3). */
const isSignedIn = fleet.signedIn;
onMounted(() => {
  void loadPullStatus();
});
watch(isSignedIn, (now) => {
  if (now) void loadPullStatus();
});
const isDegraded = computed(() => state.value === 'degraded');
const isSigningIn = computed(() => state.value === 'signing_in');
const identity = fleet.identity;

/**
 * The caller's teams as a tree (kenaz-fleet spec 018 H-1), read from Fleet's
 * /api/v1/me whenever the session becomes usable or the account changes.
 * Empty (signed out, read failed, older Fleet with no teams) falls back to
 * the single enrolled team row.
 */
const fleetTeams = useFleetTeams(client);
const teams = fleetTeams.teams;
watch(
  () => [isSignedIn.value, identity.value?.userId ?? '', identity.value?.orgId ?? ''] as const,
  ([signedIn]) => {
    // Never keep showing the previous account's teams while the new ones load.
    fleetTeams.reset();
    if (signedIn) void fleetTeams.load();
  },
  { immediate: true },
);
const profile = computed(() => fleet.session.value?.profile ?? null);

const badgeColor = computed(() => profile.value?.badgeColor ?? '');
const envName = computed(() => (profile.value?.name ?? '').toUpperCase());
const tierLabel = computed(() => identity.value?.tier ?? '');
/** Roles from the enroll payload (FR-9 / F8b). */
const rolesLabel = computed(() => formatRoles(identity.value?.roles));
/**
 * Primary name line: display name, else nothing (email has its own row).
 * Fleet falls back to the email when the user set no display name; a
 * display name that is just the email is not a name, so the row hides.
 */
const nameLabel = computed(() => {
  const name = identity.value?.displayName?.trim() ?? '';
  const email = identity.value?.email?.trim() ?? '';
  if (name && email && name.toLowerCase() === email.toLowerCase()) return '';
  return name;
});
/** This device's registered handoff-key fingerprint (sha256:<hex>). */
const handoffFingerprint = computed(() => {
  const dk = fleet.session.value?.deviceKeys;
  return dk?.status === 'registered' ? dk.handoffFingerprint ?? '' : '';
});

/** Not-provisioned, from the session (mount) or from the last action. */
const signupRequired = computed(
  () =>
    actionSignupRequired.value ||
    (isDegraded.value && fleet.session.value?.reason === 'not_provisioned'),
);

/** Session-level message: degraded reason, or why a session ended. */
const sessionMessage = computed(() => {
  const s = fleet.session.value;
  if (!s) return '';
  if (s.state === 'degraded') {
    if (s.reason === 'not_provisioned') {
      return "You signed in with Zitadel, but this account hasn't finished Fleet signup yet.";
    }
    if (s.reason === 'node_id_invalid') {
      // Fleet refused this device's id as invalid, and the new one this app
      // made for it too (core/fleet enrollRepairingNodeID). Retrying alone
      // will not help, so automatic retries stop.
      return "Fleet refused this device's id, even after the app made a new one. Try again later, or ask your administrator.";
    }
    if (s.reason === 'needs_reauth') {
      return (
        'Your sign-in predates a permission fleet now needs (your organisation claim). ' +
        'Everything else keeps working; sign in again to re-enable telemetry export.'
      );
    }
    return `${describeFleetReason(s.reason)} — showing your last known account details.`;
  }
  if (s.state === 'signed_out' && s.reason === 'session_expired') {
    return 'Your session expired. Sign in again.';
  }
  if (s.state === 'signed_out' && s.reason === 'node_removed') {
    // Terminal (fleet 403 node_removed): signing in again registers this
    // install as a new device (device-keys-handoff-01DEVKH01 WP02).
    return (
      s.message ||
      'This device was removed from your organization by an org admin. Sign in again to re-register it as a new device.'
    );
  }
  return '';
});

/**
 * Why this device's keys aren't registered (too many devices, rejected key,
 * a fresh sign-in needed or refused). Its own line, so it shows alongside a
 * degraded session's message instead of being hidden by it.
 */
const deviceKeysMessage = computed(() => {
  const dk = fleet.session.value?.deviceKeys;
  if (!dk || dk.status === 'registered') return '';
  return dk.message ?? '';
});

const needsReauth = computed(
  () => isDegraded.value && fleet.session.value?.reason === 'needs_reauth',
);
/**
 * kenaz-fleet ER-40: Fleet kept this device's previous key because replacing
 * it needs a fresh sign-in (e.g. after a recovery-code import). Offer
 * "Sign in again"; the session message explains why.
 */
const keysNeedReauth = computed(
  () => fleet.session.value?.deviceKeys?.status === 'reauth_required',
);
/**
 * A fresh sign-in was presented and still refused (status reauth_refused):
 * the organization's sign-in can't confirm the change yet (e.g. SSO-only
 * sessions until a Fleet setting is on). The message says to contact the
 * administrator; "Try again" stays available, demoted to secondary.
 */
const keysReauthRefused = computed(
  () => fleet.session.value?.deviceKeys?.status === 'reauth_refused',
);
/**
 * One sign-in button at most: when the session itself needs a new sign-in
 * (needs_reauth), "Update sign-in" runs a full sign-in, whose fresh ID token
 * also covers the key update, so the device-key button is not shown.
 */
const showKeysReauth = computed(
  () => !needsReauth.value && (keysNeedReauth.value || keysReauthRefused.value),
);
/** The device-key step-up is waiting for the browser. */
const keysReauthing = ref(false);
const degradedHeadline = computed(() => {
  switch (fleet.session.value?.reason) {
    case 'not_provisioned':
      return 'Account setup not finished';
    case 'needs_reauth':
      return 'Update your sign-in to re-enable telemetry export';
    case 'node_id_invalid':
      return "Fleet refused this device's id";
    default:
      return 'Not connected to fleet';
  }
});
/** Background lanes currently failing (FR-6). */
const degradedLanes = fleet.degradedLanes;

/** One line under the actions: the action's own error wins. */
const error = computed(() => actionError.value || sessionMessage.value);

// ── actions ───────────────────────────────────────────────────────────────

async function signIn() {
  loading.value = true;
  actionError.value = '';
  actionSignupRequired.value = false;
  // Pre-flight: if the build hasn't populated the env profile's client_id,
  // explain why sign-in is unavailable instead of trying and failing with
  // an opaque message.
  if (profile.value && !profile.value.configured) {
    actionError.value =
      `Sign-in is not available for the "${profile.value.name}" build profile — ` +
      `the identity provider is not configured in this build. ` +
      `This is a build-pipeline gap; contact your administrator.`;
    loading.value = false;
    return;
  }
  try {
    const err = await fleet.signIn();
    if (err && !isSignInCancelled(err)) {
      // Branch on the sentinel, not a substring of the raw fleet server
      // response (core/fleet/identity.go wraps ErrUserNotProvisioned with a
      // stable prefix) — this is what lets the template render a real link
      // instead of the raw JSON body.
      actionSignupRequired.value = isUserNotProvisionedError(err);
      const raw = err instanceof Error ? err.message : String(err ?? '');
      actionError.value = humanizeFleetError(raw);
    }
    // Sign-in mutates fleet state long after boot; the capability gates must
    // follow (docs/dead-code-audit-2026-08-16.md finding A4, part 2).
    await refreshFeatureFlags(client);
  } finally {
    loading.value = false;
  }
}

// humanizeFleetError maps the raw Go error string into an actionable
// message for the user. Patterns mirror the sentinel error wording in
// core/fleet/errors.go.
function humanizeFleetError(raw: string): string {
  if (!raw) return 'Sign-in failed. Please try again.';
  if (isUserNotProvisionedError(raw)) {
    return "You signed in with Zitadel, but this account hasn't finished Fleet signup yet.";
  }
  if (raw.includes('env profile not populated')) {
    return (
      'Sign-in is not available: the identity provider is not configured in this build. ' +
      'Contact your administrator to set up fleet integration.'
    );
  }
  if (raw.includes('dashboard SPA fall-through') || raw.includes('returned HTML')) {
    return (
      'Sign-in succeeded, but the fleet server returned an unexpected response. ' +
      'The fleet ingress may not be routing API requests correctly. ' +
      'Contact your fleet administrator; your session tokens are saved locally.'
    );
  }
  if (raw.includes('server unreachable') || raw.includes('no such host')) {
    return (
      'Can\'t reach the fleet server. Check your VPN connection (LLE fleet is ' +
      'VPN-gated) and retry.'
    );
  }
  if (raw.includes('connection refused') || raw.includes('i/o timeout')) {
    return (
      'Fleet server is not responding. The deployment may be offline. Retry ' +
      'in a minute, or check fleet status with your team.'
    );
  }
  if (raw.includes('refresh failed') || raw.includes('re-sign-in required')) {
    return 'Your session expired. Sign in again.';
  }
  if (raw.includes('enroll route not registered')) {
    return (
      'Sign-in succeeded, but the fleet server is not ready for enrollment yet. ' +
      'Contact your administrator. Your access token is saved locally in the meantime.'
    );
  }
  if (raw.includes('state mismatch') || raw.includes('ErrStateMismatch')) {
    return (
      'Sign-in request expired or was redirected unexpectedly. ' +
      'Try signing in again from a fresh tab.'
    );
  }
  if (raw.includes('disabled by env')) {
    return (
      'Fleet integration has been disabled by an administrator setting. ' +
      'Contact your administrator to re-enable fleet features.'
    );
  }
  // Fall back to the raw error — at least it\'s informative for a developer.
  return raw;
}

/**
 * keysReauth runs the fresh sign-in Fleet requires before it replaces this
 * device's keys, then the key update is retried once (backend). Never
 * automatic: only this click starts it, so a refusal cannot loop. Cancel
 * leaves the reauth_required message in place.
 */
async function keysReauth() {
  keysReauthing.value = true;
  actionError.value = '';
  try {
    await client.settings.fleetDeviceKeysReauth();
  } catch (e: unknown) {
    if (!isSignInCancelled(e)) {
      const raw = e instanceof Error ? e.message : String(e ?? '');
      actionError.value = humanizeKeysReauthError(raw);
    }
  } finally {
    keysReauthing.value = false;
    await fleet.refresh();
  }
}

async function cancelKeysReauth() {
  try {
    await client.settings.fleetSignInCancel();
  } catch {
    // Nothing in flight: the session snapshot is the truth either way.
  }
}

function humanizeKeysReauthError(raw: string): string {
  if (raw.includes('different account')) {
    return 'You signed in with a different account. Sign in again with the account this device uses.';
  }
  if (raw.includes("can't confirm this change")) {
    // The session's reauth_refused copy ("Contact your administrator")
    // already says it, persistently; no second, temporary line.
    return '';
  }
  return humanizeFleetError(raw);
}

async function signOut() {
  loading.value = true;
  actionError.value = '';
  try {
    const err = await fleet.signOut();
    if (err) {
      actionError.value = err instanceof Error ? err.message : 'Sign-out failed.';
    }
  } finally {
    // FleetSignOut stops the capability poller and clears tokens *before* it
    // reports a partial keychain failure, so the session is gone whether or
    // not the RPC resolved cleanly — the gates must close either way (the
    // fail-OPEN direction is the one that matters). refreshFeatureFlags
    // never throws.
    await refreshFeatureFlags(client);
    loading.value = false;
  }
}

async function refreshIdentity() {
  loading.value = true;
  actionError.value = '';
  actionSignupRequired.value = false;
  try {
    await client.settings.fleetRefreshIdentity();
  } catch (e: unknown) {
    // Same terminal condition as signIn(): route through humanizeFleetError
    // so a re-enroll that starts 403ing renders the actionable message +
    // link, not raw JSON. The session itself turns degraded via the store.
    actionSignupRequired.value = isUserNotProvisionedError(e);
    const raw = e instanceof Error ? e.message : String(e ?? 'Refresh failed.');
    actionError.value = humanizeFleetError(raw);
  } finally {
    await fleet.refresh();
    // Re-enrolment is where a tier change lands; capabilities follow it.
    await refreshFeatureFlags(client);
    loading.value = false;
  }
}
</script>

<template>
  <!-- ── Disabled state ─────────────────────────────────────────────────── -->
  <div v-if="fleetDisabled" class="account-panel">
    <div class="panel-banner disabled-banner" data-testid="fleet-disabled-banner">
      <p class="banner-title">Fleet features disabled</p>
      <p class="banner-body">
        Fleet integration has been disabled by an administrator setting.
        Contact your administrator to enable fleet features.
      </p>
    </div>
  </div>

  <!-- ── Signed-out state ──────────────────────────────────────────────── -->
  <div v-else-if="!isSignedIn" class="account-panel" data-testid="signed-out-panel">
    <div class="panel-header">
      <h2 class="panel-title">Account</h2>
      <span
        v-if="badgeColor"
        class="env-badge"
        :class="`env-badge--${badgeColor}`"
        data-testid="env-badge"
      >{{ envName }}</span>
    </div>
    <p class="panel-explainer">
      Sign in to access fleet features like shared team context, org-level
      settings, and role-based capabilities.
    </p>
    <div class="panel-actions">
      <button
        class="btn btn-primary"
        :disabled="loading || isSigningIn"
        data-testid="sign-in-btn"
        @click="signIn"
      >
        {{ loading || isSigningIn ? 'Waiting for browser…' : 'Sign in to fleet' }}
      </button>
      <button
        v-if="isSigningIn"
        class="btn btn-secondary"
        data-testid="sign-in-cancel-btn"
        @click="fleet.cancelSignIn()"
      >
        Cancel
      </button>
    </div>
    <FleetDeviceNameNotice :refresh-key="state" />
    <p v-if="error" class="error-msg" data-testid="error-msg">
      {{ error }}
      <a
        v-if="signupRequired && profile?.fleetBaseUrl"
        :href="profile.fleetBaseUrl"
        target="_blank"
        rel="noopener noreferrer"
        class="finish-signup-link"
        data-testid="finish-signup-link"
      >Finish signup at {{ profile.fleetBaseUrl }}</a>
    </p>
  </div>

  <!-- ── Signed-in state ───────────────────────────────────────────────── -->
  <div v-else class="account-panel" data-testid="signed-in-panel">
    <div class="panel-header">
      <h2 class="panel-title">Account</h2>
      <span
        v-if="badgeColor"
        class="env-badge"
        :class="`env-badge--${badgeColor}`"
        data-testid="env-badge"
      >{{ envName }}</span>
    </div>

    <!-- kenaz-fleet PR 206: a staff pause hold on the org. Not a tier or
         sign-in problem; never upsell copy. -->
    <OrgPausedBanner />

    <p
      v-if="isDegraded"
      class="degraded-banner"
      role="status"
      data-testid="account-degraded"
    >
      {{ degradedHeadline }}
    </p>
    <ul v-if="degradedLanes.length" class="degraded-lanes" data-testid="account-sync-lanes">
      <li v-for="lane in degradedLanes" :key="lane.key" :data-testid="`account-sync-${lane.key}`">
        {{ lane.label }}: not syncing — {{ lane.reason }}
      </li>
    </ul>

    <div v-if="bundleNotices.length" class="org-settings-notices" data-testid="account-org-settings">
      <div
        v-for="n in bundleNotices"
        :key="n.id"
        class="org-settings-notice"
        :class="`org-settings-notice--${n.severity}`"
        role="status"
        :data-testid="n.id"
      >
        <p class="org-settings-title">{{ n.title }}</p>
        <p class="org-settings-body">{{ n.body }}</p>
        <p v-if="n.detail" class="org-settings-detail">Settings: {{ n.detail }}</p>
      </div>
    </div>

    <div class="identity-card" data-testid="identity-card">
      <div v-if="nameLabel" class="identity-row">
        <span class="identity-label">Name</span>
        <span class="identity-value" data-testid="identity-name">{{ nameLabel }}</span>
      </div>
      <div v-if="identity?.email" class="identity-row">
        <span class="identity-label">Email</span>
        <span class="identity-value" data-testid="identity-email">
          {{ identity.email }}
        </span>
      </div>
      <div v-if="tierLabel" class="identity-row">
        <span class="identity-label">Tier</span>
        <span class="identity-value tier-badge" :class="`tier-badge--${tierLabel}`" data-testid="tier-badge">
          {{ tierLabel }}
        </span>
      </div>
      <div v-if="identity?.orgName" class="identity-row">
        <span class="identity-label">Organisation</span>
        <span class="identity-value" data-testid="identity-org">
          {{ identity.orgName }}
        </span>
      </div>
      <div v-if="teams.length > 0" class="identity-row identity-row--teams">
        <span class="identity-label">{{ teams.length === 1 ? 'Team' : 'Teams' }}</span>
        <div class="identity-value" data-testid="identity-teams">
          <TeamTreeList :teams="teams" />
        </div>
      </div>
      <div v-else-if="identity?.teamName" class="identity-row">
        <span class="identity-label">Team</span>
        <span class="identity-value" data-testid="identity-team">
          {{ identity.teamName }}
        </span>
      </div>
      <div v-if="rolesLabel" class="identity-row">
        <span class="identity-label">Role</span>
        <span class="identity-value" data-testid="identity-roles">{{ rolesLabel }}</span>
      </div>
      <!-- device-keys-handoff-01DEVKH01 review fix #4: this device's own
           handoff-key fingerprint, so a teammate can compare it out of band
           with what their share dialog lists for you. -->
      <div v-if="handoffFingerprint" class="identity-row">
        <span class="identity-label" title="Teammates' share dialogs list this fingerprint for this device">
          Device key
        </span>
        <span class="identity-value fingerprint" data-testid="identity-device-fingerprint">
          {{ handoffFingerprint }}
        </span>
      </div>
      <FleetDeviceNameNotice :refresh-key="state" />
    </div>

    <div v-if="deviceKeysMessage" class="device-keys" data-testid="device-keys">
      <p class="error-msg" role="status" data-testid="device-keys-msg">{{ deviceKeysMessage }}</p>
      <div v-if="showKeysReauth" class="panel-actions">
        <button
          class="btn"
          :class="keysReauthRefused ? 'btn-secondary' : 'btn-primary'"
          :disabled="loading || keysReauthing"
          data-testid="keys-reauth-btn"
          @click="keysReauth"
        >
          {{ keysReauthing ? 'Waiting for browser…' : keysReauthRefused ? 'Try again' : 'Sign in again' }}
        </button>
        <button
          v-if="keysReauthing"
          class="btn btn-secondary"
          data-testid="keys-reauth-cancel-btn"
          @click="cancelKeysReauth"
        >
          Cancel
        </button>
      </div>
    </div>

    <div class="panel-actions">
      <button
        v-if="needsReauth"
        class="btn btn-primary"
        :disabled="loading"
        data-testid="reauth-btn"
        @click="signIn"
      >
        {{ loading ? 'Waiting for browser…' : 'Update sign-in' }}
      </button>
      <button
        class="btn btn-secondary"
        :disabled="loading"
        data-testid="refresh-btn"
        @click="refreshIdentity"
      >
        {{ loading ? 'Refreshing…' : isDegraded ? 'Retry' : 'Refresh' }}
      </button>
      <button
        class="btn btn-danger"
        :disabled="loading"
        data-testid="sign-out-btn"
        @click="signOut"
      >
        Sign out
      </button>
    </div>
    <p v-if="error" class="error-msg" data-testid="error-msg">
      {{ error }}
      <a
        v-if="signupRequired && profile?.fleetBaseUrl"
        :href="profile.fleetBaseUrl"
        target="_blank"
        rel="noopener noreferrer"
        class="finish-signup-link"
        data-testid="finish-signup-link"
      >Finish signup at {{ profile.fleetBaseUrl }}</a>
    </p>
  </div>
</template>

<style scoped>
.account-panel {
  padding: var(--space-24);
  max-width: 480px;
}

.panel-header {
  display: flex;
  align-items: center;
  gap: var(--space-8);
  margin-bottom: var(--space-12);
}

.panel-title {
  font-size: var(--type-title-size);
  font-weight: 600;
  margin: 0;
}

.panel-explainer {
  font-size: var(--type-body-size);
  color: var(--ink-muted);
  margin-bottom: var(--space-16);
}

.panel-banner {
  border-radius: var(--radius-md);
  padding: var(--space-16);
}

.disabled-banner {
  background: var(--surface-2);
  border: 1px solid var(--warn);
}

.banner-title {
  font-weight: 600;
  margin: 0 0 var(--space-8);
}

.banner-body {
  font-size: var(--type-body-size);
  color: var(--ink-muted);
  margin: 0;
}

.env-badge {
  font-size: var(--type-caption-size);
  font-weight: 700;
  padding: var(--space-2) var(--space-8);
  border-radius: var(--radius-sm);
  text-transform: uppercase;
  letter-spacing: 0.05em;
}

.env-badge--yellow {
  background: var(--warn);
  color: var(--surface-0);
}

.env-badge--blue {
  background: var(--info);
  color: var(--surface-0);
}

.env-badge--red {
  background: var(--danger);
  color: var(--surface-0);
}

.identity-card {
  background: var(--surface-1);
  border: 1px solid var(--border);
  border-radius: var(--radius-md);
  padding: var(--space-16);
  margin-bottom: var(--space-16);
}

.identity-row {
  display: flex;
  align-items: baseline;
  gap: var(--space-8);
  margin-bottom: var(--space-8);
}

.identity-row--teams {
  align-items: flex-start;
}

.identity-row--teams .identity-value {
  flex: 1;
  min-width: 0;
}

.identity-row:last-child {
  margin-bottom: 0;
}

.identity-label {
  font-size: var(--type-small-size);
  color: var(--ink-muted);
  min-width: 90px;
}

.identity-value {
  font-size: var(--type-body-size);
}

.tier-badge {
  font-size: var(--type-caption-size);
  font-weight: 600;
  padding: var(--space-2) var(--space-6);
  border-radius: var(--radius-sm);
  text-transform: capitalize;
  background: var(--accent-dim);
  color: var(--accent-text);
}

.panel-actions {
  display: flex;
  gap: var(--space-8);
}

.btn {
  padding: var(--space-8) var(--space-16);
  border: none;
  border-radius: var(--radius-md);
  cursor: pointer;
  font-size: var(--type-body-size);
  font-weight: 500;
  transition: opacity 0.15s;
}

.btn:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.btn-primary {
  background: var(--accent);
  color: var(--surface-0);
}

.btn-secondary {
  background: var(--surface-3);
  color: var(--ink);
}

.btn-danger {
  background: var(--danger);
  color: var(--surface-0);
}

.degraded-banner {
  font-size: var(--type-ui-size);
  color: var(--warn);
  margin: 0 0 var(--space-12);
}

.degraded-lanes {
  font-size: var(--type-ui-size);
  color: var(--warn);
  margin: 0 0 var(--space-12);
  padding-left: var(--space-16);
}

.device-keys {
  margin-bottom: var(--space-12);
}

.org-settings-notices {
  display: flex;
  flex-direction: column;
  gap: var(--space-8);
  margin: 0 0 var(--space-12);
}

.org-settings-notice {
  font-size: var(--type-ui-size);
  border-left: 3px solid var(--warn);
  padding: var(--space-4) 0 var(--space-4) var(--space-10);
}

.org-settings-notice--error {
  border-left-color: var(--danger);
}

.org-settings-title {
  font-weight: 600;
  color: var(--ink);
  margin: 0;
}

.org-settings-body {
  color: var(--ink);
  margin: var(--space-2) 0 0;
}

.org-settings-detail {
  font-family: var(--font-mono, monospace);
  font-size: var(--type-caption-size);
  color: var(--ink);
  opacity: 0.7;
  margin: var(--space-2) 0 0;
  word-break: break-all;
}

.error-msg {
  font-size: var(--type-ui-size);
  color: var(--danger);
  margin-top: var(--space-8);
}

.finish-signup-link {
  display: block;
  margin-top: var(--space-6);
  color: var(--accent-text);
  text-decoration: underline;
}
.fingerprint {
  font-family: var(--font-mono, monospace);
  font-size: var(--type-caption-size);
  word-break: break-all;
}
</style>
