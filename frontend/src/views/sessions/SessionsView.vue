<script setup lang="ts">
/**
 * SessionsView — the chat surface (FR-001b). Renders:
 *   - CanvasHead with the active session name + numbered section header.
 *   - MessageList of historical + currently-streaming messages.
 *   - ChatInput at the bottom.
 *
 * Route shape:
 *   `/sessions`        → empty state ("pick a session in the rail")
 *   `/sessions/<id>`   → load + render that session
 *
 * Uses the chat-ui composables `useSession` + `useShellStatus` and the
 * typed RPC client from `useHarnessClient`. Components never reach into
 * `wailsjs/*` directly — that's the FR-007 isolation rule.
 */

import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { isServedMode } from '@/lib/useServedMode';
import { servedUnavailable } from '@/lib/servedCapabilities';
import CanvasHead from '@/shell/CanvasHead.vue';
import NewSessionDialog from '@/shell/NewSessionDialog.vue';
import MessageList from '@/components/chat/MessageList.vue';
import SessionHeader from '@/components/chat/SessionHeader.vue';
import {
  SYNC_UNSUPPORTED_REASON,
  describeSyncReason,
  fleetSessionSyncFailure,
  fleetSessionSyncUnsupported,
} from '@/lib/fleetSession';
import ChatInput from '@/components/chat/ChatInput.vue';
import ComposerError from '@/components/chat/ComposerError.vue';
import DeliveryBanner from '@/components/chat/DeliveryBanner.vue';
import { STOPPED_CODE, offersToolsMenu, type DeliveryFailure } from '@/lib/delivery';
import { sendableTokens } from '@/lib/toolExposure';
import { REASONING_OFF_WITH_TOOLS_NOTE, reasoningOffWithTools } from '@/lib/reasoningRules';
import ReasoningControl from '@/components/chat/ReasoningControl.vue';
import SlashArgFill from '@/components/chat/SlashArgFill.vue';
import ResolvedContextPanel from '@/views/sessions/ResolvedContextPanel.vue';
import PlanApprovalModal from '@/views/sessions/PlanApprovalModal.vue';
import BranchSidebar from '@/components/chat/BranchSidebar.vue';
import SubagentTab from '@/components/chat/SubagentTab.vue';
import BranchBreadcrumb from '@/components/chat/BranchBreadcrumb.vue';
import CreateBranchModal from '@/components/chat/CreateBranchModal.vue';
import AuthFailureToast from '@/components/chat/AuthFailureToast.vue';
// WP02 review fix: CostThresholdToast, MergeSuggestionToast, RetryAfterRotateToast
// replaced by useEventToasts (single toast mechanism).
import { useEventToasts } from '@/composables/useEventToasts';
import FallbackActivePill from '@/components/chat/FallbackActivePill.vue';
import MigrationToast from '@/components/permissions/MigrationToast.vue';
import ArtifactPreview from '@/views/artifacts/ArtifactPreview.vue';
import CostCell from '@/components/chat/CostCell.vue';
import ModelCallsDisclosure from '@/components/chat/ModelCallsDisclosure.vue';
import LongSessionNudge from '@/components/chat/LongSessionNudge.vue';
import ContextCompositionPopover from '@/components/chat/ContextCompositionPopover.vue';
import ToolsMenu from '@/components/chat/ToolsMenu.vue';
import type { RequestSizeContext } from '@/lib/delivery';
import AdviceChip from '@/components/chat/AdviceChip.vue';
import AdviceAutoActedBanner from '@/components/chat/AdviceAutoActedBanner.vue';
import ShareSessionDialog from '@/views/sessions/ShareSessionDialog.vue';
import HandoffInboxPanel from '@/views/sessions/HandoffInboxPanel.vue';
import ConfirmDialog from '@/components/ui/ConfirmDialog.vue';
import TextPromptDialog from '@/components/ui/TextPromptDialog.vue';
import { push as pushToast } from '@/composables/useToastQueue';
import { useConfirmDialog } from '@/composables/useConfirmDialog';
import { useArtifacts, useHarnessClient, useSessions } from '@/lib/useHarnessAPI';
import { useSession, streamTruncatedCopy } from '@/lib/useSession';
import { useEventStream } from '@/lib/useEventStream';
import { useLongSessionNudge } from '@/lib/useLongSessionNudge';
import { useAdviceChips } from '@/lib/useAdviceChips';
import { countTurns } from '@/lib/transcript';
import { usePlanMode } from '@/lib/planmode';
import type {
  Artifact,
  ArtifactScope,
  ArtifactWithBytes,
  CostEstimate,
  FleetSessionSyncStatus,
  FleetInboxItemView,
  MemoryScopeKind,
  Message,
  Provider,
  ReasoningConfig,
  ReasoningStyle,
  SessionUsage,
  Settings,
  SlashExecuteResult,
  SubagentBranch,
  UserCommand,
} from '@/lib/types';
import { flattenChoices, inferFamily } from '@/lib/modelFamily';
import { parseUnsupportedFeatureError } from '@/lib/errors';
import { mergeTransientByTime } from '@/lib/mergeTransient';
import { readSessionModel, writeSessionModel } from '@/lib/sessionModelStash';
import { resolveBinding } from '@/lib/shortcuts/registry';
import { matchesEvent } from '@/lib/shortcuts/platform';
import { useShortcutOverrides } from '@/lib/shortcuts/overrides';

const route = useRoute();
const router = useRouter();
const client = useHarnessClient();
const { list: sessionList, refresh: refreshSessions } = useSessions();

// WP02 review fix: mount the unified event-toast composable here so all three
// previously-bespoke toasts (cost threshold, merge suggestion, retry-after-rotate)
// flow through the single useToastQueue pathway (ToastRoot renders them).
useEventToasts();

// Refresh the rail's session list when SessionsView mounts so the
// empty-state checks against an up-to-date count instead of an
// initially-empty ref.
void refreshSessions();

// Session id is the route's :id param (e.g. /sessions/sess-abc).
const sessionId = computed(() => {
  const p = route.params.id;
  return typeof p === 'string' ? p : '';
});

const hasSession = computed(() => sessionId.value.length > 0);

// Three distinct empty / error states:
//   - 'no-sessions'        no sessions exist anywhere → big welcome
//   - 'no-selection'       sessions exist, none selected → pick from rail
//   - 'session-not-found'  url id has no matching backend row
//   - 'loaded'             session loaded successfully (may have a
//                          send-time error — that's surfaced inline,
//                          not by replacing the surface)
const surfaceState = computed<
  'no-sessions' | 'no-selection' | 'session-not-found' | 'loaded'
>(() => {
  if (!hasSession.value) {
    return sessionList.value.length === 0 ? 'no-sessions' : 'no-selection';
  }
  // session.value goes to null only when load() failed (404 or
  // backend error during sessions.get / listMessages). Send-time
  // errors set session.error but leave session.value populated, so
  // we don't conflate them here.
  if (session.session.value === null && !session.loading.value) {
    return 'session-not-found';
  }
  return 'loaded';
});

const sessionIdRef = computed(() => sessionId.value);
const session = useSession(sessionIdRef);

// ── Plan approval (plan-mode-posture-01KZNP3F WP06 / p0-wiring-fixes WP01) ──
// usePlanMode subscribes to `plan_mode_changed` Wails events and exposes
// pendingPlanId when the model is awaiting user approval on a plan artifact.
// NOTE: usePlanMode is a composable — it must be called at setup time with
// a static sessionId. We pass the computed sessionId.value; the composable
// is re-created whenever SessionsView re-mounts, which is sufficient since
// plan approval is a per-session transient state.
const { pendingPlanId, setActive: setPlanModeActive } = usePlanMode(sessionId.value);

// Tracks the plan text fetched from the artifacts store when pendingPlanId is set.
const pendingPlanText = ref<string | null>(null);

watch(
  pendingPlanId,
  async (planId) => {
    if (!planId) {
      pendingPlanText.value = null;
      return;
    }
    try {
      const artifact = await client.artifacts.get(planId);
      // bytes is base64-encoded; plan artifacts are plain text (markdown).
      pendingPlanText.value = artifact.bytes ? atob(artifact.bytes) : '';
    } catch {
      pendingPlanText.value = '';
    }
  },
);

function onPlanApproved(_planId: string) {
  setPlanModeActive(false);
  pendingPlanText.value = null;
  void session.refresh();
}

function onPlanDiscarded(_planId: string) {
  setPlanModeActive(false);
  pendingPlanText.value = null;
}

function onPlanEdited(_planId: string, _editedPlan: string) {
  setPlanModeActive(false);
  pendingPlanText.value = null;
  void session.refresh();
}

const providers = ref<readonly Provider[]>([]);
const providersLoaded = ref(false);

async function refreshProviders() {
  try {
    providers.value = await client.llm.listProviders();
  } catch {
    providers.value = [];
  } finally {
    providersLoaded.value = true;
  }
}

// Refresh providers whenever the user lands on / changes sessions —
// vue-router keeps SessionsView mounted across /sessions/<id> param
// changes, so a once-on-setup fetch misses providers that were added
// while we were already on the page.
watch(
  () => route.path,
  () => {
    void refreshProviders();
  },
  { immediate: true },
);

// Also refresh when the window regains focus, in case the user just
// returned from the providers tab.
window.addEventListener('focus', () => {
  void refreshProviders();
});

// Kinds the backend currently has a working stream adapter for.
// Adding others (openai, bedrock, …) is a per-kind mission; until then
// the chat surface picks the first provider whose kind we know works,
// rather than blindly using providers[0] and hitting "no adapter for
// kind X" on send.
const SUPPORTED_KINDS = new Set([
  'anthropic',
  'bedrock',
  'openai',
  'openrouter',
]);

// Active (provider, model) tuple for this session. Model defaults to
// the profile's primary; the switcher pill below lets the user pick
// a different model from the same FAMILY (cross-family transfers
// would mean swapping tokenisers mid-conversation, so we block them).
const activeProviderId = ref<string>('');
const activeModelId = ref<string>('');

// ── Reasoning effort state (provider-implementation-uniformity-01KQ8V4F WP07) ──
// Set via the /effort slash command; the ReasoningControl chip reads it.
// Both fields are retained so switching providers mid-session and back
// restores the previously-set value for that provider's style.
const activeReasoningConfig = ref<ReasoningConfig | undefined>(undefined);

// ── ComposerError state (provider-implementation-uniformity-01KQ8V4F WP08) ──
// Holds an ErrUnsupportedFeature string when the last stream failed due to
// a knob-policy rejection. Cleared on dismiss or on next successful send.
// We watch session.error separately so we can distinguish knob errors from
// other stream errors (auth failures, transient errors, etc.).
const composerErrorText = ref<string | null>(null);

watch(
  () => session.error.value,
  (err) => {
    if (!err) return;
    // Only surface ErrUnsupportedFeature in the ComposerError banner;
    // other errors continue to render via MessageList's error-message prop.
    if (parseUnsupportedFeatureError(err)) {
      composerErrorText.value = err;
    }
  },
);

function onComposerErrorDismiss() {
  composerErrorText.value = null;
}

const activeProvider = computed<Provider | null>(() => {
  if (providers.value.length === 0) return null;
  // Prefer a provider whose kind has a working stream adapter.
  const supported = providers.value.filter((p) => {
    const kind = p.kind ?? '';
    return SUPPORTED_KINDS.has(kind);
  });
  const pool = supported.length > 0 ? supported : providers.value;
  // Honour an explicitly-selected provider when it exists.
  if (activeProviderId.value) {
    const match = pool.find((p) => p.id === activeProviderId.value);
    if (match) return match;
  }
  return pool[0] ?? null;
});

const activeProviderUnsupported = computed(() => {
  const p = activeProvider.value;
  if (!p) return false;
  return !SUPPORTED_KINDS.has(p.kind ?? '');
});

const activeFamily = computed<string>(() => {
  const p = activeProvider.value;
  if (!p || !activeModelId.value) return '';
  return inferFamily(p.kind, activeModelId.value);
});

// All (provider, model) tuples available across all configured
// providers, with their inferred family. Drives the switcher pill.
const allChoices = computed(() => flattenChoices(providers.value));

// ── Reasoning style (provider-implementation-uniformity-01KQ8V4F WP07) ──
// Derived from the active provider kind + model ID. No round-trip needed;
// the capability YAML rules are: Anthropic sonnet-* / opus-* → token_budget;
// OpenAI o-series → effort_string.
const activeReasoningStyle = computed<ReasoningStyle>(() => {
  const p = activeProvider.value;
  if (!p) return 'none';
  const kind = p.kind ?? '';
  const model = activeModelId.value.toLowerCase();
  if (kind === 'anthropic' || kind === 'bedrock') {
    // claude-sonnet-* and claude-opus-* (with and without anthropic. prefix)
    if (/claude[-.]sonnet/.test(model) || /claude[-.]opus/.test(model)) {
      return 'token_budget';
    }
  }
  if (reasoningOffWithTools(kind, model)) {
    // The capability row says effort_string; show the chip so it can say
    // that the setting has no effect in chat on this model.
    return 'effort_string';
  }
  if (kind === 'openai' || kind === 'openrouter') {
    // o1, o3, o4, o1-mini, o3-mini, etc.
    if (/^(openai\/)?o\d/.test(model) || /\/(o\d)/.test(model)) {
      return 'effort_string';
    }
  }
  return 'none';
});

// Set when the active model ignores the reasoning setting in chat
// (lib/reasoningRules.ts). The chip and the /effort reply say so.
const activeReasoningOffWithToolsNote = computed<string | undefined>(() => {
  const p = activeProvider.value;
  if (!p) return undefined;
  return reasoningOffWithTools(p.kind ?? '', activeModelId.value)
    ? REASONING_OFF_WITH_TOOLS_NOTE
    : undefined;
});

// Same family as the active session — these are click-able. Other
// families render disabled with a tooltip.
const familyChoices = computed(() =>
  allChoices.value.filter((c) => c.family === activeFamily.value),
);
const otherFamilyChoices = computed(() =>
  allChoices.value.filter((c) => c.family !== activeFamily.value),
);

