<script setup lang="ts">
/**
 * BasePermissionModal — shared shell for all four family-specific
 * permission modals.
 *
 * Wire flow (identical for all four families):
 *   1. Parent subscribes to its broker topic via useEventStream and
 *      calls show(request) when a payload arrives.
 *   2. BasePermissionModal renders the request + three buttons.
 *   3. On decision, BasePermissionModal calls
 *      client.permissions.resolve(requestID, decision) and emits
 *      'resolved' so the parent can pop the queue.
 *   4. Esc key = Deny (via BaseDialog). The registry denies on its own
 *      5 minutes after the prompt was raised (`remaining_ms` on the
 *      wire; see "deadline" below for why not `deadline_at`). The
 *      modal shows the time left, warns in the last minute, and offers
 *      "I need more time", which pushes the deadline back server-side
 *      (WCAG 2.2 SC 2.2.1 Timing Adjustable, HARNESSUI-006).
 *   5. Every prompt names the session that raised it, and marks a
 *      session other than the one on screen (HARNESSUI-005/023): the
 *      modals are mounted app-wide, so a background session or a
 *      Workflows "Run now" can ask while the user is anywhere.
 *
 * The escape hatch (fix for the backend-restart trap):
 *   The prompt this modal is answering lives in `cedar.Registry`, an
 *   in-process, non-persistent map (core/policy/cedar/prompt.go). A
 *   backend restart, crash, or update-and-relaunch while this modal is
 *   open wipes that map — the frontend is left holding a request_id the
 *   backend has never heard of. Every one of the three buttons then
 *   fails identically with cedar.ErrUnknownRequest
 *   ("cedar/prompt: unknown request id"), and Esc maps to the same
 *   decide('deny') call — so without this handling the modal is a
 *   genuine trap: three buttons and Esc that all fail, no way out.
 *   `isUnknownRequest` recognises that error class and, instead of
 *   re-arming the retry timer, emits 'resolved' so the parent drops the
 *   stale row (closing the modal) and pushes a toast — a surface that
 *   outlives the modal — telling the user plainly that the request
 *   expired and nothing was approved. This is also the fail-closed
 *   case: the vanished registry entry never grants anything, and the
 *   tool call that raised it belonged to the OLD process — it died with
 *   the restart, so there is no live turn left hanging behind this
 *   modal.
 *
 * Props:
 *   - familyIcon  — permission family key (`bash` | `fs` | `credential` |
 *                   `tool` | `network` | `lock`) → DS glyph in the eyebrow
 *   - familyLabel — e.g. "Bash command", "Filesystem", etc.
 *   - request     — the PermissionRequest to render (null = hidden)
 *   - queueLength — total pending count (renders "+N more" badge)
 *   - allowAlwaysEnabled — when false, the "Allow always" button is
 *     disabled (dangerous-tier + PermissionCacheDangerousOps=false).
 *   - allowAlwaysLabel — override button label for the dangerous tier.
 *   - allowAlwaysDisabledTitle — tooltip on the disabled "Allow always"
 *     button (defaults to the dangerous-ops explanation).
 *
 * Slots:
 *   - default — additional family-specific detail rendered between
 *     the resource display and the reason text.
 *
 * Emits:
 *   - resolved(requestID: string, decision: string)
 *
 * Migrated (FR-001 / WP01 review): uses BaseDialog for Escape-to-close +
 * focus-trap instead of a hand-rolled overlay.
 */

import { PERMISSION_FAMILY_ICONS } from '@/shell/icons';
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import { useHarnessClient } from '@/lib/harnessClientContext';
import { useSessionLabels } from '@/lib/useSessionLabels';
import type { PermissionRequest } from '@/lib/types';
import BaseDialog from '@/components/ui/BaseDialog.vue';
import { push as pushToast } from '@/composables/useToastQueue';

