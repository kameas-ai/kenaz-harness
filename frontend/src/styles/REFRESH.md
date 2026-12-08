# Refreshing Kenaz design tokens

`tokens.css` is no longer a vendored copy. As of the `feat/design-system-adoption`
change it `@import`s `@kameas-ai/kenaz-design-system/tokens.css` directly from
the published npm package (GitHub Packages — see `../../PACKAGES_AUTH.md`).
Importing the package **is** the drift check: there is nothing to diff or
copy by hand, and nothing can silently go stale the way the old vendored
copy did (it was still pointing at a contributor's local filesystem path
from the original vendoring commit).

## When to refresh

Whenever you want the harness to pick up a new DS token release, bump the
`@kameas-ai/kenaz-design-system` version in `frontend/package.json` (and
`package-lock.json` via `npm install`). That's the entire procedure —
then run `npm run typecheck && npm run test && npm run check:css-tokens`.

## Theme model

The DS's `tokens.css` defines:

- a base `:root` block (the "ink" — near-black — palette), and
- four named themes selected via `[data-theme="ink|linen|azure|paper"]`.

The harness previously maintained its own **fifth**, bespoke light theme
(`:root:not(.dark)`) with a diverging `--ink-subtle` value (`#8C8C96`,
picked because it AA-passed on the harness's own palette) instead of the
DS's AA-checked `#6F6F78`. That divergent theme was folded/dropped in the
design-system-adoption change — see that PR's description for the
decision record. The harness now offers exactly the DS's four named
themes, nothing more:

- Standalone harness (no host embedding): `useTheme.ts`'s light/dark/system
  toggle now drives `data-theme="ink"` (dark) or `data-theme="linen"`
  (light) directly, instead of a `.dark` class paired with hand-rolled
  light-mode overrides.
- Embedded-in-workbench-chrome: unchanged — `?theme=<ink|linen|azure|paper>`
  (spec 073, `CONTRACTS.md` § `kenaz.workbench.surface-theme-param`) sets
  `data-theme` directly to whichever of the four the host chrome is using.

The `.dark` class is still synced alongside `data-theme` purely so
Tailwind's `dark:` variant keeps working for any call site that hasn't
been migrated to a token utility (`bg-surface-0`, `text-ink`, etc., which
resolve automatically per the active theme and don't need a `dark:` twin
at all — prefer that where you can).

## What the DS provides (v0.16.1)

- Colour, spacing (`--space-*`), type (`--type-*`), radius (`--radius-*`)
  and family (`--font-ui|mono|heading`) tokens — mapped onto Tailwind in
  `frontend/tailwind.config.ts` (`text-caption`, `p-3`, `rounded-sm`,
  `tracking-eyebrow`, `font-heading`, `bg-signal-warn-soft`, …).
- Geist / Geist Mono woff2 files — `fonts.css` points into the package.
- The icon registry — `src/shell/dsIcon.ts` renders `ICON_REGISTRY`
  glyphs as Vue components; `src/shell/icons.ts` is the one place call
  sites import icons from. Glyphs the DS lacks stay on Lucide there.

## Text-colour roles (DS 0.16.1)

Words use `text-ink` / `text-ink-muted` / `text-ink-subtle` (the lowest
text grey, about 4.6:1 on `--surface-2` in every theme), `text-accent-text`
for brass words and links, or a signal's text cut (`text-signal-ok-text`,
…). `--ink-dim`, `--ink-trace` and `--accent` are non-text tokens: icons,
separators, fills, borders, focus rings and disabled controls. The
`Text-colour roles` block in `src/__tests__/css-tokens.test.ts` enforces
this; its per-file list of reviewed icon / glyph sites only shrinks.

The harness imports `tokens.css` only, not the DS `global.css`, so the
DS 0.15 `forms.css` (themed bare inputs) does not apply here; the
per-theme `color-scheme` it added matches what `useTheme.ts` already sets.
The v0.14 web-register tokens (`--type-display-xl-*`, `--space-64/96/128`,
`--layout-content-max`) are for marketing pages; do not use them in the app.

After a bump: `npm run typecheck && npm test && npm run check:css-tokens`,
then grep the DS CHANGELOG for removed assets (0.12 removed the
Newsreader font file, which `fonts.css` referenced — the build fails
until the `@font-face` is removed).

## Future

If the DS ever ships its own `--motion-*` tokens, drop the HARNESS-LOCAL
block at the bottom of `tokens.css` and consume the DS's instead.
