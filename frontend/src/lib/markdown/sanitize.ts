/**
 * sanitize — DOMPurify wrapper with per-renderer profiles.
 *
 * Usage:
 *   sanitize(html)                  // default profile: model / user markdown
 *   sanitize(html, 'katex')         // allows KaTeX class names + MathML
 *   sanitize(html, 'mermaid-svg')   // allows SVG, forbids <foreignObject>
 *
 * Security boundary: every path that puts model output, tool output or
 * artifact text into the DOM must call sanitize() before inserting it
 * with v-html / innerHTML. This module is the only place that may call
 * DOMPurify (HARNESSUI-001); `__tests__/sanitizeBoundary.spec.ts` fails
 * the build when another file imports it. Model output is untrusted
 * wherever it is used (OWASP Top 10 for LLM Applications 2025, LLM05
 * Improper Output Handling).
 *
 * What the default profile removes, beyond DOMPurify's own defaults:
 *   - inline `style` (F-005): CSS can draw a full-window overlay;
 *   - `class` tokens outside a short allowlist: the app's own utility
 *     classes (`fixed inset-0 z-50` …) would otherwise do the same thing;
 *   - form controls, dialogs and embedded media (fake prompts and
 *     buttons that look like the app's own);
 *   - link targets other than absolute http(s) and mailto URLs. Kept
 *     links get `target="_blank" rel="noopener noreferrer"`, and the
 *     renderers open them through `openSafeLink` (lib/markdown/links.ts)
 *     instead of navigating the app (HARNESSUI-003).
 *   - `role`, `tabindex` and every `aria-*` attribute: markup must not
 *     announce itself to a screen reader as the app's own dialog
 *     (`role="alertdialog" aria-modal="true"`) or insert itself into the
 *     tab order. The renderers add their own ARIA after sanitising;
 *   - DOM clobbering: `id` and `name` values are prefixed with
 *     `user-content-` (DOMPurify SANITIZE_NAMED_PROPS), so `<a id="go">`
 *     can never become `window.go`.
 */
import DOMPurify from 'dompurify';
import { isSafeLinkHref } from './links';

export type SanitizeProfile = 'default' | 'katex' | 'mermaid-svg';

type DomPurifyConfig = Parameters<typeof DOMPurify.sanitize>[1];

/**
 * A private DOMPurify instance, so the hooks below apply only to calls made
 * through this module and never leak into a third-party caller of the
 * shared default instance.
 */
const purifier = DOMPurify(window);

/** Which profile the current (synchronous) sanitize call runs under. */
let activeProfile: SanitizeProfile = 'default';

/**
 * Class tokens model-authored markup may keep under the default profile.
 * marked emits `language-*` on fenced code; the chat renderer wraps code
 * and math in the three named containers. Everything else is dropped so
 * markup cannot borrow the app's layout classes.
 */
