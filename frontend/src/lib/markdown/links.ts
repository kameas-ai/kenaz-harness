/**
 * links — the one rule for links that come from model, tool or artifact
 * text (HARNESSUI-003).
 *
 * A link in rendered markdown never navigates the harness's own window
 * (the Wails webview on desktop, the workbench iframe when served). The
 * renderers delegate clicks to `openSafeLink`, which opens absolute
 * http(s) and mailto URLs in the user's browser through the client's
 * `openExternalURL` and drops everything else. `sanitize()` uses
 * `isSafeLinkHref` to strip unsafe hrefs before they reach the DOM.
 */

const SAFE_SCHEMES = new Set(['http:', 'https:', 'mailto:']);

/**
 * True for absolute http:, https: and mailto: URLs. Relative, fragment,
 * protocol-relative and every other scheme (javascript:, data:, file:,
 * wails:, tel: …) are rejected.
 */
export function isSafeLinkHref(href: string | null | undefined): boolean {
  if (!href) return false;
  const trimmed = href.trim();
  // Control characters and whitespace inside a scheme are a classic
  // filter bypass ("java\tscript:"); refuse them outright.
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/.test(trimmed)) return false;
  if (trimmed.startsWith('//')) return false;
  let url: URL;
  try {
    url = new URL(trimmed);
  } catch {
    return false; // relative or malformed
  }
  if (!SAFE_SCHEMES.has(url.protocol)) return false;
  if (url.protocol !== 'mailto:' && !url.hostname) return false;
  return true;
}

/**
 * Click handler for a container of rendered markdown. Any click inside an
 * `<a>` is taken over: the default navigation is always cancelled, and a
 * safe href is handed to `open` (normally `client.openExternalURL`).
 * Returns true when the click was a link click.
 */
export function openSafeLink(event: MouseEvent | Event, open: (url: string) => void): boolean {
  const target = event.target as Element | null;
  if (!target || typeof (target as Element).closest !== 'function') return false;
  const anchor = target.closest('a');
  if (!anchor) return false;
  event.preventDefault();
  const href = anchor.getAttribute('href');
  if (href && isSafeLinkHref(href)) {
    open(href.trim());
  }
  return true;
}

/** Fallback opener when no HarnessClient is in scope (tests, previews). */
export function openInNewWindow(url: string): void {
  if (typeof window !== 'undefined' && typeof window.open === 'function') {
    window.open(url, '_blank', 'noopener,noreferrer');
  }
}