// On session id or provider list change, seed the active selection.
// Priority: stashed dialog config > previously-set value > provider
// primary model.
watch(
  [sessionId, providers],
  ([newSid]) => {
    // Reset prior selection when switching sessions.
    if (newSid) {
      // The session's stashed (provider, model): written by
      // NewSessionDialog and by every switch (pickModel), so a
      // cross-family choice the switcher would block, and the latest
      // switch, both survive a re-seed.
      const stashed = readSessionModel(newSid);
      if (stashed) {
        activeProviderId.value = stashed.providerId;
        activeModelId.value = stashed.modelId;
        return;
      }
    }
    const p = activeProvider.value;
    if (!p) return;
    if (!activeProviderId.value) activeProviderId.value = p.id;
    if (!activeModelId.value) {
      const list = p.models && p.models.length > 0 ? p.models : [p.model];
      activeModelId.value = list[0] || '';
    }
  },
  { immediate: true },
);

// Hydrate the session-level reasoning-knob default on session switch
// (model-settings-reach-the-model-01PMZ101 UNIT-6 / WP11). Without this,
// activeReasoningConfig only ever reflected the CURRENT process's /effort
// calls and tune-panel saves — a session reopened (or the app restarted)
// showed no reasoning-effort chip / tune-panel state even though the
// stored default was already reaching the model on the send path
// (chat.LLMProviderAdapter.Generate merges it server-side regardless of
// whether this ref is populated). Soft-fail on error, matching every
// other best-effort per-session read in this file (refreshCompactionOverhead
// et al.) — a resolver hiccup should not block opening the session.
watch(
  sessionId,
  async (newSid) => {
    activeReasoningConfig.value = undefined;
    if (!newSid) return;
    try {
      const knobs = await client.sessions.getKnobsDefault(newSid);
      activeReasoningConfig.value = knobs ?? undefined;
    } catch {
      // Soft-fail: leave activeReasoningConfig unset, matching the
      // "no override" state — the tune panel will simply show blank
      // until the user re-saves, and the stored default (if any)
      // still reaches the model independently of this ref.
    }
  },
  { immediate: true },
);

const switcherOpen = ref(false);
const switcherTrigger = ref<HTMLButtonElement | null>(null);
function toggleSwitcher() {
  switcherOpen.value = !switcherOpen.value;
  if (switcherOpen.value) toolsMenuOpen.value = false;
}
/** Escape closes the model list and puts focus back on its button. */
function closeSwitcher() {
  if (!switcherOpen.value) return;
  switcherOpen.value = false;
  switcherTrigger.value?.focus();
}

// Composer Tools menu (tool-context-budget-01TCBUD01 WP06, FR-K2). Opened
// from the status bar or from a request_too_large remedy.
const toolsMenuOpen = ref(false);
function openToolsMenu() {
  switcherOpen.value = false;
  toolsMenuOpen.value = true;
}

/**
 * True when the model's catalog entry says requests carry prompt-cache
 * markers (ModelInfo.supportsPromptCache, set by LLM_ListProviders from
 * the adapter's flag or the curated table). Absent renders nothing.
 */
function modelCachesPrompts(providerId: string, modelId: string): boolean {
  const p = providers.value.find((x) => x.id === providerId);
  return p?.modelInfos?.find((m) => m.id === modelId)?.supportsPromptCache === true;
}
const activeModelCachesPrompts = computed(() =>
  modelCachesPrompts(activeProvider.value?.id ?? '', activeModelId.value),
);
function pickModel(providerId: string, modelId: string) {
  activeProviderId.value = providerId;
  activeModelId.value = modelId;
  switcherOpen.value = false;
  // Persist the switch where the session's selection is seeded from, so
  // a later re-seed (session switch, branch Merge) keeps it.
  writeSessionModel(sessionId.value ?? '', { providerId, modelId });
}

const sessionTitle = computed(() => {
  switch (surfaceState.value) {
    case 'no-sessions':
      return 'Welcome';
    case 'no-selection':
      return 'Sessions';
    case 'session-not-found':
      return 'Session not found';
    default:
      return session.session.value?.name ?? 'Session';
  }
});
const sessionSubtitle = computed(() => {
  switch (surfaceState.value) {
    case 'no-sessions':
      // HR-13: say the same thing the welcome body says. In the workbench
      // there is no provider screen to configure — the provider comes
      // from Kenaz on the host.
      if (servedMode) {
        return hasAnyProvider.value
          ? 'This workbench has a model ready. Start your first conversation.'
          : 'No provider yet. This workbench gets its provider from Kenaz on the host.';
      }
      return hasAnyProvider.value
        ? 'Pick a model and start your first conversation.'
        : 'Configure a provider, then start your first conversation.';
    case 'no-selection':
      return 'Pick a session from the rail or start a new one.';
    case 'session-not-found':
      return 'This session was deleted or its id is wrong.';
    default:
      // Active chat: show no subtitle. The session name in the header
      // is sufficient; chrome below it just wastes vertical space.
      return undefined;
  }
});

// In the active-chat default, drop the breadcrumb (`01 / SESSIONS`)
// chrome too — the session name alone is enough orientation. Empty/
// error states keep the breadcrumb so the user knows where they are.
const showSessionBreadcrumb = computed(
  () => surfaceState.value !== 'loaded',
);

// ── Branch breadcrumb (branching-ux-polish-01KQ8TD7 WP04) ───────────────────
// Displayed just below CanvasHead when the active session is a branch.

/** Whether the current session is a branch (has a parent). */
const isBranchSession = computed(
  () => !!session.session.value?.parentSessionId,
);

/** The parent session ID (empty string for root sessions). */
const breadcrumbParentSessionId = computed(
  () => session.session.value?.parentSessionId ?? '',
);

/** Parent session's display name — looked up in the rail's session list. */
const breadcrumbParentTitle = computed(() => {
  const parentId = breadcrumbParentSessionId.value;
  if (!parentId) return '';
  const parent = sessionList.value.find((s) => s.id === parentId);
  if (parent) return parent.name;
  // Parent may have been deleted — use branchTitle snapshot if available.
  return session.session.value?.branchTitle ?? 'Deleted session';
});

/** Whether the parent session no longer exists in the session list. */
const breadcrumbParentDeleted = computed(() => {
  const parentId = breadcrumbParentSessionId.value;
  if (!parentId) return false;
  return !sessionList.value.some((s) => s.id === parentId);
});

// controls-and-readouts-that-tell-the-truth-01PMZ808 UNIT-8 (WP13,
// FR-019 / AC-032): ancestorCount was never passed, so the ">1 levels
// deep" expander and readout were permanently unreachable dead code.
// branchDepth is pre-computed server-side (core/rpc/views/sessions/
// api.go's Session.BranchDepth doc: "pre-computed by iterative ancestor
// walks capped at 32") and LeftRail.vue already proves it arrives
// populated on session-list rows. turnNumber has no source (nothing
// converts a message id to a turn ordinal) and stays unpassed — see the
// prop doc narrowing on BranchBreadcrumb.vue.
const breadcrumbAncestorCount = computed(
  () => session.session.value?.branchDepth,
);

// A Retry being dispatched counts as streaming: until its startStream
// resolves there is no subscription id yet, and a send in that window
// would start a second, concurrent run instead of queueing
// (undelivered-message-retry review fix).
const isStreaming = computed(
  () =>
    session.streamSubscriptionId.value !== null ||
    session.retryInFlight.value,
);

// "Thinking…" — stream is open but no chunks have arrived yet.
const isWaitingForFirstChunk = computed(
  () =>
    session.streamSubscriptionId.value !== null &&
    session.streamingMoves.value.length === 0,
);

// Per-model context window — sourced from the backend's curated
// capability table via Provider.modelInfos. 0 means "unknown"; the
// meter enters an explicit "unknown" state rather than a misleading
// 200k fallback.
//
// Resolution order (WP05):
//   1. User override from contextWindowOverrides[provider.kind]
//   2. Catalog value from provider.modelInfos[].contextWindow
//   3. 0 (unknown — meter shows "—")
//
// contextDenominator: >0 = known window; 0 = unknown.
const contextDenominator = computed((): number => {
  const provider = activeProvider.value;
  const modelId = activeModelId.value;
  if (!provider || !modelId) return 0;
  // WP05: prefer any user-supplied override for this provider kind.
  const providerKind = provider.kind ?? '';
  const override =
    providerKind && contextWindowOverrides.value
      ? contextWindowOverrides.value[providerKind]
      : undefined;
  if (typeof override === 'number' && override > 0) return override;
  // Fall back to the catalog-derived value from ModelInfos.
  const info = provider.modelInfos?.find((m) => m.id === modelId);
  const cw = info?.contextWindow ?? 0;
  return cw > 0 ? cw : 0;
});

// hasContextWindow: true when the backend has supplied a non-zero cap.
const hasContextWindow = computed(() => contextDenominator.value > 0);

// The request_too_large remedy names the tool definitions the NEXT
// request would send (Tools_SchemaCosts' sendable tokens for this session,
// before budget) against the active model's window. A failed first turn
// has no measured composition, so the last call's numbers cannot be used.
// Either number 0 = unknown, and the remedy falls back to plain copy.
const nextToolTokens = ref(0);
const tooLargePending = computed(() =>
  [...session.undelivered.value.values()].some((f) => offersToolsMenu(f)),
);
async function refreshNextToolTokens() {
  const sid = sessionId.value;
  if (!tooLargePending.value || servedMode || !sid) {
    nextToolTokens.value = 0;
    return;
  }
  try {
    const costs = await client.tools.schemaCosts(sid, '');
    if (sid === sessionId.value) nextToolTokens.value = sendableTokens(costs);
  } catch {
    if (sid === sessionId.value) nextToolTokens.value = 0;
  }
}
const deliverySizeContext = computed<RequestSizeContext>(() => ({
  toolsTokens: nextToolTokens.value,
  windowTokens: contextDenominator.value,
}));

// contextNumerator: the cumulative input-token count for the session.
// Reads from session.lastUsage which is updated in near-real-time via
// the `session.usage.updated` broker event after each LLM turn
// (backend-context-window-length-01KQ8TD3 WP03+WP04).
// Falls back to 0 when no turn has completed yet.
const contextNumerator = computed(
  () => session.lastUsage.value?.promptTokens ?? 0,
);

const contextWindowPct = computed(() => {
  const max = contextDenominator.value;
  if (max <= 0) return 0;
  return Math.min(100, Math.round((contextNumerator.value / max) * 100));
});

const contextWindowLabel = computed(() => {
  const max = contextDenominator.value;
  const used = contextNumerator.value;
  // Compact thousands formatter ("1.2k", "12k", "128k").
  const fmt = (n: number) => {
    if (n < 1_000) return String(n);
    if (n < 10_000) return (n / 1_000).toFixed(1).replace(/\.0$/, '') + 'k';
    return Math.round(n / 1_000) + 'k';
  };
  if (!hasContextWindow.value) return '—';
  return `${fmt(used)} / ${fmt(max)}`;
});

const contextBarTone = computed<'ok' | 'warn' | 'danger'>(() => {
  const pct = contextWindowPct.value;
  if (pct >= 85) return 'danger';
  if (pct >= 65) return 'warn';
  return 'ok';
});

// Dogfood 2026-10-05: the footer is CUMULATIVE for the conversation
// (Sessions_GetUsage aggregate, refreshed per turn). It previously read
// the per-turn lastUsage snapshot, whose cost legitimately rises and
// falls with caching and prompt size — which read as "the cost readout
// is broken". The context meter still reads lastUsage (per-turn prompt
// size is the right numerator there). Falls back to the per-turn
// snapshot only while the aggregate has not loaded yet.
const composerUsageEstimate = computed<CostEstimate>(() => {
  const cu = session.cumulativeUsage.value;
  if (cu) return { tokens: cu.totalTokens ?? 0, usd: cu.costUsd ?? 0 };
  const usage = session.lastUsage.value;
  if (!usage) return { tokens: 0, usd: 0 };
  return { tokens: usage.totalTokens ?? 0, usd: usage.costUsd ?? 0 };
});

// ── send queue ─────────────────────────────────────────────────────
//
// While a turn is streaming, follow-up sends are queued instead of
// blocked. The watch on `isStreaming` drains the queue as soon as the
// current turn ends (whether by completion or cancel). A queued turn
// dispatches with whatever provider/model is active at drain time, so
// the user can switch models between queueing and dispatch.
type QueuedTurn =
  | { kind: 'text'; content: string }
  | { kind: 'blocks'; blocks: import('@/lib/types').ContentBlock[] };

const sendQueue = ref<QueuedTurn[]>([]);

async function onSend(content: string) {
  if (!hasSession.value || !activeProvider.value) return;
  // When the user staged any multimodal attachments, the
  // sendBlocks event has already fired and routed through
  // session.sendBlocks — skip the legacy text-only path so we don't
  // double-persist the user turn. We also bail when content is empty
  // (e.g. attachments-only sends).
  if (sentBlocksThisTurn.value || content.length === 0) {
    sentBlocksThisTurn.value = false;
    return;
  }
  if (isStreaming.value) {
    sendQueue.value = [...sendQueue.value, { kind: 'text', content }];
    return;
  }
  await session.send(content, activeProvider.value.id, activeModelId.value);
}

const sentBlocksThisTurn = ref(false);

async function onSendBlocks(contentBlocks: import('@/lib/types').ContentBlock[]) {
  if (!hasSession.value || !activeProvider.value) return;
  sentBlocksThisTurn.value = true;
  if (isStreaming.value) {
    sendQueue.value = [
      ...sendQueue.value,
      { kind: 'blocks', blocks: contentBlocks },
    ];
    return;
  }
  await session.sendBlocks(
    contentBlocks,
    activeProvider.value.id,
    activeModelId.value,
  );
}

// ── undelivered-message-retry ──────────────────────────────────────
//
// A user message whose run failed before the model accepted it is NOT
// DELIVERED: a sticky badge on the message (persisted, survives reload)
// plus the composer banner, both offering Retry. Retry re-runs the SAME
// message through the same LLM_StartStream dispatch a send uses — no new
// user row, so the owner's 2026-10-07 workaround (retype + resend after
// topping up OpenRouter credits) is no longer needed.

const EMPTY_UNDELIVERED: ReadonlyMap<string, DeliveryFailure> = new Map();

/** Badges are hidden while a turn streams: that run is delivering them. */
const undeliveredForList = computed<ReadonlyMap<string, DeliveryFailure>>(() =>
  isStreaming.value ? EMPTY_UNDELIVERED : session.undelivered.value,
);

