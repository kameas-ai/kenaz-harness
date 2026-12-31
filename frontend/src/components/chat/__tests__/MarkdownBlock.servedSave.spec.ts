/**
 * HARNESSUI-010 (review follow-up): the code-block "save" button in chat
 * calls Sessions_SaveAsArtifact, which the workbench build does not
 * serve, and its failure is swallowed. It must not be offered there.
 */
import { describe, it, expect, vi, afterEach } from 'vitest';
import { mount, enableAutoUnmount } from '@vue/test-utils';
import ChatMarkdownBlock from '@/components/chat/MarkdownBlock.vue';
import { HarnessClientKey } from '@/lib/harnessClientContext';

let served = false;
vi.mock('@/lib/useServedMode', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/useServedMode')>();
  return { ...actual, isServedMode: () => served };
});

enableAutoUnmount(afterEach);
afterEach(() => {
  served = false;
});

const SRC = 'Here:\n\n```bash\necho hi\n```\n';

function mountBlock() {
  const client = { openExternalURL: vi.fn(), sessions: { saveAsArtifact: vi.fn() } };
  return mount(ChatMarkdownBlock, {
    props: { source: SRC, sessionId: 's1', messageId: 'm1' },
    global: { provide: { [HarnessClientKey as symbol]: client } },
  });
}

describe('chat MarkdownBlock code-block save', () => {
  it('desktop: offers save', () => {
    const w = mountBlock();
    expect(w.find('[data-testid="code-block-copy-0"]').exists()).toBe(true);
    expect(w.find('[data-testid="code-block-save-0"]').exists()).toBe(true);
  });

  it('served: copy only, no save that would fail', () => {
    served = true;
    const w = mountBlock();
    expect(w.find('[data-testid="code-block-copy-0"]').exists()).toBe(true);
    expect(w.find('[data-testid="code-block-save-0"]').exists()).toBe(false);
  });
});
