/**
 * HARNESSUI-024: a Mermaid diagram re-renders in the new theme when the
 * app's theme class flips. The theme was a computed over an untracked
 * DOM class, so every re-render reused the first value.
 */
import { describe, it, expect, vi, afterEach } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';

const initialize = vi.fn();
vi.mock('mermaid', () => ({
  default: {
    initialize: (cfg: unknown) => initialize(cfg),
    render: async () => ({ svg: '<svg></svg>' }),
  },
}));

import MermaidDiagram from '@/components/rendering/MermaidDiagram.vue';

async function settle() {
  await new Promise((r) => setTimeout(r, 0));
  await vi.dynamicImportSettled();
  await flushPromises();
}

describe('MermaidDiagram theme', () => {
  afterEach(() => {
    document.documentElement.classList.remove('dark');
    initialize.mockClear();
  });

  it('re-renders with the current theme after the theme class changes', async () => {
    document.documentElement.classList.add('dark');
    const w = mount(MermaidDiagram, { props: { source: 'graph TD; A-->B' } });
    await settle();
    expect(initialize).toHaveBeenLastCalledWith(expect.objectContaining({ theme: 'dark' }));

    document.documentElement.classList.remove('dark');
    await settle();
    await settle();
    expect(initialize).toHaveBeenLastCalledWith(expect.objectContaining({ theme: 'default' }));
    w.unmount();
  });
});