/**
 * The message Retry re-runs: the newest persisted user message, and only
 * when it is undelivered. Retry dispatches LLM_StartStream, which resolves
 * the newest user row server-side — so offering it on any older message
 * would re-run the wrong one. Older undelivered messages ride along in
 * history with the next delivered turn.
 */
const retryMessageId = computed<string>(() => {
  const msgs = session.messages.value;
  for (let i = msgs.length - 1; i >= 0; i--) {
    if (msgs[i].role !== 'user') continue;
    return session.undelivered.value.has(msgs[i].id) ? msgs[i].id : '';
  }
  return '';
});

/** The composer banner: why the newest message did not reach the model. */
const deliveryBannerFailure = computed<DeliveryFailure | null>(() => {
  if (isStreaming.value || !retryMessageId.value) return null;
  const f = session.undelivered.value.get(retryMessageId.value) ?? null;
  return f && f.code !== STOPPED_CODE ? f : null;
});

async function onRetryDelivery(messageId?: string) {
  if (!hasSession.value || !activeProvider.value) return;
  if (messageId !== undefined && messageId !== retryMessageId.value) return;
  if (isStreaming.value) return;
  await session.retry(activeProvider.value.id, activeModelId.value);
}

async function onCancelDeliveryRetry() {
  await session.cancel();
}

function onOpenProviderSettings() {
  void router.push('/providers');
}

// Drain one queued turn each time the stream ends. Recursively re-fires
// itself via the watch — one streaming turn at a time, in FIFO order.
//
// Held while the newest message is NOT DELIVERED or an automatic retry is
// pending: draining would dispatch the queued turn into the same failure
// (or race the automatic retry). The queue resumes on the next stream end
// after a delivered Retry, so a retry never double-sends a queued turn.
watch(isStreaming, async (now, prev) => {
  if (!prev || now) return; // only act on true → false transitions
  if (sendQueue.value.length === 0) return;
  if (session.autoRetry.value || deliveryBannerFailure.value) return;
  if (!hasSession.value || !activeProvider.value) return;
  const [next, ...rest] = sendQueue.value;
  sendQueue.value = rest;
  if (next.kind === 'text') {
    await session.send(
      next.content,
      activeProvider.value.id,
      activeModelId.value,
    );
  } else {
    await session.sendBlocks(
      next.blocks,
      activeProvider.value.id,
      activeModelId.value,
    );
  }
});

async function onCancel() {
  await session.cancel();
}

// ── slash commands ──────────────────────────────────────────────────
//
// Slash commands ride alongside the regular chat flow. The composer
// emits `slashCommand(raw)` instead of `send` / `sendBlocks` when the
// user submits a `/...` line. We dispatch via the typed RPC, then
// surface the result inline as a synthetic system / assistant-shaped
// Message in the chat. `/model` results carry metadata that updates
// the local active provider+model. `/clear` returns metadata that
// triggers a refresh of the on-disk message list (the divider was
// persisted server-side).

interface SlashTransientMessage {
  id: string;
  role: 'system' | 'assistant';
  content: string;
  createdAt: string;
}

// Per-session transient slash output. Keyed by session id so
// switching sessions doesn't leak previous-session results into the
// new view.
const slashResults = ref<Record<string, SlashTransientMessage[]>>({});

const activeSlashResults = computed<readonly SlashTransientMessage[]>(() => {
  const sid = sessionId.value;
  if (!sid) return [];
  return slashResults.value[sid] ?? [];
});

