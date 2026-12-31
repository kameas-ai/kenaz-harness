/**
 * BootstrapStep.spec.ts — WP07 (context-bootstrap-harness-integration),
 * HARNESSUI-016.
 *
 * The consent list is the connectors a run could actually read
 * (contextBootstrap.sources()), and nothing is ticked until the user
 * ticks it: "Silence, pre-ticked boxes or inactivity should not …
 * constitute consent" (GDPR Recital 32).
 */
import { describe, it, expect, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import BootstrapStep from '@/components/context/BootstrapStep.vue';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import { HarnessClientKey } from '@/lib/harnessClientContext';

async function setup(sources: Array<{ id: string; label: string }> | Error) {
  const client = createFakeHarnessClient();
  if (sources instanceof Error) {
    vi.spyOn(client.contextBootstrap, 'sources').mockRejectedValue(sources);
  } else {
    vi.spyOn(client.contextBootstrap, 'sources').mockResolvedValue(sources);
  }
  const runFn = vi.spyOn(client.onboarding, 'runBootstrap').mockResolvedValue('run-xyz');
  const wrapper = mount(BootstrapStep, {
    global: { provide: { [HarnessClientKey as symbol]: client } },
  });
  await flushPromises();
  return { wrapper, runFn };
}

const GMAIL = { id: 'gmail', label: 'Gmail' };
const SLACK = { id: 'slack', label: 'Slack' };

describe('BootstrapStep', () => {
  it('lists exactly the connected tools the backend reports, by label', async () => {
    const { wrapper } = await setup([GMAIL, SLACK]);
    expect(wrapper.find('[data-testid="bootstrap-src-gmail"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="bootstrap-src-slack"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="bootstrap-src-github"]').exists()).toBe(false);
    expect(wrapper.text()).toContain('Gmail');
  });

  it('starts with nothing ticked and Start disabled', async () => {
    const { wrapper } = await setup([GMAIL, SLACK]);
    for (const id of ['gmail', 'slack']) {
      expect((wrapper.find(`[data-testid="bootstrap-src-${id}"]`).element as HTMLInputElement).checked).toBe(false);
    }
    expect((wrapper.find('[data-testid="bootstrap-start"]').element as HTMLButtonElement).disabled).toBe(true);
  });

  it('Start runs over only the tools the user ticked and emits done', async () => {
    const { wrapper, runFn } = await setup([GMAIL, SLACK]);
    await wrapper.find('[data-testid="bootstrap-src-slack"]').setValue(true);
    await wrapper.find('[data-testid="bootstrap-start"]').trigger('click');
    await flushPromises();
    expect(runFn).toHaveBeenCalledWith(['slack']);
    expect(wrapper.emitted('done')?.[0]).toEqual(['run-xyz']);
  });

  it('with nothing connected, says so and offers no Start', async () => {
    const { wrapper } = await setup([]);
    expect(wrapper.find('[data-testid="bootstrap-sources-empty"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="bootstrap-start"]').exists()).toBe(false);
    expect(wrapper.find('input[type="checkbox"]').exists()).toBe(false);
  });

  it('a failed lookup shows the error, not invented tools', async () => {
    const { wrapper } = await setup(new Error('engine not wired'));
    expect(wrapper.find('[data-testid="bootstrap-sources-error"]').text()).toContain('engine not wired');
    expect(wrapper.find('input[type="checkbox"]').exists()).toBe(false);
  });
});
