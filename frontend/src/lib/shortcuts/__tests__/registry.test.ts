import { describe, it, expect } from 'vitest';
import {
  SHORTCUTS,
  RESERVED_SYSTEM_BINDINGS,
  resolveBinding,
  groupByCategory,
  getShortcut,
  defaultBindingFor,
} from '../registry';

describe('shortcuts/registry', () => {
  // 17 in v1; five with no feature behind them were removed on
  // 2026-12-05 (HARNESSUI-012, see the SHORTCUTS doc comment).
  it('has 12 shortcuts', () => {
    expect(SHORTCUTS).toHaveLength(12);
  });

  it('the composer and modal keys are fixed, and send is plain Enter', () => {
    expect(getShortcut('chat.send')).toMatchObject({ defaultBinding: 'Enter', fixed: true });
    expect(getShortcut('chat.newline')?.fixed).toBe(true);
    expect(getShortcut('editing.dismiss-modal')?.fixed).toBe(true);
    expect(resolveBinding('chat.send', { 'chat.send': 'Cmd+Enter' })).toBe('Enter');
  });

  it('every shortcut has a non-empty id, label, defaultBinding', () => {
    for (const s of SHORTCUTS) {
      expect(s.id).toBeTruthy();
      expect(s.label).toBeTruthy();
      expect(s.defaultBinding).toBeTruthy();
    }
  });

  it('no two shortcuts share the same id', () => {
    const ids = SHORTCUTS.map((s) => s.id);
    const unique = new Set(ids);
    expect(unique.size).toBe(ids.length);
  });

  it('no default binding collides within the same scope', () => {
    const seen = new Map<string, string>(); // scope+binding -> id
    for (const s of SHORTCUTS) {
      const key = `${s.scope}:${s.defaultBinding}`;
      if (seen.has(key)) {
        throw new Error(
          `Binding collision: ${s.id} and ${seen.get(key)} both use ${s.defaultBinding} in scope ${s.scope}`,
        );
      }
      seen.set(key, s.id);
    }
  });

  it('no default binding is a reserved system binding', () => {
    for (const s of SHORTCUTS) {
      expect(
        RESERVED_SYSTEM_BINDINGS.has(s.defaultBinding),
        `${s.id} uses reserved binding ${s.defaultBinding}`,
      ).toBe(false);
    }
  });

  it('resolveBinding returns default when no override', () => {
    expect(resolveBinding('chat.copy-last', {})).toBe('Cmd+Shift+C');
  });

  it('resolveBinding returns override when set', () => {
    expect(resolveBinding('chat.copy-last', { 'chat.copy-last': 'Cmd+Shift+Enter' })).toBe(
      'Cmd+Shift+Enter',
    );
  });

  it('resolveBinding returns default when override is empty string', () => {
    expect(resolveBinding('chat.copy-last', { 'chat.copy-last': '' })).toBe('Cmd+Shift+C');
  });

  it('resolveBinding returns undefined for unknown id', () => {
    expect(resolveBinding('nonexistent.id', {})).toBeUndefined();
  });

  it('getShortcut looks up by id', () => {
    const s = getShortcut('chat.send');
    expect(s?.label).toBe('Send message');
  });

  it('groupByCategory groups all shortcuts', () => {
    const groups = groupByCategory(SHORTCUTS);
    let total = 0;
    for (const entries of groups.values()) {
      total += entries.length;
    }
    expect(total).toBe(SHORTCUTS.length);
  });

  it('chat.send id is present', () => {
    const s = SHORTCUTS.find((x) => x.id === 'chat.send');
    expect(s).toBeDefined();
    expect(s?.defaultBinding).toBe('Enter');
  });

  it('nav.focus-search uses Cmd+F', () => {
    const s = SHORTCUTS.find((x) => x.id === 'nav.focus-search');
    expect(s?.defaultBinding).toBe('Cmd+F');
  });

  it('editing.dismiss-modal uses Escape', () => {
    const s = SHORTCUTS.find((x) => x.id === 'editing.dismiss-modal');
    expect(s?.defaultBinding).toBe('Escape');
  });

  it('help.cheat-sheet uses ?', () => {
    const s = SHORTCUTS.find((x) => x.id === 'help.cheat-sheet');
    expect(s?.defaultBinding).toBe('?');
  });
});

describe('nav.open-settings per mode', () => {
  it('keeps ⌘, on the desktop build and uses ⌘⇧S when served', () => {
    const def = getShortcut('nav.open-settings');
    expect(def).toBeDefined();
    // test-setup.ts stubs the Wails bridge, so this is desktop mode.
    expect(resolveBinding('nav.open-settings', {})).toBe('Cmd+,');
    expect(defaultBindingFor(def!, false)).toBe('Cmd+,');
    expect(defaultBindingFor(def!, true)).toBe('Cmd+Shift+S');
  });

  it('entries without a served default keep their default when served', () => {
    const def = getShortcut('nav.new-session');
    expect(defaultBindingFor(def!, true)).toBe(def!.defaultBinding);
  });
});
