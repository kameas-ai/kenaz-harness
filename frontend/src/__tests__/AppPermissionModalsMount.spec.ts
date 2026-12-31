/**
 * AppPermissionModalsMount.spec.ts — HARNESSUI-005.
 *
 * The Bash, filesystem, credential and tool permission modals used to be
 * mounted only inside SessionsView. A prompt raised while the user was on
 * Workflows ("Run now"), Library or Settings had no surface and became a
 * deny when the registry's deadline passed. They are now mounted in
 * App.vue beside ConfirmToolModal; these tests mount App on routes other
 * than /sessions and prove each family's prompt renders and can be
 * answered there, and that it names the asking session.
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import { createRouter, createMemoryHistory } from 'vue-router';
import App from '@/App.vue';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import { HarnessClientKey } from '@/lib/harnessClientContext';
import { setConnectionState } from '@/lib/useConnectionState';
import type { PermissionRequest } from '@/lib/types';

interface FakeRuntime {
  EventsOn: (topic: string, cb: (payload: unknown) => void) => () => void;
  EventsOff: (topic: string) => void;
  emit: (topic: string, payload?: unknown) => void;
  handlers: Map<string, Set<(payload: unknown) => void>>;
}

function installFakeRuntime(): FakeRuntime {
  const handlers = new Map<string, Set<(payload: unknown) => void>>();
  const rt: FakeRuntime = {
    handlers,
    EventsOn(topic, cb) {
      let s = handlers.get(topic);
      if (!s) {
        s = new Set();
        handlers.set(topic, s);
      }
      s.add(cb);
      return () => {
        s!.delete(cb);
      };
    },
    EventsOff(topic) {
      handlers.delete(topic);
    },
    emit(topic, payload) {
      const s = handlers.get(topic);
      if (!s) return;
      for (const cb of s) cb(payload ?? null);
    },
  };
  (window as unknown as { runtime: FakeRuntime }).runtime = rt;
  return rt;
}

const stubComponent = { template: '<div />' };

// Mirrors the real route table's shape for the routes this suite cares
// about (frontend/src/main.ts) — named 'sessions' with an optional :id
// param, plus the sibling top-level routes the bug report names
// (/workflows, a stand-in "scheduled" route for ScheduledInbox).
function makeRouter() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', redirect: '/sessions' },
      { path: '/sessions/:id?', name: 'sessions', component: stubComponent },
      { path: '/workflows', name: 'workflows', component: stubComponent },
      { path: '/scheduled', name: 'scheduled-inbox', component: stubComponent },
    ],
  });
}


function pending(family: string, overrides: Partial<PermissionRequest> = {}): PermissionRequest {
  return {
    request_id: `req-${family}`,
    session_id: 'sess-background',
    family: family as PermissionRequest['family'],
    resource_display: `${family} resource`,
    ...overrides,
  };
}

const TOPICS: Array<[string, string]> = [
  ['bash', 'bash:permission-pending'],
  ['fs', 'fs:permission-pending'],
  ['cred', 'cred:permission-pending'],
  ['tool', 'tool:permission-pending'],
];

describe('App.vue — the family permission modals are mounted app-wide', () => {
  let rt: FakeRuntime;
  let router: ReturnType<typeof makeRouter>;
  let client: ReturnType<typeof createFakeHarnessClient>;

  beforeEach(() => {
    rt = installFakeRuntime();
    setConnectionState('ready');
    router = makeRouter();
    client = createFakeHarnessClient();
    vi.spyOn(client.sessions, 'list').mockResolvedValue([
      { id: 'sess-background', name: 'Weekly digest' } as never,
    ]);
  });

  afterEach(() => {
    delete (window as unknown as { runtime?: unknown }).runtime;
    document.body.innerHTML = '';
  });

  function mountApp() {
    return mount(App, {
      attachTo: document.body,
      global: {
        plugins: [router],
        provide: { [HarnessClientKey as symbol]: client },
        stubs: {
          Shell: stubComponent,
          CommandPalette: stubComponent,
          ToastRoot: stubComponent,
          OnboardingDialog: stubComponent,
          AboutDialog: stubComponent,
        },
      },
    });
  }

  it.each(TOPICS)('a %s prompt raised on /workflows renders there and names its session', async (family, topic) => {
    await router.push('/workflows');
    vi.spyOn(client.settings, 'loadRoute').mockResolvedValue('/workflows');
    const wrapper = mountApp();
    await flushPromises();

    expect(rt.handlers.get(topic)?.size ?? 0).toBeGreaterThan(0);
    rt.emit(topic, pending(family));
    await flushPromises();

    const resource = document.querySelector('[data-testid="perm-modal-resource"]');
    expect(resource?.textContent).toContain(`${family} resource`);
    const who = document.querySelector('[data-testid="perm-modal-session"]');
    expect(who?.textContent).toContain('Weekly digest');
    expect(document.querySelector('[data-testid="perm-modal-foreign"]')).not.toBeNull();
    wrapper.unmount();
  });

  it('answering from /scheduled reaches client.permissions.resolve', async () => {
    await router.push('/scheduled');
    vi.spyOn(client.settings, 'loadRoute').mockResolvedValue('/scheduled');
    const resolve = vi.spyOn(client.permissions, 'resolve').mockResolvedValue(undefined);
    const wrapper = mountApp();
    await flushPromises();

    rt.emit('bash:permission-pending', pending('bash'));
    await flushPromises();
    (document.querySelector('[data-testid="perm-modal-allow-once"]') as HTMLButtonElement).click();
    await flushPromises();

    expect(resolve).toHaveBeenCalledWith('req-bash', 'allow_once');
    wrapper.unmount();
  });
});
