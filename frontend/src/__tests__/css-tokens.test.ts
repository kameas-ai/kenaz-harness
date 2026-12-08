import { describe, it, expect } from 'vitest';
import { readFileSync, statSync, readdirSync } from 'node:fs';
import { resolve, join, relative, sep } from 'node:path';
import { spawnSync } from 'node:child_process';

/**
 * Privacy CI invariant #4 (plan §4.3): no raw hex/rgb/hsl/oklch literal
 * outside frontend/src/styles/tokens.css. This test mirrors what
 * `scripts/ci/check-css-tokens.mjs` does so the gate runs inside Vitest
 * even when the shell harness is unavailable.
 *
 * The text-colour role guard below keeps the DS non-text tokens
 * (--ink-dim, --ink-trace, --accent) off words.
 */
const ROOT = resolve(__dirname, '..');
const TOKENS_FILE = resolve(ROOT, 'styles/tokens.css');
const ALLOWLISTED_PATHS = new Set([
  TOKENS_FILE,
  resolve(ROOT, 'assets/fonts/OFL.txt'),
]);
const SKIP_DIRS = new Set(['node_modules', 'dist', '.git']);
const FILE_EXT = /\.(vue|ts|tsx|js|jsx|css|html)$/;

// css-tokens-allow: regex patterns are the matchers, not raw colors
const HEX_RE = /#[0-9a-fA-F]{3,8}\b/;
// css-tokens-allow: regex patterns are the matchers, not raw colors
const RGB_RE = /\brgba?\s*\(/;
// css-tokens-allow: regex patterns are the matchers, not raw colors
const HSL_RE = /\bhsla?\s*\(/;
// css-tokens-allow: regex patterns are the matchers, not raw colors
const OKLCH_RE = /\boklch\s*\(/;
const FORBIDDEN = [HEX_RE, RGB_RE, HSL_RE, OKLCH_RE];

const ALLOW_MARKER = /css-tokens-allow:/;

function* walk(dir: string): Generator<string> {
  for (const entry of readdirSync(dir)) {
    if (SKIP_DIRS.has(entry)) continue;
    const full = join(dir, entry);
    const s = statSync(full);
    if (s.isDirectory()) yield* walk(full);
    else yield full;
  }
}

describe('CSS token discipline (privacy CI invariant #4)', () => {
  it('no raw color literal outside tokens.css', () => {
    const violations: string[] = [];
    for (const file of walk(ROOT)) {
      if (ALLOWLISTED_PATHS.has(file)) continue;
      if (!FILE_EXT.test(file)) continue;
      const text = readFileSync(file, 'utf8');
      const lines = text.split('\n');
      for (let i = 0; i < lines.length; i++) {
        const line = lines[i];
        if (ALLOW_MARKER.test(line)) continue;
        if (FORBIDDEN.some((re) => re.test(line))) {
          violations.push(`${file}:${i + 1} ${line.trim()}`);
        }
      }
    }
    if (violations.length > 0) {
      throw new Error(
        `[css-tokens] ${violations.length} violation(s):\n${violations.join('\n')}`,
      );
    }
    expect(violations).toEqual([]);
  });
});

/**
 * Text-colour roles (DS v0.16.1, WCAG 2.2 SC 1.4.3).
 *
 * Words use `--ink`, `--ink-muted`, `--ink-subtle` (the lowest text grey),
 * `--accent-text` (brass words) or a signal's text cut. `--ink-dim`,
 * `--ink-trace` and `--accent` are NON-TEXT tokens: icons, separators,
 * fills, borders, focus rings and disabled controls only. So:
 *
 *   - a Tailwind `text-ink-dim` / `text-ink-trace` / `text-accent` class
 *     (any variant except `disabled:`) is allowed only in the files and
 *     counts below, each reviewed as an icon, an icon-only control, an
 *     icon component or a decorative glyph; and
 *   - a CSS `color:` in one of those tokens is allowed only when its
 *     selector is a disabled state or an svg / icon.
 *
 * The per-file counts are exact, not ceilings: a new site fails, and a
 * removed site fails until its count is lowered here. The list only
 * shrinks. A NEW non-text site (an icon) needs an entry with the reason
 * and the date; a word needs `text-ink-subtle` / `text-accent-text`.
 *
 * Replaces the WP04 ratchet (2026-07-05), which only capped the number of
 * `text-ink-dim` lines at 340 and did not look at `text-accent`.
 */
// Reviewed 2026-12-07 (DS 0.16.1 adoption). Classes: icon = the class is on
// an icon component / svg / <component :is="icon">; icon-only = a button
// whose only content is an icon (needs 3:1 under SC 1.4.11, which --ink-dim
// does not reach: follow-up); glyph = an aria-hidden or separator character.
const REVIEWED_NON_TEXT_COLOUR_SITES: Readonly<Record<string, number>> = {
  'components/chat/ArtifactChip.vue': 2, // icon; glyph (· separator)
  'components/chat/BranchBreadcrumb.vue': 2, // icon ×2
  'components/chat/ChatInput.vue': 5, // icon; icon-only ×3 (incl. hover brass); glyph (·)
  'components/chat/DocumentChip.vue': 3, // icon; icon-only ×2 (grey + hover brass)
  'components/chat/ImageLightbox.vue': 1, // icon-only
  'components/chat/MessageBubble.vue': 3, // icon; icon-only ×2 (grey + hover brass)
  'components/chat/SlashArgFill.vue': 3, // icon-only ×3
  'components/chat/TodoChip.vue': 1, // icon
  'components/chat/TodoSidePanel.vue': 5, // icon ×4; icon-only
  'components/contexts/AttachmentRow.vue': 1, // glyph (aria-hidden drag handle)
  'components/contexts/AttachmentTreePicker.vue': 1, // icon-only
  'components/workflows/WorkflowRunsSection.vue': 2, // icon ×2
  'shell/CanvasHead.vue': 1, // glyph (/ breadcrumb separator)
  'shell/LeftRail.vue': 10, // icon ×3; icon-only ×7
  'shell/RailEntry.vue': 1, // icon (active rail glyph)
  'shell/SessionTreeRow.vue': 2, // icon; icon-only
  'views/artifacts/ArtifactPreview.vue': 1, // icon-only
  'views/capabilities/plugins/McpRecipeDetail.vue': 1, // icon
  'views/contexts/ContextTree.vue': 1, // icon-only (hover brass)
  'views/memory/MemoryHealthPanel.vue': 6, // glyph (• row bullets)
  'views/memory/ProvenanceDrawer.vue': 2, // icon-only; glyph (aria-hidden →)
  'views/sessions/SessionsView.vue': 1, // glyph (aria-hidden + hero mark, brass)
  'views/settings/SettingsTabs.vue': 1, // icon (active tab glyph)
  'views/tools/DirectoryPicker.vue': 1, // icon-only
  'views/tools/RecipeKeyPromptModal.vue': 1, // icon (svg)
};

// A Tailwind text-colour class in a non-text token. `(?![\w-])` keeps
// `text-accent-text` / `text-ink-dim-x` out; `/NN` opacity still counts.
const NON_TEXT_CLASS_RE = /(?<![\w-])((?:[\w-]+:)*)!?text-(?:ink-dim|ink-trace|accent)(?![\w-])/g;
// A CSS (or inline style) colour declaration in a non-text token.
const NON_TEXT_COLOR_DECL_RE = /(?<![\w-])color\s*:\s*['"`]?var\(--(?:ink-dim|ink-trace|accent)\)/g;
// Selectors that may use a non-text colour: disabled states and graphics.
// Tested after `:not(...)` is stripped, so `:not(:disabled)` (every ENABLED
// control) is not exempt; `icon` must end the class name (`.row__icon`,
// `.btn-icon`), so `.row-icon-label` is not exempt.
const NON_TEXT_SELECTOR_OK = /disabled|\bsvg(?![\w-])|(?:__|-)icons?(?![\w-])/;

export function nonTextClassHits(text: string): number {
  let n = 0;
  for (const m of text.matchAll(NON_TEXT_CLASS_RE)) {
    if (!/disabled/.test(m[1] ?? '')) n++;
  }
  return n;
}

/**
 * Is the match at `index` inside a stylesheet rule? A `.css` file always
 * is; in a Vue SFC only inside a `<style>` block; in a script file never.
 * Outside a stylesheet the hit is an inline style (`:style`, a style
 * object), and the "selector" found by scanning back to the last `{` would
 * be arbitrary template text, which can contain `svg` / `disabled` / `icon`
 * by accident and exempt a word.
 */
function inStylesheet(text: string, index: number, lang: 'css' | 'sfc' | 'script'): boolean {
  if (lang === 'css') return true;
  if (lang === 'script') return false;
  const before = text.slice(0, index);
  return before.lastIndexOf('<style') > before.lastIndexOf('</style>');
}

export function nonTextColorDeclHits(
  text: string,
  lang: 'css' | 'sfc' | 'script' = /<(?:template|script)\b/.test(text) ? 'sfc' : 'css',
): string[] {
  const out: string[] = [];
  for (const m of text.matchAll(NON_TEXT_COLOR_DECL_RE)) {
    const before = text.slice(0, m.index);
    const css = inStylesheet(text, m.index ?? 0, lang);
    const open = before.lastIndexOf('{');
    const prevClose = before.lastIndexOf('}', open);
    const selector = css && open >= 0 ? before.slice(prevClose + 1, open).trim() : '';
    const tested = selector.replace(/:not\([^)]*\)/g, '');
    if (tested && NON_TEXT_SELECTOR_OK.test(tested)) continue;
    const line = before.split('\n').length;
    out.push(`${line}: ${selector || '(inline)'} { ${m[0]} }`);
  }
  return out;
}

function isTestPath(file: string): boolean {
  return /[\\/]__tests__[\\/]|\.(?:test|spec)\.[jt]sx?$/.test(file);
}

describe('Text-colour roles (DS 0.16.1, SC 1.4.3)', () => {
  it('non-text tokens colour words only at the reviewed sites', () => {
    const counts: Record<string, number> = {};
    for (const file of walk(ROOT)) {
      if (!/\.(vue|ts|tsx|js|css)$/.test(file) || isTestPath(file)) continue;
      const n = nonTextClassHits(readFileSync(file, 'utf8'));
      if (n > 0) counts[relative(ROOT, file).split(sep).join('/')] = n;
    }
    const problems: string[] = [];
    for (const [f, n] of Object.entries(counts)) {
      const want = REVIEWED_NON_TEXT_COLOUR_SITES[f] ?? 0;
      if (n > want) {
        problems.push(
          `${f}: ${n} text-ink-dim/text-ink-trace/text-accent class(es), ${want} reviewed. ` +
            `Words take text-ink-subtle / text-accent-text; an icon needs a reviewed entry.`,
        );
      }
    }
    for (const [f, want] of Object.entries(REVIEWED_NON_TEXT_COLOUR_SITES)) {
      const n = counts[f] ?? 0;
      if (n < want) {
        problems.push(`${f}: ${n} site(s) left, ${want} listed. Lower the entry (the list only shrinks).`);
      }
    }
    expect(problems).toEqual([]);
  });

  it('no CSS color: in --ink-dim / --ink-trace / --accent outside disabled or icon selectors', () => {
    const problems: string[] = [];
    for (const file of walk(ROOT)) {
      if (!/\.(vue|css|ts|tsx)$/.test(file) || isTestPath(file)) continue;
      const lang = file.endsWith('.css') ? 'css' : file.endsWith('.vue') ? 'sfc' : 'script';
      for (const hit of nonTextColorDeclHits(readFileSync(file, 'utf8'), lang)) {
        problems.push(`${relative(ROOT, file)}:${hit}`);
      }
    }
    expect(problems).toEqual([]);
  });

  it('planted violations are caught and legitimate sites pass', () => {
    expect(nonTextClassHits('<span class="text-caption text-ink-dim">x</span>')).toBe(1);
    expect(nonTextClassHits(':class="on ? \'text-accent\' : \'text-ink-muted\'"')).toBe(1);
    expect(nonTextClassHits('class="hover:text-accent text-accent/60 text-ink-trace"')).toBe(3);
    expect(nonTextClassHits('class="text-ink-subtle text-accent-text hover:text-accent-text"')).toBe(0);
    expect(nonTextClassHits('class="disabled:hover:text-accent disabled:text-ink-dim"')).toBe(0);
    expect(nonTextClassHits('class="bg-accent border-accent ring-accent accent-accent"')).toBe(0);

    expect(nonTextColorDeclHits('.link {\n  color: var(--accent);\n}')).toHaveLength(1);
    expect(nonTextColorDeclHits('.hint { color: var(--ink-dim); }')).toHaveLength(1);
    expect(nonTextColorDeclHits(":style=\"{ color: 'var(--accent)' }\"")).toHaveLength(1);
    expect(nonTextColorDeclHits('.btn:disabled { color: var(--ink-dim); }')).toHaveLength(0);
    expect(nonTextColorDeclHits('.title svg { color: var(--accent); }')).toHaveLength(0);
    expect(nonTextColorDeclHits('.row__icon { color: var(--ink-dim); }')).toHaveLength(0);
    expect(nonTextColorDeclHits('.a { color: var(--accent-text); background: var(--accent); }')).toHaveLength(0);
    expect(nonTextColorDeclHits('.a { border-color: var(--accent); }')).toHaveLength(0);
    // `:not(:disabled)` is every enabled control, not a disabled state.
    expect(nonTextColorDeclHits('.link:not(:disabled) { color: var(--accent); }')).toHaveLength(1);
    expect(nonTextColorDeclHits('.btn:not(.x):disabled { color: var(--ink-dim); }')).toHaveLength(0);
    expect(nonTextColorDeclHits('.row-icon-label { color: var(--ink-dim); }')).toHaveLength(1);
    expect(nonTextColorDeclHits('.btn-icon { color: var(--ink-dim); }')).toHaveLength(0);
    // An inline style in a template is never exempt, whatever precedes it.
    const sfc = (style: string) =>
      `<template>\n  <svg class="x" /><button :disabled="busy" />\n` +
      `  <span :style="{ color: 'var(--accent)' }">LLM</span>\n</template>\n<style>\n${style}\n</style>`;
    expect(nonTextColorDeclHits(sfc(''))).toHaveLength(1);
    expect(nonTextColorDeclHits(sfc('.x svg { color: var(--accent); }'))).toHaveLength(1);
    expect(nonTextColorDeclHits("const s = { color: 'var(--ink-dim)' }; // icon svg", 'script')).toHaveLength(1);
  });
});

/**
 * DS v0.13.0 adoption: the space / type / radius token groups, the retired
 * serif register and the @font-face exemption live in the CI script itself
 * (scripts/ci/check-css-tokens.mjs). pr.yml runs that script with
 * `continue-on-error: true`, so running it here is what makes the full
 * invariant blocking — vitest is a required check.
 */
describe('DS token discipline — full check-css-tokens.mjs gate', () => {
  it('scripts/ci/check-css-tokens.mjs passes on the tree', () => {
    const script = resolve(ROOT, '../../scripts/ci/check-css-tokens.mjs');
    const r = spawnSync(process.execPath, [script], { encoding: 'utf8' });
    if (r.status !== 0) {
      throw new Error(`[css-tokens] gate failed (exit ${r.status}):\n${r.stdout}\n${r.stderr}`);
    }
    expect(r.stdout).toMatch(/clean across \d+ files/);
  });
});