const props = withDefaults(
  defineProps<{
    familyIcon?: string;
    familyLabel: string;
    request: PermissionRequest | null;
    queueLength?: number;
    allowAlwaysEnabled?: boolean;
    allowAlwaysLabel?: string;
    allowAlwaysDisabledTitle?: string;
    /**
     * Grant scope sent with an Allow-always, as `allow_always:<scope>`
     * (the filesystem modal's radio: 'directory' | 'directory_rw').
     * Empty / 'exact' sends the bare decision — the exact-resource grant.
     */
    allowAlwaysScope?: string;
    /**
     * The session on screen, for attribution only — never to filter.
     * Empty marks every prompt as coming from another session.
     */
    activeSessionId?: string;
  }>(),
  {
    familyIcon: 'lock',
    queueLength: 0,
    allowAlwaysEnabled: true,
    allowAlwaysLabel: 'Allow always',
    allowAlwaysDisabledTitle: 'Disabled for dangerous ops. Enable in Settings → Permissions.',
    allowAlwaysScope: '',
    activeSessionId: '',
  },
);

const emit = defineEmits<{
  resolved: [requestID: string, decision: string];
}>();

const client = useHarnessClient();
const sessions = useSessionLabels(client);
const isForeign = computed(
  () => !!props.request && props.request.session_id !== props.activeSessionId,
);
const submitting = ref(false);
const lastError = ref<string | null>(null);
const familyLabelLower = computed(() => props.familyLabel.toLowerCase());

// ── deadline ─────────────────────────────────────────────────────────
//
// The registry owns the clock: it denies the prompt at its deadline.
// The modal counts down to the same moment, and when its own count
// runs out it asks the registry first, so the dialog closes in step.
//
// The count is measured on THIS clock only. In a workbench the
// registry runs on the VM's clock and this webview on the Mac's, so
// comparing `deadline_at` with Date.now() would deny a prompt the
// moment it appeared whenever the Mac ran ahead of the VM by more
// than the time left. The modal therefore takes the time left
// (`remaining_ms`, or `deadline_at − issued_at` from an older backend,
// both differences on the registry's own clock) and adds it to
// Date.now(). Without either it falls back to the registry's 5-minute
// budget from first sight.
const FALLBACK_TIMEOUT_MS = 5 * 60 * 1000;
/** Warn this long before expiry (WCAG 2.2.1 asks for at least 20 s). */
const WARN_MS = 60 * 1000;
/** Below this, a registry answer of "still pending" is treated as due. */
const RECHECK_SLACK_MS = 1000;
/** How long to wait for the registry's answer before failing closed. */
const RECHECK_TIMEOUT_MS = 5000;

const deadlineMs = ref<number | null>(null);
const nowMs = ref(Date.now());
let timer: ReturnType<typeof setTimeout> | null = null;
let ticker: ReturnType<typeof setInterval> | null = null;
const extending = ref(false);

/** The registry's budget for one prompt, as the backend reported it. */
function windowOf(r: PermissionRequest): number {
  const issued = r.issued_at ? Date.parse(r.issued_at) : NaN;
  const due = r.deadline_at ? Date.parse(r.deadline_at) : NaN;
  const span = due - issued;
  return Number.isFinite(span) && span > 0 ? span : FALLBACK_TIMEOUT_MS;
}

/** Time left on the registry's clock, or null when the backend gave none. */
function remainingOf(r: PermissionRequest): number | null {
  const ms = r.remaining_ms;
  return typeof ms === 'number' && Number.isFinite(ms) && ms >= 0 ? ms : null;
}

/** When this webview should treat the prompt as due, on its own clock. */
function localDeadline(r: PermissionRequest): number {
  return Date.now() + (remainingOf(r) ?? windowOf(r));
}

function armDeadline(at: number) {
  clearTimer();
  deadlineMs.value = at;
  nowMs.value = Date.now();
  timer = setTimeout(() => {
    void onLocalDeadline();
  }, Math.max(0, at - Date.now()));
  ticker = setInterval(() => {
    nowMs.value = Date.now();
  }, 1000);
}

