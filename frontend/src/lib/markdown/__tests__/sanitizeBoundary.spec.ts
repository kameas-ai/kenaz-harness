/**
 * sanitizeBoundary.spec.ts — HARNESSUI-001 gate.
 *
 * `lib/markdown/sanitize.ts` is the only module that may import DOMPurify.
 * A renderer that calls DOMPurify directly skips the hardened profile
 * (no inline style, no app classes, safe links), which is exactly how the
 * chat renderer came to let model output draw overlays over the app.
 */
import { describe, it, expect } from 'vitest';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

const SRC = resolve(__dirname, '../../..');

/**
 * Files allowed to import DOMPurify, each with its reason.
 * - sanitize.ts: the boundary itself.
 * - markdownToHtml.ts: builds the srcdoc for the sandboxed artifact iframe,
 *   whose own CSP + sandbox are the boundary there (HARNESSUI-020 tracks
 *   moving it onto sanitize()).
 */
const ALLOWED = new Set(['lib/markdown/sanitize.ts', 'views/artifacts/preview/markdownToHtml.ts']);

function walk(dir: string, out: string[]): void {
  for (const name of readdirSync(dir)) {
    if (name === '__tests__' || name === 'node_modules') continue;
    const p = join(dir, name);
    if (statSync(p).isDirectory()) walk(p, out);
    else if (/\.(ts|vue)$/.test(name) && !/\.spec\.ts$/.test(name)) out.push(p);
  }
}

describe('DOMPurify import boundary', () => {
  it('only lib/markdown/sanitize.ts (and the listed exceptions) import dompurify', () => {
    const files: string[] = [];
    walk(SRC, files);
    const offenders = files
      .map((f) => relative(SRC, f))
      .filter((rel) => !ALLOWED.has(rel) && rel !== 'test-setup.ts')
      .filter((rel) => /from\s+['"]dompurify['"]|import\(\s*['"]dompurify['"]\s*\)/.test(
        readFileSync(join(SRC, rel), 'utf8'),
      ));
    expect(offenders).toEqual([]);
  });
});
