<script setup lang="ts">
/**
 * SettingsTabs — vertical sub-nav rail for the Settings hub.
 *
 * Rendered (via SettingsShell) on the left of SettingsView, ProvidersView,
 * BundlesView, PermissionsView, and PolicyView so users land in a coherent
 * "settings" surface no matter which route they enter through. Routes stay
 * individually addressable for deep-linking (/providers, /policy,
 * /permissions/*, and the /settings?tab=… query-param panels).
 * (HooksView dropped from this list — deleted in engineer-truth-pass-
 * 01PMTP01 WP05, finding B13b: a routed-but-unlinked rival of
 * HooksSettingsView, reached below via the /settings?tab=hooks entry.
 * This comment was accurate when the audit flagged it — HooksView really
 * did render SettingsShell — it went stale only as a consequence of this
 * deletion, not before it.)
 *
 * Layout: a vertical, grouped, icon'd rail mirroring the app's LeftRail /
 * RailEntry vocabulary (icon + label, grouped under uppercase small-caps
 * headers, active = surface-2 + accent hairline ring + accent icon). Labels
 * collapse to icons-only under the two-col (960px) breakpoint.
 */
import type { Component } from 'vue';
import { computed } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { railPathMatches } from '@/shell/railMatch';
import { isServedMode } from '@/lib/useServedMode';
import {
  Activity,
  AlertTriangle,
  Archive,
  CircleUser,
  Command,
  Download,
  FileText,
  GitBranch,
  Globe,
  KeyRound,
  Layers,
  Package,
  Plug,
  RefreshCw,
  Route,
  Scale,
  Server,
  Shield,
  SlidersHorizontal,
  Webhook,
} from '@/shell/icons';

// useRoute / useRouter return undefined when the component is mounted
// outside a router context (vitest unit tests). Guard so the rail
// degrades to "no active state" instead of crashing the host view.
const route = useRoute() as ReturnType<typeof useRoute> | undefined;
const router = useRouter() as ReturnType<typeof useRouter> | undefined;

interface Tab {
  to: string;
  label: string;
  icon: Component;
  /** Optional path-prefix used to keep the tab highlighted across
   *  nested routes (e.g. /permissions/fs still highlights Permissions).
   *  Segment-bounded (railPathMatches), like the app LeftRail. */
  matchPrefix?: string;
  /**
   * Show the tab in a served (workbench) build. Default false: a tab is
   * hidden there unless its page works over the served RPCs
   * (core/serve/methods.go). Before, only two tabs opted OUT, so about
   * seventeen tabs in the workbench led to one generic "Other settings"
   * panel or to raw RPC errors (HARNESSUI-018). Opt-in keeps a new
   * desktop-only tab from appearing in the workbench by default.
   */
  servedOk?: boolean;
  /**
   * Optional query-param marker used to keep two tabs that share the
   * same path distinguishable (e.g. General and Updates both live under
   * /settings; Updates is reached via /settings?tab=updates). When set,
   * isActive() requires both the path AND the query.tab to match this
   * value. Tabs without a `query` only match when query.tab is absent.
   */
  query?: string;
}

interface TabGroup {
  label: string;
  tabs: ReadonlyArray<Tab>;
}

