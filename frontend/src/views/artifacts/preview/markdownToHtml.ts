/**
 * markdownToHtml.ts — synchronous marked adapter for converting markdown to
 * HTML before handing it to IframeSandbox (WP05).
 *
 * sanitize() (the shared DOMPurify boundary) runs as defence-in-depth
 * before iframe handoff. The iframe's own
 * CSP + sandbox attribute are the primary security boundary; DOMPurify is
 * an additional layer.
 *
 * Why synchronous? The `composeIframeDoc` path runs in a computed property
 * inside a Vue SFC. Async would require a watcher + ref; the current approach
 * keeps the component simple. marked() with `async: false` (the default) is
 * synchronous.
 */

import { marked } from 'marked';
import { sanitize } from '@/lib/markdown/sanitize';

/**
 * Convert markdown source to a sanitized HTML string.
 * The result is safe to embed inside an `IframeSandbox` srcdoc document.
 */
export function markdownToHtml(source: string): string {
  // marked() with default options is synchronous (returns string when async
  // option is not set). Cast to string because the overloaded return type
  // includes Promise<string> for the async variant.
  const raw = marked(source) as string;
  // The shared default profile (lib/markdown/sanitize.ts), the same one
  // every other model-output renderer uses: one boundary, one policy
  // (HARNESSUI-001 follow-up). The iframe's CSP and empty sandbox stay
  // the primary guard.
  return sanitize(raw);
}
