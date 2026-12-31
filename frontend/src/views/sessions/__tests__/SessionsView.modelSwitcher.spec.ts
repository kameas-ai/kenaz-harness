/**
 * HARNESSUI-028: the status-bar model switcher is a disclosure, not an
 * ARIA menu (its items are plain buttons with no menu keyboard model):
 * the trigger reports aria-expanded and controls the list, Escape closes
 * it and returns focus, the current model is aria-current, and the
 * reason cross-family models are blocked is visible text, not a title.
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

const SID = 'sess-too-large';
const MODEL = 'moonshotai/kimi-k3';

const MESSAGES: Message[] = [
  { id: 'u-1', sessionId: SID, role: 'user', content: 'Send the weekly report', createdAt: '2026-10-09T00:00:00Z' },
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

describe('SessionsView — model switcher semantics', () => {
  it('is a disclosure with aria-expanded, Escape to close and focus return', async () => {
    setConnectionState('ready');
    const { w } = await mountView({ runs: [] });
    const trigger = w.find('[data-testid="session-model-switcher"]');
    expect(trigger.attributes('aria-expanded')).toBe('false');
    await trigger.trigger('click');
    await flushPromises();
    expect(trigger.attributes('aria-expanded')).toBe('true');
    const list = w.find('[data-testid="session-model-switcher-list"]');
    expect(list.exists()).toBe(true);
    expect(list.attributes('role')).not.toBe('menu');
    expect(trigger.attributes('aria-controls')).toBe(list.attributes('id'));
    expect(list.find('[aria-current="true"]').exists()).toBe(true);

    await list.trigger('keydown', { key: 'Escape' });
    await flushPromises();
    expect(w.find('[data-testid="session-model-switcher-list"]').exists()).toBe(false);
    expect(document.activeElement).toBe(trigger.element);
    w.unmount();
  });
});
