<script setup lang="ts">
/**
 * ContextsView — the Context Library landing page.
 *
 * Three-column layout (plan §6 / spec §6):
 *   1. Tree   (left)   — folders + files rooted at <DataDir>/contexts/
 *   2. Preview (centre) — read view + in-place editor (WP05)
 *   3. Recent (right)   — N most-recently-applied paths (LRU JSON)
 *
 * WP05 additions on top of WP01:
 *   - Inline editor in ContextPreview wired through `client.contexts.save`
 *     (Save → re-fetch tree so size + modified refresh).
 *   - "Show hidden" toggle in the page header (calls `listAll` instead
 *     of `list` when on; chassis-internal .trash + .recent.json stay
 *     hidden either way).
 *   - "Import file…" button reads a local `.md` / `.markdown` / `.txt`
 *     and saves it under the currently-selected directory (or the
 *     library root when nothing is selected).
 *   - Listener on the `contexts:tree-changed` topic emitted by the Go
 *     side fsnotify watcher (WP05 watcher polish). External writes
 *     fan out to every subscriber within ~200 ms; we re-fetch the
 *     tree and surface a brief "external change detected" toast.
 *
 * WP07 additions (fleet-context-graph-sync-01NDFSEX17):
 *   - Sync status strip in the tree panel header (team cap, pull count,
 *     cursor). Hidden when fleet is not signed in / team cap absent.
 *   - "Share to team" affordance in the preview panel for files. Usable
 *     when the fleet-session store's `team_graph_sharing` capability is on
 *     (fleet-session-truth-01DOGF0A FR-8 — the D5 switch-over); otherwise
 *     rendered disabled with `sharingDisabledReason`
 *     (knowledge-home-01DOGF0E WP04 — it used to be hidden, contradicting
 *     the "hidden vs broken" doctrine below).
 *   - First-publish confirm: "This entry will be visible to your org" so
 *     users don't accidentally publish secrets into a shared layer (NFR-006).
 *   - `publish` calls `client.contexts.publish` with the path as the LOCAL
 *     node id; the Go sync layer maps it to a stable per-install UUID
 *     (core/fleet/wire_id.go) — fleet only accepts UUID node ids.
 *
 * WP16 additions (controls-and-readouts-that-tell-the-truth-01PMZ808 UNIT-11):
 *   - Rename / delete are inline row affordances in `ContextTree` — this view
 *     owns the `client.contexts.rename` / `.delete` calls and the sibling-path
 *     computation. Delete moves the node to the library trash (30-day TTL,
 *     `core/contexts/library.go:Delete`), not a hard delete.
 *   - "Promote to org" sits beside "Share to team" and calls
 *     `client.contexts.promote` with the same deterministic nodeID. Per
 *     spec §1.10 it renders disabled-with-a-reason when fleet's team cap is
 *     off rather than hidden — a hidden control and a broken one are
 *     different lies.
 *   - The "Team search" panel calls `client.contexts.search`
 *     (Contexts_ContextSearch), a server-side title+body search over the
 *     *fleet* context graph — distinct from the WP11 client-side text
 *     filter above, which only searches the locally-loaded tree. "Export"
 *     calls `client.contexts.export` (Contexts_ContextExport) and downloads
 *     the decoded payload. Both are disabled-with-a-reason under the same
 *     fleet gate as promote, for the same reason.
 *
 * Publish layer:
 *   - The publish confirm dialog offers an explicit "team" vs. "org"
 *     choice (`publishLayer`). For "team" it shows the caller's teams as a
 *     tree (kenaz-fleet spec 018 H-1) and sends the chosen team's id. When
 *     the team list is unavailable no team_id is sent and the backend
 *     resolves a "team" request to the enrolled fleet identity's team_id
 *     (Context_Publish in core/rpc/views/contexts/impl.go); a teamless
 *     identity gets an error
 *     and nothing is shared. "org" is disabled for a known non-admin because
 *     Fleet allows it only for admins and owners.
 *     `publishResult.effective_layer` states where the entry went.
 *
 * knowledge-home-01DOGF0E FR-7 (owner ruled D4 "build", 2026-10-05):
 *   - With a folder selected, Share… / Promote become "Share folder…" /
 *     "Promote folder…" and open FolderShareDialog — a client-side
 *     sequential batch over the per-entry publish/promote bindings
 *     (folderBatch.ts). The interim per-file-only folder sentence is
 *     retired; a folder gets the same `sharingDisabledReason` as a file.
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue';
import CanvasHead from '@/shell/CanvasHead.vue';
import { Plus, FileText } from '@/shell/icons';
import { useHarnessClient } from '@/lib/useHarnessAPI';
import { isKnownNonAdmin, useFleetSession } from '@/lib/fleetSession';
import { useServedMode } from '@/lib/useServedMode';
import NotAvailableInServedMode from '@/components/ui/NotAvailableInServedMode.vue';
import type {
  ContextNode,
  ContextSyncStatusView,
  ContextShareStateView,
  ContextPublishResult,
  ContextPromoteResult,
  ContextSearchHitView,
} from '@/lib/types';
import ContextTree from './ContextTree.vue';
import ContextPreview from './ContextPreview.vue';
import { isPulledEntryPath, PULLED_ENTRY_READ_ONLY_REASON } from '@/lib/pulledContext';
import GlobalContextPanel from '@/components/settings/GlobalContextPanel.vue';
import ContextRecent from './ContextRecent.vue';
import ContextHealthCard from '@/components/context/ContextHealthCard.vue';
import FolderShareDialog from './FolderShareDialog.vue';
import { contextEntryTitle, contextNodeID, type FolderBatchMode } from './folderBatch';
import { publishOutcome } from './shareOutcome';
import TeamPicker from '@/components/fleet/TeamPicker.vue';
import {
  initialShareTeam,
  pickableTeams,
  readShareStates,
  shareMoveWarning,
  staysWithTeamNote,
  useFleetTeams,
} from '@/lib/fleetTeams';

const props = defineProps<{
  /**
   * Rendered inside KnowledgeView's Curated section (knowledge-home-01DOGF0E
   * WP02): Knowledge owns the page header, so this view drops its own
   * CanvasHead and shows the library location in its toolbar instead.
   */
  embedded?: boolean;
}>();

const servedMode = useServedMode();
const client = useHarnessClient();

const tree = ref<ContextNode | null>(null);
const recent = ref<readonly string[]>([]);
const rootPath = ref<string>('');
const treeError = ref<string | null>(null);

const selectedPath = ref<string | null>(null);

const previewContent = ref<string>('');
const previewLoading = ref(false);
const previewError = ref<string | null>(null);

