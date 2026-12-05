/**
 * main-served.ts — Entry point for the served-mode frontend bundle.
 *
 * This module must NOT import anything from wailsjs/ or depend on the Wails
 * runtime.  It wires createServedHarnessClient() as the transport instead of
 * createHarnessClient().
 *
 * Token injection: the Go-side serve handler is expected to inject either
 *   <meta name="harness-token" content="<token>">
 * or set window.__HARNESS_TOKEN__ = "<token>" before this script runs.
 * servedTransport.ts resolves the token in that priority order.
 */
import { createApp } from 'vue';
import App from './App.vue';
import { createRouter, createWebHashHistory, type RouteRecordRaw } from 'vue-router';

import './styles/global.css';

import { installHarnessClient } from '@/lib/harnessClientContext';
import { createServedHarnessClient } from '@/lib/harnessClient';
import { bootFeatureFlags } from '@/lib/featureFlags';
import { logEvent } from '@/lib/eventLog';
import { redirectLegacySettingsTab } from '@/lib/legacyRoutes';
import { requestNewSessionDialog } from '@/lib/newSessionRequest';

// Exported so `__tests__/entrypoint.routes.test.ts` can diff this table against
// main.ts's, with the desktop-only surfaces named explicitly. Nothing else
// could see the two drift apart.
export const routes: RouteRecordRaw[] = [
  { path: '/', redirect: '/sessions' },
  // /sessions/new is not a session id. An older menu, a bookmark or a
  // typed URL lands here: open the new-session dialog and show the
  // sessions list instead of "Session not found" (HARNESSUI-013).
  {
    path: '/sessions/new',
    redirect: () => {
      requestNewSessionDialog();
      return { path: '/sessions' };
    },
  },
  {
    path: '/sessions/:id?',
    name: 'sessions',
    component: () => import('@/views/sessions/SessionsView.vue'),
  },
  {
    path: '/tools',
    name: 'tools',
    component: () => import('@/views/tools/ToolsView.vue'),
  },
  // install-framework-01DOGF0B Phase 4 WP09: the Marketplace folded into
  // Capabilities (/tools). Mirrors main.ts so a bookmarked /marketplace lands
  // on ToolsView's served-mode boundary panel (Catalog_* has no serve
  // dispatch) instead of not-found.
  { path: '/marketplace', redirect: (to) => ({ path: '/tools', query: to.query }) },
  {
    path: '/bundles',
    name: 'bundles',
    component: () => import('@/views/bundles/BundlesView.vue'),
  },
  {
    path: '/providers',
    name: 'providers',
    component: () => import('@/views/providers/ProvidersView.vue'),
  },
  {
    path: '/audit',
    name: 'audit',
    component: () => import('@/views/audit/AuditView.vue'),
  },
  // knowledge-home-01DOGF0E WP02 (FR-1, FR-2): Contexts and Memory are one
  // Knowledge surface with Curated and Learned sections; the stores stay
  // separate. The old paths redirect into the matching section, keeping the
  // query string (MemoryView reads ?scopeKind=/?scopeId=, MemoryBadge pushes
  // ?project=), so bookmarks, palette history and a persisted lastRoute of
  // either old path still land in the right place.
  { path: '/knowledge', redirect: (to) => ({ path: '/knowledge/curated', query: to.query }) },
  {
    path: '/knowledge/:section(curated|learned)',
    name: 'knowledge',
    component: () => import('@/views/knowledge/KnowledgeView.vue'),
  },
  { path: '/contexts', redirect: (to) => ({ path: '/knowledge/curated', query: to.query }) },
  {
    path: '/projects/:id',
    name: 'project',
    component: () => import('@/views/projects/ProjectLandingPage.vue'),
  },
  // `/memory/<chunk id>` (an old CrossReferenceLink target that never had a
  // route) lands in Learned with the chunk targeted via ?chunk=<id>.
  {
    path: '/memory/:pathMatch(.*)*',
    redirect: (to) => {
      const seg = to.params.pathMatch;
      const chunk = Array.isArray(seg) ? seg[0] : seg;
      return {
        path: '/knowledge/learned',
        query: chunk ? { ...to.query, chunk } : to.query,
      };
    },
  },
  {
    path: '/workflows',
    name: 'workflows',
    component: () => import('@/views/workflows/WorkflowsView.vue'),
  },
  {
    path: '/settings',
    name: 'settings',
    component: () => import('@/views/settings/SettingsView.vue'),
    // nav-ia-sweep-01DOGF0F WP05: ?tab=scheduledchats|tasks|workflows moved
    // to the Workflows surface; old links redirect (lib/legacyRoutes.ts).
    beforeEnter: redirectLegacySettingsTab,
  },
  {
    path: '/permissions/:family?',
    name: 'permissions',
    component: () => import('@/views/permissions/PermissionsView.vue'),
  },
  // artifacts-as-units-01DOGF0C WP06 (FR-7): Artifacts and Documents are one
  // Library surface with Captured and Authored views. The old paths redirect
  // into the matching view, keeping the query string (DocumentsView reads
  // ?session=), so bookmarks, palette history and a persisted lastRoute of
  // either old path still land in the right place.
  { path: '/library', redirect: (to) => ({ path: '/library/captured', query: to.query }) },
  {
    path: '/library/:view(captured|authored)',
    name: 'library',
    component: () => import('@/views/library/LibraryView.vue'),
  },
  { path: '/artifacts', redirect: (to) => ({ path: '/library/captured', query: to.query }) },
  { path: '/documents', redirect: (to) => ({ path: '/library/authored', query: to.query }) },
  {
    // FR-002 (01NKNOW01): Corpora surface retired; redirect to Contexts,
    // which knowledge-home-01DOGF0E made Knowledge › Curated.
    path: '/corpora/:pathMatch(.*)*',
    redirect: '/knowledge/curated',
  },
  {
    path: '/agentgraph',
    name: 'graphs',
    component: () => import('@/views/agentgraph/GraphsView.vue'),
  },
  {
    path: '/agentgraph/edit/:id',
    name: 'graph-editor',
    component: () => import('@/views/agentgraph/GraphEditor.vue'),
  },
  {
    path: '/agentgraph/run/:runId',
    name: 'graph-run',
    component: () => import('@/views/agentgraph/RunView.vue'),
  },
  {
    // The executed run, rendered as a graph
    // (agentgraph-total-convergence-01PMGX01 WP12). Reuses the
    // editor: a materialized conversation and an authored graph are
    // the same artifact, so they get the same viewer — the spec comes
    // back with scope 'materialized', which puts the editor in
    // read-only mode. Chat turns are addressable here too; their run
    // id is the chat stream's sub id.
    path: '/agentgraph/run/:runId/graph',
    name: 'graph-materialized',
    component: () => import('@/views/agentgraph/GraphEditor.vue'),
  },
  {
    path: '/policy',
    name: 'policy',
    component: () => import('@/views/policy/PolicyView.vue'),
  },
  {
    // Catch-all not-found route, mirroring main.ts. Its absence meant an
    // unmatched hash rendered a blank <router-view> with no explanation —
    // Shell.vue has no fallback slot. Note that `/sites` is deliberately
    // NOT registered here (see docs/served-mode-boundary.md): the served RPC
    // surface is the allowlist in core/serve/methods.go, which carries no
    // Sites_* method, so the view would render a shell over a backend that
    // answers "unknown method" to every call. The LeftRail entry that reaches
    // it is gated on !isServedMode() for the same reason; this catch-all is
    // the backstop for a bookmarked or hand-typed URL. (`/marketplace` used
    // to be the other one; it is now a redirect to /tools in both tables.)
    // (docs/dead-code-audit-2026-08-16.md finding B4)
    path: '/:pathMatch(.*)*',
    name: 'not-found',
    component: () => import('@/views/NotFoundView.vue'),
  },
];

