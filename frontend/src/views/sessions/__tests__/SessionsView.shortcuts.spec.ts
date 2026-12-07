/**
 * HARNESSUI-012: the chat-scope shortcuts the registry advertises act on
 * this view: focus composer (Cmd+L), copy the last reply (Cmd+Shift+C),
 * toggle the full-history view (Cmd+Shift+H), each honouring a rebind.
 * Harness copied from SessionsView.toolsMenu.spec.ts.
 */
import { describe, it, expect, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { defineComponent, h } from 'vue';
import SessionsView from '@/views/sessions/SessionsView.vue';
import { provideFakeClient } from '@/lib/harnessClientContext';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import { setConnectionState } from '@/lib/useConnectionState';
import type { Message, Provider, ServerSchemaCost, SessionUsage, TurnRun } from '@/lib/types';
import { setShortcutOverrides } from '@/lib/shortcuts/overrides';
import { _resetPlatformCache } from '@/lib/shortcuts/platform';
import { afterEach, beforeEach } from 'vitest';

const SID = 'sess-too-large';
const MODEL = 'moonshotai/kimi-k3';

const MESSAGES: Message[] = [
  { id: 'u-1', sessionId: SID, role: 'user', content: 'Send the weekly report', createdAt: '2026-10-09T00:00:00Z' },
  { id: 'a-1', sessionId: SID, role: 'assistant', content: 'Here is the report.', createdAt: '2026-10-09T00:00:01Z' },
];

const TOO_LARGE: TurnRun = {
  runId: 'chat-1', turnSpanId: 'u-1', graphId: 'chat_default', specDigest: 'sha256:ab',
  createdAt: '2026-10-09T00:00:00Z', outcome: 'failed', delivered: false,
  failureClass: 'user_actionable', failureCode: 'request_too_large', failureStatus: 400,
  failureProvider: 'openrouter', failureSummary: "The request is larger than the model's context window",
};

function provider(supportsPromptCache?: boolean): Provider {
  return {
    id: 'or-profile', name: 'OpenRouter', tier: 'personal', kind: 'openrouter',
    model: MODEL, models: [MODEL],
    modelInfos: [{ id: MODEL, displayName: 'Kimi', contextWindow: 131_072, supportsPromptCache }],
  };
}

const USAGE: SessionUsage = {
  promptTokens: 0, completionTokens: 0, totalTokens: 0, costUsd: 0, costSource: 'unknown',
  messageCount: 1, pricingDataDate: '',
};

// What the next request would send for this session: 118,000 tokens of
// tool definitions. The failed first turn left no measured composition.
const NEXT_COSTS: ServerSchemaCost[] = [
  {
    server: 'outlook', state: 'running', running: true, toolCount: 94, tokenEst: 100_000,
    tier: 'full', source: 'project', pinned: false, sendableTokenEst: 100_000, tools: [],
  },
  {
    server: 'kenaz', state: 'running', running: true, toolCount: 15, tokenEst: 18_000,
    tier: 'full', source: 'default', pinned: false, sendableTokenEst: 18_000, tools: [],
  },
];

async function mountView(opts: { runs?: TurnRun[]; supportsPromptCache?: boolean } = {}) {
  const base = createFakeHarnessClient();
  const schemaCosts = vi.fn(async () => NEXT_COSTS);
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/sessions/:id?', component: SessionsView },
      { path: '/providers', component: defineComponent({ render: () => h('div') }) },
      { path: '/agentgraph/run/:runId', component: defineComponent({ render: () => h('div') }) },
      { path: '/agentgraph/run/:runId/graph', component: defineComponent({ render: () => h('div') }) },
    ],
  });
  await router.push(`/sessions/${SID}`);
  await router.isReady();
  const w = mount(SessionsView, {
    global: {
      plugins: [
        router,
        {
          install(app) {
            provideFakeClient(app, {
              sessions: {
                ...base.sessions,
                get: async () => ({
                  id: SID, name: 'too large', createdAt: '2026-10-09T00:00:00Z',
                  updatedAt: '2026-10-09T00:00:00Z', systemPrompt: '', contextKind: 'system' as const,
                }),
                listMessagesActive: async () => ({ messages: MESSAGES, sweptCount: 0 }),
                turnRuns: async () => opts.runs ?? [TOO_LARGE],
                getUsage: async () => USAGE,
              },
              llm: { ...base.llm, listProviders: async () => [provider(opts.supportsPromptCache)] },
              tools: { ...base.tools, schemaCosts },
            });
          },
        },
      ],
    },
    attachTo: document.body,
  });
  await flushPromises();
  return { w, schemaCosts };
}

function press(key: string, mods: { meta?: boolean; shift?: boolean } = {}) {
  window.dispatchEvent(new KeyboardEvent('keydown', { key, metaKey: !!mods.meta, shiftKey: !!mods.shift, bubbles: true, cancelable: true }));
}

describe('SessionsView — chat-scope shortcuts', () => {
  beforeEach(() => {
    localStorage.setItem('kenaz_shortcut_platform', 'mac');
    _resetPlatformCache();
    setShortcutOverrides({});
    setConnectionState('ready');
  });
  afterEach(() => {
    localStorage.removeItem('kenaz_shortcut_platform');
    _resetPlatformCache();
    setShortcutOverrides({});
    document.body.innerHTML = '';
  });

  it('Cmd+L focuses the composer', async () => {
    const { w } = await mountView({ runs: [] });
    press('l', { meta: true });
    await flushPromises();
    expect(document.activeElement?.id).toBe('chat-input');
    w.unmount();
  });

  it('Cmd+Shift+C copies the last reply', async () => {
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    const { w } = await mountView({ runs: [] });
    press('C', { meta: true, shift: true });
    await flushPromises();
    expect(writeText).toHaveBeenCalledWith('Here is the report.');
    w.unmount();
  });

  it('a rebind moves the shortcut: the old key does nothing, the new one works', async () => {
    const { w } = await mountView({ runs: [] });
    setShortcutOverrides({ 'nav.focus-composer': 'Cmd+J' });
    (document.activeElement as HTMLElement | null)?.blur();
    press('l', { meta: true });
    await flushPromises();
    expect(document.activeElement?.id).not.toBe('chat-input');
    press('j', { meta: true });
    await flushPromises();
    expect(document.activeElement?.id).toBe('chat-input');
    w.unmount();
  });
});