/**
 * selectedFolder — the folder row the user last clicked
 * (knowledge-home-01DOGF0E WP05, FR-7). The owner's F10 case was "kameas-ai
 * folder selected → no sharing affordance at all", because folder clicks
 * only expanded the row. Folder and file selection are mutually exclusive:
 * selecting a folder clears the previewed file (otherwise the preview would
 * show one file while the sharing section talked about the folder — review
 * F6), and "+ Folder" / import then target the selected folder. Share /
 * Promote then act on the folder via the FR-7 batch dialog.
 */
const selectedFolder = ref<string | null>(null);

function selectFolder(path: string) {
  selectedFolder.value = path;
  selectedPath.value = null;
  previewContent.value = '';
  previewError.value = null;
  previewLoading.value = false;
}

const showHidden = ref(false);
const externalChangeToast = ref(false);
let externalChangeToastTimer: ReturnType<typeof setTimeout> | null = null;

const importInputRef = ref<HTMLInputElement | null>(null);
const importError = ref<string | null>(null);

// ── Fleet context-graph sync (WP07) ──────────────────────────────────────────

/** Snapshot of the fleet context-graph syncer state. */
const syncStatus = ref<ContextSyncStatusView | null>(null);

/**
 * showPublishConfirm controls the "visible to your org" first-publish
 * dialog. The dialog must be confirmed before the actual publish call.
 */
const showPublishConfirm = ref(false);
/**
 * publishLayer is the user's deliberate layer choice in the confirm
 * dialog — "team" (default) or "org".
 */
const publishLayer = ref<'team' | 'org'>('team');
/**
 * The caller's teams as a tree and the one a "team" share goes to, by id
 * (kenaz-fleet spec 018 H-1). Loaded fresh each time the share dialog opens
 * (this view is kept alive across account switches). Fleet overwrites an
 * entry's team on re-share, so the dialog starts on the team the entry is
 * shared with now (Fleet's team_id for the node this install pushed, else the
 * local share record; Context_ShareStates); a never-shared entry starts on
 * the enrolled identity's team. Until both reads finish there is no picker
 * and "Yes, share" is disabled.
 */
const fleetTeams = useFleetTeams(client);
const publishTeams = computed(() => pickableTeams(fleetTeams.teams.value));
const publishTeamId = ref('');
const publishPrior = ref<ContextShareStateView | null>(null);
const publishReady = ref(false);
let publishOpenSeq = 0;
/** Plain warning when the chosen audience moves the entry off its current team. */
const publishMoveWarning = computed(() =>
  publishReady.value
    ? shareMoveWarning(fleetTeams.teams.value, publishPrior.value, {
        layer: publishLayer.value,
        teamId: publishTeamId.value,
      })
    : null,
);
/** With no team list, says a re-share keeps the entry on its recorded team. */
const publishStaysNote = computed(() =>
  publishReady.value ? staysWithTeamNote(publishTeams.value, [publishPrior.value], publishLayer.value) : null,
);
/** Result of the most recent publish call (shown inline). */
const publishResult = ref<ContextPublishResult | null>(null);
/** Error string from the last publish call. */
const publishError = ref<string | null>(null);
/** Whether a publish call is in progress. */
const publishLoading = ref(false);

/**
 * teamCapEnabled is true when fleet has the team-graph sharing cap.
 *
 * fleet-session-truth-01DOGF0A FR-8: read from the shared fleet-session
 * capability set — the same one LeftRail's gates read — instead of this
 * view's one-shot syncStatus() fetch, which only refreshed on mount. A
 * capability arriving or leaving now re-renders this gate and the rail's in
 * the same tick (dogfood F10a: the org-promote affordance stayed hidden
 * behind a capability snapshot the rest of the app disagreed with).
 * syncStatus still feeds the strip's cursor / pull count / errors.
 */
const fleetSessionStore = useFleetSession(client);
const teamCapEnabled = computed(() => fleetSessionStore.capability('team_graph_sharing'));
/**
 * A known member (not admin/owner): an org-wide share is admin-governed, so
 * Fleet opens a merge request for an entry the member already shares with a
 * team and an admin reviews it (spec 018 H-3, contract §1b). Unknown roles
 * get no note; Fleet decides either way.
 */
const orgNeedsReview = computed(() => isKnownNonAdmin(fleetSessionStore.identity.value?.roles));
/** The last publish's per-item outcome in plain words (shareOutcome.ts). */
const publishOutcomeView = computed(() => (publishResult.value ? publishOutcome(publishResult.value) : null));
/** An org-wide share of the entry waiting for review, from the share record. */
const publishPendingId = computed(() => publishPrior.value?.pending_merge_request_id ?? '');

/**
 * sharingDisabledReason — why Share… / Promote are disabled, or null when
 * they are usable (knowledge-home-01DOGF0E WP04, spec FR-6). Sharing
 * controls are never hidden for capability reasons: a user who cannot see
 * the control cannot learn the feature exists or what would enable it
 * (dogfood F10b — "i see no way to promote my kameas-ai context").
 *
 * Source: the FleetSession store (fleet-session-truth-01DOGF0A) — the D5
 * switch-over, completed at release assembly (adversarial-review F1: both
 * branches had assumed the other would do it). The store's state splits
 * signed-out / needs-reauth / degraded / capability-missing; the gate
 * (`teamCapEnabled`) reads the same store.
 */
const sharingDisabledReason = computed<string | null>(() => {
  if (teamCapEnabled.value) return null;
  const snap = fleetSessionStore.session.value;
  const st = snap?.state;
  // needs-reauth is a degraded reason, not a state (the token lacks a
  // required claim/scope until the user re-signs-in).
  if (st === 'degraded' && snap?.reason === 'needs_reauth') {
    return 'Sharing is paused — your sign-in needs an update. Use “Update sign-in” in the account menu, then sharing resumes.';
  }
  switch (st) {
    case 'signed_out':
      return 'Sharing is off — you are signed out of fleet. Sign in with a team-graph-enabled account to share.';
    case 'degraded':
      return 'Sharing is paused — the fleet connection is degraded right now. It retries automatically; sharing resumes when the connection recovers.';
    case 'signing_in':
      return 'Sharing will be available once sign-in completes.';
    case 'signed_in':
      // Signed in but the team-graph capability is off for this account.
      return 'Sharing is off — this account does not have the team-graph capability. Ask an admin to enable team context sharing.';
    case 'disabled':
    default:
      // Fleet disabled/not configured (local-only), or no snapshot yet.
      return 'Sharing is off — fleet team sync is not set up on this device. Sharing needs a signed-in fleet connection with the team-graph capability.';
  }
});

/** What the sharing controls act on: the last-clicked folder, else the selected file. */
const shareTarget = computed<'folder' | 'file' | null>(() => {
  if (selectedFolder.value !== null) return 'folder';
  if (selectedPath.value) return 'file';
  return null;
});

