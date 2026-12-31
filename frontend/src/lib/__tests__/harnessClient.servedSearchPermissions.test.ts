/**
 * Served overlay for the methods this branch routes in core/serve:
 *   - Search_Sessions (HARNESSUI-011): Cmd+F works in the workbench.
 *   - Permissions_Extend (HARNESSUI-006): "I need more time" works there.
 * Search_Unified stays unserved (it reaches memory and audit) and rejects
 * with ServedUnsupportedError rather than inventing results.
 */
import { describe, it, expect, afterEach } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { isServedUnsupportedError } from '@/lib/errors';

interface RPCCall {
  method: string;
  params: Record<string, unknown>;
}

const originalFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = originalFetch;
});

async function servedClientRecording(result: unknown) {
  const calls: RPCCall[] = [];
  globalThis.fetch = (async (_input: RequestInfo | URL, init?: RequestInit) => {
    const body = JSON.parse((init?.body as string) ?? '{}') as RPCCall;
    calls.push({ method: body.method, params: body.params ?? {} });
    return new Response(JSON.stringify({ result }), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    });
  }) as typeof globalThis.fetch;
  const { createServedHarnessClient } = await import('@/lib/harnessClient');
  return { client: createServedHarnessClient({ baseURL: 'http://127.0.0.1:7880', token: '' }), calls };
}

function servedMethods(): string[] {
  const methodsGo = readFileSync(resolve(__dirname, '../../../../core/serve/methods.go'), 'utf8');
  return [...methodsGo.matchAll(/"([A-Za-z]+_[A-Za-z]+)"/g)].map((m) => m[1]);
}

describe('served overlay — search and permission extend', () => {
  it('search.sessions calls Search_Sessions with query and filters', async () => {
    const { client, calls } = await servedClientRecording([]);
    await client.search.sessions('budget', { roleFilter: 'user' });
    expect(calls).toEqual([
      { method: 'Search_Sessions', params: { query: 'budget', filters: { roleFilter: 'user' } } },
    ]);
  });

  it('permissions.extend calls Permissions_Extend', async () => {
    const { client, calls } = await servedClientRecording('2026-12-04T12:05:00Z');
    await expect(client.permissions.extend('r-1')).resolves.toBe('2026-12-04T12:05:00Z');
    expect(calls).toEqual([{ method: 'Permissions_Extend', params: { requestId: 'r-1' } }]);
  });

  it('both methods are on the Go served allowlist; Search_Unified is not', () => {
    const served = servedMethods();
    expect(served).toContain('Search_Sessions');
    expect(served).toContain('Permissions_Extend');
    expect(served).not.toContain('Search_Unified');
  });

  it('search.unified rejects with ServedUnsupportedError', async () => {
    const { client, calls } = await servedClientRecording([]);
    const err = await client.search.unified('budget').catch((e: unknown) => e);
    expect(isServedUnsupportedError(err)).toBe(true);
    expect(calls).toEqual([]);
  });
});
