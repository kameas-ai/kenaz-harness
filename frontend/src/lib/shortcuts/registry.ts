/**
 * shortcuts/registry — single source of truth for every keyboard shortcut
 * in the harness (keyboard-shortcuts-settings-01KQ8TDR plan §2.1).
 *
 * Pure data + small helpers; no Vue component imports. Components and
 * composables READ from this file; they never hard-code binding strings.
 *
 * Binding format: `Modifier+Modifier+Key` with modifiers in fixed order
 * Cmd|Ctrl|Alt|Shift. Registry stores canonical form using `Cmd`
 * (translated to `Ctrl` on Win/Linux at evaluation/display time).
 */

import { isServedMode } from '@/lib/useServedMode';

export type ShortcutCategory = 'Chat' | 'Navigation' | 'Editing' | 'Selection';
export type ShortcutScope = 'global' | 'chat' | 'modal' | 'sidebar';

export interface ShortcutDef {
  /** Stable functional identifier (e.g. 'chat.send'). */
  id: string;
  /** Short human-readable label. */
  label: string;
  /** Longer description shown in cheat-sheet and settings. */
  description: string;
  category: ShortcutCategory;
  scope: ShortcutScope;
  /** Canonical default binding using `Cmd` for the primary modifier. */
  defaultBinding: string;
  /**
   * Default used instead of `defaultBinding` in served mode (the harness
   * running in a browser or in the Kenaz workbench window). Set only where
   * the desktop default cannot reach the page there: inside Kenaz the host
   * menu owns ⌘, ("Kenaz Settings…") and takes the key before the page
   * sees it, and in a browser ⌘, opens the browser's own settings.
   */
  servedDefaultBinding?: string;
  /**
   * True for keys the platform or the composer handles directly (Enter,
   * Shift+Enter, Escape). They are listed so the cheat sheet is complete,
   * but cannot be rebound: no handler reads an override for them.
   */
  fixed?: boolean;
}

/**
 * RESERVED_SYSTEM_BINDINGS — combos that the registry must never accept
 * as defaults or user overrides (C-002). Stored in canonical form.
 */
export const RESERVED_SYSTEM_BINDINGS = new Set<string>([
  'Cmd+Tab',
  'Cmd+Q',
  'Cmd+W',
  'Cmd+Space',
  'Cmd+H',
  'Alt+F4',
  'Ctrl+Alt+Delete',
]);

/**
 * SHORTCUTS — the registry. Order is display order inside each category
 * group.
 *
 * Every entry that is not `fixed` must have a handler that resolves its
 * binding through resolveBinding('<id>', overrides) in non-test code;
 * `__tests__/registryWired.spec.ts` fails otherwise (HARNESSUI-012: 12 of
 * the 17 v1 entries were advertised and rebindable with no handler).
 * Removed 2026-12-05 because no feature stood behind them:
 * chat.regenerate (there is no regenerate action), nav.prev-session /
 * nav.next-session and nav.toggle-sidebar (no handler; candidates for a
 * left-rail keyboard mission), selection.select-all-msg (Cmd+A is the
 * platform's select-all).
 */