/**
 * Why Share… / Promote cannot act, for either target. A folder target
 * (FR-7, D4 ruled 2026-10-05) gets the same FleetSession reason as a file:
 * there is one capability gate, not a folder-specific one.
 */
const shareBlockedReason = computed<string | null>(() => {
  if (shareTarget.value === null) return null;
  // A teammate's pulled entry is never re-shared as the member's own.
  if (shareTarget.value === 'file' && isPulledEntryPath(selectedPath.value)) {
    return PULLED_ENTRY_READ_ONLY_REASON;
  }
  return sharingDisabledReason.value;
});

// ── Folder share / promote batch (knowledge-home-01DOGF0E FR-7) ─────────
/**
 * folderDialogMode — which batch dialog is open for the selected folder,
 * or null. The folder buttons open the dialog even when sharing is off:
 * the dialog then lists the entries with every control disabled and the
 * same `sharingDisabledReason` sentence, so the user can see what a folder
 * share would cover and what would enable it (FR-6 "never hidden").
 */
const folderDialogMode = ref<FolderBatchMode | null>(null);
/**
 * folderDialogNode — the folder node captured when the dialog opened. The
 * dialog is gated on THIS, not on a recompute from `tree`: a
 * `contexts:tree-changed` reload (an outside rename/removal) must not
 * unmount a running batch and orphan it out of sight.
 */
const folderDialogNode = ref<ContextNode | null>(null);

function closeFolderDialog() {
  folderDialogMode.value = null;
  folderDialogNode.value = null;
}

const selectedFolderNode = computed<ContextNode | null>(() =>
  selectedFolder.value === null ? null : findNode(tree.value, selectedFolder.value),
);

function openFolderDialog(mode: FolderBatchMode) {
  if (shareTarget.value !== 'folder' || !selectedFolderNode.value) return;
  folderDialogNode.value = selectedFolderNode.value;
  folderDialogMode.value = mode;
}

function onShareClick() {
  if (shareTarget.value === 'folder') openFolderDialog('share');
  else openPublishConfirm();
}

function onPromoteButton() {
  if (shareTarget.value === 'folder') openFolderDialog('promote');
  else void onPromoteClick();
}

/** Local node ID for the selected file (its path; shared with the folder batch). */
const selectedNodeID = computed(() => (selectedPath.value ? contextNodeID(selectedPath.value) : ''));

async function loadSyncStatus() {
  try {
    syncStatus.value = await client.contexts.syncStatus();
  } catch {
    // Fleet not wired — treat as local-only.
    syncStatus.value = null;
  }
}

/**
 * openPublishConfirm — show the "visible to your org" confirm dialog.
 * Guarded on teamCapEnabled (the button is disabled, not hidden, when the
 * cap is off). Resets the
 * layer choice to "team" (the default, still-most-common intent) each
 * time the dialog opens.
 */
function openPublishConfirm() {
  if (!teamCapEnabled.value || shareTarget.value !== 'file') return;
  if (isPulledEntryPath(selectedPath.value)) return;
  publishError.value = null;
  publishResult.value = null;
  publishLayer.value = 'team';
  // Never show or send a previous account's teams: start empty each time.
  fleetTeams.reset();
  publishTeamId.value = '';
  publishPrior.value = null;
  publishReady.value = false;
  showPublishConfirm.value = true;
  const seq = ++publishOpenSeq;
  const nodeID = selectedNodeID.value;
  const prior = readShareStates(client, [nodeID]).then(
    (states) => states.find((st) => st.node_id === nodeID) ?? null,
  );
  void Promise.all([fleetTeams.load(), prior]).then(([, p]) => {
    if (seq !== publishOpenSeq) return; // the dialog was reopened meanwhile
    publishPrior.value = p;
    publishTeamId.value = initialShareTeam(
      publishTeams.value,
      p?.layer === 'team' ? p.team_id : undefined,
      fleetSessionStore.identity.value?.teamId,
    );
    publishReady.value = true;
  });
}

/**
 * confirmPublish — the user clicked "Yes, share" in the confirm dialog.
 * Calls client.contexts.publish with the selected file's metadata and the
 * user's chosen layer. The nodeID is derived from the path (stable
 * cross-session). A "team" share sends the picked team's id; with no team
 * list (older Fleet, read failed) none is sent and the backend uses the
 * enrolled identity's team, refusing a "team" request for a teamless
 * identity. `result.effective_layer` is
 * always what actually happened and is what gets shown to the user, not
 * the requested layer.
 */
async function confirmPublish() {
  // Not before the team list and the entry's share record are read: a click
  // then could move a team-shared entry to the org root.
  if (!publishReady.value) return;
  showPublishConfirm.value = false;
  if (!selectedPath.value || !previewContent.value) return;
  publishLoading.value = true;
  publishError.value = null;
  publishResult.value = null;
  try {
    // With no team list, a re-share stays on the entry's current team rather
    // than falling back to the enrolled (root) team.
    const prior = publishPrior.value;
    const fallback = prior?.layer === 'team' ? prior.team_id ?? '' : '';
    const teamID =
      publishLayer.value === 'team' ? (publishTeams.value.length > 0 ? publishTeamId.value : fallback) : '';
    const result = await client.contexts.publish({
      node_id: selectedNodeID.value,
      layer: publishLayer.value,
      kind: 'guidance',
      title: contextEntryTitle(selectedPath.value),
      body: previewContent.value,
      version: 1,
      ...(teamID ? { team_id: teamID } : {}),
    });
    publishResult.value = result;
    // Reload sync status to show updated pull count.
    await loadSyncStatus();
  } catch (e) {
    publishError.value = e instanceof Error ? e.message : 'Publish failed.';
  } finally {
    publishLoading.value = false;
  }
}

// ── Promote (WP16) ────────────────────────────────────────────────────────
/** Result of the most recent promote call. */
const promoteResult = ref<ContextPromoteResult | null>(null);
/** Error string from the last promote call. */
const promoteError = ref<string | null>(null);
/** Whether a promote call is in progress. */
const promoteLoading = ref(false);

/**
 * onPromoteClick — elevate the selected file's fleet entry from
 * team_shared to org_shared. Guarded on `teamCapEnabled` per spec §1.10:
 * the button stays visible and clickable-looking whenever a file is
 * selected, but a disabled state (with the reason shown alongside it)
 * covers the fleet-off case rather than hiding the control outright.
 */
