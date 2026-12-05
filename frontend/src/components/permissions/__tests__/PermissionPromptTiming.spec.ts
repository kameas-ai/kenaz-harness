/**
 * Permission prompts: visible deadline, "I need more time", session
 * attribution, and no silent overflow deny.
 *
 * HARNESSUI-006 — WCAG 2.2 SC 2.2.1 Timing Adjustable: the user is warned
 * before time expires and can extend it with a simple action.
 * HARNESSUI-005 / 023 — a prompt names the session that raised it.
 * HARNESSUI-007 — a request turned away for queue overflow is announced.
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { mount, flushPromises, type VueWrapper } from '@vue/test-utils';
import BasePermissionModal from '@/components/permissions/BasePermissionModal.vue';
import BashPermissionModal from '@/components/permissions/BashPermissionModal.vue';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import { HarnessClientKey } from '@/lib/harnessClientContext';
import { useToastQueue, _resetToastQueue as clearToasts } from '@/composables/useToastQueue';
import type { PermissionRequest } from '@/lib/types';

const NOW = Date.parse('2026-12-04T12:00:00Z');

// Unmount before the DOM is wiped: the modal teleports, and a pending
// re-render against a cleared body throws.
const mounted: VueWrapper[] = [];
function track<T extends VueWrapper>(w: T): T {
  mounted.push(w);
  return w;
}
function unmountAll() {
  while (mounted.length) mounted.pop()!.unmount();
}

function req(overrides: Partial<PermissionRequest> = {}): PermissionRequest {
  return {
    request_id: 'r-1',
    session_id: 'sess-bg',
    family: 'bash',
    resource_display: 'make test',
    issued_at: new Date(NOW).toISOString(),
    deadline_at: new Date(NOW + 5 * 60 * 1000).toISOString(),
    ...overrides,
  };
}

function q(id: string): HTMLElement | null {
  return document.querySelector(`[data-testid="${id}"]`);
}

describe('BasePermissionModal — deadline and attribution', () => {
  let client: ReturnType<typeof createFakeHarnessClient>;

  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'setInterval', 'clearTimeout', 'clearInterval', 'Date'] });
    vi.setSystemTime(NOW);
    document.body.innerHTML = '';
    client = createFakeHarnessClient();
    vi.spyOn(client.sessions, 'list').mockResolvedValue([
      { id: 'sess-bg', name: 'Nightly report' } as never,
    ]);
  });
  afterEach(() => {
    unmountAll();
    vi.useRealTimers();
    document.body.innerHTML = '';
  });

  function mountBase(request: PermissionRequest, activeSessionId = 'sess-front') {
    return track(mount(BasePermissionModal, {
      attachTo: document.body,
      props: { familyLabel: 'Bash command', request, activeSessionId },
      global: { provide: { [HarnessClientKey as symbol]: client } },
    }));
  }

  it('shows the time left, counted to the server deadline', async () => {
    mountBase(req({ deadline_at: new Date(NOW + 4 * 60 * 1000 + 12 * 1000).toISOString() }));
    await flushPromises();
    expect(q('perm-modal-countdown')!.textContent).toContain('4:12');
    vi.advanceTimersByTime(2000);
    await flushPromises();
    expect(q('perm-modal-countdown')!.textContent).toContain('4:10');
  });

  it('warns assertively in the last minute, not before', async () => {
    mountBase(req());
    await flushPromises();
    expect(q('perm-modal-expiry-warning')).toBeNull();
    vi.advanceTimersByTime(4 * 60 * 1000 + 1000);
    await flushPromises();
    const warn = q('perm-modal-expiry-warning')!;
    expect(warn.getAttribute('aria-live')).toBe('assertive');
    expect(warn.textContent).toContain('I need more time');
  });

  it('"I need more time" pushes the deadline back and the prompt is not denied at the old one', async () => {
    const resolve = vi.spyOn(client.permissions, 'resolve');
    const extend = vi
      .spyOn(client.permissions, 'extend')
      .mockImplementation(async () => new Date(Date.now() + 5 * 60 * 1000).toISOString());
    mountBase(req());
    await flushPromises();

    vi.advanceTimersByTime(4 * 60 * 1000 + 30 * 1000); // 0:30 left
    await flushPromises();
    q('perm-modal-extend')!.click();
    await flushPromises();
    expect(extend).toHaveBeenCalledWith('r-1');
    expect(q('perm-modal-countdown')!.textContent).toContain('5:00');

    vi.advanceTimersByTime(60 * 1000); // past the ORIGINAL deadline
    await flushPromises();
    expect(resolve).not.toHaveBeenCalled();
    expect(q('perm-modal-expiry-warning')).toBeNull();
  });

  it('still denies at the deadline when nobody answers', async () => {
    const resolve = vi.spyOn(client.permissions, 'resolve');
    mountBase(req());
    await flushPromises();
    vi.advanceTimersByTime(5 * 60 * 1000 + 10);
    await flushPromises();
    expect(resolve).toHaveBeenCalledWith('r-1', 'deny');
  });

  it('names the asking session and marks it when it is not the one on screen', async () => {
    mountBase(req());
    await flushPromises();
    expect(q('perm-modal-session')!.textContent).toContain('Nightly report');
    expect(q('perm-modal-foreign')).not.toBeNull();
  });

  it('does not mark the session on screen as foreign', async () => {
    mountBase(req(), 'sess-bg');
    await flushPromises();
    expect(q('perm-modal-foreign')).toBeNull();
  });
});

describe('BashPermissionModal — overflow is never silent', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    clearToasts();
  });
  afterEach(() => {
    unmountAll();
    document.body.innerHTML = '';
    clearToasts();
  });

  it('denies a sixth queued request and says so, naming the resource', async () => {
    const client = createFakeHarnessClient();
    const resolve = vi.spyOn(client.permissions, 'resolve').mockResolvedValue(undefined);
    const five = Array.from({ length: 5 }, (_, i) =>
      req({ request_id: `r-${i}`, resource_display: `cmd-${i}` }),
    );
    const sixth = req({ request_id: 'r-6', resource_display: 'curl example.org' });
    vi.spyOn(client.permissions, 'listPending').mockResolvedValue([...five, sixth]);
    track(mount(BashPermissionModal, {
      global: { provide: { [HarnessClientKey as symbol]: client } },
    }));
    await flushPromises();
    await flushPromises();

    expect(resolve).toHaveBeenCalledWith('r-6', 'deny');
    const messages = useToastQueue().toasts.map((t) => t.message);
    expect(messages.some((m) => m.includes('denied') && m.includes('curl example.org'))).toBe(true);
  });
});
