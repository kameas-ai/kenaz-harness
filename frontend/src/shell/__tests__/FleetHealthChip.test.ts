/**
 * FleetHealthChip — fleet config-source chip (bundle-key-rotation WP01).
 *
 * Pins the "unknown-key" branch: FleetHealth.configSource === "unknown-key"
 * (fleet.ErrSigningKeyUnknown — the latest bundle was signed with a key this
 * build never pinned) renders "unknown key — update" in the warn style, with
 * the poller's error in the tooltip. Also pins the neighbouring states so the
 * new branch cannot swallow them.
 */
import { describe, it, expect, vi } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import FleetHealthChip from '@/shell/FleetHealthChip.vue';
import { provideFakeClient } from '@/lib/harnessClientContext';
import type { FleetHealthView, FleetSessionView } from '@/lib/types';
import { dispatchServedEvent } from '@/lib/useServedEvents';

async function mountChip(view: Partial<FleetHealthView>) {
  const full: FleetHealthView = {
    configDistributionEnabled: true,
    configSource: 'fleet',
    configLastError: '',
    signedIn: true,
    ...view,
  };
  const w = mount(FleetHealthChip, {
    global: {
      plugins: [
        {
          install(app) {
            provideFakeClient(app, {
              settings: { fleetHealth: vi.fn().mockResolvedValue(full) } as any,
            });
          },
        },
      ],
    },
  });
  await flushPromises();
  return w;
}

describe('FleetHealthChip', () => {
  it('renders "unknown key — update" in warn style for configSource unknown-key', async () => {
    const err =
      'bundle verification failed (hard-reject): fleet: bundle signed with an unknown key: key_id "630dcd2966c43366" matches none of the 1 key(s) pinned in this build';
    const w = await mountChip({ configSource: 'unknown-key', configLastError: err });
    const chip = w.find('[data-testid="fleet-health-chip"]');
    expect(chip.exists()).toBe(true);
    expect(chip.text()).toBe('fleet: unknown key — update');
    expect(chip.classes()).toContain('text-signal-warn');
    expect(chip.attributes('title')).toContain('bundle signed with an unknown key');
  });

  it('names the applied bundle and the fleet rules in force (fleet-policy push-down)', async () => {
    const w = await mountChip({
      configSource: 'fleet',
      lastAppliedId: 42,
      lastAppliedAt: '2026-10-31T12:00:00Z',
      fleetRulesActive: true,
      fleetCedarRules: ['r1'],
      mcpAllowlistActive: true,
    });
    const title = w.find('[data-testid="fleet-health-chip"]').attributes('title');
    expect(title).toContain('Bundle #42 applied at 2026-10-31T12:00:00Z.');
    expect(title).toContain('In force: 1 fleet Cedar rule, fleet MCP allow-list.');
  });

  it('says when a bundle is applied but no fleet rules are in force', async () => {
    const w = await mountChip({ lastAppliedId: 7, fleetRulesActive: false, fleetCedarRules: [] });
    expect(w.find('[data-testid="fleet-health-chip"]').attributes('title')).toContain(
      'No fleet rules in force.',
    );
  });

  it('keeps the healthy fleet state green', async () => {
    const w = await mountChip({ configSource: 'fleet' });
    const chip = w.find('[data-testid="fleet-health-chip"]');
    expect(chip.text()).toBe('fleet: fleet');
    expect(chip.classes()).toContain('text-signal-ok');
  });

  it('stays hidden when no signing key is pinned (no-key)', async () => {
    const w = await mountChip({ configDistributionEnabled: false, configSource: 'no-key' });
    expect(w.find('[data-testid="fleet-health-chip"]').exists()).toBe(false);
  });

  it('explains the default-deny state in its tooltip', async () => {
    const w = await mountChip({ configSource: 'default-deny' });
    const chip = w.find('[data-testid="fleet-health-chip"]');
    expect(chip.text()).toBe('fleet: default-deny');
    expect(chip.attributes('title')).toContain('no fleet config bundle is in force on this device');
  });
});