async function onPromoteClick() {
  if (!teamCapEnabled.value || shareTarget.value !== 'file' || !selectedPath.value) return;
  if (isPulledEntryPath(selectedPath.value)) return;
  promoteLoading.value = true;
  promoteError.value = null;
  promoteResult.value = null;
  try {
    promoteResult.value = await client.contexts.promote(selectedNodeID.value);
  } catch (e) {
    promoteError.value = e instanceof Error ? e.message : 'Promote failed.';
  } finally {
    promoteLoading.value = false;
  }
}

// ── Rename / delete (WP16) ───────────────────────────────────────────────

/** siblingPath computes the new path for a rename: same parent dir, new leaf name. */
function siblingPath(path: string, newName: string): string {
  const safeName = newName.replace(/[/\\]+/g, '-');
  const i = path.lastIndexOf('/');
  return i === -1 ? safeName : `${path.slice(0, i)}/${safeName}`;
}

async function onRenameNode({ path, newName }: { path: string; newName: string }) {
  const trimmed = newName.trim();
  if (!trimmed) return;
  const newPath = siblingPath(path, trimmed);
  if (newPath === path) return;
  treeError.value = null;
  try {
    await client.contexts.rename(path, newPath);
    if (selectedPath.value === path) {
      selectedPath.value = newPath;
    }
    if (selectedFolder.value === path) {
      selectedFolder.value = newPath;
      closeFolderDialog();
    }
    await loadTree();
  } catch (e) {
    treeError.value = e instanceof Error ? e.message : 'Rename failed.';
  }
}

async function onDeleteNode(path: string) {
  const name = path.split('/').pop() ?? path;
  if (
    typeof window !== 'undefined' &&
    typeof window.confirm === 'function' &&
    !window.confirm(`Delete "${name}"? It moves to the library trash (recoverable for 30 days).`)
  ) {
    return;
  }
  treeError.value = null;
  try {
    await client.contexts.delete(path);
    if (selectedPath.value === path) {
      selectedPath.value = null;
      previewContent.value = '';
    }
    if (selectedFolder.value === path) {
      selectedFolder.value = null;
      closeFolderDialog();
    }
    await loadTree();
  } catch (e) {
    treeError.value = e instanceof Error ? e.message : 'Delete failed.';
  }
}

// ── Team search + export (WP16, register A-14 Tier 1) ───────────────────
// Server-side search/export over the *fleet* context graph — distinct
// from `contextTextFilter` above, which only filters the already-loaded
// local tree. Both are gated on `teamCapEnabled`, rendered disabled with
// a visible reason rather than hidden (spec §1.10 / plan.md UNIT-11).

const teamSearchQuery = ref('');
const teamSearchResults = ref<ContextSearchHitView[]>([]);
const teamSearchLoading = ref(false);
const teamSearchError = ref<string | null>(null);
/** True once a search has actually been dispatched, so the "no matches"
 *  empty state doesn't show before the user has searched at all. */
const teamSearchDispatched = ref(false);

async function runTeamSearch() {
  if (!teamCapEnabled.value) return;
  const q = teamSearchQuery.value.trim();
  if (!q) return;
  teamSearchLoading.value = true;
  teamSearchError.value = null;
  teamSearchDispatched.value = true;
  try {
    teamSearchResults.value = await client.contexts.search(q, '', 20);
  } catch (e) {
    teamSearchResults.value = [];
    teamSearchError.value = e instanceof Error ? e.message : 'Search failed.';
  } finally {
    teamSearchLoading.value = false;
  }
}

const exportLoading = ref(false);
const exportError = ref<string | null>(null);