function appendSlashResult(sid: string, kind: string, text: string) {
  // Map slash result kinds to message-bubble roles. The system role
  // renders centered + italic which fits info / warning / system; the
  // assistant role renders left-aligned which fits errors well
  // enough that the user notices something went wrong without us
  // shipping a new bubble variant in v1.
  const role: 'system' | 'assistant' = kind === 'error' ? 'assistant' : 'system';
  const id = `slash-${sid}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  const entry: SlashTransientMessage = {
    id,
    role,
    content: text,
    createdAt: new Date().toISOString(),
  };
  const existing = slashResults.value[sid] ?? [];
  slashResults.value = {
    ...slashResults.value,
    [sid]: [...existing, entry],
  };
}

// ── SlashArgFill state (WP06) ────────────────────────────────────────
//
// When the user picks a user-defined slash command that declares one or
// more inputs, we intercept the slashCommand event, look up the full
// command shape (which carries the inputs array), and surface the
// SlashArgFill panel above the composer instead of immediately dispatching.
// Once all args are resolved the panel emits `submit(args)` and we call
// `client.slashcmd.run`.

interface PendingArgFill {
  command: UserCommand;
  /** The original raw text the user typed (e.g. "/deploy"); kept for
   * display but not used in the run call — args come from the panel. */
  raw: string;
}

const pendingArgFill = ref<PendingArgFill | null>(null);

function dismissArgFill() {
  pendingArgFill.value = null;
}

async function onArgFillSubmit(args: Record<string, string>) {
  const fill = pendingArgFill.value;
  pendingArgFill.value = null;
  if (!fill) return;
  const sid = sessionId.value;
  if (!sid) return;
  await runUserSlashCommand(sid, fill.command, args, '');
}

/**
 * runUserSlashCommand runs a user-defined slash command. A PROMPT-kind
 * command's rendered body is an instruction for the model, so it is sent
 * as the user's turn, with any text typed after the command appended.
 * Text and tool commands render their result as a slash bubble.
 */
async function runUserSlashCommand(
  sid: string,
  cmd: UserCommand,
  args: Record<string, string>,
  rest: string,
) {
  let result;
  try {
    result = await client.slashcmd.run(cmd.name, args, sid, cmd.projectId ?? '', '', '');
  } catch (err) {
    appendSlashResult(sid, 'error', err instanceof Error ? err.message : String(err));
    return;
  }
  if (result.kind !== 'error' && result.metadata?.['prompt_rendered'] === true) {
    const prompt = rest ? `${result.text}\n\n${rest}` : result.text;
    await onSend(prompt);
    return;
  }
  appendSlashResult(sid, result.kind, result.text);
}

// Built-in slash command names (fleet skills excluded — they rank below
// user commands), fetched once per view. A failed fetch reads as "no
// built-ins" for this command only and is retried next time.
let builtinSlashNames: Promise<Set<string>> | null = null;
async function isBuiltinSlash(token: string): Promise<boolean> {
  if (!builtinSlashNames) {
    builtinSlashNames = client.slash
      .list()
      .then((list) => new Set(list.filter((c) => !c.isUser && !c.isSkill).map((c) => c.name)));
  }
  try {
    return (await builtinSlashNames).has(token);
  } catch {
    builtinSlashNames = null;
    return false;
  }
}

/**
 * Copy for a slash token that matches neither registry. Keyed on the
 * registry's "unknown command" text: Slash_Execute exposes no typed code
 * for it, only the message.
 */
function unknownSlashMessage(token: string): string {
  return `No user or built-in command named "/${token}". Type /help to list commands.`;
}

async function onSlashCommand(raw: string) {
  const sid = sessionId.value;
  if (!sid) {
    return;
  }

  // ── User-command arg-fill intercept (WP06) ───────────────────────────
  // Parse the command name from the raw string (first token after `/`).
  // If it resolves to a user-defined command with declared inputs, open
  // the SlashArgFill panel rather than dispatching immediately.
  const trimmedRaw = raw.trim();
  let slashToken = '';
  if (trimmedRaw.startsWith('/')) {
    const token = trimmedRaw.slice(1).split(/\s+/)[0] ?? '';
    slashToken = token;
    // Built-ins take precedence over a user command of the same name
    // (/model, /clear, /help … keep their meaning whatever the user
    // saves), so a built-in token never consults the user store.
    if (token && !(await isBuiltinSlash(token))) {
      let userCmd: UserCommand | null = null;
      try {
        // The session's project, so a project-scoped command resolves
        // too; LoadUserOne still finds global commands under any id.
        userCmd = await client.slashcmd.get(token, session.session.value?.projectId ?? '');
      } catch {
        // not a user command — fall through to built-in dispatch
      }
      if (userCmd && userCmd.inputs && userCmd.inputs.length > 0) {
        pendingArgFill.value = { command: userCmd, raw };
        return;
      }
      if (userCmd) {
        // A user command without declared inputs runs as a user command;
        // the built-in registry below knows only built-ins.
        const rest = trimmedRaw.slice(1 + token.length).trim();
        await runUserSlashCommand(sid, userCmd, {}, rest);
        return;
      }
    }
  }

  // ── Built-in dispatch ─────────────────────────────────────────────────
  let result: SlashExecuteResult;
  try {
    result = await client.slash.execute(sid, raw);
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    appendSlashResult(
      sid,
      'error',
      // The registry's own text ("slashcmd: unknown command: …") reads
      // as if user commands were never consulted. They were.
      /unknown command/i.test(msg) && slashToken ? unknownSlashMessage(slashToken) : msg,
    );
    return;
  }
  if (result.kind === 'error' && /^unknown command/i.test(result.text) && slashToken) {
    result = { ...result, text: unknownSlashMessage(slashToken) };
  }
  if (result.metadata?.['reasoningKnob'] && activeReasoningOffWithToolsNote.value) {
    result = { ...result, text: `${result.text}\n${activeReasoningOffWithToolsNote.value}` };
  }
  appendSlashResult(sid, result.kind, result.text);

  // /model — apply provider+model metadata to the local active state
  // so the next regular message dispatches to the chosen tuple.
  const modelId = result.metadata?.['modelId'];
  const providerId = result.metadata?.['providerId'];
  if (typeof modelId === 'string' && typeof providerId === 'string' && modelId !== '' && providerId !== '') {
    pickModel(providerId, modelId);
  }

  // /effort — apply the reasoning knob to local state so ReasoningControl
  // reflects the new setting immediately without a round-trip.
  // (provider-implementation-uniformity-01KQ8V4F WP07)
  if (result.metadata?.['reasoningKnob']) {
    const knob = result.metadata['reasoningKnob'] as Record<string, unknown>;
    const newConfig: ReasoningConfig = {};
    if (typeof knob['openAIEffort'] === 'string' && knob['openAIEffort']) {
      newConfig.openAIEffort = knob['openAIEffort'];
    }
    if (typeof knob['anthropicThinkingBudget'] === 'number' && knob['anthropicThinkingBudget'] > 0) {
      newConfig.anthropicThinkingBudget = knob['anthropicThinkingBudget'];
    }
    // Merge: keep the non-active style's stored value so a provider switch
    // and switch-back restores the previous setting for that provider.
    activeReasoningConfig.value = {
      ...activeReasoningConfig.value,
      ...newConfig,
    };
  }

  // /clear — the backend appended a system divider; refresh the
  // message list so the divider shows up in the transcript.
  if (trimmedRaw.startsWith('/clear')) {
    void refreshActiveMessages();
  }
}

async function onBashCommand(cmd: string) {
  const sid = sessionId.value;
  if (!sid) return;
  // Echo the user's command first (mirrors what the user typed) so the
  // transcript reads naturally — same convention slash commands follow.
  appendSlashResult(sid, 'info', `$ ${cmd}`);
  try {
    const result = await client.bash.exec(sid, cmd);
    const parts: string[] = [];
    if (result.stdout) parts.push(result.stdout.trimEnd());
    if (result.stderr) parts.push(`stderr:\n${result.stderr.trimEnd()}`);
    if (result.exitCode !== 0) parts.push(`exit ${result.exitCode}`);
    if (result.truncated) parts.push('… (output truncated at 64 KiB)');
    const body = parts.length > 0 ? parts.join('\n\n') : '(no output)';
    appendSlashResult(sid, result.exitCode === 0 ? 'info' : 'error', body);
  } catch (err) {
    appendSlashResult(sid, 'error', err instanceof Error ? err.message : String(err));
  }
}

async function refreshActiveMessages() {
  const sid = sessionId.value;
  if (!sid) return;
  try {
    await session.refresh();
  } catch {
    /* swallow — the next user turn will re-fetch anyway. */
  }
}

// Combined view: persisted messages + transient slash results,
// ordered by createdAt so a slash result lands in the right spot.
const visibleMessages = computed<readonly Message[]>(() => {
  const persisted = session.messages.value;
  const transient = activeSlashResults.value;
  if (transient.length === 0) return persisted;
  // Transient messages are not real Message objects; map them up.
  const sid = sessionId.value;
  const synthetic: Message[] = transient.map((t) => ({
    id: t.id,
    sessionId: sid,
    role: t.role,
    content: t.content,
    createdAt: t.createdAt,
  }));
  // Merged by time so a slash result sits where it happened.
  return mergeTransientByTime(persisted, synthetic);
});

function gotoProviders() {
  void router.push('/providers');
}

const newSessionDialogOpen = ref(false);
function openNewSession() {
  newSessionDialogOpen.value = true;
}
async function onNewSessionDialogClose() {
  newSessionDialogOpen.value = false;
  await refreshSessions();
}

// ── branches sidebar (agent-kernel-graph; Bundle B WP09) ──────────────
//
// served-mode-is-a-real-mode-01PMZ707 WP04: GATED, not ported. Ten
// Branches_* methods back this surface (list/merge/abandon in
// BranchSidebar.vue, recommendModel/create in CreateBranchModal.vue); a
// branch flow that can list but not merge/create is exactly "half a
// flow", and porting ten methods is a mission in its own right, not a WP.
// `<BranchSidebar>`'s mount below is gated on `servedMode`; this function
// is ALSO a no-op there so the other entry points that call it
// (MessageBubble's "branch from this turn", BranchSuggestionBanner,
// LongSessionNudge) fail closed rather than opening a modal whose submit
// would hit the unported RPC.
const createBranchModalOpen = ref(false);
function openCreateBranchModal() {
  if (servedMode) return;
  createBranchModalOpen.value = true;
}
function closeCreateBranchModal() {
  createBranchModalOpen.value = false;
}
function onBranchOpen(childSessionId: string) {
  if (!childSessionId) return;
  void router.push(`/sessions/${childSessionId}`);
}

// ── sub-agent live-worker view (subagent-control-and-background-
// tasks-01PMZB11 UNIT-10) ──────────────────────────────────────────
//
// activeSubagentBranch is derived from BranchSidebar's OWN
// Branches_List rows (defineExpose'd as `branches`) — the same real
// data the sidebar renders, not a second fetch and not a placeholder.
// A branch qualifies when its childSessionId matches the session
// currently open AND UNIT-9 populated subagentStatus (Go omits that
// field for every branch that was not created by
// kenaz__subagent_dispatch — see branches/impl.go's
// enrichSubagentFields), so this check is exactly "is the tab I'm
// looking at a dispatched sub-agent's own transcript".
const branchSidebarRef = ref<InstanceType<typeof BranchSidebar> | null>(null);
const activeSubagentBranch = computed<SubagentBranch | null>(() => {
  if (servedMode) return null;
  const rows = branchSidebarRef.value?.branches ?? [];
  const match = rows.find(
    (b) => b.childSessionId === sessionId.value && !!b.subagentStatus,
  );
  if (!match) return null;
  return {
    ...match,
    isSubagent: true,
    profileId: match.profileId ?? '',
    subagentStatus: match.subagentStatus,
  } as SubagentBranch;
});

const subagentControlError = ref<string | null>(null);

async function onSubagentAbort(branchId: string) {
  subagentControlError.value = null;
  try {
    await client.branches.abortSubagent(branchId);
  } catch (err) {
    subagentControlError.value = err instanceof Error ? err.message : String(err);
  }
  await branchSidebarRef.value?.refresh();
}

async function onSubagentSteer(branchId: string, message: string) {
  subagentControlError.value = null;
  try {
    await client.branches.steerSubagent(branchId, message);
  } catch (err) {
    subagentControlError.value = err instanceof Error ? err.message : String(err);
  }
  await branchSidebarRef.value?.refresh();
}

async function onSubagentPause(branchId: string) {
  subagentControlError.value = null;
  try {
    await client.branches.pauseSubagent(branchId);
  } catch (err) {
    subagentControlError.value = err instanceof Error ? err.message : String(err);
  }
  await branchSidebarRef.value?.refresh();
}

async function onSubagentResume(branchId: string) {
  subagentControlError.value = null;
  try {
    await client.branches.resumeSubagent(branchId);
  } catch (err) {
    subagentControlError.value = err instanceof Error ? err.message : String(err);
  }
  await branchSidebarRef.value?.refresh();
}

// ── "Branch from this turn" handler (branching-ux-polish-01KQ8TD7 WP05) ─────
const branchFromTurnError = ref<string | null>(null);
const branchFromTurnLoading = ref(false);

async function onBranchFromTurn(message: { id?: string }) {
  // Gated per WP04 (see openCreateBranchModal above) — the button that
  // fires this is itself hidden under served mode (MessageBubble.vue), but
  // this stays a no-op too rather than relying on the render gate alone.
  if (servedMode) return;
  const parentSessionId = sessionId.value;
  const parentMessageId = message.id;
  if (!parentSessionId || !parentMessageId) return;
  if (branchFromTurnLoading.value) return;
  branchFromTurnLoading.value = true;
  branchFromTurnError.value = null;
  try {
    const branch = await client.branches.createExplicit({
      parentSessionId,
      parentMessageId,
    });
    if (branch.childSessionId) {
      void router.push(`/sessions/${branch.childSessionId}`);
    }
  } catch (err) {
    branchFromTurnError.value = err instanceof Error ? err.message : String(err);
  } finally {
    branchFromTurnLoading.value = false;
  }
}

const hasAnyProvider = computed(() => providers.value.length > 0);

/**
 * Served mode runs inside a Kenaz workbench, where providers come from the
 * host control plane and there is no in-VM way to add one. The no-provider
 * copy therefore has to point at Kenaz, not at a Providers form the user
 * cannot submit.
 */
const servedMode = isServedMode();

// Re-read the remedy's tool tokens when a request_too_large failure
// appears, the session changes, or the Tools menu closes (its writes
// change what the next request sends).
watch(
  [tooLargePending, sessionId, toolsMenuOpen],
  ([, , menuOpen]) => {
    if (!menuOpen) void refreshNextToolTokens();
  },
  { immediate: true },
);

const welcomeReadyHelp = servedMode
  ? 'Pick one of the models this workbench was given and start chatting. Sessions persist in the workbench across restarts.'
  : 'Pick a model and start chatting — sessions live locally and persist across restarts.';

// Session chrome the served build cannot back (audit finding HR-10). One
// map decides, the same one that marks the left-rail nav.
const fleetSyncAvailable = servedUnavailable('session.syncToFleet') === null;
const shareAvailable = servedUnavailable('session.share') === null;
const purgeRemoteAvailable = servedUnavailable('session.purgeRemote') === null;

/** HR-12: SessionHeader is on screen, so the canvas title would repeat it. */
const sessionHeaderShown = computed(
  () =>
    surfaceState.value === 'loaded' &&
    activeTab.value === 'chat' &&
    !!session.session.value,
);

const noProviderHelp = computed(() =>
  servedMode
    ? 'No provider was delivered to this workbench. Add one in Kenaz → profile → provider, then reopen the workbench.'
    : 'Configure an LLM provider, then start chatting. Sessions live locally and persist across restarts.',
);

// long-turn-resilience WP03: resume a partial message stream.
// resumeMessage opens a continuation stream; errors surface via the
// stream-closed event rather than here.
async function onResumeMessage(messageId: string) {
  const sid = sessionId.value;
  if (!sid || !messageId) return;
  try {
    await client.sessions.resumeMessage(sid, messageId);
  } catch (e) {
    // A rejected resume never opened a stream, so no stream event will
    // report it: say so here rather than leaving the click silent
    // (HARNESSUI-008).
    const msg = e instanceof Error ? e.message : String(e);
    pushToast(`Could not resume the reply: ${msg}. Send your request again.`, {
      level: 'error',
      durationMs: 8000,
    });
  }
}

// Long-term-memory opt-in. Off by default (privacy posture); read once
// on mount and again when the window regains focus so toggling it in
// settings takes effect on the next chat.
const memoryEnabled = ref(false);
const lastRememberError = ref<string | null>(null);

// per-message-token-meter-01KR3PQR: loaded alongside compaction settings
// so the chip visibility is reactive to settings changes.
const showPerMessageTokenMeter = ref(false);

// Soft-archive retention window — drives the swept-count placeholder
// copy in MessageList. Falls back to the locked default 90 (plan §2.9)
// when settings have not been loaded or the call fails.
const compactionArchiveDays = ref<number>(90);

// Per-provider-kind context-window overrides
// (backend-context-window-length-01KQ8TD3 WP05). Loaded once on mount
// and refreshed on window focus so settings changes in the Settings
// panel take effect without a full reload. When a key is absent the
// contextDenominator falls back to the catalog-derived value.
const contextWindowOverrides = ref<Settings['contextWindowOverrides']>({});

// provider-keychain-rotation-01KQ8TD9 WP05 — auto-resume on key rotation.
// Default true on a fresh install.
const autoResumeOnKeyRotation = ref(true);

// Compaction overhead surface (chat-turn-integrity-01PMZ606 WP12, owner
// ruling X-7 / CK-08 — docs/escalation-register-2026-08-19.md:331-346,
// "compaction silently spends the user's tokens and money"). The backend
// tags every compaction-driven LLM call with cost.kind = "compaction" and
// accumulates a running total (core/agentgraph/compaction/wiring/llm.go
// OverheadTotals via compactionLLM.Overhead()). Both compactionLLM and
// compactionAudit were already constructed at boot before this WP — the
// only missing piece was a caller: nothing read Overhead() or Recent(),
// so this row was permanently hidden behind a hardcoded-zero placeholder
// (compaction-strategy-ui-01KQ8TDI WP08's original TODO).
//
// Process-wide, not per-session (see core/rpc.CompactionOverheadInfo's
// Go-side doc comment: the backend counter accumulates for the whole
// process's lifetime, not keyed by session id). Rendered as "$X.XX
// across N compactions" rather than the originally-planned "$X of
// session total $Y" — that framing would have compared two different
// populations (all-process compaction spend vs. one session's spend) and
// misled the exact user this ruling exists to be honest with.
const compactionOverheadUSD = ref<number>(0);
const compactionOverheadCalls = ref<number>(0);
const compactionOverheadIndeterminate = ref<number>(0);
const compactionOverheadVisible = computed(
  () => compactionOverheadCalls.value > 0,
);

// Auto-title overhead surface (model-settings-reach-the-model-01PMZ101
// WP07). Same process-wide, not-per-session shape as the compaction
// readout immediately above — both are projected off the SAME
// CompactionOverheadInfo response (core/rpc.API.CompactionOverhead),
// which is why they share refreshCompactionOverhead() below rather than
// each polling its own RPC.
const autoTitleOverheadUSD = ref<number>(0);
const autoTitleOverheadCalls = ref<number>(0);
const autoTitleOverheadIndeterminate = ref<number>(0);
const autoTitleOverheadVisible = computed(
  () => autoTitleOverheadCalls.value > 0,
);

async function refreshCompactionOverhead() {
  try {
    const overhead = await client.compactionOverhead();
    compactionOverheadUSD.value = overhead.total;
    compactionOverheadCalls.value = overhead.calls;
    compactionOverheadIndeterminate.value = overhead.indeterminateCalls;
    autoTitleOverheadUSD.value = overhead.autoTitleTotal ?? 0;
    autoTitleOverheadCalls.value = overhead.autoTitleCalls ?? 0;
    autoTitleOverheadIndeterminate.value = overhead.autoTitleIndeterminateCalls ?? 0;
  } catch {
    // Soft-fail: leave the hidden default in place, matching
    // refreshCompactionSettings' existing soft-fail convention below.
  }
}

async function refreshMemoryFlag() {
  try {
    memoryEnabled.value = await client.settings.getMemory();
  } catch {
    memoryEnabled.value = false;
  }
}

async function refreshCompactionSettings() {
  try {
    const s = await client.settings.get();
    if (typeof s.compactionArchiveDays === 'number' && s.compactionArchiveDays > 0) {
      compactionArchiveDays.value = s.compactionArchiveDays;
    }
    // WP05: pull context-window overrides so contextDenominator respects
    // any user-supplied values without requiring a full reload.
    if (s.contextWindowOverrides && typeof s.contextWindowOverrides === 'object') {
      contextWindowOverrides.value = s.contextWindowOverrides;
    }
    // per-message-token-meter-01KR3PQR
    showPerMessageTokenMeter.value = s.showPerMessageTokenMeter === true;
  } catch {
    // Soft-fail: leave the locked default in place.
  }
  // provider-keychain-rotation-01KQ8TD9 WP05
  try {
    autoResumeOnKeyRotation.value = await client.settings.getAutoResumeOnKeyRotation();
  } catch {
    autoResumeOnKeyRotation.value = true;
  }
}

// ── chat-scope keyboard shortcuts (HARNESSUI-012) ─────────────────────
//
// Resolved through the registry and the user's rebinds, like Shell.vue's
// global ones. They act on this view, so they live here.
const shortcutOverrides = useShortcutOverrides();
function shortcutMatches(id: string, e: KeyboardEvent): boolean {
  const b = resolveBinding(id, shortcutOverrides.value);
  return !!b && matchesEvent(b, e);
}

async function copyLastAssistantMessage(): Promise<void> {
  const msgs = session.messages.value;
  let text = '';
  for (let i = msgs.length - 1; i >= 0; i--) {
    if (msgs[i].role === 'assistant' && msgs[i].content) {
      text = msgs[i].content;
      break;
    }
  }
  if (!text) {
    pushToast('There is no reply to copy yet.', { level: 'info' });
    return;
  }
  let ok = false;
  try {
    await navigator.clipboard.writeText(text);
    ok = true;
  } catch {
    // Same fallback as MessageBubble's copy: the Wails webview can
    // refuse navigator.clipboard, the runtime binding does not.
    try {
      const setter = window.runtime?.ClipboardSetText;
      if (setter) ok = await setter(text);
    } catch {
      ok = false;
    }
  }
  pushToast(ok ? 'Copied the last reply.' : 'Could not copy the last reply.', {
    level: ok ? 'info' : 'warn',
  });
}

function onChatShortcut(e: KeyboardEvent) {
  if (shortcutMatches('nav.focus-composer', e)) {
    const composer = document.getElementById('chat-input');
    if (composer) {
      e.preventDefault();
      composer.focus();
    }
    return;
  }
  if (shortcutMatches('chat.copy-last', e)) {
    e.preventDefault();
    void copyLastAssistantMessage();
    return;
  }
  if (shortcutMatches('nav.toggle-full-history', e) && hasSession.value) {
    e.preventDefault();
    session.showFullHistory.value = !session.showFullHistory.value;
  }
}

onMounted(() => {
  window.addEventListener('keydown', onChatShortcut);
});
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onChatShortcut);
});

onMounted(() => {
  void refreshMemoryFlag();
  void refreshCompactionSettings();
  void refreshCompactionOverhead();
});
window.addEventListener('focus', () => {
  void refreshMemoryFlag();
  void refreshCompactionSettings();
  void refreshCompactionOverhead();
});

// ── search-focus pulse (cross-session-search WP05) ─────────────────────
//
// When the SearchModal navigates to /sessions/<id>#<messageId>, scroll
// the matching message into view and apply a brief 'search-focus-pulse'
// CSS class. The class is removed after the animation finishes (3 s)
// so the pulse plays exactly once per arrival.
//
// We poll for a short window because the message list mounts
// asynchronously after the session loads. If the message is never found
// (e.g. archived / wrong session) the polling gives up silently.
function focusSearchHashTarget(messageId: string) {
  if (!messageId) return;
  const start = Date.now();
  const tryFocus = () => {
    const el = document.querySelector(
      `[data-message-id="${CSS.escape(messageId)}"]`,
    ) as HTMLElement | null;
    if (el) {
      el.scrollIntoView({ behavior: 'smooth', block: 'center' });
      el.classList.add('search-focus-pulse');
      window.setTimeout(() => el.classList.remove('search-focus-pulse'), 3000);
      return;
    }
    if (Date.now() - start > 5000) return;
    window.setTimeout(tryFocus, 100);
  };
  tryFocus();
}

/**
 * The message id the current route hash points at, reactive.
 *
 * `MoveTrail` needs this handed to it rather than reading
 * `window.location.hash` itself: `router.push('/sessions/<id>#<msg>')`
 * is a `history.pushState`, which fires neither `hashchange` nor
 * `popstate`. A hit in the session already on screen therefore changes
 * the hash without any window event, and a trail that folded the target
 * away would stay folded — `focusSearchHashTarget` below would find the
 * bare anchor, scroll to a zero-height span inside the fold, and the
 * link would dead-end. Only the router sees that navigation.
 */
const searchFocusMessageId = computed(() =>
  route.hash.startsWith('#') ? decodeURIComponent(route.hash.slice(1)) : '',
);

watch(
  () => [route.path, route.hash] as const,
  ([_path, hash]) => {
    if (!hash || !hash.startsWith('#')) return;
    void nextTick(() => focusSearchHashTarget(hash.slice(1)));
  },
  { immediate: true },
);

async function onRemember(m: Message, scope: MemoryScopeKind = 'session') {
  if (!sessionId.value || !m.id) return;
  lastRememberError.value = null;
  try {
    await client.memory.rememberMessage(sessionId.value, m.id, scope);
  } catch (err) {
    lastRememberError.value =
      err instanceof Error ? err.message : String(err);
  }
}

// ── Artifacts (artifacts-storage WP03) ───────────────────────────────
//
// Session-scoped artifact list — fetched once per session via the
// useArtifacts composable, projected to a per-message map so individual
// MessageBubbles never trigger their own RPC fetches (FR-009 / plan §5).
const sessionArtifacts = useArtifacts({});
const activeTab = ref<'chat' | 'artifacts' | 'context'>('chat');
const artifactPreviewOpen = ref(false);
const artifactPreviewPayload = ref<ArtifactWithBytes | null>(null);
const lastArtifactError = ref<string | null>(null);

function refreshSessionArtifacts() {
  if (!sessionId.value) return;
  void sessionArtifacts.setFilter({ sessionId: sessionId.value });
}

watch(sessionId, () => {
  refreshSessionArtifacts();
}, { immediate: true });

// Refresh the session artifact list when the LLM stream closes so that
// tool-created artifacts (e.g. kenaz__save_artifact) appear immediately
// without requiring a manual navigation or session switch.
useEventStream<{ session_id?: string }>('llm:stream-closed', (payload) => {
  if (payload?.session_id && payload.session_id !== sessionId.value) return;
  refreshSessionArtifacts();
  // Refresh cost pill on every stream close (token-cost-telemetry WP04).
  void refreshSessionUsage();
});

// ── Cost telemetry (token-cost-telemetry-01KQ8TD7 WP04) ──────────────
const sessionUsage = ref<SessionUsage | null>(null);
const sessionUsageLoading = ref(false);

async function refreshSessionUsage() {
  if (!sessionId.value) return;
  sessionUsageLoading.value = true;
  try {
    sessionUsage.value = await client.sessions.getUsage(sessionId.value);
  } catch {
    // Non-fatal: leave existing value, don't surface error to user.
  } finally {
    sessionUsageLoading.value = false;
  }
}

watch(sessionId, () => {
  sessionUsage.value = null;
  void refreshSessionUsage();
}, { immediate: true });

const artifactsByMessage = computed<ReadonlyMap<string, readonly Artifact[]>>(() => {
  const map = new Map<string, Artifact[]>();
  for (const a of sessionArtifacts.list.value) {
    const mid = a.sourceRef.messageId;
    if (!mid) continue;
    const list = map.get(mid) ?? [];
    list.push(a);
    map.set(mid, list);
  }
  return map;
});

function defaultArtifactTitle(content: string): string {
  const flat = content.replace(/\s+/g, ' ').trim();
  return flat.slice(0, 60) || 'pinned message';
}

// Save-as-artifact asks for a title in an in-app dialog, not
// window.prompt (HARNESSUI-010), and is not offered where the save cannot
// work (served mode: no Artifacts_* routes).
const saveArtifactAvailable = servedUnavailable('session.saveArtifact') === null;
const saveArtifactTarget = ref<Message | null>(null);
const saveArtifactSuggested = computed(() =>
  saveArtifactTarget.value ? defaultArtifactTitle(saveArtifactTarget.value.content) : '',
);

function onSaveArtifactFromMessage(m: Message) {
  if (!sessionId.value || !m.id) return;
  saveArtifactTarget.value = m;
}

async function confirmSaveArtifact(title: string) {
  const m = saveArtifactTarget.value;
  saveArtifactTarget.value = null;
  if (!m || !sessionId.value || !m.id) return;
  const trimmed = title.trim() || defaultArtifactTitle(m.content);
  lastArtifactError.value = null;
  try {
    await sessionArtifacts.saveFromMessage(sessionId.value, m.id, trimmed);
  } catch (err) {
    lastArtifactError.value = err instanceof Error ? err.message : String(err);
  }
}

async function openArtifactPreview(a: Artifact) {
  lastArtifactError.value = null;
  try {
    artifactPreviewPayload.value = await client.artifacts.get(a.id);
    artifactPreviewOpen.value = true;
  } catch (err) {
    lastArtifactError.value = err instanceof Error ? err.message : String(err);
  }
}

function closeArtifactPreview() {
  artifactPreviewOpen.value = false;
  artifactPreviewPayload.value = null;
}

async function promoteArtifact(
  id: string,
  scopeKind: ArtifactScope,
  scopeId: string,
): Promise<Artifact> {
  const updated = await client.artifacts.promote(id, scopeKind, scopeId);
  refreshSessionArtifacts();
  if (
    artifactPreviewPayload.value &&
    artifactPreviewPayload.value.artifact.id === id
  ) {
    artifactPreviewPayload.value = {
      artifact: updated,
      bytes: artifactPreviewPayload.value.bytes,
    };
  }
  return updated;
}

async function deleteArtifact(id: string): Promise<void> {
  await client.artifacts.remove(id);
  refreshSessionArtifacts();
}

function formatTimestamp(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString();
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const kb = bytes / 1024;
  if (kb < 1024) return kb < 10 ? `${kb.toFixed(1)} KB` : `${Math.round(kb)} KB`;
  const mb = kb / 1024;
  return mb < 10 ? `${mb.toFixed(1)} MB` : `${Math.round(mb)} MB`;
}

// ── Long-session nudge (v0.5.6 memory-trust-signals) ──────────────────────
//
// The nudge banner fires when the session crosses either threshold:
//   - 30 human turns (counted by countTurns — NOT a row count), OR
//   - 50,000 conversation-history tokens (last request's composition)
// Both thresholds are configurable via Settings → Display.
//
// Per-session dismiss: the user can click "Dismiss for this session" and
// the banner won't re-appear until the next session (no persistence needed).
//
// Reset the composable when the session changes so crossing thresholds in
// a previous session doesn't immediately re-trigger the banner.

// One turn is one human message — not one row. See countTurns'
// docstring for why the row count it replaced was wrong
// (model-moves-transcript-01PMCH01 WP04).
const _nudgeTurnCount = computed(() => countTurns(visibleMessages.value));

// The nudge measures how long the CONVERSATION is: the history part of
// the last request's composition (Sessions_GetUsage). Prompt tokens —
// per-turn or cumulative — also count the system prompt and every tool
// definition, so a one-message session with ~220k tokens of tool schemas
// would read as "long" on turn 1. Refetched whenever a turn completes or
// the session switches. A session whose last call predates the
// composition has no history figure and is judged on turn count alone.
const _nudgeHistoryTokens = ref(0);
async function refreshNudgeHistoryTokens() {
  const id = sessionId.value;
  if (!id) {
    _nudgeHistoryTokens.value = 0;
    return;
  }
  try {
    const usage = await client.sessions.getUsage(id);
    _nudgeHistoryTokens.value = usage.composition?.history ?? 0;
  } catch {
    // Transient RPC failure: keep the last known value rather than
    // flapping the nudge visibility to zero.
  }
}
watch(() => session.lastUsage.value, () => { void refreshNudgeHistoryTokens(); });

const longSessionNudge = useLongSessionNudge({
  turnCount: _nudgeTurnCount,
  historyTokens: _nudgeHistoryTokens,
});

// laya-advisors-01LAYA001 WP07: the advisor seam's passive chip.
// sessionId is the same reactive ref every other per-session composable
// on this view reads (useSession, the nudge above) — session-scoping
// happens inside useAdviceChips itself (payload.session_id === sessionId).
const adviceChips = useAdviceChips({ sessionID: sessionId });
async function onAdviceChipAccept() {
  await adviceChips.accept();
}
async function onAdviceChipDismiss() {
  await adviceChips.dismiss();
}
// spec §3: "auto-act AND notify (banner + audit event)". Before
// AdviceAutoActedBanner.vue existed, autoActedBanner/clearAutoActedBanner
// were computed by useAdviceChips with zero .vue consumers — the app
// silently branched a session with no visible notice.
function onAdviceAutoActedOpen(childSessionId: string) {
  adviceChips.clearAutoActedBanner();
  onBranchOpen(childSessionId);
}
function onAdviceAutoActedDismiss() {
  adviceChips.clearAutoActedBanner();
}

// Reset dismiss state when navigating to a different session.
// FR-020: SessionsView lives inside Shell.vue's <KeepAlive> with no
// :key, so this component (and useLongSessionNudge's closure) is never
// re-instantiated across a session switch. Calling dismiss() here (the
// pre-fix code) permanently disabled the banner after the very first
// switch, because `dismissed` was write-once with no way back to
// false. reset() clears dismissed/shownOnce without tearing down the
// composable, restoring correct per-session behaviour.
watch(sessionId, () => {
  longSessionNudge.reset();
  void refreshNudgeHistoryTokens();
}, { immediate: true });

// ── Scroll position (controls-and-readouts-that-tell-the-truth-01PMZ808
// UNIT-8, WP13, FR-021) ─────────────────────────────────────────────────
//
// core/session's SaveScrollPosition + the scroll_position column existed
// with zero non-test callers. This is the client/binding/serve chain
// (mirroring SaveDraft) plus the MessageList wiring. `:key="sessionId"`
// on the <MessageList> mount below forces a remount on session switch
// (MessageList otherwise persists as the same instance the same way
// SessionsView itself persists under Shell.vue's KeepAlive), so its
// onMounted restore logic runs fresh per session rather than only once.
const messageListInitialScrollPosition = ref(0);
async function loadInitialScrollPosition() {
  const id = sessionId.value;
  if (!id) {
    messageListInitialScrollPosition.value = 0;
    return;
  }
  try {
    messageListInitialScrollPosition.value = await client.sessions.loadScrollPosition(id);
  } catch {
    messageListInitialScrollPosition.value = 0;
  }
}
watch(sessionId, () => { void loadInitialScrollPosition(); }, { immediate: true });

// agentgraph-settings-linkage-01DOGF0D WP04 (FR-3 / FR-5): the turn ->
// run links that let every chat turn open the graph of what the agent
// actually did (/agentgraph/run/:runId/graph) and its RunView. Keyed by
// turn span id, from Sessions_TurnRuns (migration sessions/0342).
//
// Refetched on session switch AND whenever the stream subscription
// changes: the backend records a turn's run before StartStream returns,
// so the fetch that follows a new sub id already carries the live turn,
// and the fetch after the stream closes settles the completed one.
//
// Served builds never fetch and pass `undefined` — Graph_* has no serve
// dispatch (D-701), so a link would dead-end; MessageList then renders no
// strip at all. A failed fetch also yields `undefined` (no strip) rather
// than an empty map, which would wrongly mark every turn "not recorded".
const turnRunsBySpan = ref<ReadonlyMap<string, string> | undefined>(undefined);
async function loadTurnRuns() {
  const id = sessionId.value;
  if (servedMode || !id) {
    turnRunsBySpan.value = undefined;
    return;
  }
  try {
    const runs = await client.sessions.turnRuns(id);
    if (sessionId.value !== id) return; // switched away mid-fetch
    const bySpan = new Map<string, string>();
    for (const r of runs) {
      if (r.turnSpanId) bySpan.set(r.turnSpanId, r.runId);
    }
    turnRunsBySpan.value = bySpan;
  } catch {
    if (sessionId.value === id) turnRunsBySpan.value = undefined;
  }
}
watch(
  [sessionId, () => session.streamSubscriptionId.value],
  () => { void loadTurnRuns(); },
  { immediate: true },
);

function onMessageListScrollPosition(pos: number) {
  const id = sessionId.value;
  if (!id) return;
  void client.sessions.saveScrollPosition(id, pos).catch(() => {
    // Best-effort: a failed persist shouldn't interrupt scrolling.
  });
}

// Per-session dismiss: track which session the user dismissed so that
// navigating to a new session shows the banner fresh.
const nudgeDismissedForSessionId = ref<string>('');

const nudgeVisible = computed<boolean>(() => {
  if (!hasSession.value) return false;
  if (activeTab.value !== 'chat') return false;
  if (nudgeDismissedForSessionId.value === sessionId.value) return false;
  return longSessionNudge.nudgeVisible.value;
});

function onNudgeDismiss() {
  nudgeDismissedForSessionId.value = sessionId.value;
}

async function onNudgeBranch() {
  // Open the CreateBranchModal — same flow as the header "Branch" button.
  openCreateBranchModal();
}

async function onNudgeNewSession() {
  // Open NewSessionDialog in the same project.
  newSessionDialogOpen.value = true;
}

// ── Fleet context sync (fleet-context-sync-01NDFSEX15 WP07) ─────────────────
//
// Lightweight session-sync toggle + share dialog state.
// The actual encryption/upload happens inside the Go backend — this UI
// only calls the RPC surface and reflects the returned status.

const syncStatus = ref<FleetSessionSyncStatus | null>(null);
const syncToggling = ref(false);
const shareDialogOpen = ref(false);

/** Inbox items received via Handoff_Inbox. Refreshed on mount when cap enabled. */
const inboxItems = ref<FleetInboxItemView[]>([]);
const inboxLoaded = ref(false);

// Refresh inbox when the view mounts and any time the session changes.
watch(
  sessionId,
  async (id) => {
    if (!id) return;
    // Also reset sync status — a different session may have a different toggle state.
    syncStatus.value = null;
  },
);

async function loadInbox() {
  try {
    inboxItems.value = await client.Handoff_Inbox();
  } catch {
    // Non-fatal — inbox is an optional affordance.
    inboxItems.value = [];
  } finally {
    inboxLoaded.value = true;
  }
}

onMounted(() => {
  void loadInbox();
});

/** Inbox panel (device-keys-handoff-01DEVKH01 WP06): open / dismiss. */
const inboxOpen = ref(false);
function onInboxOpened(localSessionID: string) {
  inboxOpen.value = false;
  void router.push(`/sessions/${localSessionID}`);
}

const isSyncEnabled = computed(() => syncStatus.value?.enabled ?? false);

/**
 * fleet-session-truth-01DOGF0A FR-6 (dogfood F7): this session's context-sync
 * appends are failing — the toolbar says "Synced to fleet" while nothing is
 * syncing. Read from the shared fleet-session store (the backend's append
 * breaker reports per-session state into it); null when syncing fine.
 */
const syncFailure = computed(() => fleetSessionSyncFailure(sessionId.value));
/**
 * The fleet server has no session-sync route (latched by the backend after a
 * plain 404). The toggle may have persisted "enabled", but nothing leaves the
 * device — say so instead of "Synced to fleet", and don't offer to enable.
 */
const syncUnsupported = computed(() => fleetSessionSyncUnsupported.value);
const syncFailureText = computed(() => {
  if (syncFailure.value) return `Not syncing — ${describeSyncReason(syncFailure.value.reason)}`;
  if (syncUnsupported.value) return `Not syncing — ${describeSyncReason(SYNC_UNSUPPORTED_REASON)}`;
  return '';
});
const syncToggleLabel = computed(() => {
  if (syncUnsupported.value) return isSyncEnabled.value ? 'Sync on — kept local' : 'Sync unavailable';
  return isSyncEnabled.value ? 'Synced to fleet' : 'Sync to fleet';
});
const syncFailureTitle = computed(() => {
  const f = syncFailure.value;
  if (!f) {
    return syncUnsupported.value
      ? 'The connected fleet server has no session-sync endpoint. Sign in again after fleet ships it to retry.'
      : '';
  }
  const parts = [f.lastError ?? ''];
  if (f.open) parts.push('Automatic retries stopped; toggle sync off and on to retry.');
  if (f.dropped > 0) parts.push(`${f.dropped} message(s) were not synced.`);
  return parts.filter(Boolean).join(' ');
});

async function onToggleSync() {
  const id = sessionId.value;
  if (!id || syncToggling.value) return;
  syncToggling.value = true;
  try {
    syncStatus.value = await client.SessionSync_Toggle(id, !isSyncEnabled.value);
  } catch {
    // Ignore — capability may be unavailable; button returns to previous state.
  } finally {
    syncToggling.value = false;
  }
}

// ── Remote purge (fleet-enforcement-truth-01PMZ505 WP13) ────────────────────
//
// SessionSync_DeleteRemote purges every fleet event uploaded for this
// session AND disables sync (core/fleet/session_sync.go:209) — the confirm
// copy below names both effects so a user who only wants to stop future
// uploads reaches for the sync toggle instead. The backend already emits
// the audit event (session_sync_test.go:238); this WP adds no second emit.
const { confirmState, confirm } = useConfirmDialog();
const purgingRemote = ref(false);

async function onPurgeRemote() {
  const id = sessionId.value;
  if (!id || purgingRemote.value) return;
  const ok = await confirm({
    title: 'Purge remote sync data?',
    message:
      'This permanently deletes every fleet event uploaded for this session from the server, and turns sync off for this session. It does not affect messages stored on this device.',
    danger: true,
    confirmLabel: 'Purge',
  });
  if (!ok) return;
  purgingRemote.value = true;
  try {
    await client.SessionSync_DeleteRemote(id);
    syncStatus.value = {
      sessionID: id,
      enabled: false,
      resumedCount: 0,
      lastSeq: 0,
      lastSyncAt: '',
    };
  } catch {
    // Ignore — capability may be unavailable.
  } finally {
    purgingRemote.value = false;
  }
}

function onOpenShare() {
  shareDialogOpen.value = true;
}

function onShareClose() {
  shareDialogOpen.value = false;
}

async function onShared() {
  // Refresh inbox so the recipient's copy shows up if they're the same user.
  void loadInbox();
}
</script>

<template>
  <div class="grid h-full" style="grid-template-rows: auto 1fr">
    <!-- header -->
    <div>
      <!-- HR-12: when the chat surface is up, SessionHeader below already
           shows the session name (with rename / suggest-title), so the big
           canvas title only repeated it and added a second rule with an
           empty band between. Other tabs and empty states keep it. -->
      <CanvasHead
        v-if="!sessionHeaderShown"
        :number="showSessionBreadcrumb ? '01' : undefined"
        :section="showSessionBreadcrumb ? 'SESSIONS' : undefined"
        :title="sessionTitle"
        :subtitle="sessionSubtitle"
      />
      <!-- Branch breadcrumb (branching-ux-polish-01KQ8TD7 WP04) -->
      <BranchBreadcrumb
        v-if="isBranchSession"
        :parent-session-id="breadcrumbParentSessionId"
        :parent-title="breadcrumbParentTitle"
        :parent-deleted="breadcrumbParentDeleted"
        :ancestor-count="breadcrumbAncestorCount"
      />
      <!-- Fleet sync toolbar (fleet-context-sync-01NDFSEX15 WP07) -->
      <!-- Only rendered when a session is loaded. -->
      <!-- HR-10: in the workbench (served) build fleet sync, share and
           purge have no backend (lib/servedCapabilities.ts), so they are
           withheld rather than shown as controls that silently fail. The
           toolbar then only appears when it has something to show. -->
      <div
        v-if="surfaceState === 'loaded' && (fleetSyncAvailable || shareAvailable || inboxItems.length > 0)"
        class="flex items-center gap-2 px-4 py-1 border-b border-border-muted bg-surface-1"
        data-testid="session-sync-toolbar"
      >
        <!-- Sync toggle -->
        <button
          v-if="fleetSyncAvailable"
          type="button"
          class="flex items-center gap-1.5 rounded px-2 py-0.5 font-ui text-caption uppercase tracking-eyebrow transition-colors"
          :class="isSyncEnabled
            ? 'bg-accent/15 text-accent-text border border-accent/40'
            : 'bg-surface-2 text-ink-muted border border-border-muted hover:bg-surface-3'"
          :disabled="syncToggling || (syncUnsupported && !isSyncEnabled)"
          :aria-pressed="isSyncEnabled"
          :title="syncUnsupported ? describeSyncReason(SYNC_UNSUPPORTED_REASON) : undefined"
          data-testid="session-sync-toggle"
          @click="onToggleSync"
        >
          <span
            class="inline-block w-1.5 h-1.5 rounded-full"
            :class="isSyncEnabled ? 'bg-accent' : 'bg-ink-subtle'"
          />
          {{ syncToggleLabel }}
        </button>
        <!-- Context-sync failure badge (fleet-session-truth-01DOGF0A FR-6) -->
        <span
          v-if="fleetSyncAvailable && (syncFailure || syncUnsupported)"
          class="rounded px-2 py-0.5 font-ui text-caption text-signal-warn border border-signal-warn/40 bg-surface-2"
          role="status"
          :title="syncFailureTitle"
          data-testid="session-sync-degraded"
        >
          {{ syncFailureText }}
        </span>
        <!-- Share button (only shown when session is loaded) -->
        <button
          v-if="shareAvailable"
          type="button"
          class="flex items-center gap-1 rounded px-2 py-0.5 font-ui text-caption uppercase tracking-eyebrow text-ink-muted border border-border-muted bg-surface-2 hover:bg-surface-3 transition-colors"
          data-testid="session-share-btn"
          @click="onOpenShare"
        >
          Share
        </button>
        <!-- Purge remote sync data (fleet-enforcement-truth-01PMZ505 WP13).
             Shown alongside the toggle regardless of its current state —
             turning sync off leaves already-uploaded events on the server,
             and this is the only in-app control that removes them. -->
        <button
          v-if="purgeRemoteAvailable"
          type="button"
          class="flex items-center gap-1 rounded px-2 py-0.5 font-ui text-caption uppercase tracking-eyebrow text-signal-danger-text border border-signal-danger/40 bg-surface-2 hover:bg-signal-danger/10 transition-colors"
          :disabled="purgingRemote"
          data-testid="session-purge-remote-btn"
          @click="onPurgeRemote"
        >
          Purge remote
        </button>
        <!-- Inbox badge (shown when there are pending handoff items); opens
             the inbox panel (device-keys-handoff-01DEVKH01 WP06). -->
        <div v-if="inboxItems.length > 0" class="relative ml-auto">
          <button
            type="button"
            class="rounded-full bg-accent px-2 py-0.5 font-ui text-eyebrow text-white"
            data-testid="session-inbox-badge"
            :aria-expanded="inboxOpen"
            @click="inboxOpen = !inboxOpen"
          >
            {{ inboxItems.length }} shared
          </button>
          <HandoffInboxPanel
            v-if="inboxOpen"
            class="absolute right-0 top-full z-30 mt-1"
            :items="inboxItems"
            @opened="onInboxOpened"
            @changed="loadInbox"
            @close="inboxOpen = false"
          />
        </div>
      </div>
    </div>

    <!-- main canvas -->
    <div class="flex flex-col min-h-0">
      <div
        v-if="providersLoaded && providers.length === 0 && surfaceState === 'loaded'"
        class="mx-6 my-3 rounded-md border border-signal-warn bg-surface-1 px-4 py-3 font-ui text-small"
        role="status"
      >
        <div class="text-signal-warn uppercase tracking-eyebrow text-caption">
          No provider configured
        </div>
        <p class="mt-1 text-ink">
          Add an LLM provider to start a conversation.
        </p>
        <button
          type="button"
          class="mt-2 px-3 py-1 rounded-md border border-accent text-accent-text text-caption uppercase tracking-eyebrow hover:bg-surface-2"
          @click="gotoProviders"
        >
          Configure providers
        </button>
      </div>

      <div
        v-else-if="activeProviderUnsupported && surfaceState === 'loaded'"
        class="mx-6 my-3 rounded-md border border-signal-warn bg-surface-1 px-4 py-3 font-ui text-small"
        role="status"
      >
        <div class="text-signal-warn uppercase tracking-eyebrow text-caption">
          Provider not yet supported
        </div>
        <p class="mt-1 text-ink">
          Streaming for this provider's kind isn't wired in this build.
          Add an Anthropic provider to start chatting today.
        </p>
        <button
          type="button"
          class="mt-2 px-3 py-1 rounded-md border border-accent text-accent-text text-caption uppercase tracking-eyebrow hover:bg-surface-2"
          @click="gotoProviders"
        >
          Configure providers
        </button>
      </div>

      <!-- ────── State A: no sessions exist anywhere ────── -->
      <div
        v-if="surfaceState === 'no-sessions'"
        class="flex-1 grid place-items-center px-6 py-12"
      >
        <div class="max-w-md text-center">
          <div
            class="mx-auto mb-6 flex h-16 w-16 items-center justify-center rounded-md border border-accent-hairline bg-surface-1 text-accent text-hero"
            aria-hidden="true"
          >
            +
          </div>
          <h2 class="font-ui text-title font-semibold text-ink">
            Start your first conversation
          </h2>
          <p class="mt-2 font-ui text-sm text-ink-muted">
            {{
              hasAnyProvider
                ? welcomeReadyHelp
                : noProviderHelp
            }}
          </p>
          <div class="mt-6 flex items-center justify-center gap-2">
            <button
              v-if="!hasAnyProvider"
              type="button"
              class="rounded-md border border-accent text-accent-text px-4 py-2 text-xs uppercase tracking-eyebrow font-ui hover:bg-surface-2"
              @click="gotoProviders"
            >
              {{ servedMode ? 'Provider status' : 'Configure providers' }}
            </button>
            <button
              v-else
              type="button"
              class="rounded-md border border-accent bg-surface-1 text-accent-text px-4 py-2 text-xs uppercase tracking-eyebrow font-ui hover:bg-surface-2"
              :data-testid="'welcome-new-session'"
              @click="openNewSession"
            >
              New session
            </button>
          </div>
        </div>
      </div>

      <!-- ────── State B: sessions exist but none selected ────── -->
      <div
        v-else-if="surfaceState === 'no-selection'"
        class="flex-1 grid place-items-center px-6 py-12"
      >
        <div class="max-w-md text-center">
          <div
            class="font-ui text-caption uppercase tracking-eyebrow text-ink-subtle"
          >
            {{ sessionList.length }}
            {{ sessionList.length === 1 ? 'session' : 'sessions' }} ready
          </div>
          <h2 class="mt-2 font-ui text-title font-semibold text-ink">
            Pick a session from the rail
          </h2>
          <p class="mt-1 font-ui text-sm text-ink-muted">
            Or start a fresh one — the new-session dialog lets you pick a
            different model up front.
          </p>
          <button
            type="button"
            class="mt-5 rounded-md border border-accent text-accent-text px-4 py-2 text-xs uppercase tracking-eyebrow font-ui hover:bg-surface-2"
            @click="openNewSession"
          >
            New session
          </button>
        </div>
      </div>

      <!-- ────── State C: url id has no matching session ────── -->
      <div
        v-else-if="surfaceState === 'session-not-found'"
        class="flex-1 grid place-items-center px-6 py-12"
      >
        <div class="max-w-md text-center">
          <div
            class="font-ui text-caption uppercase tracking-eyebrow text-signal-warn"
          >
            Gone
          </div>
          <h2 class="mt-2 font-ui text-title font-semibold text-ink">
            This session doesn't exist
          </h2>
          <p class="mt-1 font-ui text-sm text-ink-muted">
            It may have been deleted, or the link is wrong. Pick another
            from the rail or start a new one.
          </p>
          <div class="mt-5 flex items-center justify-center gap-2">
            <button
              v-if="sessionList.length > 0"
              type="button"
              class="rounded-md border border-border-muted text-ink px-4 py-2 text-xs uppercase tracking-eyebrow font-ui hover:bg-surface-2"
              @click="router.push('/sessions')"
            >
              Back to sessions
            </button>
            <button
              type="button"
              class="rounded-md border border-accent text-accent-text px-4 py-2 text-xs uppercase tracking-eyebrow font-ui hover:bg-surface-2"
              @click="openNewSession"
            >
              New session
            </button>
          </div>
        </div>
      </div>

      <!-- ────── State D: live chat surface ────── -->
      <template v-else>
        <div
          v-if="session.streamingTimedOut.value"
          class="px-4 py-2 border-b border-signal-warn bg-surface-1 font-ui text-small text-signal-warn"
          role="status"
        >
          waiting for stream… (no chunks received in 30s)
        </div>
        <div
          v-if="lastRememberError"
          class="mx-4 my-2 rounded-md border border-signal-warn bg-surface-1 px-3 py-2 font-ui text-small text-signal-warn"
          role="alert"
          data-testid="remember-error-toast"
        >
          <template v-if="lastRememberError.includes('embedder unavailable')">
            <p class="font-semibold">Memory needs an embedder.</p>
            <p class="mt-0.5 text-ink-muted">
              Add a memory-capable provider to enable pin/search/retrieval.
            </p>
            <button
              type="button"
              class="mt-2 font-ui text-caption rounded-sm border border-signal-warn px-2 py-1 hover:bg-surface-2"
              data-testid="remember-error-open-memory-settings"
              @click="router.push('/settings')"
            >
              Open Memory settings
            </button>
          </template>
          <template v-else>
            Could not remember message: {{ lastRememberError }}
          </template>
        </div>
        <div
          class="px-4 pt-2 flex items-center gap-1 border-b border-border-muted"
          data-testid="session-tabs"
        >
          <button
            type="button"
            class="px-3 py-1 rounded-t-sm font-ui text-caption uppercase tracking-eyebrow border-b-2"
            :class="
              activeTab === 'chat'
                ? 'text-accent-text border-accent'
                : 'text-ink-muted border-transparent hover:text-ink'
            "
            data-testid="session-tab-chat"
            @click="activeTab = 'chat'"
          >
            Chat
          </button>
          <button
            type="button"
            class="px-3 py-1 rounded-t-sm font-ui text-caption uppercase tracking-eyebrow border-b-2 flex items-center gap-1"
            :class="
              activeTab === 'artifacts'
                ? 'text-accent-text border-accent'
                : 'text-ink-muted border-transparent hover:text-ink'
            "
            data-testid="session-tab-artifacts"
            @click="activeTab = 'artifacts'"
          >
            <span>Artifacts</span>
            <span class="text-ink-subtle font-mono text-eyebrow">
              ({{ sessionArtifacts.list.value.length }})
            </span>
          </button>
          <button
            type="button"
            class="px-3 py-1 rounded-t-sm font-ui text-caption uppercase tracking-eyebrow border-b-2"
            :class="
              activeTab === 'context'
                ? 'text-accent-text border-accent'
                : 'text-ink-muted border-transparent hover:text-ink'
            "
            data-testid="session-tab-context"
            @click="activeTab = 'context'"
          >
            Context
          </button>
          <!-- Compaction overhead readout (chat-turn-integrity-01PMZ606
               WP12, owner ruling X-7 / CK-08). Hidden until at least one
               compaction call has run anywhere in this process; renders
               the running total tagged with cost.kind = "compaction".
               Deliberately NOT "$X of session total $Y" — the backend
               counter is process-wide, not per-session (see
               core/rpc.CompactionOverheadInfo's doc comment), so a
               session-scoped denominator would misstate what the number
               means. -->
          <span
            v-if="compactionOverheadVisible"
            class="ml-auto px-3 py-1 font-ui text-caption tracking-meta text-ink-muted"
            data-testid="compaction-overhead-line"
            :title="`Running total across this app session; not specific to the conversation you're viewing.${compactionOverheadIndeterminate > 0 ? ` ${compactionOverheadIndeterminate} call(s) had no matching price entry and are excluded from the dollar total.` : ''}`"
          >
            Compaction overhead:
            <span class="text-ink font-mono">
              ${{ compactionOverheadUSD.toFixed(2) }}
            </span>
            across
            <span class="text-ink font-mono">{{ compactionOverheadCalls }}</span>
            {{ compactionOverheadCalls === 1 ? 'compaction' : 'compactions' }}
          </span>
          <!-- Auto-title overhead readout (model-settings-reach-the-model-
               01PMZ101 WP07). Same process-wide-not-per-session shape as
               the compaction row above; hidden until at least one
               auto-title call has run anywhere in this process. -->
          <span
            v-if="autoTitleOverheadVisible"
            class="ml-auto px-3 py-1 font-ui text-caption tracking-meta text-ink-muted"
            data-testid="autotitle-overhead-line"
            :title="`Running total across this app session; not specific to the conversation you're viewing.${autoTitleOverheadIndeterminate > 0 ? ` ${autoTitleOverheadIndeterminate} call(s) had no matching price entry and are excluded from the dollar total.` : ''}`"
          >
            Auto-title overhead:
            <span class="text-ink font-mono">
              ${{ autoTitleOverheadUSD.toFixed(2) }}
            </span>
            across
            <span class="text-ink font-mono">{{ autoTitleOverheadCalls }}</span>
            {{ autoTitleOverheadCalls === 1 ? 'call' : 'calls' }}
          </span>
          <!-- Show full history toggle (compaction-strategy-ui WP07).
               Per-session UI state (NOT persisted) — flips the
               scrollback fetch between listMessagesActive (default,
               hides archived rows) and listMessagesAll (reveals them).
               Always rendered; the toggle is harmless on sessions
               with no compacted history. -->
          <button
            type="button"
            class="px-3 py-1 rounded-sm font-ui text-caption uppercase tracking-eyebrow border"
            :class="[
              compactionOverheadVisible || autoTitleOverheadVisible ? '' : 'ml-auto',
              session.showFullHistory.value
                ? 'border-accent text-accent-text bg-surface-1'
                : 'border-border-muted text-ink-muted hover:text-ink hover:bg-surface-2',
            ]"
            data-testid="show-full-history-toggle"
            :aria-pressed="session.showFullHistory.value"
            @click="session.showFullHistory.value = !session.showFullHistory.value"
          >
            {{ session.showFullHistory.value ? 'Hide archived' : 'Show full history' }}
          </button>
        </div>
        <div
          v-if="lastArtifactError"
          class="mx-4 my-2 rounded-md border border-signal-warn bg-surface-1 px-3 py-2 font-ui text-small text-signal-warn"
          role="alert"
        >
          {{ lastArtifactError }}
        </div>
        <SessionHeader
          v-if="session.session.value && activeTab === 'chat'"
          :session="session.session.value"
          @title-changed="session.refresh()"
        />
        <!-- Reasoning-effort chip: shown when the active model has a reasoning
             knob (provider-implementation-uniformity-01KQ8V4F WP07). -->
        <div
          v-if="session.session.value && activeTab === 'chat' && activeReasoningStyle !== 'none'"
          class="flex justify-end px-4 py-1 border-b border-border-muted"
        >
          <ReasoningControl
            :reasoning-style="activeReasoningStyle"
            :config="activeReasoningConfig"
            :session-id="sessionId"
            :off-with-tools-note="activeReasoningOffWithToolsNote"
            @config-change="(cfg) => { activeReasoningConfig = cfg ?? undefined }"
          />
        </div>
        <div
          v-if="activeTab === 'chat'"
          class="flex-1 min-h-0 grid grid-cols-[minmax(0,1fr)_auto]"
          style="grid-template-rows: minmax(0, 1fr)"
        >
          <!-- Sub-agent live-worker view (subagent-control-and-background-
               tasks-01PMZB11 UNIT-10): when the session currently open IS
               a dispatched sub-agent's child session (activeSubagentBranch
               is non-null — computed off BranchSidebar's real
               Branches_List rows, not a placeholder), SubagentTab owns
               this cell instead of a bare MessageList: same transcript
               (passed through its #transcript slot, unchanged props), plus
               the real status pill / budget meter / Abort-Steer-Pause-
               Resume controls wired to the UNIT-8 RPCs. The standalone
               ChatInput below is hidden in this mode (see its own
               v-if) — SubagentTab's composer is the one steering surface. -->
          <SubagentTab
            v-if="activeSubagentBranch"
            :branch="activeSubagentBranch"
            :child-session-id="sessionId"
            data-testid="session-subagent-tab"
            @abort="onSubagentAbort"
            @steer="onSubagentSteer"
            @pause="onSubagentPause"
            @resume="onSubagentResume"
          >
            <template #transcript>
              <MessageList
                :key="sessionId"
                :messages="visibleMessages"
                :focus-message-id="searchFocusMessageId"
                :streaming-messages="session.streamingMoves.value"
                :waiting="isWaitingForFirstChunk"
                :error-message="session.error.value"
                :error-kind="session.errorKind.value"
                :rememberable="memoryEnabled"
                :saveable="saveArtifactAvailable"
                :project-id="session.session.value?.projectId ?? ''"
                :artifacts-by-message="artifactsByMessage"
                :swept-count="session.sweptCount.value"
                :archive-days="compactionArchiveDays"
                :show-token-meter="showPerMessageTokenMeter"
                :initial-scroll-position="messageListInitialScrollPosition"
                :turn-runs="turnRunsBySpan"
                :undelivered="undeliveredForList"
                :retry-message-id="retryMessageId"
                :auto-retry="session.autoRetry.value"
                :delivery-size-context="deliverySizeContext"
                :tools-menu-available="!servedMode"
                @open-tools="openToolsMenu"
                @retry-delivery="onRetryDelivery"
                @cancel-retry="onCancelDeliveryRetry"
                @new-session="onNudgeNewSession"
                @remember="onRemember"
                @save-artifact="onSaveArtifactFromMessage"
                @open-artifact="openArtifactPreview"
                @branch-from-turn="onBranchFromTurn"
                @resume="onResumeMessage"
                @scroll-position="onMessageListScrollPosition"
              />
            </template>
          </SubagentTab>
          <MessageList
            v-else
            :key="sessionId"
            :messages="visibleMessages"
            :focus-message-id="searchFocusMessageId"
            :streaming-messages="session.streamingMoves.value"
            :waiting="isWaitingForFirstChunk"
            :error-message="session.error.value"
            :error-kind="session.errorKind.value"
            :rememberable="memoryEnabled"
            :saveable="saveArtifactAvailable"
            :project-id="session.session.value?.projectId ?? ''"
            :artifacts-by-message="artifactsByMessage"
            :swept-count="session.sweptCount.value"
            :archive-days="compactionArchiveDays"
            :show-token-meter="showPerMessageTokenMeter"
            :initial-scroll-position="messageListInitialScrollPosition"
            :turn-runs="turnRunsBySpan"
            :undelivered="undeliveredForList"
            :retry-message-id="retryMessageId"
            :auto-retry="session.autoRetry.value"
            :delivery-size-context="deliverySizeContext"
            :tools-menu-available="!servedMode"
            @open-tools="openToolsMenu"
            @retry-delivery="onRetryDelivery"
            @cancel-retry="onCancelDeliveryRetry"
            @new-session="onNudgeNewSession"
            @remember="onRemember"
            @save-artifact="onSaveArtifactFromMessage"
            @open-artifact="openArtifactPreview"
            @branch-from-turn="onBranchFromTurn"
            @resume="onResumeMessage"
            @scroll-position="onMessageListScrollPosition"
          />
          <!-- Sub-agent control-verb failure (UNIT-10) — Abort/Steer/
               Pause/Resume calls can be denied by Cedar or fail at the
               task registry; this surfaces that instead of leaving the
               click silently do nothing. -->
          <div
            v-if="subagentControlError"
            class="mx-4 mb-2 rounded-sm border border-signal-danger bg-surface-1 px-3 py-2 font-ui text-small text-signal-danger"
            role="alert"
            data-testid="subagent-control-error"
          >
            {{ subagentControlError }}
          </div>
          <!-- Branch-from-turn failure — rendered below the chat thread
               (FR-003: the error ref was set but never displayed). -->
          <div
            v-if="branchFromTurnError"
            class="mx-4 mb-2 rounded-sm border border-signal-danger bg-surface-1 px-3 py-2 font-ui text-small text-signal-danger"
            role="alert"
            data-testid="branch-from-turn-error"
          >
            Branch from turn failed: {{ branchFromTurnError }}
          </div>
          <!-- Mid-turn context-overflow recovery (01PMGX01 WP17). The
               conversation outgrew the model's context, so the backend
               compacted it and re-drove the turn. The reply is still
               coming; without this the multi-second compaction pause is
               indistinguishable from a hang. Distinct from the
               session-full banner, which means the turn is over. -->
          <div
            v-if="session.overflowRecovery.value"
            class="mx-4 mb-2 rounded-sm border border-border-muted bg-surface-1 px-3 py-2 font-ui text-small text-ink-muted"
            role="status"
            data-testid="overflow-recovery-notice"
          >
            This conversation outgrew the model's context. It was
            compacted and the turn is being retried.
          </div>

          <!-- Live-stream truncation (served mode only). The server drops
               frames rather than stalling the whole harness when this
               browser cannot keep up; when it does, the transcript above
               is INCOMPLETE. Saying nothing here would leave a half
               answer looking like a whole one. The full turn is persisted
               server-side, so reopening the conversation recovers it. -->
          <div
            v-if="session.streamTruncated.value"
            class="mx-4 mb-2 rounded-sm border border-signal-warn bg-surface-1 px-3 py-2 font-ui text-small text-signal-warn"
            role="status"
            data-testid="stream-truncated-notice"
          >
            {{ streamTruncatedCopy(session.streamTruncated.value) }}
            <button
              type="button"
              class="ml-2 underline underline-offset-2"
              data-testid="stream-truncated-reload"
              @click="session.refresh()"
            >
              Reload conversation
            </button>
          </div>
          <BranchSidebar
            v-if="hasSession && !servedMode"
            ref="branchSidebarRef"
            :parent-session-id="sessionId"
            class="hidden lg:flex"
            @open="onBranchOpen"
            @create="openCreateBranchModal"
          />
        </div>
        <div
          v-else-if="activeTab === 'artifacts'"
          class="flex-1 min-h-0 overflow-y-auto px-4 py-3"
          data-testid="session-artifacts-tab"
        >
          <p
            v-if="sessionArtifacts.list.value.length === 0"
            class="font-ui text-xs text-ink-muted"
            data-testid="session-artifacts-empty"
          >
            No artifacts yet. Code blocks with
            <code class="font-mono">title="filename.ext"</code> and tool
            outputs are captured automatically.
          </p>
          <table
            v-else
            class="w-full text-left font-ui text-xs"
            data-testid="session-artifacts-table"
          >
            <thead>
              <tr
                class="text-eyebrow uppercase tracking-eyebrow text-ink-subtle"
              >
                <th class="px-2 py-1.5 font-medium">Source</th>
                <th class="px-2 py-1.5 font-medium">Title</th>
                <th class="px-2 py-1.5 font-medium">Mime</th>
                <th class="px-2 py-1.5 font-medium">Size</th>
                <th class="px-2 py-1.5 font-medium">Created</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="a in sessionArtifacts.list.value"
                :key="a.id"
                class="cursor-pointer hover:bg-surface-2"
                :data-testid="`session-artifacts-row-${a.id}`"
                @click="openArtifactPreview(a)"
              >
                <td class="px-2 py-1.5 text-ink-subtle font-mono text-caption">
                  {{ a.source }}
                </td>
                <td class="px-2 py-1.5 text-ink truncate max-w-[40ch]">
                  {{ a.title }}
                </td>
                <td class="px-2 py-1.5 text-ink-muted font-mono text-caption">
                  {{ a.mimeType }}
                </td>
                <td class="px-2 py-1.5 text-ink-muted font-mono text-caption">
                  {{ formatSize(a.byteSize) }}
                </td>
                <td class="px-2 py-1.5 text-ink-subtle font-mono text-caption">
                  {{ formatTimestamp(a.createdAt) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div
          v-else-if="activeTab === 'context'"
          class="flex-1 min-h-0 overflow-y-auto"
          data-testid="session-context-tab"
        >
          <ResolvedContextPanel :session-id="sessionId" />
        </div>

        <!-- footer status bar: muted model picker + context window meter -->
        <div
          v-if="activeProvider && allChoices.length > 0"
          class="relative flex items-center justify-between gap-3 border-t border-border-muted bg-surface-0 px-4 py-1.5 font-ui text-caption text-ink-subtle"
          data-testid="session-status-bar"
        >
          <!-- A disclosure, not an ARIA menu: the list holds plain buttons
               and no menu keyboard model (HARNESSUI-028, WAI-ARIA APG
               disclosure pattern; WCAG 2.2 SC 4.1.2). -->
          <button
            ref="switcherTrigger"
            type="button"
            class="flex items-center gap-1.5 rounded-sm px-1.5 py-0.5 hover:bg-surface-2 hover:text-ink"
            :data-testid="'session-model-switcher'"
            :aria-expanded="switcherOpen"
            aria-controls="session-model-switcher-list"
            @click="toggleSwitcher"
            @keydown.esc="closeSwitcher"
          >
            <span class="uppercase tracking-eyebrow text-ink-subtle">
              model
            </span>
            <span class="font-mono text-ink-muted">
              {{ activeModelId || '—' }}
            </span>
            <span
              v-if="activeModelCachesPrompts"
              class="rounded-sm border border-border-muted px-1 text-eyebrow text-ink-subtle"
              title="Requests to this model mark the system prompt and loaded tools for the provider's prompt cache."
              data-testid="session-model-caches-prompts"
            >caches prompts</span>
            <span aria-hidden="true">▾</span>
          </button>
          <div
            v-if="switcherOpen"
            id="session-model-switcher-list"
            class="absolute z-30 bottom-full mb-1 left-3 max-h-72 w-80 overflow-y-auto rounded-sm border border-border-muted bg-surface-1 shadow-lg"
            role="group"
            aria-label="Choose a model"
            data-testid="session-model-switcher-list"
            @keydown.esc="closeSwitcher"
          >
            <div
              class="px-3 py-1.5 text-eyebrow uppercase tracking-eyebrow text-ink-subtle border-b border-border-muted"
            >
              {{
                activeFamily ? `Same family (${activeFamily})` : 'Available'
              }}
            </div>
            <button
              v-for="c in familyChoices"
              :key="`${c.providerId}::${c.modelId}`"
              type="button"
              class="block w-full px-3 py-1.5 text-left text-sm font-ui hover:bg-surface-2"
              :class="
                c.providerId === activeProviderId &&
                c.modelId === activeModelId
                  ? 'text-accent-text'
                  : 'text-ink'
              "
              :aria-current="c.providerId === activeProviderId && c.modelId === activeModelId ? 'true' : undefined"
              @click="pickModel(c.providerId, c.modelId)"
            >
              <div class="font-mono text-xs">{{ c.modelId }}</div>
              <div class="text-eyebrow text-ink-subtle">
                {{ c.providerName }}<template v-if="modelCachesPrompts(c.providerId, c.modelId)"> · caches prompts</template>
              </div>
            </button>
            <div
              v-if="otherFamilyChoices.length > 0"
              class="px-3 py-1.5 text-eyebrow uppercase tracking-eyebrow text-ink-subtle border-t border-border-muted"
            >
              Other families (cross-family blocked)
            </div>
            <p
              v-if="otherFamilyChoices.length > 0"
              class="px-3 pb-1 text-eyebrow text-ink-subtle"
              data-testid="session-model-switcher-blocked-reason"
            >
              Switching family mid-conversation would change tokenisers. Start a new session to use one of these.
            </p>
            <div
              v-for="c in otherFamilyChoices"
              :key="`disabled-${c.providerId}::${c.modelId}`"
              class="block w-full px-3 py-1.5 text-left text-sm font-ui text-ink-subtle opacity-60 cursor-not-allowed"
              aria-disabled="true"
              :title="
                `Different family (${c.family}) — would swap tokenisers ` +
                `mid-conversation. Start a new session to use this model.`
              "
            >
              <div class="font-mono text-xs">{{ c.modelId }}</div>
              <div class="text-eyebrow">
                {{ c.providerName }} · {{ c.family }}
              </div>
            </div>
          </div>
          <ToolsMenu
            v-if="hasSession"
            v-model:open="toolsMenuOpen"
            :session-id="sessionId"
            :project-id="session.session.value?.projectId ?? ''"
            :composition="sessionUsage?.composition ?? null"
            :window-tokens="contextDenominator"
            :served-mode="servedMode"
          />
          <!-- Cost pill (token-cost-telemetry-01KQ8TD7 WP04) -->
          <CostCell
            :usage="sessionUsage"
            :loading="sessionUsageLoading"
          />
          <!-- llm-call-telemetry-01LLMTEL01 WP02: read-only "Model calls"
               disclosure under the cost readout (local model-call store). -->
          <ModelCallsDisclosure
            v-if="hasSession"
            :session-id="sessionId"
            :served-mode="servedMode"
          />
          <!-- Context window meter.
               Known window (hasContextWindow): bar + pct + used/max label.
               Unknown window (!hasContextWindow): greyed label only — no bar,
               no percentage, no misleading 200k fallback. -->
          <ContextCompositionPopover
            v-slot="{ open: compositionOpen }"
            :composition="sessionUsage?.composition ?? null"
          >
          <span
            class="flex items-center gap-2"
            data-testid="session-context-meter"
            :title="compositionOpen
              ? undefined
              : hasContextWindow
                ? `Context use — ${contextNumerator.toLocaleString()} of ${contextDenominator.toLocaleString()} tokens`
                : 'Context window size unknown for this model'"
          >
            <span
              class="uppercase tracking-eyebrow"
              :class="hasContextWindow ? 'text-ink-subtle' : 'text-ink-subtle'"
            >
              context
            </span>
            <template v-if="hasContextWindow">
              <span class="block h-1 w-24 rounded-full bg-surface-2 overflow-hidden">
                <span
                  class="block h-full transition-[width] duration-300"
                  :class="{
                    'bg-signal-ok': contextBarTone === 'ok',
                    'bg-signal-warn': contextBarTone === 'warn',
                    'bg-signal-danger': contextBarTone === 'danger',
                  }"
                  :style="{ width: contextWindowPct + '%' }"
                ></span>
              </span>
              <span class="font-mono text-ink-muted tabular-nums">
                {{ contextWindowPct }}%
              </span>
              <span class="font-mono text-ink-subtle">
                {{ contextWindowLabel }}
              </span>
            </template>
            <span
              v-else
              class="font-mono text-ink-subtle"
              data-testid="session-context-meter-unknown"
            >
              unknown
            </span>
          </span>
          </ContextCompositionPopover>
        </div>
        <!-- Long-session nudge banner (v0.5.6 memory-trust-signals).
             Appears once per session when message/token thresholds are crossed.
             Dismissed per-session via nudgeDismissedForSessionId. -->
        <LongSessionNudge
          v-if="nudgeVisible"
          data-testid="long-session-nudge-banner"
          @branch="onNudgeBranch"
          @new-session="onNudgeNewSession"
          @dismiss="onNudgeDismiss"
        />
        <!-- Advisor seam chip (laya-advisors-01LAYA001 WP07). Passive
             inline chip; accept/dismiss round-trips through
             Advice_Respond via useAdviceChips. -->
        <AdviceChip
          v-if="adviceChips.activeChip.value"
          :chip="adviceChips.activeChip.value"
          @accept="onAdviceChipAccept"
          @dismiss="onAdviceChipDismiss"
        />
        <!-- Advisor seam auto-act notice (laya-advisors-01LAYA001 WP07,
             spec §3: "auto-act AND notify"). Fires when branch_now
             auto-acts at the Autonomous tier — the ONLY visible signal
             the user gets that a branch was created on their behalf. -->
        <AdviceAutoActedBanner
          v-if="adviceChips.autoActedBanner.value"
          :notice="adviceChips.autoActedBanner.value"
          @open="onAdviceAutoActedOpen"
          @dismiss="onAdviceAutoActedDismiss"
        />
        <!-- SlashArgFill panel (WP06): shown when the user picks a
             user-defined slash command that declares input args.
             Rendered above the composer so the arg-fill panel and the
             input are both visible. The panel owns its own submit/cancel
             buttons; the composer stays visible for context. -->
        <SlashArgFill
          v-if="pendingArgFill"
          :command="pendingArgFill.command"
          class="mx-4 mb-2"
          data-testid="session-slash-arg-fill"
          @submit="onArgFillSubmit"
          @cancel="dismissArgFill"
        />
        <!-- ComposerError: surfaced when a knob-policy rejection (ErrUnsupportedFeature)
             stops the last message (provider-implementation-uniformity-01KQ8V4F WP08). -->
        <DeliveryBanner
          v-if="deliveryBannerFailure && !activeSubagentBranch"
          :failure="deliveryBannerFailure"
          :auto-retry="session.autoRetry.value"
          :settings-available="!servedMode"
          :size-context="deliverySizeContext"
          :tools-available="!servedMode"
          class="mx-3 mb-2"
          @open-tools="openToolsMenu"
          @retry="onRetryDelivery()"
          @cancel-retry="onCancelDeliveryRetry"
          @open-settings="onOpenProviderSettings"
        />
        <ComposerError
          v-if="composerErrorText"
          :error="composerErrorText"
          class="mx-3 mb-2"
          @dismiss="onComposerErrorDismiss"
        />
        <ChatInput
          v-if="!activeSubagentBranch"
          v-model="session.draft.value"
          :streaming="isStreaming"
          :queue-depth="sendQueue.length"
          :disabled="
            !activeProvider ||
            activeProviderUnsupported ||
            session.loading.value
          "
          :disabled-hint="
            !activeProvider && providersLoaded
              ? 'No provider configured — go to Providers to add one before sending.'
              : undefined
          "
          :estimate="composerUsageEstimate"
          :session-id="sessionId"
          :error-banner="session.error.value"
          :provider-kind="activeProvider?.kind ?? ''"
          :model-id="activeModelId"
          @send="onSend"
          @send-blocks="onSendBlocks"
          @cancel="onCancel"
          @slash-command="onSlashCommand"
          @bash-command="onBashCommand"
        />
      </template>
    </div>
    <NewSessionDialog
      :open="newSessionDialogOpen"
      @close="onNewSessionDialogClose"
    />
    <!-- Confirm-each tool confirmations moved to App.vue
         (workflow-tool-permission-gate hang fix): the queue is
         process-global (ConfirmBus.HasChannel() is not per-session/per-view),
         so mounting the modal only here meant navigating to /workflows
         unsubscribed the one surface that could answer a parked
         confirm_each call, hanging any workflow tool dispatch that
         parked. See App.vue for the live mount. -->
    <!-- Plan approval modal (p0-wiring-fixes WP01) — renders when the model
         has exited plan_mode and the toolloop is awaiting user approval. -->
    <PlanApprovalModal
      v-if="pendingPlanId && pendingPlanText !== null && sessionId"
      :session-id="sessionId"
      :plan-id="pendingPlanId"
      :plan="pendingPlanText"
      @approved="onPlanApproved"
      @discarded="onPlanDiscarded"
      @edited="onPlanEdited"
    />
    <CreateBranchModal
      v-if="hasSession"
      :parent-session-id="sessionId"
      :open="createBranchModalOpen"
      @close="closeCreateBranchModal"
      @created="closeCreateBranchModal"
    />
    <!-- provider-keychain-rotation-01KQ8TD9 WP05 — auth failure toast (rich-UI; not in useEventToasts) -->
    <!-- MergeSuggestionToast, CostThresholdToast, RetryAfterRotateToast removed in WP02 review fix — now handled by useEventToasts() -->
    <AuthFailureToast :auto-resume-enabled="autoResumeOnKeyRotation" />
    <!-- model-fallback-routing-01NDFSEX04 WP05 — fallback-active indicator pill -->
    <FallbackActivePill />
    <!-- The four family permission modals live in App.vue (HARNESSUI-005):
         a prompt raised while the user is on another route must still be
         answerable. -->
    <MigrationToast />
    <ArtifactPreview
      :open="artifactPreviewOpen"
      :payload="artifactPreviewPayload"
      :project-id="session.session.value?.projectId ?? ''"
      :on-promote="promoteArtifact"
      :on-delete="deleteArtifact"
      @close="closeArtifactPreview"
    />
    <!-- Fleet handoff: share session dialog (fleet-context-sync-01NDFSEX15 WP07) -->
    <ShareSessionDialog
      v-if="shareDialogOpen"
      :open="shareDialogOpen"
      :session-i-d="sessionId"
      @close="onShareClose"
      @shared="onShared"
    />
    <!-- Remote purge confirm (fleet-enforcement-truth-01PMZ505 WP13) -->
    <TextPromptDialog
      :open="saveArtifactTarget !== null"
      title="Save as artifact"
      label="Title"
      :initial-value="saveArtifactSuggested"
      confirm-label="Save"
      @confirm="confirmSaveArtifact"
      @cancel="saveArtifactTarget = null"
    />
    <ConfirmDialog
      v-bind="confirmState"
      @confirm="confirmState.resolve(true)"
      @cancel="confirmState.resolve(false)"
    />
  </div>
</template>