// Groups keep related items adjacent so the rail reads as a structured
// nav instead of a long undifferentiated list.
const groups: ReadonlyArray<TabGroup> = [
  {
    label: 'App',
    tabs: [
      // Served: /settings renders the workbench settings page (Fleet
      // telemetry, Models, Agent Profiles — all served RPCs).
      { to: '/settings', label: 'General', icon: SlidersHorizontal, servedOk: true },
      // fleet-auth-foundation-01NDFSEX08 WP06 — Account (fleet identity) sub-tab.
      { to: '/settings?tab=account', label: 'Account', query: 'account', icon: CircleUser },
      { to: '/settings?tab=updates', label: 'Updates', query: 'updates', icon: Download },
      // settings-cleanup-01SETUX01 WP01: Flags and Health (developer
      // surfaces) were deleted by owner ruling; database problems now
      // surface in SettingsIssuesBanner on every settings page. Their old
      // ?tab= URLs redirect — see lib/legacyRoutes.ts.
    ],
  },
  {
    label: 'Authoring',
    tabs: [
      // agentgraph-settings-linkage-01DOGF0D WP05 (FR-4): the agent-graph
      // library + editor moved here from the top-level rail. GraphsView is a
      // separately-routed hub panel (like Permissions / Policy), so every
      // /agentgraph* deep link, the `graphs` route name and the nav.agentgraph
      // palette action keep working unchanged; matchPrefix keeps the entry lit
      // on the editor and run routes. Desktop-only: Graph_* has no serve
      // dispatch case (D-701). Watching what a chat turn actually did is
      // reached from the turn itself (TurnRunLinks), not from here.
      {
        to: '/agentgraph',
        label: 'Agent graphs',
        matchPrefix: '/agentgraph',
        icon: Layers,
      },
      { to: '/settings?tab=compaction', label: 'Compaction', query: 'compaction', icon: Archive },
      { to: '/settings?tab=slashcmds', label: 'Slash Commands', query: 'slashcmds', icon: Command },
      { to: '/settings?tab=hooks', label: 'Hooks', query: 'hooks', icon: Webhook },
      // engineer-truth-pass-01PMTP01 WP03 (finding B2b) — the panel existed
      // and had zero mount sites; this is the real click path FR-004 requires.
      { to: '/settings?tab=branch-advisor', label: 'Branch Advisor', query: 'branch-advisor', icon: GitBranch },
      // laya-advisors-01LAYA001 WP13 — the local ML engine's install/status panel.
      { to: '/settings?tab=recommendations', label: 'Recommendations', query: 'recommendations', icon: Server },
    ],
  },
  // nav-ia-sweep-01DOGF0F WP05: the Runtime group (Scheduled Chats, Tasks)
  // and Authoring › Workflows moved to the Workflows surface (Schedules /
  // Tasks / Library tabs). Their old ?tab= URLs redirect — see
  // lib/legacyRoutes.ts.
  {
    label: 'Integrations',
    tabs: [
      // Served read-only: LLM_ListProviders is in methods.go.
      { to: '/providers', label: 'Providers', icon: Plug, servedOk: true },
      { to: '/bundles', label: 'Bundles', icon: Package },
      { to: '/settings?tab=secrets', label: 'Secrets', query: 'secrets', icon: KeyRound },
      { to: '/settings?tab=llm-routing', label: 'LLM Routing', query: 'llm-routing', icon: Route },
      // MCP auto-restart dial (MCPHealthSettingsPanel). Kept when the Health
      // tab was deleted (PR 405, ruling G-5); mounted here once its Go knob was
      // verified to gate the stdio healthPinger's restart trip. Desktop-only:
      // Settings_{Get,Set}MCPAutoRestart have no serve dispatch case.
      {
        to: '/settings?tab=mcp-servers',
        label: 'MCP Servers',
        query: 'mcp-servers',
        icon: Server,
      },
      // acp-orchestration-integration-01NDFSEX06 WP05 — ACP Peers tab.
      { to: '/settings?tab=peers', label: 'Peers', query: 'peers', icon: Globe },
      // fleet-share-and-sync-01NDFSEX14 WP06 — Settings sync tab.
      { to: '/settings?tab=sync', label: 'Sync', query: 'sync', icon: RefreshCw },
    ],
  },
  {
    label: 'Security',
    tabs: [
      { to: '/permissions/bash', label: 'Permissions', matchPrefix: '/permissions', icon: Shield },
      { to: '/policy', label: 'Policy', matchPrefix: '/policy', icon: Scale },
      // audit-log-enhancement-01KX5R8F WP07 — Audit retention settings
      // nav-settings-ia-cleanup WP04: renamed from "Audit" to "Audit Settings" to
      // distinguish from the "Audit Log" viewer entry below.
      { to: '/settings?tab=audit', label: 'Audit Settings', query: 'audit', icon: FileText },
      // nav-settings-ia-cleanup WP04: audit-log viewer promoted into Settings → Security.
      // Navigates directly to /audit (the viewer keeps its own CanvasHead layout).
      { to: '/audit', label: 'Audit Log', matchPrefix: '/audit', icon: Activity },
      // settings-cleanup-01SETUX01 WP01: the Logs entry (runtime log ring
      // viewer) was deleted by owner ruling. Recent warnings/errors now
      // travel in the issue banner's Copy diagnostics text instead.
      // fleet-audit-archival-01NDFSEX13 WP06 — Compliance (Team+ tier gated)
      { to: '/settings?tab=compliance', label: 'Compliance', query: 'compliance', icon: Server },
    ],
  },
  {
    label: 'Privacy',
    tabs: [
      {
        to: '/settings?tab=crash-reporting',
        label: 'Crash Reporting',
        query: 'crash-reporting',
        icon: AlertTriangle,
      },
    ],
  },
];

