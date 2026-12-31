/**
 * Sweep wave 3, P2: inside Kenaz the host menu owns ⌘, ("Kenaz
 * Settings…") and takes it before the page; in a browser ⌘, opens the
 * browser's settings. In served mode the harness's "Open settings"
 * shortcut is ⌘⇧S, the cheat sheet shows ⌘⇧S, and ⌘, is not claimed.
 * The desktop build keeps ⌘, (Shell.navShortcuts.spec.ts, registry.test.ts).
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@/lib/useServedMode', async () => {
  const { readonly, ref } = await import('vue');
  const f = ref(true);
  return { isServedMode: () => f.value, useServedMode: () => readonly(f) };
});

import { mount, flushPromises } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { defineComponent, h } from 'vue';
import Shell from '@/shell/Shell.vue';
import CheatSheetModal from '@/components/shortcuts/CheatSheetModal.vue';
import { HarnessClientKey } from '@/lib/harnessClientContext';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import { setConnectionState } from '@/lib/useConnectionState';
import { _resetPlatformCache } from '@/lib/shortcuts/platform';
import { resolveBinding } from '@/lib/shortcuts/registry';
import type { Settings } from '@/lib/types';

const blank = defineComponent({ render: () => h('div') });

function router() {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', component: blank },
      { path: '/settings', component: blank },
      { path: '/tools', component: blank },
    ],
  });
}

async function mountShell() {
  const settings: Settings = {
    schemaVersion: 1, lastRoute: '/sessions', theme: 'dark', accent: 'default',
    windowSize: { width: 1280, height: 800 }, keyboardShortcuts: {},
  };
  const client = createFakeHarnessClient({
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    settings: { get: async () => settings } as any,
  });
  const r = router();
  await r.push('/');
  await r.isReady();
  const w = mount(Shell, {
    global: {
      plugins: [r],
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
  return { w, router: r };
}

function press(key: string, mods: { meta?: boolean; shift?: boolean } = {}) {
  const e = new KeyboardEvent('keydown', { key, metaKey: !!mods.meta, shiftKey: !!mods.shift, cancelable: true });
  window.dispatchEvent(e);
  return e;
}

describe('served mode — Open settings shortcut', () => {
  beforeEach(() => {
    setConnectionState('ready');
    localStorage.setItem('kenaz_shortcut_platform', 'mac');
    _resetPlatformCache();
  });
  afterEach(() => {
    localStorage.removeItem('kenaz_shortcut_platform');
    _resetPlatformCache();
    document.body.innerHTML = '';
  });

  it('resolves to ⌘⇧S', () => {
    expect(resolveBinding('nav.open-settings', {})).toBe('Cmd+Shift+S');
  });

  it('⌘⇧S opens Settings and ⌘, is left alone', async () => {
    const { w, router: r } = await mountShell();
    const comma = press(',', { meta: true });
    await flushPromises();
    expect(r.currentRoute.value.path).toBe('/');
    expect(comma.defaultPrevented).toBe(false);
    press('S', { meta: true, shift: true });
    await flushPromises();
    expect(r.currentRoute.value.path).toBe('/settings');
    w.unmount();
  });

  it('the cheat sheet lists ⌘⇧S, not ⌘,', () => {
    const w = mount(CheatSheetModal, {
      props: { open: true },
      global: { plugins: [router()], stubs: { Teleport: true } },
    });
    const keys = w
      .find('[data-testid="cheat-sheet-row-nav.open-settings"]')
      .findAll('kbd')
      .map((k) => k.text());
    expect(keys.join('+')).toBe('Cmd+Shift+S');
    w.unmount();
  });

  it('a user rebind still wins over the served default', () => {
    expect(resolveBinding('nav.open-settings', { 'nav.open-settings': 'Cmd+Shift+Y' })).toBe('Cmd+Shift+Y');
  });
});