/** base64 → Blob → object URL → click a synthetic <a download>. */
async function onExportClick() {
  if (!teamCapEnabled.value) return;
  exportLoading.value = true;
  exportError.value = null;
  try {
    const result = await client.contexts.export('', 'jsonl');
    if (!result.data_base64) {
      exportError.value = 'Export returned no data — nothing is published to the fleet graph yet.';
      return;
    }
    const bin = atob(result.data_base64);
    const bytes = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
    const blob = new Blob([bytes], { type: result.content_type || 'application/octet-stream' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `context-graph-${new Date().toISOString().slice(0, 19).replace(/:/g, '-')}.jsonl`;
    a.click();
    URL.revokeObjectURL(url);
  } catch (e) {
    exportError.value = e instanceof Error ? e.message : 'Export failed.';
  } finally {
    exportLoading.value = false;
  }
}

const hasFiles = computed(() => {
  const t = tree.value;
  return t !== null && Array.isArray(t.children) && t.children.length > 0;
});

// WP11: text filter for the context tree.
const contextTextFilter = ref<string>('');

/** Recursively collect all file nodes from the tree into a flat array. */
function flattenFiles(node: ContextNode): ContextNode[] {
  if (node.kind === 'file') return [node];
  const out: ContextNode[] = [];
  for (const child of node.children ?? []) {
    out.push(...flattenFiles(child));
  }
  return out;
}

/** File nodes matching the current text filter (used when filter is active). */
const filteredContextFiles = computed<ContextNode[]>(() => {
  const q = contextTextFilter.value.trim().toLowerCase();
  if (!q || !tree.value) return [];
  return flattenFiles(tree.value).filter((n) =>
    n.name.toLowerCase().includes(q) || n.path.toLowerCase().includes(q),
  );
});

async function loadTree() {
  treeError.value = null;
  try {
    tree.value = showHidden.value
      ? await client.contexts.listAll()
      : await client.contexts.list();
  } catch (e) {
    tree.value = null;
    treeError.value = e instanceof Error ? e.message : 'Failed to load library.';
  }
}

async function loadRecent() {
  try {
    recent.value = await client.contexts.recentlyApplied(10);
  } catch {
    recent.value = [];
  }
}

async function loadRoot() {
  try {
    rootPath.value = await client.contexts.rootPath();
  } catch {
    rootPath.value = '';
  }
}

async function selectFile(path: string) {
  selectedFolder.value = null;
  selectedPath.value = path;
  previewContent.value = '';
  previewError.value = null;
  previewLoading.value = true;
  try {
    previewContent.value = await client.contexts.get(path);
  } catch (e) {
    previewError.value = e instanceof Error ? e.message : 'Failed to read file.';
  } finally {
    previewLoading.value = false;
  }
}

// A pulled team/org entry is a teammate's shared context: read-only, so
// no Edit button (and no Share / Promote — see shareBlockedReason).
const previewOnSave = computed(() =>
  isPulledEntryPath(selectedPath.value) ? undefined : savePreview,
);

async function savePreview(payload: { path: string; content: string }) {
  // Throws on failure — ContextPreview surfaces the error inline.
  await client.contexts.save(payload.path, payload.content);
  previewContent.value = payload.content;
  await loadTree();
}

// Inline "new folder" prompt state. The "+ Folder" affordance reveals a
// text input in the tree header; the user types a name and presses Enter
// to create it. The folder nests under the current selection (a selected
// folder, or the parent of a selected file) so the user controls WHERE it
// lands, and names it so it isn't an opaque timestamp.
const creatingFolder = ref(false);
const newFolderName = ref('');
const newFolderInputRef = ref<HTMLInputElement | null>(null);

function beginCreateFolder() {
  treeError.value = null;
  creatingFolder.value = true;
  newFolderName.value = '';
  void nextTick(() => newFolderInputRef.value?.focus());
}

function cancelCreateFolder() {
  creatingFolder.value = false;
  newFolderName.value = '';
}

// folderParentPath returns the library-relative directory the new folder
// should be created in, derived from the current selection (folder → into
// it; file → its parent; nothing selected → root). Mirrors importTargetPath.
function folderParentPath(): string {
  const sel = selectedFolder.value ?? selectedPath.value;
  if (!sel) return '';
  const node = findNode(tree.value, sel);
  if (!node) return '';
  if (node.kind === 'folder') return sel;
  const i = sel.lastIndexOf('/');
  return i === -1 ? '' : sel.slice(0, i);
}

async function confirmCreateFolder() {
  // Sanitize: a folder name is a single path segment. Strip slashes and
  // surrounding whitespace so the name can't escape the chosen parent.
  const name = newFolderName.value.trim().replace(/[/\\]+/g, '-');
  if (!name) {
    cancelCreateFolder();
    return;
  }
  const parent = folderParentPath();
  const path = parent ? `${parent}/${name}` : name;
  try {
    await client.contexts.createFolder(path);
    cancelCreateFolder();
    await loadTree();
  } catch (e) {
    treeError.value = e instanceof Error ? e.message : 'Folder create failed.';
  }
}

async function toggleShowHidden() {
  showHidden.value = !showHidden.value;
  await loadTree();
}

function openImportDialog() {
  importError.value = null;
  importInputRef.value?.click();
}

/**
 * importTargetPath — the slash-separated library-relative path the
 * imported file should land at. When the user has a folder selected
 * in the tree, the import drops in there; otherwise it lands at the
 * root. The selected file is the file's basename — we don't preserve
 * the OS-side directory tree because that would cross the library
 * boundary in confusing ways.
 */
function importTargetPath(name: string): string {
  const sel = selectedFolder.value ?? selectedPath.value;
  if (!sel) return name;
  // If the selection is a file, drop its basename and use its
  // parent directory. If it's a folder, use it directly.
  const node = findNode(tree.value, sel);
  if (!node) return name;
  if (node.kind === 'folder') {
    return sel ? `${sel}/${name}` : name;
  }
  const i = sel.lastIndexOf('/');
  return i === -1 ? name : `${sel.slice(0, i)}/${name}`;
}

function findNode(root: ContextNode | null, path: string): ContextNode | null {
  if (!root) return null;
  if (root.path === path) return root;
  for (const c of root.children ?? []) {
    const hit = findNode(c, path);
    if (hit) return hit;
  }
  return null;
}

async function onImportChange(ev: Event) {
  const input = ev.target as HTMLInputElement;
  const file = input.files?.[0];
  // Reset so re-picking the same file fires `change` again.
  input.value = '';
  if (!file) return;
  importError.value = null;
  try {
    const text = await file.text();
    const target = importTargetPath(file.name);
    await client.contexts.save(target, text);
    await loadTree();
    selectedPath.value = target;
    previewContent.value = text;
  } catch (e) {
    importError.value = e instanceof Error ? e.message : 'Import failed.';
  }
}

function flashExternalChangeToast() {
  externalChangeToast.value = true;
  if (externalChangeToastTimer) {
    clearTimeout(externalChangeToastTimer);
  }
  externalChangeToastTimer = setTimeout(() => {
    externalChangeToast.value = false;
    externalChangeToastTimer = null;
  }, 1500);
}

let unsubscribeExternal: (() => void) | undefined;

onMounted(() => {
  void loadTree();
  void loadRecent();
  void loadRoot();
  void loadSyncStatus();
  if (typeof window !== 'undefined' && window.runtime?.EventsOn) {
    unsubscribeExternal = window.runtime.EventsOn(
      'contexts:tree-changed',
      () => {
        flashExternalChangeToast();
        void loadTree();
      },
    );
  }
});

onBeforeUnmount(() => {
  if (unsubscribeExternal) {
    unsubscribeExternal();
  }
  if (externalChangeToastTimer) {
    clearTimeout(externalChangeToastTimer);
    externalChangeToastTimer = null;
  }
});
</script>

<template>
  <NotAvailableInServedMode
    v-if="servedMode"
    feature="Contexts"
      reason="Context library reads and writes are not wired into the in-workbench build yet. A session's own system prompt is still set when you create it."
  />
  <div
    v-else
    class="h-full flex flex-col"
  >
    <CanvasHead
      v-if="!props.embedded"
      number="07"
      section="CONTEXTS"
      title="Context library"
      :subtitle="
        rootPath
          ? `Markdown + text files in ${rootPath}. Drop a file in the folder or use the “+ Folder” affordance to organise.`
          : 'Markdown + text files attached to sessions, projects, or globally. Local-only — context files never leave the device (fleet config-apply ACKs and opted-in telemetry are the only egress when fleet config distribution is active).'
      "
    />
    <!-- Library toolbar. Lived in CanvasHead's trailing slot until
         knowledge-home-01DOGF0E WP02; a row of its own so the controls
         survive when Knowledge mounts this view without its header. -->
    <div
      class="px-6 py-2 border-b border-border-muted flex flex-wrap items-center gap-3"
      data-testid="context-toolbar"
    >
      <span
        v-if="props.embedded"
        class="font-ui text-caption text-ink-muted flex-1 min-w-0 truncate"
        data-testid="context-library-location"
      >
        <template v-if="rootPath">Markdown + text files in <span class="font-mono">{{ rootPath }}</span></template>
        <template v-else>Markdown + text files, local to this device</template>
      </span>
        <div class="flex items-center gap-3">
          <!-- Context-health rollup (context-bootstrap-harness-integration
               WP07b) as a one-line chip, expand on click (knowledge-home-
               01DOGF0E WP06). Self-contained: loads health on mount. Not
               gated by servedMode — the whole view is already inside the
               v-else block above. -->
          <ContextHealthCard />
          <label
            class="flex items-center gap-1.5 font-ui text-caption text-ink-muted cursor-pointer"
          >
            <input
              type="checkbox"
              class="accent-accent"
              :checked="showHidden"
              data-testid="context-show-hidden"
              @change="toggleShowHidden"
            />
            Show hidden
          </label>
          <button
            type="button"
            class="font-ui text-caption text-ink-subtle hover:text-accent-text flex items-center gap-1"
            data-testid="context-import"
            @click="openImportDialog"
          >
            <Plus :size="12" />
            <span>Import file…</span>
          </button>
          <input
            ref="importInputRef"
            type="file"
            accept=".md,.markdown,.txt"
            class="hidden"
            data-testid="context-import-input"
            @change="onImportChange"
          />
        </div>
    </div>

    <!-- Global-scope attachments — moved here from Settings (every
         session inherits these as the prefix). -->
    <div class="px-4 pt-3 pb-1 border-b border-border-muted">
      <GlobalContextPanel />
    </div>

    <div
      v-if="externalChangeToast"
      class="px-4 py-1 bg-surface-1 border-b border-border-muted font-ui text-caption text-ink-muted"
      role="status"
      data-testid="context-external-change-toast"
    >
      External change detected, refreshing…
    </div>
    <div
      v-if="importError"
      class="px-4 py-1 bg-surface-1 border-b border-border-muted font-ui text-caption text-signal-danger"
      role="alert"
      data-testid="context-import-error"
    >
      {{ importError }}
    </div>

    <!-- Sync status strip — only shown when fleet team-graph cap is active -->
    <div
      v-if="teamCapEnabled"
      class="px-4 py-1 bg-surface-1 border-b border-border-muted font-ui text-caption text-ink-muted flex items-center gap-3"
      data-testid="context-sync-status-strip"
    >
      <span class="flex items-center gap-1">
        <span
          class="inline-block w-2 h-2 rounded-full bg-signal-ok"
          data-testid="context-sync-cap-indicator"
        />
        <span>Team sync active</span>
      </span>
      <span v-if="syncStatus && syncStatus.pull_count > 0" data-testid="context-sync-pull-count">
        {{ syncStatus.pull_count }} shared entr{{ syncStatus.pull_count === 1 ? 'y' : 'ies' }} received
      </span>
      <span
        v-if="syncStatus && (syncStatus.skipped_unknown_kinds ?? 0) > 0"
        class="text-ink-subtle"
        data-testid="context-sync-skipped-kinds"
        title="Shared items of kinds Knowledge › Curated does not show (library units, other sources, or kinds this version does not know). They are skipped, not lost."
      >
        {{ syncStatus.skipped_unknown_kinds }} item{{ syncStatus.skipped_unknown_kinds === 1 ? '' : 's' }} of other kinds skipped
      </span>
      <span v-if="syncStatus && syncStatus.last_pull_err" class="text-signal-danger" data-testid="context-sync-pull-err">
        Pull error: {{ syncStatus.last_pull_err }}
      </span>
      <span v-if="syncStatus && syncStatus.last_push_err" class="text-signal-danger" data-testid="context-sync-push-err">
        Push error: {{ syncStatus.last_push_err }}
      </span>
    </div>

    <!-- Publish confirm dialog — first-publish "visible to your org" warning -->
    <div
      v-if="showPublishConfirm"
      class="fixed inset-0 z-50 flex items-center justify-center bg-modal-overlay"
      data-testid="context-publish-confirm-overlay"
    >
      <div
        class="bg-surface-1 rounded-xl shadow-xl border border-border-muted p-6 max-w-sm w-full mx-4"
        data-testid="context-publish-confirm-dialog"
      >
        <h2 class="font-ui font-semibold text-sm text-ink mb-2">Share this entry?</h2>
        <p class="font-ui text-small text-ink-muted leading-relaxed mb-3">
          Do not share credentials, private keys, or sensitive personal information in shared
          layers.
        </p>
        <!-- Layer choice — "org" is an explicit option, disabled for a known
             non-admin. "team" picks one of the caller's teams, by id. -->
        <fieldset class="flex flex-col gap-2 mb-4" data-testid="context-publish-layer-choice">
          <legend class="font-ui text-eyebrow uppercase tracking-eyebrow text-ink-subtle mb-1">
            Visibility
          </legend>
          <label class="flex items-center gap-2 font-ui text-small text-ink cursor-pointer">
            <input
              v-model="publishLayer"
              type="radio"
              value="team"
              data-testid="context-publish-layer-team"
            />
            <span>Share to team</span>
          </label>
          <div v-if="publishReady && publishLayer === 'team' && publishTeams.length > 0" class="pl-6">
            <TeamPicker
              v-model="publishTeamId"
              :teams="publishTeams"
              testid="context-publish-team-picker"
            />
          </div>
          <label class="flex items-center gap-2 font-ui text-small text-ink cursor-pointer">
            <input
              v-model="publishLayer"
              type="radio"
              value="org"
              data-testid="context-publish-layer-org"
            />
            <span>Publish org-wide (visible to everyone in your organisation)</span>
          </label>
          <p
            v-if="orgNeedsReview"
            class="font-ui text-caption text-ink-muted"
            data-testid="context-publish-org-review-note"
          >
            An org admin reviews org-wide shares. Share the entry with a team first; asking for
            org-wide then waits for an admin's review.
          </p>
          <p
            v-if="publishPendingId"
            class="font-ui text-caption text-signal-warn-text"
            data-testid="context-publish-pending-note"
          >
            An org-wide share of this entry is waiting for review (request {{ publishPendingId }}).
          </p>
        </fieldset>
        <p
          v-if="publishMoveWarning"
          class="font-ui text-small text-signal-warn-text leading-relaxed mb-4"
          role="alert"
          data-testid="context-publish-move-warning"
        >
          {{ publishMoveWarning }}
        </p>
        <p
          v-if="publishStaysNote"
          class="font-ui text-small text-ink-muted leading-relaxed mb-4"
          data-testid="context-publish-stays-note"
        >
          {{ publishStaysNote }}
        </p>
        <div class="flex justify-end gap-3">
          <button
            type="button"
            class="font-ui text-small text-ink-subtle hover:text-ink px-3 py-1.5 rounded-md border border-border-muted"
            data-testid="context-publish-confirm-cancel"
            @click="showPublishConfirm = false"
          >
            Cancel
          </button>
          <button
            type="button"
            class="font-ui text-small text-accent-text hover:text-accent-muted px-3 py-1.5 rounded-md bg-accent/10 hover:bg-accent/20"
            data-testid="context-publish-confirm-ok"
            :disabled="!publishReady"
            @click="confirmPublish"
          >
            Yes, share
          </button>
        </div>
      </div>
    </div>

    <!-- Folder share / promote batch dialog (FR-7). -->
    <FolderShareDialog
      v-if="folderDialogMode && folderDialogNode"
      :folder="folderDialogNode"
      :mode="folderDialogMode"
      :disabled-reason="sharingDisabledReason"
      :org-needs-review="orgNeedsReview"
      @close="closeFolderDialog"
      @finished="loadSyncStatus"
    />

    <!-- Publish result toast — Fleet's per-item outcome (spec 018 H-3):
         published (to the EFFECTIVE audience, never the requested one),
         waiting for review, or refused with the reason in plain words. -->
    <div
      v-if="publishResult && publishOutcomeView"
      class="px-4 py-1 bg-surface-1 border-b border-border-muted font-ui text-caption"
      :class="{
        'text-signal-ok-text': publishOutcomeView.tone === 'success',
        'text-signal-warn-text': publishOutcomeView.tone === 'warning',
        'text-signal-danger': publishOutcomeView.tone === 'danger',
      }"
      :data-status="publishOutcomeView.status"
      data-testid="context-publish-result"
    >
      {{ publishOutcomeView.text }}
      <span
        v-if="publishOutcomeView.status === 'published' && publishResult.audience !== 'org' && publishPendingId"
        class="text-signal-warn-text ml-2"
        data-testid="context-publish-still-pending"
      >
        · the org-wide request {{ publishPendingId }} is still waiting for review
      </span>
      <span
        v-if="publishResult.superseded_merge_request_id"
        class="text-ink-muted ml-2"
        data-testid="context-publish-superseded"
      >
        · replaces request {{ publishResult.superseded_merge_request_id }}
      </span>
    </div>
    <div
      v-if="publishError"
      class="px-4 py-1 bg-surface-1 border-b border-border-muted font-ui text-caption text-signal-danger"
      data-testid="context-publish-error"
    >
      {{ publishError }}
    </div>

    <!-- Promote result / error toast (WP16) -->
    <div
      v-if="promoteResult"
      class="px-4 py-1 bg-surface-1 border-b border-border-muted font-ui text-caption text-signal-ok-text"
      data-testid="context-promote-result"
    >
      Promoted to {{ promoteResult.new_classification }}
    </div>
    <div
      v-if="promoteError"
      class="px-4 py-1 bg-surface-1 border-b border-border-muted font-ui text-caption text-signal-danger"
      data-testid="context-promote-error"
    >
      {{ promoteError }}
    </div>

    <!-- Team search + export (WP16, register A-14 Tier 1) — a server-side
         search/export over the fleet context graph, distinct from the
         local text filter in the tree header below. Always rendered;
         disabled with a visible reason when fleet's team cap is off. -->
    <div
      class="px-4 py-2 border-b border-border-muted"
      data-testid="context-team-search-panel"
    >
      <div class="flex items-center gap-2">
        <span class="font-ui text-eyebrow uppercase tracking-eyebrow text-ink-subtle shrink-0">
          Team search
        </span>
        <input
          v-model="teamSearchQuery"
          type="text"
          placeholder="Search the fleet context graph…"
          aria-label="Search the fleet context graph"
          spellcheck="false"
          autocomplete="off"
          :disabled="!teamCapEnabled"
          class="min-w-0 flex-1 rounded-sm border border-border-muted bg-surface-1 px-2 py-1 font-ui text-small text-ink placeholder:text-ink-subtle focus:border-accent focus:outline-none disabled:opacity-50"
          data-testid="context-team-search-input"
          @keydown.enter.prevent="runTeamSearch"
        />
        <button
          type="button"
          class="font-ui text-caption text-accent-text hover:text-accent-muted disabled:opacity-50 disabled:hover:text-accent-text shrink-0"
          :disabled="!teamCapEnabled || teamSearchLoading"
          data-testid="context-team-search-btn"
          @click="runTeamSearch"
        >
          {{ teamSearchLoading ? 'Searching…' : 'Search' }}
        </button>
        <button
          type="button"
          class="font-ui text-caption text-ink-subtle hover:text-accent-text disabled:opacity-50 disabled:hover:text-ink-subtle shrink-0"
          :disabled="!teamCapEnabled || exportLoading"
          data-testid="context-export-btn"
          @click="onExportClick"
        >
          {{ exportLoading ? 'Exporting…' : 'Export' }}
        </button>
      </div>
      <p
        v-if="!teamCapEnabled"
        class="mt-1 font-ui text-eyebrow text-ink-subtle"
        data-testid="context-team-search-disabled-reason"
      >
        Fleet team sync is off — search and export need a signed-in fleet connection with the team-graph capability.
      </p>
      <template v-else>
        <p
          v-if="teamSearchError"
          class="mt-1 font-ui text-caption text-signal-danger"
          data-testid="context-team-search-error"
        >
          {{ teamSearchError }}
        </p>
        <ul
          v-else-if="teamSearchResults.length > 0"
          class="mt-1 space-y-1"
          data-testid="context-team-search-results"
        >
          <li
            v-for="hit in teamSearchResults"
            :key="hit.node_id"
            class="font-ui text-caption text-ink-muted"
            :data-testid="`context-search-hit-${hit.node_id}`"
          >
            <span class="text-ink font-medium">{{ hit.title }}</span>
            <span class="text-ink-subtle">· {{ hit.classification }}</span>
            <p class="text-ink-subtle">{{ hit.snippet }}</p>
          </li>
        </ul>
        <p
          v-else-if="teamSearchDispatched"
          class="mt-1 font-ui text-caption text-ink-subtle"
          data-testid="context-team-search-empty"
        >
          No matches.
        </p>
        <p
          v-if="exportError"
          class="mt-1 font-ui text-caption text-signal-danger"
          data-testid="context-export-error"
        >
          {{ exportError }}
        </p>
      </template>
    </div>

    <div class="flex-1 grid grid-cols-[260px_1fr_240px] min-h-0">
      <!-- left: tree -->
      <nav
        class="border-r border-border-muted bg-surface-0 flex flex-col min-h-0"
        aria-label="Context tree"
      >
        <header class="px-3 py-2 border-b border-border-muted flex items-center gap-2">
          <span class="font-ui text-eyebrow uppercase tracking-eyebrow text-ink-subtle flex-1">
            Library
          </span>
          <!-- Publish affordance — visible whenever an entry is selected;
               disabled with the reason below when fleet's team cap is off
               (knowledge-home-01DOGF0E WP04, FR-6 — it used to be hidden,
               which is how the owner concluded sharing did not exist).
               Opens a dialog offering both "team" and the explicit "org"
               choice (finding #97); label stays generic since the
               destination is chosen in the dialog, not implied by the
               button. -->
          <button
            v-if="shareTarget"
            type="button"
            class="text-caption text-accent-text hover:text-accent-muted flex items-center gap-1 disabled:opacity-50 disabled:hover:text-accent-text"
            :disabled="shareTarget === 'folder' ? !selectedFolderNode || publishLoading || promoteLoading : shareBlockedReason !== null || publishLoading"
            :title="shareBlockedReason ?? undefined"
            data-testid="context-publish-btn"
            @click="onShareClick"
          >
            <span v-if="publishLoading">Sharing…</span>
            <span v-else-if="shareTarget === 'folder'">Share folder…</span>
            <span v-else>Share…</span>
          </button>
          <!-- Promote affordance (WP16) — visible whenever a file is
               selected, disabled (with the shared reason below) when
               fleet's team cap is off, rather than hidden. See spec §1.10. -->
          <button
            v-if="shareTarget"
            type="button"
            class="text-caption text-accent-text hover:text-accent-muted flex items-center gap-1 disabled:opacity-50 disabled:hover:text-accent-text"
            :disabled="shareTarget === 'folder' ? !selectedFolderNode || publishLoading || promoteLoading : shareBlockedReason !== null || promoteLoading"
            :title="shareBlockedReason ?? undefined"
            data-testid="context-promote-btn"
            @click="onPromoteButton"
          >
            <span v-if="promoteLoading">Promoting…</span>
            <span v-else-if="shareTarget === 'folder'">Promote folder…</span>
            <span v-else>Promote to org</span>
          </button>
          <button
            type="button"
            class="text-caption text-ink-subtle hover:text-accent-text flex items-center gap-1"
            data-testid="context-create-folder"
            @click="beginCreateFolder"
          >
            <Plus :size="12" />
            <span>Folder</span>
          </button>
        </header>
        <!-- Why Share… / Promote are disabled, and what would enable them
             (knowledge-home-01DOGF0E WP04, FR-6). One reason for both. -->
        <p
          v-if="shareBlockedReason"
          class="px-3 py-1.5 border-b border-border-muted font-ui text-eyebrow leading-snug text-ink-subtle"
          :data-share-target="shareTarget"
          data-testid="context-share-disabled-reason"
        >
          {{ shareBlockedReason }}
          <a
            v-if="sharingDisabledReason"
            href="#/settings?tab=account"
            class="text-accent-text hover:text-accent-muted underline"
            data-testid="context-share-account-link"
          >Settings › Account</a>
        </p>
        <!-- WP11: text filter input for the context tree -->
        <div class="px-2 pt-2">
          <input
            v-model="contextTextFilter"
            type="text"
            placeholder="Filter contexts…"
            aria-label="Filter context files"
            spellcheck="false"
            autocomplete="off"
            class="w-full rounded-sm border border-border-muted bg-surface-1 px-2 py-1 font-ui text-small text-ink placeholder:text-ink-subtle focus:border-accent focus:outline-none"
            data-testid="context-text-filter"
          />
        </div>

        <!-- Inline new-folder name prompt. Revealed by "+ Folder"; the
             folder is created under the current selection (shown in the
             hint) so the user controls name AND location. -->
        <div
          v-if="creatingFolder"
          class="px-2 pt-2"
          data-testid="context-new-folder-row"
        >
          <input
            ref="newFolderInputRef"
            v-model="newFolderName"
            type="text"
            placeholder="Folder name…"
            aria-label="New folder name"
            spellcheck="false"
            autocomplete="off"
            class="w-full rounded-sm border border-border-muted bg-surface-1 px-2 py-1 font-ui text-small text-ink focus:border-accent focus:outline-none"
            data-testid="context-new-folder-input"
            @keydown.enter.prevent="confirmCreateFolder"
            @keydown.esc.prevent="cancelCreateFolder"
            @blur="cancelCreateFolder"
          />
          <p class="mt-1 font-ui text-eyebrow text-ink-subtle">
            Creates in
            <span class="font-mono">{{ folderParentPath() || 'library root' }}</span>
            · Enter to create, Esc to cancel
          </p>
        </div>
        <div class="flex-1 overflow-y-auto px-2 py-2">
          <div
            v-if="treeError"
            class="px-2 py-2 font-ui text-small text-signal-danger"
            role="alert"
          >
            {{ treeError }}
          </div>
          <div
            v-else-if="!hasFiles"
            class="px-2 py-3 space-y-2"
            data-testid="context-empty-state"
          >
            <div class="flex items-center gap-2 text-ink">
              <FileText :size="14" />
              <span class="font-ui text-sm">No contexts yet</span>
            </div>
            <p class="font-ui text-small text-ink-muted leading-relaxed">
              Drop a <span class="font-mono">.md</span> /
              <span class="font-mono">.markdown</span> /
              <span class="font-mono">.txt</span> file into the library
              folder, then refresh this page.
            </p>
            <p
              v-if="rootPath"
              class="font-mono text-caption text-ink-subtle break-all"
            >
              {{ rootPath }}
            </p>
            <button
              type="button"
              class="font-ui text-small text-accent-text hover:text-accent-muted"
              data-testid="context-empty-create-folder"
              @click="beginCreateFolder"
            >
              Create a folder →
            </button>
          </div>
          <!-- WP11: flat search results when filter is active -->
          <template v-else-if="contextTextFilter">
            <div
              v-if="filteredContextFiles.length === 0"
              class="px-2 py-3 font-ui text-small text-ink-muted"
              data-testid="context-filter-empty"
            >
              No files match "{{ contextTextFilter }}"
            </div>
            <ul v-else class="space-y-0.5" data-testid="context-filter-results">
              <li
                v-for="node in filteredContextFiles"
                :key="node.path"
              >
                <button
                  type="button"
                  class="w-full rounded-sm px-2 py-1 text-left font-ui text-small hover:bg-surface-2"
                  :class="selectedPath === node.path ? 'bg-surface-2 text-ink' : 'text-ink-muted'"
                  :data-testid="`context-filter-item-${node.path}`"
                  @click="selectFile(node.path)"
                >
                  {{ node.name }}
                </button>
              </li>
            </ul>
          </template>
          <ContextTree
            v-else-if="tree"
            :node="tree"
            :selected-path="selectedPath"
            :is-root="true"
            @select="selectFile"
            @select-folder="selectFolder"
            @rename="onRenameNode"
            @delete="onDeleteNode"
          />
        </div>
      </nav>

      <!-- centre: preview / editor -->
      <ContextPreview
        :path="selectedPath"
        :content="previewContent"
        :loading="previewLoading"
        :error="previewError"
        :on-save="previewOnSave"
      />

      <!-- right: recents. Context health moved to a status chip in the
           toolbar (knowledge-home-01DOGF0E WP06, dogfood F11). -->
      <div class="flex flex-col gap-3 border-l border-border-muted bg-surface-0 overflow-y-auto p-3">
        <ContextRecent
          :paths="recent"
          :selected-path="selectedPath"
          @select="selectFile"
        />
      </div>
    </div>
  </div>
</template>
