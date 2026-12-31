/**
 * ModelAccessibleSecretsPanel — HARNESSBE-003: the expose form binds a
 * secret to the hosts web_fetch may send it to, and the table shows the
 * binding ("Not bound" when there is none).
 */
import { describe, it, expect, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import ModelAccessibleSecretsPanel from '../ModelAccessibleSecretsPanel.vue';
import { HarnessClientKey } from '@/lib/harnessClientContext';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import type { ModelSecretExposeRequest, ModelSecretRow } from '@/lib/types';

function mountWith(rows: ModelSecretRow[], expose = vi.fn(async (_req: ModelSecretExposeRequest) => {})) {
  const client = createFakeHarnessClient();
  client.secrets.list = vi.fn(async () => rows);
  client.secrets.expose = expose;
  const wrapper = mount(ModelAccessibleSecretsPanel, {
    global: { provide: { [HarnessClientKey as symbol]: client } },
  });
  return { wrapper, expose };
}

describe('ModelAccessibleSecretsPanel allowed hosts', () => {
  it('sends the parsed allowed hosts with the expose request', async () => {
    const { wrapper, expose } = mountWith([]);
    await flushPromises();
    await wrapper.get('[data-testid="secrets-expose-btn"]').trigger('click');
    await wrapper.get('[data-testid="expose-locator-input"]').setValue('user:gh');
    await wrapper.get('[data-testid="expose-plaintext-input"]').setValue('ghp_x');
    await wrapper.get('[data-testid="expose-hosts-input"]').setValue(' api.github.com,  *.example.com ');
    await wrapper.get('[data-testid="expose-submit-btn"]').trigger('click');
    await flushPromises();

    expect(expose).toHaveBeenCalledTimes(1);
    expect(expose.mock.calls[0][0].allowedHosts).toEqual(['api.github.com', '*.example.com']);
  });

  it('shows each row\'s binding, and "Not bound" when there is none', async () => {
    const base = { description: '', kind: 'bearer', scope: 'session', exposedAt: '2026-12-04T00:00:00Z' };
    const { wrapper } = mountWith([
      { ...base, ref: '@secret:user:gh', locator: 'user:gh', allowedHosts: ['api.github.com'] },
      { ...base, ref: '@secret:user:old', locator: 'user:old', allowedHosts: null },
    ]);
    await flushPromises();
    expect(wrapper.get('[data-testid="secrets-hosts-user:gh"]').text()).toBe('api.github.com');
    expect(wrapper.get('[data-testid="secrets-hosts-user:old"]').text()).toBe('Not bound');
  });
});