const router = createRouter({
  history: createWebHashHistory(),
  routes,
});

const app = createApp(App);
app.use(router);

// Served mode: HTTP/WS transport, no Wails dependency.
const client = createServedHarnessClient();
installHarnessClient(app, client);

// Fleet capability gating — same reasoning as main.ts. `AppInfo` is one of the
// methods core/serve/methods.go dispatches, so the served bundle gets a real
// capability snapshot; without this call every gate here is false too.
// (docs/dead-code-audit-2026-08-16.md finding A4)
void bootFeatureFlags(client);

app.config.errorHandler = (err, _instance, info) => {
  const e = err instanceof Error ? err : new Error(String(err));
  // eslint-disable-next-line no-console
  console.error('[vue.errorHandler]', info, e);
  logEvent('error', 'vue.error', {
    info: String(info),
    message: e.message,
    stack: e.stack ?? '',
  });
};
window.addEventListener('error', (ev) => {
  logEvent('error', 'window.error', {
    message: ev.message,
    source: ev.filename ?? '',
    pos: `${ev.lineno ?? 0}:${ev.colno ?? 0}`,
    stack: ev.error instanceof Error ? (ev.error.stack ?? '') : '',
  });
});
window.addEventListener('unhandledrejection', (ev) => {
  const r = ev.reason;
  const e = r instanceof Error ? r : new Error(String(r));
  logEvent('error', 'window.unhandledrejection', {
    message: e.message,
    stack: e.stack ?? '',
  });
});

app.mount('#app');