/**
 * The registry's current view of this request: the time it has left,
 * or null when it no longer has it (or cannot be asked).
 */
async function registryRemaining(requestID: string): Promise<number | null | 'gone'> {
  let bound: ReturnType<typeof setTimeout> | null = null;
  try {
    // Bounded: a backend that never answers must not hold the dialog
    // open past its deadline. No answer in time reads as "cannot be
    // asked", which the caller treats as due (fail closed: deny).
    const pending = await Promise.race([
      client.permissions.listPending(),
      new Promise<never>((_, reject) => {
        bound = setTimeout(() => reject(new Error('listPending timed out')), RECHECK_TIMEOUT_MS);
      }),
    ]);
    const live = pending.find((p) => p.request_id === requestID);
    if (!live) return 'gone';
    return remainingOf(live);
  } catch {
    return null;
  } finally {
    if (bound !== null) clearTimeout(bound);
  }
}

/**
 * Our count ran out. Another window may have pushed the deadline back
 * ("I need more time" is not broadcast), so ask the registry before
 * denying: if it still gives the request time, count down to that
 * instead. Otherwise send the deny, which is a no-op server-side when
 * the registry has already fired.
 */
async function onLocalDeadline() {
  const req = props.request;
  if (!req) return;
  const left = await registryRemaining(req.request_id);
  if (props.request?.request_id !== req.request_id) return;
  if (typeof left === 'number' && left > RECHECK_SLACK_MS) {
    armDeadline(Date.now() + left);
    return;
  }
  void decide('deny');
}

/** Re-arm after a failed decision: never sooner than 30 s, so a deny
 *  that keeps failing at the deadline cannot spin. */
function startTimer() {
  if (!props.request) return;
  const at = deadlineMs.value ?? localDeadline(props.request);
  armDeadline(Math.max(at, Date.now() + 30_000));
}

function clearTimer() {
  if (timer) {
    clearTimeout(timer);
    timer = null;
  }
  if (ticker) {
    clearInterval(ticker);
    ticker = null;
  }
}

const remainingMs = computed(() =>
  deadlineMs.value === null ? 0 : Math.max(0, deadlineMs.value - nowMs.value),
);
const remainingLabel = computed(() => {
  const total = Math.ceil(remainingMs.value / 1000);
  const m = Math.floor(total / 60);
  const sec = total % 60;
  return `${m}:${String(sec).padStart(2, '0')}`;
});
const expiringSoon = computed(() => deadlineMs.value !== null && remainingMs.value <= WARN_MS);

async function extend() {
  const req = props.request;
  if (!req || extending.value) return;
  extending.value = true;
  try {
    // The returned deadline is on the registry's clock, so it is not
    // compared with ours. Extend restarts the registry's full budget;
    // ask for the exact time left, and fall back to that budget.
    await client.permissions.extend(req.request_id);
    const left = await registryRemaining(req.request_id);
    if (left === 'gone') {
      expired(req);
      return;
    }
    armDeadline(Date.now() + (left ?? windowOf(req)));
  } catch (err) {
    if (isUnknownRequest(err)) {
      expired(req);
      return;
    }
    lastError.value = err instanceof Error ? err.message : String(err);
  } finally {
    extending.value = false;
  }
}

watch(
  () => props.request,
  (r) => {
    if (r) {
      deadlineMs.value = null;
      armDeadline(localDeadline(r));
      void sessions.hydrate([r.session_id]);
    } else {
      clearTimer();
      deadlineMs.value = null;
    }
  },
  { immediate: true },
);

onBeforeUnmount(clearTimer);

// Esc = Deny. Delegated to BaseDialog's @close handler (see template).

/**
 * True when an error means "the registry no longer has this request" —
 * most commonly a backend restart while the prompt was pending, but
 * also a late click racing another window's decision. Matched on the
 * message because the error crosses the Wails / HTTP boundary as a
 * string in both transports; there is no error code to key on. Mirrors
 * ConfirmToolModal.vue's `isAlreadyResolved` / AskUserQuestion.vue's
 * same-named helper — same failure class, same fix shape, applied here
 * to the family permission modals (Bash / Filesystem / Credential /
 * Tool) which share this component.
 */
