/**
 * ModelCallTelemetryPanel (llm-call-telemetry-01LLMTEL01 WP02): reads the
 * three model-call settings, writes each change through
 * Settings_SetModelCallTelemetry, defaults sharing OFF and says plainly
 * that content is never sent.
 */
import { describe, it, expect, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import ModelCallTelemetryPanel from '@/views/settings/ModelCallTelemetryPanel.vue';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import { HarnessClientKey } from '@/lib/harnessClientContext';
import type { ModelCallTelemetrySettings } from '@/lib/types';

function setup(initial?: Partial<ModelCallTelemetrySettings>) {
  const base = createFakeHarnessClient();
  let stored: ModelCallTelemetrySettings = {
    statsPullEnabled: true,
    retentionDays: 0,
    effectiveRetentionDays: 30,
    shareWithFleet: false,
    ...initial,
  };
  const get = vi.fn(async () => ({ ...stored }));
  const set = vi.fn(async (mc: ModelCallTelemetrySettings) => {
    stored = { ...mc, effectiveRetentionDays: mc.retentionDays || 30 };
  });
  const client = {
    ...base,
    settings: { ...base.settings, getModelCallTelemetry: get, setModelCallTelemetry: set },
  };
  const w = mount(ModelCallTelemetryPanel, {
    global: { provide: { [HarnessClientKey as symbol]: client } },
  });
  return { w, get, set, client };
}

describe('ModelCallTelemetryPanel', () => {
  it('loads the defaults: stats pull on, sharing off, 30 days', async () => {
    const { w } = setup();
    await flushPromises();
    const pull = w.find('[data-testid="model-call-stats-pull"]').element as HTMLInputElement;
    const share = w.find('[data-testid="model-call-share-fleet"]').element as HTMLInputElement;
    expect(pull.checked).toBe(true);
    expect(share.checked).toBe(false);
    expect(w.text()).toContain('now 30');
    // B4a text, legal D82 (counsel review pending), text revision 1: verbatim; whitespace normalised.
    expect(w.find('[data-testid="model-call-share-explainer"]').text().replace(/\s+/g, ' ').trim()).toBe(
      "Off by default, and separate from the Fleet Telemetry level above. This setting applies to this device only. " +
        "When it is on and you are signed in, each model call you make from then on is sent to your organization's " +
        'Fleet account, attributed to you: model and provider IDs, token counts, latency, cost, finish reason, error ' +
        "class and a keyed hash of the session ID. Your organization's Fleet administrators can see these records. " +
        'Calls made before you turn it on are never sent. Prompts, responses, tool arguments and tool results are ' +
        "never sent. Turning it off stops sending; records already sent are kept under your organization's retention " +
        'settings. This setting does not control usage records your organization receives directly from an AI ' +
        'provider it has connected to Fleet, such as OpenRouter; Fleet lists any such connection under Settings. ' +
        'Details: kenaz.kameas.ai/telemetry',
    );
  });

  it('the disclosure link opens externally and does not toggle the opt-in', async () => {
    const { w, set, client } = setup();
    await flushPromises();
    const open = vi.spyOn(client, 'openExternalURL');
    await w.find('[data-testid="model-call-disclosure-link"]').trigger('click');
    await flushPromises();
    expect(open).toHaveBeenCalledWith('https://kenaz.kameas.ai/telemetry');
    expect((w.find('[data-testid="model-call-share-fleet"]').element as HTMLInputElement).checked).toBe(false);
    expect(set).not.toHaveBeenCalled();
  });

  it('writes the Fleet opt-in and the stats-pull toggle through the setter', async () => {
    const { w, set } = setup();
    await flushPromises();
    await w.find('[data-testid="model-call-share-fleet"]').setValue(true);
    await flushPromises();
    expect(set).toHaveBeenLastCalledWith(expect.objectContaining({ shareWithFleet: true, statsPullEnabled: true }));
    await w.find('[data-testid="model-call-stats-pull"]').setValue(false);
    await flushPromises();
    expect(set).toHaveBeenLastCalledWith(expect.objectContaining({ shareWithFleet: true, statsPullEnabled: false }));
  });

  it('writes retention days, blank meaning the default, and refuses junk', async () => {
    const { w, set } = setup();
    await flushPromises();
    const input = w.find('[data-testid="model-call-retention"]');
    await input.setValue('7');
    await input.trigger('change');
    await flushPromises();
    expect(set).toHaveBeenLastCalledWith(expect.objectContaining({ retentionDays: 7 }));
    expect(w.text()).toContain('now 7');
    const calls = set.mock.calls.length;
    await input.setValue('-4');
    await input.trigger('change');
    await flushPromises();
    expect(set.mock.calls.length).toBe(calls);
    expect(w.find('[data-testid="model-call-telemetry-error"]').exists()).toBe(true);
    await input.setValue('');
    await input.trigger('change');
    await flushPromises();
    expect(set).toHaveBeenLastCalledWith(expect.objectContaining({ retentionDays: 0 }));
  });
});

// Org control (owner rule 2026-12-08): the member switch is hidden and the
// org's setting and message are shown.
describe('ModelCallTelemetryPanel — org-controlled', () => {
  const MSG = 'Your organization manages telemetry for every member.';

  it('hides the member switch and shows the org message verbatim and the org state', async () => {
    const { w } = setup({ orgControlled: true, orgShares: true, orgMessage: MSG });
    await flushPromises();
    expect(w.find('[data-testid="model-call-share-fleet"]').exists()).toBe(false);
    expect(w.find('[data-testid="model-call-share-explainer"]').exists()).toBe(false);
    expect((w.find('[data-testid="model-call-share-org-message"]').element as HTMLElement).textContent).toBe(MSG);
    expect(w.find('[data-testid="model-call-share-org-state"]').text()).toContain('shares model-call telemetry');
    // Local-only settings stay editable.
    expect(w.find('[data-testid="model-call-stats-pull"]').exists()).toBe(true);
  });

  it('says so when the org does not share', async () => {
    const { w } = setup({ orgControlled: true, orgShares: false, orgMessage: MSG });
    await flushPromises();
    expect(w.find('[data-testid="model-call-share-org-state"]').text()).toContain('does not share');
  });

  it('without org control the member switch is unchanged', async () => {
    const { w } = setup();
    await flushPromises();
    expect(w.find('[data-testid="model-call-share-fleet"]').exists()).toBe(true);
    expect(w.find('[data-testid="model-call-share-org-controlled"]').exists()).toBe(false);
  });
});