// Dev-realm workbench 2026-12-05 (Harness v0.108.6): the dev Fleet was powered
// off and the chip read plain "fleet: default-deny", the same as for a
// rejected bundle, no session or a poller that never started. The backend's
// configDenyReason now says which, and the chip shows it.
describe('FleetHealthChip default-deny reason', () => {
  it('says the fetch is failing, in warn style, with the error', async () => {
    const err = 'fetch config: Get "https://api.dev.fleet.kameas.ai/api/v1/configs": dial tcp: connection refused';
    const w = await mountChip({
      configSource: 'default-deny',
      configDenyReason: 'fetch-failed',
      configLastError: err,
    });
    const chip = w.find('[data-testid="fleet-health-chip"]');
    expect(chip.text()).toBe('fleet: default-deny — fetch failing');
    expect(chip.classes()).toContain('text-signal-warn');
    const title = chip.attributes('title')!;
    expect(title).toContain('fetch this device\'s config bundle from the fleet server failed');
    expect(title).toContain('fleet-gated features stay off');
    expect(title).toContain(`Last error: ${err}`);
    expect(title).not.toContain('config poller is not running');
  });

  it('says a bundle was rejected, in warn style', async () => {
    const w = await mountChip({
      configSource: 'default-deny',
      configDenyReason: 'bundle-rejected',
      configLastError: 'bundle verification failed (hard-reject): bad signature',
    });
    const chip = w.find('[data-testid="fleet-health-chip"]');
    expect(chip.text()).toBe('fleet: default-deny — bundle rejected');
    expect(chip.classes()).toContain('text-signal-warn');
    expect(chip.attributes('title')).toContain('a config bundle was rejected');
  });

  it('says when no fleet session was found, without a stale error', async () => {
    const w = await mountChip({
      configSource: 'default-deny',
      configDenyReason: 'signed-out',
      configLastError: 'fetch config: an earlier failure',
    });
    const chip = w.find('[data-testid="fleet-health-chip"]');
    expect(chip.text()).toBe('fleet: default-deny — not signed in');
    expect(chip.classes()).toContain('text-ink-muted');
    expect(chip.attributes('title')).toContain('there is no fleet session on this device');
    expect(chip.attributes('title')).not.toContain('Last error');
  });

  it('says a check is still running', async () => {
    const w = await mountChip({ configSource: 'default-deny-degraded', configDenyReason: 'checking' });
    const chip = w.find('[data-testid="fleet-health-chip"]');
    expect(chip.text()).toBe('fleet: default-deny — checking');
    expect(chip.attributes('title')).toContain('a config check is under way and has not finished');
    // One line in the footer: a long reason truncates instead of wrapping.
    expect(chip.classes()).toEqual(expect.arrayContaining(['truncate', 'min-w-0']));
  });

  it('says when the config poller is not running', async () => {
    const w = await mountChip({ configSource: 'default-deny-degraded', configDenyReason: 'poller-not-running' });
    const chip = w.find('[data-testid="fleet-health-chip"]');
    expect(chip.text()).toBe('fleet: default-deny — poller off');
    expect(chip.attributes('title')).toContain('config poller is not running');
  });

  it('keeps plain default-deny when polls ran cleanly with nothing applied', async () => {
    const w = await mountChip({ configSource: 'default-deny-degraded', configDenyReason: 'none-applied' });
    const chip = w.find('[data-testid="fleet-health-chip"]');
    expect(chip.text()).toBe('fleet: default-deny');
    expect(chip.attributes('title')).toContain('no fleet config bundle has been applied on this device');
  });

  it('ignores a deny reason when a bundle is in force', async () => {
    const w = await mountChip({ configSource: 'fleet', configDenyReason: 'fetch-failed' });
    expect(w.find('[data-testid="fleet-health-chip"]').text()).toBe('fleet: fleet');
  });
});

// Dogfood 2026-10-08 P2: the chip read fleetHealth once on mount and showed
// `default-deny` all session after a verified bundle apply.
describe('FleetHealthChip freshness', () => {
  function mountSequenced() {
    const views: FleetHealthView[] = [
      { configDistributionEnabled: true, configSource: 'default-deny', configLastError: '', signedIn: true },
      { configDistributionEnabled: true, configSource: 'fleet', configLastError: '', signedIn: true },
    ];
    let i = 0;
    const fleetHealth = vi.fn(async () => views[Math.min(i++, views.length - 1)]);
    const w = mount(FleetHealthChip, {
      global: {
        plugins: [
          {
            install(app) {
              provideFakeClient(app, { settings: { fleetHealth } as any });
            },
          },
        ],
      },
    });
    return { w, fleetHealth };
  }

  const snapshot = (n: number): FleetSessionView =>
    ({
      state: 'signed_in',
      autoRetry: true,
      tokensUsable: true,
      claims: { hasSubject: true, hasOrgClaim: true },
      capabilities: { tier: 'team', enabled: { [`cap${n}`]: true }, fetchedAt: '', source: 'fleet' },
      sync: {},
      updatedAt: String(n),
    }) as unknown as FleetSessionView;

  it('re-reads fleet health when a fleet:session-changed event arrives', async () => {
    const { w, fleetHealth } = mountSequenced();
    await flushPromises();
    expect(w.find('[data-testid="fleet-health-chip"]').text()).toBe('fleet: default-deny');
    const before = fleetHealth.mock.calls.length;

    dispatchServedEvent('fleet:session-changed', snapshot(1));
    await flushPromises();

    expect(fleetHealth.mock.calls.length).toBeGreaterThan(before);
    expect(w.find('[data-testid="fleet-health-chip"]').text()).toBe('fleet: fleet');
    w.unmount();
  });

  it('re-reads on the 60s interval, and stops on unmount', async () => {
    vi.useFakeTimers();
    try {
      const { w, fleetHealth } = mountSequenced();
      await flushPromises();
      const afterMount = fleetHealth.mock.calls.length;

      vi.advanceTimersByTime(60_000);
      await flushPromises();
      expect(fleetHealth.mock.calls.length).toBeGreaterThan(afterMount);

      w.unmount();
      const afterUnmount = fleetHealth.mock.calls.length;
      vi.advanceTimersByTime(180_000);
      await flushPromises();
      expect(fleetHealth.mock.calls.length).toBe(afterUnmount);
    } finally {
      vi.useRealTimers();
    }
  });

  it('describes a not-yet-revalidated cache without claiming the server is unreachable', async () => {
    const w = await mountChip({ configSource: 'cache' });
    const chip = w.find('[data-testid="fleet-health-chip"]');
    expect(chip.text()).toBe('fleet: cached');
    expect(chip.attributes('title')).toContain('has not confirmed it is current');
    expect(chip.attributes('title')).not.toContain('could not be reached');
  });
});