function isUnknownRequest(err: unknown): boolean {
  const msg = (err instanceof Error ? err.message : String(err)).toLowerCase();
  return msg.includes('unknown request id') || msg.includes('unknown or already-resolved');
}

async function decide(decision: string) {
  const req = props.request;
  if (!req || submitting.value) return;
  submitting.value = true;
  lastError.value = null;
  clearTimer();
  try {
    const scope = props.allowAlwaysScope;
    const wire =
      decision === 'allow_always' && scope && scope !== 'exact'
        ? `${decision}:${scope}`
        : decision;
    await client.permissions.resolve(req.request_id, wire);
    emit('resolved', req.request_id, decision);
  } catch (err) {
    if (isUnknownRequest(err)) {
      // The pending entry is gone server-side — nothing this modal does
      // can resolve it, and nothing was ever approved. Do not leave the
      // modal on screen retrying the same failing RPC: drop the stale
      // row so the parent closes the modal, and tell the user plainly
      // via a toast, which survives the modal's own dismissal.
      expired(req);
      return;
    }
    lastError.value = err instanceof Error ? err.message : String(err);
    // Re-arm timer after an error so the modal doesn't hang open
    startTimer();
  } finally {
    submitting.value = false;
  }
}

/**
 * The registry no longer has this request: it timed out, the app
 * restarted, or another window answered it. Either way nothing was
 * approved here.
 */
function expired(req: PermissionRequest) {
  clearTimer();
  pushToast(
    `This ${familyLabelLower.value} request is no longer waiting: it timed out, was answered elsewhere, or the app restarted. It was not approved here.`,
    { level: 'warn', durationMs: 8000 },
  );
  emit('resolved', req.request_id, 'expired');
}

const extraPending = computed(() =>
  Math.max(0, (props.queueLength ?? 0) - 1),
);

defineExpose({ decide, extend });
</script>

