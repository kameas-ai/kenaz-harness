/**
 * HARNESSUI-014: the command palette works from the keyboard and follows
 * the WAI-ARIA APG combobox pattern (input role=combobox,
 * aria-activedescendant naming the active option, Down/Up/Enter), and
 * returns focus to where it was opened from (WCAG 2.2 SC 2.1.1, 2.4.3).
 */
import { describe, it, expect, afterEach, beforeEach } from 'vitest';
import { mount, flushPromises, type VueWrapper } from '@vue/test-utils';
import CommandPalette from '@/components/ui/CommandPalette.vue';
import { provideFakeClient } from '@/lib/harnessClientContext';
import { useCommandPalette } from '@/lib/useCommandPalette';
import { _resetPlatformCache } from '@/lib/shortcuts/platform';

const ran: string[] = [];
let unregister: Array<() => void> = [];
let w: VueWrapper | null = null;

async function openPalette() {
  w = mount(CommandPalette, {
    attachTo: document.body,
    global: { plugins: [{ install(app) { provideFakeClient(app); } }] },
  });
  const p = useCommandPalette();
  unregister = ['alpha', 'beta', 'gamma'].map((id) =>
    p.register({ id: `test.${id}`, label: `Zz test ${id}`, perform: () => { ran.push(id); } }),
  );
  p.open();
  await flushPromises();
}

function input(): HTMLInputElement {
  return document.querySelector('[data-testid="command-palette-input"]') as HTMLInputElement;
}
async function press(k: string) {
  input().dispatchEvent(new KeyboardEvent('keydown', { key: k, bubbles: true, cancelable: true }));
  await flushPromises();
}

describe('CommandPalette — keyboard', () => {
  beforeEach(() => {
    localStorage.setItem('kenaz_shortcut_platform', 'mac');
    _resetPlatformCache();
    ran.length = 0;
  });
  afterEach(() => {
    useCommandPalette().close();
    unregister.forEach((u) => u());
    w?.unmount();
    w = null;
    localStorage.removeItem('kenaz_shortcut_platform');
    _resetPlatformCache();
    document.body.innerHTML = '';
  });

  it('is a combobox whose active descendant is the active option', async () => {
    await openPalette();
    const el = input();
    expect(el.getAttribute('role')).toBe('combobox');
    expect(el.getAttribute('aria-expanded')).toBe('true');
    const list = document.getElementById(el.getAttribute('aria-controls')!)!;
    expect(list.getAttribute('role')).toBe('listbox');
    const active = document.getElementById(el.getAttribute('aria-activedescendant')!)!;
    expect(active.getAttribute('role')).toBe('option');
    expect(active.getAttribute('aria-selected')).toBe('true');
  });

  it('filters, moves with ArrowDown, and runs the active command on Enter', async () => {
    await openPalette();
    const el = input();
    el.value = 'zz test';
    el.dispatchEvent(new Event('input'));
    await flushPromises();
    await press('ArrowDown');
    expect(el.getAttribute('aria-activedescendant')).toBe('command-palette-option-test.beta');
    await press('Enter');
    expect(ran).toEqual(['beta']);
    expect(useCommandPalette().isOpen.value).toBe(false);
  });

  it('wraps with ArrowUp from the first option, and Tab does not leave the palette', async () => {
    await openPalette();
    const el = input();
    el.value = 'zz test';
    el.dispatchEvent(new Event('input'));
    await flushPromises();
    await press('ArrowUp');
    expect(el.getAttribute('aria-activedescendant')).toBe('command-palette-option-test.gamma');
    const tab = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true });
    input().dispatchEvent(tab);
    expect(tab.defaultPrevented).toBe(true);
  });

  it('returns focus to the element that had it before opening', async () => {
    const before = document.createElement('button');
    document.body.appendChild(before);
    before.focus();
    await openPalette();
    expect(document.activeElement).toBe(input());
    useCommandPalette().close();
    await flushPromises();
    expect(document.activeElement).toBe(before);
  });
});
