/**
 * MemorySyncPanel — memory-sync-01MEMSY01 WP08 (contract H9).
 */
import { describe, it, expect, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import MemorySyncPanel from '@/views/settings/MemorySyncPanel.vue';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import { HarnessClientKey } from '@/lib/harnessClientContext';
import type { MemorySyncStatus } from '@/lib/types';

function status(over: Partial<MemorySyncStatus> = {}): MemorySyncStatus {
  return {
    wired: true,
    entitled: true,
    enabled: false,
    scopes: ['global', 'long_term'],
    consentVersion: '',
    optedInAt: '',
    currentConsentVersion: '2026-11-14',
    liveRecords: 0,
    liveBytes: 0,
    maxRecords: 20000,
    maxBytes: 52428800,
    blockedCount: 0,
    pendingCount: 0,
    olderNotes: 0,
    unresolvedNotes: 0,
    lane: { status: 'unknown', consecutiveFailures: 0 },
    ...over,
  };
}

function mountWith(initial: MemorySyncStatus) {
  const memorySyncStatus = vi.fn(async () => initial);
  const memorySyncEnable = vi.fn(async (scopes: string[]) =>
    status({ enabled: true, scopes, liveRecords: 3 }),
  );
  const memorySyncDisable = vi.fn(async () => status({ enabled: false }));
  const memorySyncDismissNotice = vi.fn(async (notice: string) =>
    status({ inheritedErase: notice !== 'inherited_erase' }),
  );
  const memorySyncContinueOlderNotes = vi.fn(async () => status({ enabled: true, olderNotes: 0 }));
  const client = createFakeHarnessClient({
    fleet: { memorySyncStatus, memorySyncEnable, memorySyncDisable, memorySyncContinueOlderNotes, memorySyncDismissNotice } as any,
  });
  const wrapper = mount(MemorySyncPanel, {
    global: { provide: { [HarnessClientKey as symbol]: client } },
  });
  return { wrapper, memorySyncStatus, memorySyncEnable, memorySyncDisable, memorySyncContinueOlderNotes, memorySyncDismissNotice };
}

describe('MemorySyncPanel', () => {
  it('is hidden without the memory_sync capability (AC-7)', async () => {
    const { wrapper } = mountWith(status({ entitled: false }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-panel"]').exists()).toBe(false);
  });

  it('is hidden when the install has no memory store', async () => {
    const { wrapper } = mountWith(status({ wired: false }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-panel"]').exists()).toBe(false);
  });

  it('is off by default and enabling requires consent; sends scopes + consent version', async () => {
    const { wrapper, memorySyncEnable } = mountWith(status());
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-disclosure"]').exists()).toBe(true);
    const btn = wrapper.find('[data-testid="memory-sync-enable"]');
    expect(btn.attributes('disabled')).toBeDefined();
    // Only long_term and global are offered.
    expect(wrapper.find('[data-testid="memory-sync-scope-long_term"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="memory-sync-scope-global"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="memory-sync-scope-project"]').exists()).toBe(false);
    await wrapper.find('[data-testid="memory-sync-scope-global"]').setValue(false);
    await wrapper.find('[data-testid="memory-sync-consent"]').setValue(true);
    await wrapper.find('[data-testid="memory-sync-enable"]').trigger('click');
    await flushPromises();
    expect(memorySyncEnable).toHaveBeenCalledWith(['long_term'], '2026-11-14');
    expect(wrapper.find('[data-testid="memory-sync-on"]').exists()).toBe(true);
  });

  it('discloses accurately who can read synced notes, in order', async () => {
    const { wrapper } = mountWith(status());
    await flushPromises();
    const d = wrapper.find('[data-testid="memory-sync-disclosure"]');
    const items = d.findAll('li').map((li) => li.text().replace(/\s+/g, ' ').trim());
    const expected = [
      'Only you can view your synced notes in Fleet today. Kameas staff have no view of note content in the product.',
      "They're stored on Kameas servers in a form Kameas can read. They're encrypted in transit and at rest, but not end-to-end, and our systems read them to keep your devices in sync.",
      "Your organization's admins and team leads can't read them unless your organization turns that on and you first acknowledge a notice. Only notes synced after that point would be readable, and you'd be able to see who read them.",
      'If your organization enables the Kameas connector and you opt in, apps you connect to it can read and update these notes.',
      'If you leave or are removed from your organization, your synced notes are deleted from Fleet.',
    ];
    expect(items.slice(0, expected.length)).toEqual(expected);
    // The other bullets are unchanged and follow.
    expect(items.slice(expected.length)).toHaveLength(3);
    expect(items[expected.length]).toBe('Session memory never leaves this device. Project memory does not sync yet.');
    expect(items[expected.length + 1]).toContain('Memory text, titles, pins and file paths are sent');
    expect(items[expected.length + 2]).toContain("Turning this off keeps Fleet's copy.");
    // The old, inaccurate claim is gone.
    expect(d.text()).not.toContain('Private to you');
    expect(d.text()).not.toContain('no admin, teammate or Kenaz staff view exists');
  });

  it('shows usage, the sync_blocked count and lane health when on', async () => {
    const { wrapper } = mountWith(
      status({
        enabled: true,
        liveRecords: 12,
        blockedCount: 2,
        lane: { status: 'degraded', reason: 'clock_in_future', consecutiveFailures: 1 },
      }),
    );
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-usage"]').text()).toContain('12 of 20000');
    expect(wrapper.find('[data-testid="memory-sync-blocked"]').text()).toContain('2 memories stay');
    expect(wrapper.find('[data-testid="memory-sync-lane"]').text()).toContain('clock');
  });

  it('disable keeps Fleet data by default', async () => {
    const { wrapper, memorySyncDisable } = mountWith(status({ enabled: true }));
    await flushPromises();
    await wrapper.find('[data-testid="memory-sync-disable"]').trigger('click');
    await wrapper.find('[data-testid="memory-sync-disable-confirm-button"]').trigger('click');
    await flushPromises();
    expect(memorySyncDisable).toHaveBeenCalledWith(false, '');
  });

  it('delete-from-Fleet requires typing forget-all', async () => {
    const { wrapper, memorySyncDisable } = mountWith(status({ enabled: true }));
    await flushPromises();
    await wrapper.find('[data-testid="memory-sync-disable"]').trigger('click');
    await wrapper.find('[data-testid="memory-sync-delete-fleet"]').setValue(true);
    const confirm = wrapper.find('[data-testid="memory-sync-disable-confirm-button"]');
    expect(confirm.attributes('disabled')).toBeDefined();
    await wrapper.find('[data-testid="memory-sync-confirm-text"]').setValue('forget all');
    expect(confirm.attributes('disabled')).toBeDefined();
    await wrapper.find('[data-testid="memory-sync-confirm-text"]').setValue('forget-all');
    expect(confirm.attributes('disabled')).toBeUndefined();
    await confirm.trigger('click');
    await flushPromises();
    expect(memorySyncDisable).toHaveBeenCalledWith(true, 'forget-all');
  });

  // Legal D164: the exact line, shown before older notes first upload.
  it('shows the one-time line about older notes and continues on request', async () => {
    const { wrapper, memorySyncContinueOlderNotes } = mountWith(
      status({ enabled: true, olderNotes: 3, olderNotesAccount: 'a@example.test' }),
    );
    await flushPromises();
    const box = wrapper.find('[data-testid="memory-sync-older-notes"]');
    expect(box.text()).toContain(
      "3 older notes on this device will sync to a@example.test. If they aren't yours, turn off memory sync before continuing.",
    );
    await wrapper.find('[data-testid="memory-sync-older-notes-continue"]').trigger('click');
    await flushPromises();
    expect(memorySyncContinueOlderNotes).toHaveBeenCalledOnce();
    expect(wrapper.find('[data-testid="memory-sync-older-notes"]').exists()).toBe(false);
  });

  it('hides the line when no older notes are waiting', async () => {
    const { wrapper } = mountWith(status({ enabled: true }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-older-notes"]').exists()).toBe(false);
  });

  // Legal ruling on the D164 guard: shown whether sync is on or off.
  it.each([true, false])('says signed-out notes stay on this device (enabled=%s)', async (enabled) => {
    const { wrapper } = mountWith(status({ enabled }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-signed-out-note"]').text()).toBe(
      "Notes you make while signed out stay on this device and don't sync.",
    );
  });

  // Legal: requests an earlier version left unfinished are never dropped silently.
  it('offers an inherited erase and runs it only after the typed confirmation', async () => {
    const { wrapper, memorySyncDisable } = mountWith(status({ inheritedErase: true }));
    await flushPromises();
    const box = wrapper.find('[data-testid="memory-sync-inherited-erase"]');
    expect(box.text().replace(/\s+/g, ' ')).toContain(
      "An earlier request to erase your notes didn't finish. If you still want that, run it again. It erases your notes from Kameas Fleet and this device.",
    );
    expect(wrapper.find('[data-testid="memory-sync-erase-warning"]').exists()).toBe(false);
    const run = wrapper.find('[data-testid="memory-sync-erase-run"]');
    expect(run.attributes('disabled')).toBeDefined();
    await wrapper.find('[data-testid="memory-sync-erase-confirm-text"]').setValue('forget-all');
    await run.trigger('click');
    await flushPromises();
    expect(memorySyncDisable).toHaveBeenCalledWith(true, 'forget-all');
    expect(wrapper.find('[data-testid="memory-sync-inherited-erase"]').exists()).toBe(false);
  });

  it('warns that the inherited erase stops sync when sync is on', async () => {
    const { wrapper } = mountWith(status({ enabled: true, inheritedErase: true }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-erase-warning"]').text()).toBe(
      'Turning this off stops syncing on all your devices.',
    );
  });

  it('keeps each notice until it is dismissed', async () => {
    const { wrapper, memorySyncDismissNotice } = mountWith(
      status({ inheritedErase: true, inheritedOptOut: true }),
    );
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-inherited-opt-out"]').text()).toContain(
      "Memory sync was turned off by an earlier request that hadn't finished. You can turn it back on here.",
    );
    await wrapper.find('[data-testid="memory-sync-inherited-opt-out-dismiss"]').trigger('click');
    await flushPromises();
    expect(memorySyncDismissNotice).toHaveBeenCalledWith('inherited_opt_out');
    await wrapper.find('[data-testid="memory-sync-inherited-erase-dismiss"]').trigger('click');
    await flushPromises();
    expect(memorySyncDismissNotice).toHaveBeenCalledWith('inherited_erase');
  });

  it('shows notes kept on this device', async () => {
    const { wrapper } = mountWith(status({ unresolvedNotes: 2 }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-unresolved"]').text()).toBe('2 notes stay on this device only.');
  });

  it('says when notes are erased from Fleet but not yet this device', async () => {
    const { wrapper } = mountWith(status({ localErasePending: true }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-local-erase-pending"]').text()).toBe(
      'Your notes were erased from Kameas Fleet but not yet from this device. It will keep trying.',
    );
  });
});

describe('MemorySyncPanel — corrected disclosure re-acknowledgement', () => {
  const NOTICE = '[data-testid="memory-sync-disclosure-update"]';
  const ACK = '[data-testid="memory-sync-disclosure-update-ack"]';
  const IDS = ['view', 'storage', 'org', 'connector', 'leave'];

  it('shows once when sync is on and the account has not acknowledged it', async () => {
    const { wrapper } = mountWith(status({ enabled: true, disclosureAcked: false }));
    await flushPromises();
    const notice = wrapper.find(NOTICE);
    expect(notice.exists()).toBe(true);
    expect(notice.find('h3').text()).toBe('What changed about memory sync');
    expect(notice.text()).toContain('You can turn sync off at any time below.');
    for (const id of IDS) {
      expect(notice.find(`[data-testid="memory-sync-disclosure-update-${id}"]`).exists()).toBe(true);
    }
    // The sync controls stay available alongside it.
    expect(wrapper.find('[data-testid="memory-sync-disable"]').exists()).toBe(true);
  });

  it('renders the same five points as the off-state disclosure (one source)', async () => {
    const { MEMORY_SYNC_DISCLOSURE_POINTS } = await import('@/views/settings/memorySyncDisclosure');
    expect(MEMORY_SYNC_DISCLOSURE_POINTS.map((p) => p.id)).toEqual(IDS);
    const on = mountWith(status({ enabled: true, disclosureAcked: false }));
    const off = mountWith(status({ enabled: false }));
    await flushPromises();
    for (const p of MEMORY_SYNC_DISCLOSURE_POINTS) {
      expect(on.wrapper.find(`[data-testid="memory-sync-disclosure-update-${p.id}"]`).text()).toBe(p.text);
      expect(off.wrapper.find(`[data-testid="memory-sync-disclosure-${p.id}"]`).text()).toBe(p.text);
    }
    expect(off.wrapper.find('[data-testid="memory-sync-disclosure"]').text()).toContain(
      "They're stored on Kameas servers in a form Kameas can read.",
    );
  });

  it('has exactly one button, reading "I have read this"', async () => {
    const { wrapper } = mountWith(status({ enabled: true, disclosureAcked: false }));
    await flushPromises();
    const buttons = wrapper.find(NOTICE).findAll('button');
    expect(buttons).toHaveLength(1);
    expect(buttons[0].text()).toBe('I have read this');
    expect(wrapper.find(NOTICE).text()).not.toMatch(/I agree|Accept|Consent/);
  });

  it('records the ack and hides; sync state is untouched', async () => {
    const { wrapper, memorySyncDismissNotice, memorySyncEnable, memorySyncDisable } = mountWith(
      status({ enabled: true, disclosureAcked: false }),
    );
    memorySyncDismissNotice.mockImplementationOnce(async () =>
      status({ enabled: true, disclosureAcked: true }),
    );
    await flushPromises();
    await wrapper.find(ACK).trigger('click');
    await flushPromises();
    expect(memorySyncDismissNotice).toHaveBeenCalledWith('disclosure_update');
    expect(memorySyncEnable).not.toHaveBeenCalled();
    expect(memorySyncDisable).not.toHaveBeenCalled();
    expect(wrapper.find(NOTICE).exists()).toBe(false);
    expect(wrapper.find('[data-testid="memory-sync-on"]').exists()).toBe(true);
  });

  it('is hidden when sync is off', async () => {
    const { wrapper } = mountWith(status({ enabled: false, disclosureAcked: false }));
    await flushPromises();
    expect(wrapper.find(NOTICE).exists()).toBe(false);
  });

  it('is hidden when the account already acknowledged it', async () => {
    const { wrapper } = mountWith(status({ enabled: true, disclosureAcked: true }));
    await flushPromises();
    expect(wrapper.find(NOTICE).exists()).toBe(false);
  });
});

// Org control (owner rule 2026-12-08): the org sets memory sync.
describe('MemorySyncPanel — org-controlled', () => {
  it('hides the off switch and shows sync as on, set by the organization', async () => {
    const { wrapper } = mountWith(
      status({ enabled: true, orgControlled: true, enabledReason: 'org_policy', disclosureAcked: true }),
    );
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-org-controlled"]').text()).toBe(
      'Memory sync is on, set by your organization.',
    );
    expect(wrapper.find('[data-testid="memory-sync-disable"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="memory-sync-disable-confirm"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="memory-sync-on"]').exists()).toBe(true);
  });

  it('hides the turn-on flow while the org has sync off', async () => {
    const { wrapper } = mountWith(status({ enabled: false, orgControlled: true }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-off"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="memory-sync-enable"]').exists()).toBe(false);
    expect(wrapper.find('[data-testid="memory-sync-org-controlled"]').text()).toBe(
      'Memory sync is off, set by your organization.',
    );
  });

  it('says a pending erase is still finishing', async () => {
    const { wrapper } = mountWith(status({ enabled: false, orgControlled: true, forgetAllPending: true }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-org-erase-pending"]').exists()).toBe(true);
  });

  it('without orgControlled the off switch is unchanged', async () => {
    const { wrapper } = mountWith(status({ enabled: true, disclosureAcked: true }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-disable"]').exists()).toBe(true);
    expect(wrapper.find('[data-testid="memory-sync-org-controlled"]').exists()).toBe(false);
  });
});

describe('MemorySyncPanel — erase under org control', () => {
  it('offers an erase-only control that sends delete-from-Fleet with forget-all', async () => {
    const { wrapper, memorySyncDisable } = mountWith(
      status({ enabled: true, orgControlled: true, disclosureAcked: true }),
    );
    await flushPromises();
    const block = wrapper.find('[data-testid="memory-sync-org-erase"]');
    expect(block.exists()).toBe(true);
    expect(block.text()).toContain('Erase all my memory notes from Kameas Fleet');
    expect(block.text()).not.toMatch(/turn off/i);
    const btn = wrapper.find('[data-testid="memory-sync-org-erase-run"]');
    expect(btn.text()).toBe('Erase my notes');
    expect(btn.attributes('disabled')).toBeDefined();
    await wrapper.find('[data-testid="memory-sync-org-erase-confirm-text"]').setValue('forget-all');
    expect(btn.attributes('disabled')).toBeUndefined();
    await btn.trigger('click');
    await flushPromises();
    expect(memorySyncDisable).toHaveBeenCalledWith(true, 'forget-all');
  });

  it('is offered while the org has sync off too', async () => {
    const { wrapper } = mountWith(status({ enabled: false, orgControlled: true }));
    await flushPromises();
    expect(wrapper.find('[data-testid="memory-sync-org-erase"]').exists()).toBe(true);
  });

  it('is hidden while an erase is already pending, and without org control', async () => {
    const pending = mountWith(status({ enabled: false, orgControlled: true, forgetAllPending: true }));
    await flushPromises();
    expect(pending.wrapper.find('[data-testid="memory-sync-org-erase"]').exists()).toBe(false);
    const member = mountWith(status({ enabled: true, disclosureAcked: true }));
    await flushPromises();
    expect(member.wrapper.find('[data-testid="memory-sync-org-erase"]').exists()).toBe(false);
  });
});