const DEFAULT_CLASS_ALLOW = /^(language-[\w+#.-]+|code-block-wrap|math-inline|math-display)$/;

/**
 * Tags removed under the default profile: controls that can pose as the
 * app's own prompts, and elements that load or embed outside content.
 * GFM task lists keep their checkbox (see the hook below).
 */
const DEFAULT_FORBID_TAGS = [
  'form',
  'button',
  'select',
  'option',
  'optgroup',
  'textarea',
  'datalist',
  'fieldset',
  'dialog',
  'template',
  'iframe',
  'frame',
  'frameset',
  'object',
  'embed',
  'video',
  'audio',
  'source',
  'track',
  'picture',
  'meta',
  'link',
  'base',
  'style',
];

purifier.addHook('afterSanitizeAttributes', (node) => {
  const el = node as Element;
  if (!el || typeof el.getAttribute !== 'function') return;
  const tag = (el.nodeName || '').toLowerCase();

  // Links: keep only absolute http(s) / mailto, and open them away from
  // the app. Applies to every profile (mermaid SVG can carry <a> too).
  if (tag === 'a') {
    const href = el.getAttribute('href');
    if (href !== null && !isSafeLinkHref(href)) {
      el.removeAttribute('href');
    }
    el.removeAttribute('xlink:href');
    if (el.hasAttribute('href')) {
      el.setAttribute('target', '_blank');
      el.setAttribute('rel', 'noopener noreferrer');
    } else {
      el.removeAttribute('target');
      el.removeAttribute('rel');
    }
  }

  if (activeProfile !== 'default') return;

  // `popover` / `autofocus` can lift markup into the top layer or steal
  // focus from the composer.
  el.removeAttribute('popover');
  el.removeAttribute('autofocus');

  // Accessibility semantics belong to the app, not to model output
  // (review-harness-525 O3; WCAG 2.2 SC 4.1.2 Name, Role, Value).
  el.removeAttribute('role');
  el.removeAttribute('tabindex');
  for (const attr of Array.from(el.attributes)) {
    if (attr.name.startsWith('aria-')) el.removeAttribute(attr.name);
  }

  if (el.hasAttribute('class')) {
    const kept = (el.getAttribute('class') ?? '')
      .split(/\s+/)
      .filter((c) => DEFAULT_CLASS_ALLOW.test(c));
    if (kept.length) el.setAttribute('class', kept.join(' '));
    else el.removeAttribute('class');
  }

  // GFM task lists render `<input type="checkbox" disabled>`; any other
  // input is a fake control and is emptied of meaning.
  if (tag === 'input') {
    if ((el.getAttribute('type') ?? '').toLowerCase() !== 'checkbox') {
      el.parentNode?.removeChild(el);
      return;
    }
    for (const attr of Array.from(el.attributes)) {
      if (!['type', 'checked', 'disabled'].includes(attr.name)) {
        el.removeAttribute(attr.name);
      }
    }
    el.setAttribute('disabled', '');
  }
});

/** Tags DOMPurify allows in its default set that we always keep. */
const BASE_CONFIG: DomPurifyConfig = {
  ADD_ATTR: [
    'target',
    'rel',
    'class',
    'data-md-block',
    'data-md-mention',
    'data-lang',
    'data-source-b64',
  ],
  // F-005 (v0.17.0 security audit): block inline style attributes on all
  // sanitized HTML. DOMPurify's default allowlist includes `style` on
  // standard elements (<span>, <p>, …); leaving it allowed lets LLM-
  // controlled CSS inject phishing overlays / exfil via background-image.
  // FORBID_ATTR overrides ADD_ATTR so SVG profiles that add `style` back
  // (mermaid output) are also blocked here — accept the trade-off; the
  // safe rendering path is class names from tokens.css, not inline CSS.
  FORBID_ATTR: ['style', 'popover', 'autofocus', 'formaction', 'srcset'],
};

/**
 * KaTeX profile: extend the base config to allow MathML elements and
 * the CSS class names KaTeX emits. This is the curated allowlist
 * published in https://katex.org/docs/security.html — key tags are
 * <math>, <mrow>, <mi>, <mo>, <mtext>, <msup>, <msub>, <mfrac>,
 * <munder>, <mover>, <mspace>, <mtable>, <mtr>, <mtd>  etc, all
 * wrapped in <span class="katex*"> containers.
 */
const KATEX_EXTRA_TAGS = [
  'math',
  'maction',
  'maligngroup',
  'malignmark',
  'menclose',
  'merror',
  'mfenced',
  'mfrac',
  'mi',
  'mlongdiv',
  'mmultiscripts',
  'mo',
  'mover',
  'mpadded',
  'mphantom',
  'mroot',
  'mrow',
  'ms',
  'mscarries',
  'mscarry',
  'msgroup',
  'msline',
  'mspace',
  'msqrt',
  'msrow',
  'mstack',
  'mstyle',
  'msub',
  'msup',
  'msubsup',
  'mtable',
  'mtd',
  'mtext',
  'mtr',
  'munder',
  'munderover',
  'semantics',
  'annotation',
];

const KATEX_EXTRA_ATTRS = [
  'columnalign',
  'columnlines',
  'columnspacing',
  'displaystyle',
  'fence',
  'linebreak',
  'lspace',
  'mathvariant',
  'maxsize',
  'minsize',
  'movablelimits',
  'rspace',
  'rowlines',
  'rowspacing',
  'scriptlevel',
  'separator',
  'stretchy',
  'symmetric',
  'width',
  'xmlns',
];

/** Mermaid-SVG profile: allow SVG elements; forbid <foreignObject>. */
const SVG_EXTRA_TAGS = [
  'svg',
  'animate',
  'animatetransform',
  'circle',
  'clippath',
  'defs',
  'desc',
  'ellipse',
  'feblend',
  'fecolormatrix',
  'fecomponenttransfer',
  'fecomposite',
  'feconvolvematrix',
  'fediffuselighting',
  'fedisplacementmap',
  'feflood',
  'fegaussianblur',
  'feimage',
  'femerge',
  'femergenode',
  'femorphology',
  'feoffset',
  'fepointlight',
  'fespecularlighting',
  'fespotlight',
  'fetile',
  'feturbulence',
  'filter',
  'g',
  'image',
  'line',
  'lineargradient',
  'marker',
  'mask',
  'metadata',
  'path',
  'pattern',
  'polygon',
  'polyline',
  'radialgradient',
  'rect',
  'stop',
  'style',
  'switch',
  'symbol',
  'text',
  'textpath',
  'title',
  'tspan',
  'use',
  'view',
];

const SVG_EXTRA_ATTRS = [
  'accent-height',
  'accumulate',
  'additive',
  'alignment-baseline',
  'ascent',
  'attributename',
  'attributetype',
  'azimuth',
  'basefrequency',
  'baseline-shift',
  'begin',
  'bias',
  'by',
  'calcmode',
  'clip',
  'clip-path',
  'clip-rule',
  'color',
  'color-interpolation',
  'color-interpolation-filters',
  'color-rendering',
  'cx',
  'cy',
  'd',
  'dx',
  'dy',
  'diffuseconstant',
  'direction',
  'display',
  'divisor',
  'dur',
  'edgemode',
  'elevation',
  'end',
  'fill',
  'fill-opacity',
  'fill-rule',
  'filter',
  'filterres',
  'filterunits',
  'flood-color',
  'flood-opacity',
  'font-family',
  'font-size',
  'font-size-adjust',
  'font-stretch',
  'font-style',
  'font-variant',
  'font-weight',
  'fx',
  'fy',
  'g1',
  'g2',
  'glyph-name',
  'glyphref',
  'gradientunits',
  'gradienttransform',
  'height',
  'href',
  'id',
  'image-rendering',
  'in',
  'in2',
  'k',
  'k1',
  'k2',
  'k3',
  'k4',
  'kerning',
  'keypoints',
  'keysplines',
  'keytimes',
  'lang',
  'lengthadjust',
  'letter-spacing',
  'kernelmatrix',
  'kernelunitlength',
  'lighting-color',
  'limitingconeangle',
  'local',
  'marker-end',
  'marker-mid',
  'marker-start',
  'markerheight',
  'markerunits',
  'markerwidth',
  'maskcontentunits',
  'maskunits',
  'max',
  'mask',
  'media',
  'method',
  'mode',
  'min',
  'name',
  'numoctaves',
  'offset',
  'operator',
  'opacity',
  'order',
  'orient',
  'orientation',
  'origin',
  'overflow',
  'paint-order',
  'path',
  'pathlength',
  'patterncontentunits',
  'patterntransform',
  'patternunits',
  'points',
  'pointsatx',
  'pointsaty',
  'pointsatz',
  'preservealpha',
  'preserveaspectratio',
  'primitiveunits',
  'r',
  'rx',
  'ry',
  'radius',
  'refx',
  'refy',
  'repeatcount',
  'repeatdur',
  'restart',
  'result',
  'rotate',
  'scale',
  'seed',
  'shape-rendering',
  'specularconstant',
  'specularexponent',
  'spreadmethod',
  'startoffset',
  'stddeviation',
  'stitchtiles',
  'stop-color',
  'stop-opacity',
  'stroke',
  'stroke-dasharray',
  'stroke-dashoffset',
  'stroke-linecap',
  'stroke-linejoin',
  'stroke-miterlimit',
  'stroke-opacity',
  'stroke-width',
  'style',
  'surfacescale',
  'systemlanguage',
  'tabindex',
  'targetx',
  'targety',
  'transform',
  'transform-origin',
  'text-anchor',
  'text-decoration',
  'text-rendering',
  'textlength',
  'type',
  'u1',
  'u2',
  'unicode',
  'values',
  'viewbox',
  'visibility',
  'version',
  'vert-adv-y',
  'vert-origin-x',
  'vert-origin-y',
  'width',
  'word-spacing',
  'wrap',
  'writing-mode',
  'xchannelselector',
  'ychannelselector',
  'x',
  'x1',
  'x2',
  'xmlns',
  'y',
  'y1',
  'y2',
  'z',
];

export function sanitize(html: string, profile: SanitizeProfile = 'default'): string {
  activeProfile = profile;
  try {
    if (profile === 'katex') {
      return purifier.sanitize(html, {
        ...BASE_CONFIG,
        ADD_TAGS: KATEX_EXTRA_TAGS,
        ADD_ATTR: [...(BASE_CONFIG!.ADD_ATTR as string[]), ...KATEX_EXTRA_ATTRS],
        RETURN_DOM_FRAGMENT: false,
        RETURN_DOM: false,
      }) as string;
    }

    if (profile === 'mermaid-svg') {
      return purifier.sanitize(html, {
        ...BASE_CONFIG,
        ADD_TAGS: SVG_EXTRA_TAGS,
        ADD_ATTR: [...(BASE_CONFIG!.ADD_ATTR as string[]), ...SVG_EXTRA_ATTRS],
        FORBID_TAGS: ['foreignObject', 'script', 'iframe'],
        RETURN_DOM_FRAGMENT: false,
        RETURN_DOM: false,
      }) as string;
    }

    // default — GFM HTML from model, tool or artifact text.
    return purifier.sanitize(html, {
      ...BASE_CONFIG,
      FORBID_TAGS: DEFAULT_FORBID_TAGS,
      SANITIZE_NAMED_PROPS: true,
      RETURN_DOM_FRAGMENT: false,
      RETURN_DOM: false,
    }) as string;
  } finally {
    activeProfile = 'default';
  }
}

/**
 * Sanitise markup that KaTeX itself generated (renderToString with
 * `trust: false`). KaTeX lays math out with inline `style` (heights,
 * vertical offsets), so this path keeps `style` that the default
 * profile forbids. Never pass anything but KaTeX output here: the
 * styles are only safe because KaTeX builds them from validated sizes
 * and colours, and the caller bounds sizes with `maxSize`.
 */
export function sanitizeKatexOutput(html: string): string {
  activeProfile = 'katex';
  try {
    return purifier.sanitize(html, {
      ADD_TAGS: KATEX_EXTRA_TAGS,
      ADD_ATTR: ['class', 'aria-hidden', 'focusable', ...KATEX_EXTRA_ATTRS],
      FORBID_TAGS: ['foreignObject', 'script', 'iframe', 'style', 'a'],
      RETURN_DOM_FRAGMENT: false,
      RETURN_DOM: false,
    }) as string;
  } finally {
    activeProfile = 'default';
  }
}