<template>
  <!--
    FR-001 / WP01 review fix: BaseDialog provides Escape-to-close + focus-trap.
    Escape maps to @close which calls decide('deny') so the behaviour is
    preserved (Esc = Deny).
  -->
  <BaseDialog
    :open="!!request"
    :title="`${familyLabel} — permission required`"
    z-class="z-50"
    :close-on-overlay-click="false"
    panel-class="w-full max-w-lg rounded-md border border-accent-hairline bg-surface-1 p-5 shadow-xl"
    @close="decide('deny')"
  >
    <template v-if="request">
      <div data-testid="base-permission-modal">
      <!-- Eyebrow -->
      <div class="flex items-center gap-1.5 font-ui text-caption uppercase tracking-eyebrow text-ink-subtle">
        <component
          :is="PERMISSION_FAMILY_ICONS[familyIcon] ?? PERMISSION_FAMILY_ICONS.lock"
          class="inline-block" :size="12"
          aria-hidden="true"
          data-testid="permission-family-icon"
        />
        <span>{{ familyLabel }} — permission required</span>
      </div>

      <!-- Who is asking. The modal is app-wide, so a prompt can come from
           a session that is not on screen. -->
      <div
        class="mt-1 flex items-center gap-1.5 font-ui text-eyebrow uppercase tracking-eyebrow"
        :class="isForeign ? 'text-signal-warn' : 'text-ink-subtle'"
        data-testid="perm-modal-session"
      >
        <span class="truncate">Asked by {{ sessions.label(request.session_id) }}</span>
        <span v-if="isForeign" data-testid="perm-modal-foreign">· other session</span>
      </div>

      <!-- Resource display -->
      <h2
        :id="`perm-modal-title-${request.request_id}`"
        class="mt-1 font-mono text-sm font-semibold text-ink break-all"
        data-testid="perm-modal-resource"
      >
        {{ request.resource_display }}
      </h2>

      <!-- Family-specific slot (radio for fs, etc.) -->
      <slot />

      <!-- Dangerous-tier warning -->
      <div
        v-if="request.dangerous_tier"
        class="mt-2 rounded-sm border border-signal-danger bg-surface-2 px-3 py-2 font-ui text-small text-signal-danger"
        role="alert"
        data-testid="perm-modal-danger-copy"
      >
        <span class="font-semibold">Dangerous:</span>
        {{ request.danger_copy || 'This operation is flagged as dangerous.' }}
        <template v-if="!allowAlwaysEnabled">
          Enable "Cache dangerous ops" in Settings to allow persistent grants.
        </template>
      </div>

      <!-- Model reason -->
      <p
        v-if="request.reason"
        class="mt-2 font-ui text-small text-ink-muted line-clamp-2"
        data-testid="perm-modal-reason"
      >
        {{ request.reason }}
      </p>

      <!-- Error -->
      <div
        v-if="lastError"
        class="mt-2 rounded-sm border border-signal-warn bg-surface-2 px-3 py-2 font-ui text-small text-signal-warn"
        role="alert"
      >
        {{ lastError }}
      </div>

      <!-- Time left. Denial at zero is the safe default; the user can push
           the deadline back as often as they need. -->
      <div
        class="mt-3 flex flex-wrap items-center gap-2 font-ui text-small"
        :class="expiringSoon ? 'text-signal-warn' : 'text-ink-subtle'"
        data-testid="perm-modal-countdown"
      >
        <span>Denied automatically in <span class="font-mono">{{ remainingLabel }}</span> if you do not answer.</span>
        <button
          type="button"
          class="rounded-md border border-border-muted px-2 py-0.5 font-ui text-eyebrow uppercase tracking-eyebrow text-ink-muted hover:bg-surface-2 disabled:opacity-50"
          :disabled="extending || submitting"
          data-testid="perm-modal-extend"
          @click="extend"
        >
          I need more time
        </button>
      </div>
      <p
        v-if="expiringSoon"
        class="sr-only"
        role="alert"
        aria-live="assertive"
        data-testid="perm-modal-expiry-warning"
      >
        This request will be denied in under a minute. Choose "I need more time" to keep it open.
      </p>

      <!-- Buttons -->
      <div class="mt-4 flex flex-col gap-2 font-ui text-caption uppercase tracking-eyebrow">
        <div class="grid grid-cols-2 gap-2">
          <button
            type="button"
            class="rounded-md border border-accent text-accent-text px-3 py-2 hover:bg-surface-2 disabled:opacity-50"
            :disabled="submitting"
            data-testid="perm-modal-allow-once"
            @click="decide('allow_once')"
          >
            Allow once
          </button>
          <button
            type="button"
            class="rounded-md border border-border-muted text-ink-muted px-3 py-2 hover:bg-surface-2 disabled:opacity-50"
            :disabled="submitting"
            data-testid="perm-modal-deny"
            @click="decide('deny')"
          >
            Deny
          </button>
        </div>
        <button
          type="button"
          class="w-full rounded-md border border-accent-hairline text-accent-text px-3 py-2 hover:bg-surface-2 disabled:opacity-50 disabled:text-ink-muted disabled:border-border-muted disabled:cursor-not-allowed"
          :disabled="submitting || !allowAlwaysEnabled"
          data-testid="perm-modal-allow-always"
          :title="allowAlwaysEnabled ? '' : allowAlwaysDisabledTitle"
          @click="decide('allow_always')"
        >
          {{ allowAlwaysLabel }}
        </button>
      </div>

      <!-- Overflow badge -->
      <div
        v-if="extraPending > 0"
        class="mt-3 font-ui text-eyebrow uppercase tracking-eyebrow text-ink-subtle"
        data-testid="perm-modal-overflow"
      >
        +{{ extraPending }} more pending
      </div>
      </div>
    </template>
  </BaseDialog>
</template>
