/**
 * HARNESSUI-018: in the workbench the Permissions page showed raw transport
 * errors in every panel ('served mode: "permissions.listGrants" is not
 * available…', 'window.go.rpc.Bindings is not available…'). It now shows
 * the NotAvailableInServedMode boundary once, and calls none of the
 * unserved RPCs. On desktop the page is unchanged.
 */
import { describe, it, expect, vi, afterEach } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { defineComponent, h, ref, readonly } from 'vue';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import { HarnessClientKey } from '@/lib/harnessClientContext';
import { isServedUnsupportedError } from '@/lib/errors';
import { createBlockedRequestsClient } from '@/lib/blockedRequestsClient';

const served = ref(false);
vi.mock('@/lib/useServedMode', () => ({
  isServedMode: () => served.value,
  useServedMode: () => readonly(served),
}));

import PermissionsView from '@/views/permissions/PermissionsView.vue';

afterEach(() => {
  served.value = false;
});

async function mountView() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/permissions/:family?', component: PermissionsView },
      { path: '/:p(.*)*', component: defineComponent({ render: () => h('div') }) },
    ],
  });
  await router.push('/permissions/bash');
  await router.isReady();
  const client = createFakeHarnessClient();
  const listGrants = vi.spyOn(client.permissions, 'listGrants');
  const w = mount(PermissionsView, {
    global: { plugins: [router], provide: { [HarnessClientKey as symbol]: client } },
  });
  await flushPromises();
  return { w, listGrants };
}

describe('PermissionsView in served mode', () => {
  it('shows the served boundary and calls no grant RPC', async () => {
    served.value = true;
    const { w, listGrants } = await mountView();
    expect(w.find('[data-testid="not-available-in-served-mode"]').exists()).toBe(true);
    expect(w.text()).toContain('Permission prompts still appear here');
    expect(w.find('[data-testid="permissions-tablist"]').exists()).toBe(false);
    expect(listGrants).not.toHaveBeenCalled();
  });

  it('desktop renders the full page', async () => {
    const { w } = await mountView();
    expect(w.find('[data-testid="permissions-tablist"]').exists()).toBe(true);
    expect(w.find('[data-testid="not-available-in-served-mode"]').exists()).toBe(false);
  });
});

describe('side-client bridges without Wails', () => {
  it('throw ServedUnsupportedError, not a raw "must run inside Wails" message', () => {
    const w = window as unknown as { go?: unknown };
    const saved = w.go;
    delete w.go;
    try {
      let caught: unknown;
      try {
        void createBlockedRequestsClient().listPending();
      } catch (e) {
        caught = e;
      }
      expect(isServedUnsupportedError(caught)).toBe(true);
      expect(String((caught as Error).message)).not.toContain('Wails');
    } finally {
      w.go = saved;
    }
  });
});