export const SHORTCUTS: ReadonlyArray<ShortcutDef> = [
  // ── Chat ──────────────────────────────────────────────────────────────
  {
    id: 'chat.send',
    label: 'Send message',
    description: 'Submit the current composer text to the model.',
    category: 'Chat',
    scope: 'chat',
    // The composer sends on plain Enter (ChatInput.vue); this said Cmd+Enter.
    defaultBinding: 'Enter',
    fixed: true,
  },
  {
    id: 'chat.newline',
    label: 'Insert newline in composer',
    description: 'Add a line break without submitting.',
    category: 'Chat',
    scope: 'chat',
    defaultBinding: 'Shift+Enter',
    fixed: true,
  },
  {
    id: 'chat.copy-last',
    label: 'Copy last assistant message',
    description: 'Copy the most recent assistant response to the clipboard.',
    category: 'Chat',
    scope: 'chat',
    defaultBinding: 'Cmd+Shift+C',
  },

  // ── Navigation ────────────────────────────────────────────────────────
  {
    id: 'nav.new-session',
    label: 'New session',
    description: 'Open a fresh chat session.',
    category: 'Navigation',
    scope: 'global',
    defaultBinding: 'Cmd+N',
  },
  {
    id: 'nav.focus-search',
    label: 'Focus cross-session search',
    description: 'Jump to the session-search input.',
    category: 'Navigation',
    scope: 'global',
    defaultBinding: 'Cmd+F',
  },
  {
    id: 'nav.focus-composer',
    label: 'Focus composer',
    description: 'Move keyboard focus to the chat composer.',
    category: 'Navigation',
    scope: 'global',
    defaultBinding: 'Cmd+L',
  },
  {
    id: 'nav.toggle-full-history',
    label: 'Toggle compaction full-history view',
    description: 'Expand or collapse the compacted history view.',
    category: 'Navigation',
    scope: 'chat',
    defaultBinding: 'Cmd+Shift+H',
  },
  {
    id: 'nav.open-settings',
    label: 'Open settings',
    description: 'Navigate to the Settings panel.',
    category: 'Navigation',
    scope: 'global',
    defaultBinding: 'Cmd+,',
    // ⌘, never reaches the page in served mode (see servedDefaultBinding).
    // ⌘⇧S is free in the harness, in Kenaz's menus and in browsers.
    servedDefaultBinding: 'Cmd+Shift+S',
  },
  {
    id: 'nav.open-tools',
    label: 'Open Capabilities view',
    description: 'Navigate to the Capabilities panel.',
    category: 'Navigation',
    scope: 'global',
    defaultBinding: 'Cmd+Shift+T',
  },
  {
    id: 'nav.command-palette',
    label: 'Open command palette',
    description: 'Open the quick-action command palette.',
    category: 'Navigation',
    scope: 'global',
    defaultBinding: 'Cmd+K',
  },
  {
    id: 'help.cheat-sheet',
    label: 'Show keyboard cheat sheet',
    description: 'Display an overlay of all registered shortcuts.',
    category: 'Navigation',
    scope: 'global',
    defaultBinding: '?',
  },

  // ── Editing ───────────────────────────────────────────────────────────
  {
    id: 'editing.dismiss-modal',
    label: 'Dismiss modal',
    description: 'Close the currently open modal or overlay.',
    category: 'Editing',
    scope: 'modal',
    defaultBinding: 'Escape',
    fixed: true,
  },
];

/**
 * defaultBindingFor — the default binding of `def` in the current mode:
 * `servedDefaultBinding` when the harness is served and the entry has one,
 * else `defaultBinding`. `served` defaults to the detected mode.
 */
export function defaultBindingFor(def: ShortcutDef, served: boolean = isServedMode()): string {
  if (served && def.servedDefaultBinding) return def.servedDefaultBinding;
  return def.defaultBinding;
}

/** Index by id for O(1) lookup. */
const BY_ID = new Map<string, ShortcutDef>(SHORTCUTS.map((s) => [s.id, s]));

/** Look up a shortcut definition by its stable id. */
export function getShortcut(id: string): ShortcutDef | undefined {
  return BY_ID.get(id);
}

/**
 * resolveBinding — return the effective binding for `id`.
 *
 * If `overrides` contains a non-empty entry for `id`, that wins, except
 * for a `fixed` entry, which always reports its default. Otherwise falls
 * back to the registry default for the current mode (defaultBindingFor). Returns `undefined`
 * only when `id` is unknown.
 */
export function resolveBinding(
  id: string,
  overrides: Record<string, string>,
): string | undefined {
  const def = BY_ID.get(id);
  if (!def) return undefined;
  // A fixed key has no handler that reads an override, so a stored one
  // (from before it was fixed) must not be displayed as if it worked.
  if (def.fixed) return def.defaultBinding;
  const override = overrides[id];
  if (override && override.trim() !== '') return override;
  return defaultBindingFor(def);
}

/**
 * groupByCategory — returns the shortcuts array partitioned into an
 * ordered map of category → entries. Order follows the SHORTCUTS array.
 */
export function groupByCategory(
  shortcuts: ReadonlyArray<ShortcutDef>,
): Map<ShortcutCategory, ShortcutDef[]> {
  const out = new Map<ShortcutCategory, ShortcutDef[]>();
  for (const s of shortcuts) {
    const bucket = out.get(s.category) ?? [];
    bucket.push(s);
    out.set(s.category, bucket);
  }
  return out;
}
