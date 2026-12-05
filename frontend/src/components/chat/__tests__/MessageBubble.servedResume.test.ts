/**
 * HARNESSUI-008 / HARNESSUI-010 — in the workbench (served) build:
 *   - the "Resume" button on a dropped reply is not offered, because
 *     Sessions_ResumeMessage is not served and the click did nothing;
 *     the footer says to send the request again instead;
 *   - "Save as artifact" is not offered (no Artifacts_* routes).
 * On desktop both stay.
 */
import { describe, it, expect, vi, afterEach } from 'vitest';
import { mount } from '@vue/test-utils';
import MessageBubble from '@/components/chat/MessageBubble.vue';
import { servedUnavailable } from '@/lib/servedCapabilities';

let served = false;
vi.mock('@/lib/useServedMode', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/useServedMode')>();
  return { ...actual, isServedMode: () => served };
});

afterEach(() => {
  served = false;
});

const partial = {
  role: 'assistant' as const,
  content: 'hello par',
  messageId: 'partial-1',
  streamingFailedAt: '2026-04-30T12:00:00Z',
  streamingFailureKind: 'transient',
  streamingRecoverable: true,
};

describe('MessageBubble — Resume in served mode', () => {
  it('desktop: offers Resume', () => {
    const w = mount(MessageBubble, { props: partial });
    expect(w.find('[data-testid="message-partial-resume-button"]').exists()).toBe(true);
  });

  it('served: no Resume button, and the footer says what to do', () => {
    served = true;
    const w = mount(MessageBubble, { props: partial });
    expect(w.find('[data-testid="message-partial-resume-button"]').exists()).toBe(false);
    expect(w.find('[data-testid="message-partial-output-footer"]').text()).toContain(
      'Send your request again',
    );
  });
});

describe('servedCapabilities — session.saveArtifact / session.resume', () => {
  it('both are available on desktop and unavailable in the workbench', () => {
    expect(servedUnavailable('session.saveArtifact')).toBeNull();
    expect(servedUnavailable('session.resume')).toBeNull();
    served = true;
    expect(servedUnavailable('session.saveArtifact')).toMatch(/not available in the workbench/);
    expect(servedUnavailable('session.resume')).toMatch(/not available in the workbench/);
  });
});