const visibleGroups = computed<ReadonlyArray<TabGroup>>(() => {
  const served = isServedMode();
  return groups
    .map((g) => ({ ...g, tabs: g.tabs.filter((t) => !served || t.servedOk === true) }))
    .filter((g) => g.tabs.length > 0);
});

const activePath = computed(() => route?.path ?? '');
const activeQuery = computed<string>(() => {
  const v = route?.query?.tab;
  if (typeof v === 'string') return v;
  return '';
});

function isActive(t: Tab): boolean {
  if (t.matchPrefix) return railPathMatches(activePath.value, t.matchPrefix);
  // For tabs that share /settings, require an exact query.tab match so
  // General and Updates highlight independently.
  if (t.to.startsWith('/settings')) {
    if (activePath.value !== '/settings') return false;
    return (t.query ?? '') === activeQuery.value;
  }
  return activePath.value === t.to;
}

function goto(to: string) {
  if (!router) return;
  // Preserve the query-param semantics — vue-router parses ?tab=… off
  // the string-form push target so we don't have to split it manually.
  void router.push(to);
}
</script>

<template>
  <nav
    class="shrink-0 w-14 two-col:w-56 h-full overflow-y-auto border-r border-border-muted bg-surface-0 p-2 two-col:p-3"
    aria-label="Settings sections"
    data-testid="settings-tabs"
  >
    <ul class="grid gap-3">
      <li
        v-for="group in visibleGroups"
        :key="group.label"
        :aria-label="group.label"
      >
        <h3
          class="hidden two-col:block px-3 pb-1 font-ui text-eyebrow font-medium uppercase tracking-eyebrow text-ink-subtle"
        >
          {{ group.label }}
        </h3>
        <ul class="grid gap-0.5">
          <li v-for="t in group.tabs" :key="t.to">
            <button
              type="button"
              class="flex items-center gap-2 px-3 py-2 rounded-sm w-full text-left text-sm font-ui transition-fast ease-kenaz"
              :class="
                isActive(t)
                  ? 'text-ink bg-surface-2 ring-1 ring-accent-hairline'
                  : 'text-ink-muted hover:text-ink hover:bg-surface-2'
              "
              :aria-current="isActive(t) ? 'page' : undefined"
              :title="t.label"
              :data-testid="`settings-tab-${t.label.toLowerCase().replace(/\s+/g, '-')}`"
              @click="goto(t.to)"
            >
              <component
                :is="t.icon"
                :size="14"
                class="inline-block shrink-0"
                :class="isActive(t) ? 'text-accent' : ''"
              />
              <span class="truncate hidden two-col:inline">{{ t.label }}</span>
            </button>
          </li>
        </ul>
      </li>
    </ul>
  </nav>
</template>
