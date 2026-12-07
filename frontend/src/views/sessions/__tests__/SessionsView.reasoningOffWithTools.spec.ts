/**
 * Sweep wave 3, P2: on a direct-OpenAI gpt-6-luna session every chat turn
 * carries tools, and OpenAI's Chat Completions endpoint runs tools on that
 * model only with reasoning_effort "none", so the adapter sends "none"
 * whatever the user chose (core/llm/openaiwire/model_rules.go). The chip
 * and the /effort reply must say so instead of showing an effort that
 * never reaches the model. Other models keep the ordinary behaviour.
 */
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { defineComponent, h } from 'vue';
import SessionsView from '@/views/sessions/SessionsView.vue';
import ChatInput from '@/components/chat/ChatInput.vue';
import { provideFakeClient } from '@/lib/harnessClientContext';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import { setConnectionState } from '@/lib/useConnectionState';
import { REASONING_OFF_WITH_TOOLS_NOTE, reasoningOffWithTools } from '@/lib/reasoningRules';

const SID = 's-reasoning';

async function mountView(kind: string, model: string) {
  const base = createFakeHarnessClient();
  const execute = vi.fn(async () => ({
    kind: 'info',
    text: 'reasoning effort set to "high" — takes effect on the next message',
    metadata: { reasoningKnob: { openAIEffort: 'high' } },
  }));
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/sessions/:id?', component: SessionsView },
      { path: '/providers', component: defineComponent({ render: () => h('div') }) },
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
                get: async (id: string) => ({ id, name: 'r', createdAt: '', updatedAt: '' }),
                listMessages: async () => [],
                listMessagesActive: async () => ({ messages: [], sweptCount: 0 }),
              },
              llm: {
                ...base.llm,
                listProviders: async () => [
                  { id: 'p-1', name: 'P', tier: 'cloud', kind, model, models: [model] },
                ],
              },
              slash: { ...base.slash, execute, list: async () => [{ name: 'effort', description: 'Effort', comingSoon: false }] },
            } as never);
          },
        },
      ],
    },
    attachTo: document.body,
  });
  await flushPromises();
  return { w, execute };
}

describe('reasoningOffWithTools', () => {
  it('applies to gpt-6-luna on the openai kind only', () => {
    expect(reasoningOffWithTools('openai', 'gpt-6-luna')).toBe(true);
    expect(reasoningOffWithTools('openai', 'GPT-6-Luna-20260922')).toBe(true);
    expect(reasoningOffWithTools('openrouter', 'openai/gpt-6-luna')).toBe(false);
    expect(reasoningOffWithTools('openai', 'o3')).toBe(false);
  });
});

describe('SessionsView — reasoning off while tools are in use', () => {
  beforeEach(() => setConnectionState('ready'));

  it('shows the chip as off, with the reason, on direct-OpenAI gpt-6-luna', async () => {
    const { w } = await mountView('openai', 'gpt-6-luna');
    const button = w.find('[data-testid="reasoning-control-button"]');
    expect(button.exists()).toBe(true);
    expect(button.text()).toContain('reasoning: off with tools');
    expect(button.attributes('title')).toBe(REASONING_OFF_WITH_TOOLS_NOTE);
    await button.trigger('click');
    expect(w.find('[data-testid="reasoning-control-note"]').text()).toBe(REASONING_OFF_WITH_TOOLS_NOTE);
    w.unmount();
  });

  it('adds the reason to the /effort reply on that model', async () => {
    const { w } = await mountView('openai', 'gpt-6-luna');
    w.findComponent(ChatInput).vm.$emit('slashCommand', '/effort high');
    await flushPromises();
    expect(w.text()).toContain(REASONING_OFF_WITH_TOOLS_NOTE);
    // The chip still says off, not "effort: high".
    expect(w.find('[data-testid="reasoning-control-button"]').text()).toContain('off with tools');
    w.unmount();
  });

  it('leaves an o-series model as it was', async () => {
    const { w } = await mountView('openai', 'o3');
    w.findComponent(ChatInput).vm.$emit('slashCommand', '/effort high');
    await flushPromises();
    expect(w.text()).not.toContain(REASONING_OFF_WITH_TOOLS_NOTE);
    expect(w.find('[data-testid="reasoning-control-button"]').text()).toContain('effort: high');
    w.unmount();
  });
});
