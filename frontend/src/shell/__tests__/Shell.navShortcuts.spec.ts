/**
 * HARNESSUI-012: the global navigation shortcuts the cheat sheet lists
 * do something. ⌘N asks for the new-session dialog, ⌘, opens Settings,
 * ⌘⇧T opens Capabilities, and a rebind moves them.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { defineComponent, h } from 'vue';
import Shell from '@/shell/Shell.vue';
import { HarnessClientKey } from '@/lib/harnessClientContext';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import { setConnectionState } from '@/lib/useConnectionState';
import { _resetPlatformCache } from '@/lib/shortcuts/platform';
import { NEW_SESSION_EVENT, takePendingNewSessionRequest } from '@/lib/newSessionRequest';
import type { Settings } from '@/lib/types';

const blank = defineComponent({ render: () => h('div') });

async function mountShell(keyboardShortcuts: Record<string, string> = {}) {
  const settings: Settings = {
    schemaVersion: 1,
    lastRoute: '/sessions',
    theme: 'dark',
    accent: 'default',
    windowSize: { width: 1280, height: 800 },
    keyboardShortcuts,
  };
  const client = createFakeHarnessClient({
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    settings: { get: async () => settings } as any,
  });
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: blank },
      { path: '/settings', component: blank },
      { path: '/tools', component: blank },
    ],
  });
  await router.push('/');
  await router.isReady();
  const w = mount(Shell, {
    global: {
      plugins: [router],
      provide: { [HarnessClientKey as symbol]: client },
      stubs: {
        Titlebar: true, Toolbar: true, LeftRail: true, LegendBar: true, ErrorBoundary: true,
        ConnectionLostBanner: true, LockdownBanner: true, SessionExpiredBanner: true,
        BootHealthBanner: true, SearchModal: true, SearchPalette: true, CheatSheetModal: true,
      },
    },
    attachTo: document.body,
  });
  await flushPromises();
  return { w, router };
}

function press(key: string, mods: { meta?: boolean; shift?: boolean } = {}) {
  window.dispatchEvent(
    new KeyboardEvent('keydown', { key, metaKey: !!mods.meta, shiftKey: !!mods.shift, cancelable: true }),
  );
}

describe('Shell — global navigation shortcuts', () => {
  beforeEach(() => {
    setConnectionState('ready');
    localStorage.setItem('kenaz_shortcut_platform', 'mac');
    _resetPlatformCache();
    takePendingNewSessionRequest();
  });
  afterEach(() => {
    localStorage.removeItem('kenaz_shortcut_platform');
    _resetPlatformCache();
    document.body.innerHTML = '';
  });

  it('⌘N asks for the new-session dialog', async () => {
    const heard = vi.fn();
    window.addEventListener(NEW_SESSION_EVENT, heard);
    const { w } = await mountShell();
    press('n', { meta: true });
    expect(heard).toHaveBeenCalledTimes(1);
    window.removeEventListener(NEW_SESSION_EVENT, heard);
    w.unmount();
  });

  it('⌘, opens Settings and ⌘⇧T opens Capabilities', async () => {
    const { w, router } = await mountShell();
    press(',', { meta: true });
    await flushPromises();
    expect(router.currentRoute.value.path).toBe('/settings');
    press('T', { meta: true, shift: true });
    await flushPromises();
    expect(router.currentRoute.value.path).toBe('/tools');
    w.unmount();
  });

  it('a rebind moves ⌘, to the new key', async () => {
    const { w, router } = await mountShell({ 'nav.open-settings': 'Cmd+Shift+S' });
    press(',', { meta: true });
    await flushPromises();
    expect(router.currentRoute.value.path).toBe('/');
    press('S', { meta: true, shift: true });
    await flushPromises();
    expect(router.currentRoute.value.path).toBe('/settings');
    w.unmount();
  });
});
