/**
 * Gate (HARNESSUI-012): every shortcut the registry advertises and lets
 * the user rebind must have a handler that resolves it. 12 of the 17 v1
 * entries were shown in the cheat sheet and Settings, rebindable, and
 * read by nothing — the release ritual's "toggle that reports it is on".
 *
 * A handler is a call in non-test source whose first argument is the id
 * literal: resolveBinding('<id>', …), or one of the thin wrappers that
 * call it (matchesId in Shell.vue, shortcutMatches in SessionsView.vue).
 * Entries marked `fixed` are exempt: the platform or composer owns them
 * and they are not rebindable.
 */
import { describe, it, expect } from 'vitest';
import { SHORTCUTS, type ShortcutDef } from '@/lib/shortcuts/registry';

const sources = import.meta.glob(['/src/**/*.ts', '/src/**/*.vue', '!/src/**/__tests__/**', '!/src/**/*.spec.ts', '!/src/**/*.test.ts'], {
  query: '?raw',
  import: 'default',
  eager: true,
}) as Record<string, string>;

const HANDLER_CALL = /\b(?:resolveBinding|matchesId|shortcutMatches)\(\s*'([\w.-]+)'/g;

function unhandledShortcuts(defs: ReadonlyArray<ShortcutDef>, files: Record<string, string>): string[] {
  const handled = new Set<string>();
  for (const [path, text] of Object.entries(files)) {
    if (path.endsWith('/lib/shortcuts/registry.ts')) continue;
    for (const m of text.matchAll(HANDLER_CALL)) handled.add(m[1]);
  }
  return defs.filter((d) => !d.fixed && !handled.has(d.id)).map((d) => d.id);
}

describe('shortcut registry is wired', () => {
  it('found the source tree', () => {
    expect(Object.keys(sources).length).toBeGreaterThan(100);
  });

  it('every rebindable shortcut has a handler', () => {
    expect(unhandledShortcuts(SHORTCUTS, sources)).toEqual([]);
  });

  it('planted violation: an entry with no handler is reported', () => {
    const planted: ShortcutDef = {
      id: 'planted.no-handler',
      label: 'x',
      description: 'x',
      category: 'Chat',
      scope: 'chat',
      defaultBinding: 'Cmd+J',
    };
    expect(unhandledShortcuts([...SHORTCUTS, planted], sources)).toEqual(['planted.no-handler']);
    expect(unhandledShortcuts([{ ...planted, fixed: true }], sources)).toEqual([]);
  });
});
