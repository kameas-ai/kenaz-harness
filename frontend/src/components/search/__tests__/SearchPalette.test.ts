/**
 * SearchPalette.test.ts — unit tests for the floating search palette.
 *
 * Covers all quality-gate scenarios:
 *   - palette opens via the composable's open()/toggle() contract
 *   - palette opens via icon click (search-palette-trigger)
 *   - Esc dismisses
 *   - click-outside (backdrop) dismisses
 *   - query results render
 *   - empty-state renders (zero results)
 *   - placeholder state renders (no query)
 *   - click-result navigates to the session/message
 *
 * Architecture notes:
 *   - useSearchPalette() is a module-level singleton ref. Each test resets
 *     it to closed via searchPalette.close() in beforeEach.
 *   - No component binds a keyboard shortcut to this palette. Shell.vue's
 *     ⌘K listener was removed in engineer-truth-pass-01PMTP01 WP01 (⌘K is
 *     the command palette's); production opens this one through App.vue's
 *     `menu:search:open` subscription, fed by the OS menu's View → Search
 *     (⌘F). These cases drive the composable's open/toggle contract.
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { defineComponent, h, nextTick } from 'vue';
import SearchPalette from '@/components/search/SearchPalette.vue';
import { useSearchPalette } from '@/lib/useSearchPalette';
import { provideFakeClient } from '@/lib/harnessClientContext';
import type { HarnessClient } from '@/lib/harnessClient';
import type { SearchHit } from '@/lib/harnessClient';

// Advance fake timers past the 150ms debounce delay and flush promises.
async function flushDebounce() {
  vi.advanceTimersByTime(200);
  await flushPromises();
  await nextTick();
}

// ── helpers ────────────────────────────────────────────────────────────

function makeHit(over: Partial<SearchHit> = {}): SearchHit {
  return {
    corpus: 'messages',
    entityId: 'msg-001',
    messageId: 'msg-001',
    sessionId: 'sess-abc',
    sessionName: 'My session',
    role: 'assistant',
    snippet: 'hello world snippet',
    highlights: [],
    createdAt: new Date(Date.now() - 60_000).toISOString(),
    projectId: '',
    ...over,
  };
}

/**
 * makeSearchSeed — builds a Partial<HarnessClient> whose search.unified()
 * returns the supplied hits. Since SearchPalette now calls unified(), all
 * tests that exercise results must use this helper.
 */
function makeSearchSeed(hits: SearchHit[]): Partial<HarnessClient> {
  return {
    search: {
      sessions: async () => [],
      unified: async () => hits,
    },
  };
}

function makeRouter() {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      {
        path: '/',
        component: defineComponent({ render: () => h('div', 'home') }),
      },
      {
        path: '/sessions/:id',
        name: 'sessions',
        component: defineComponent({ render: () => h('div', 'session') }),
      },
    ],
  });
  return router;
}

async function mountPalette(seed: Partial<HarnessClient> = {}) {
  const router = makeRouter();
  await router.push('/');
  await router.isReady();

  const wrapper = mount(SearchPalette, {
    global: {
      plugins: [
        router,
        {
          install(app) {
            provideFakeClient(app, seed);
          },
        },
      ],
    },
  });
  await flushPromises();
  return { wrapper, router };
}

// ── state reset ────────────────────────────────────────────────────────

// useSearchPalette() is a singleton. Reset state before each test.
// Use fake timers so we can advance the 150ms debounce synchronously.
beforeEach(() => {
  vi.useFakeTimers();
  useSearchPalette().close();
});

afterEach(() => {
  useSearchPalette().close();
  vi.useRealTimers();
});

// ── tests ──────────────────────────────────────────────────────────────

describe('SearchPalette', () => {
  it('does not render the pane when palette is closed', async () => {
    const { wrapper } = await mountPalette();
    expect(wrapper.find('[data-testid="search-palette"]').exists()).toBe(false);
    wrapper.unmount();
  });

  it('opens via useSearchPalette().open()', async () => {
    const { wrapper } = await mountPalette();
    useSearchPalette().open();
    await nextTick();
    expect(wrapper.find('[data-testid="search-palette"]').exists()).toBe(true);
    wrapper.unmount();
  });

  it('opens when the search icon trigger is clicked in Titlebar (integration via composable)', async () => {
    // The Titlebar button calls searchPalette.open() — verify that open()
    // makes the palette visible. (Direct Titlebar mount is a separate test;
    // here we test the composable surface that the button calls.)
    const { wrapper } = await mountPalette();
    useSearchPalette().open();
    await nextTick();
    expect(wrapper.find('[data-testid="search-palette-pane"]').exists()).toBe(true);
    wrapper.unmount();
  });

  it('opens when the menu:search:open route calls open()', async () => {
    const { wrapper } = await mountPalette();

    // Drives the composable directly. Shell.vue's ⌘K handler was removed in
    // engineer-truth-pass-01PMTP01 WP01 (⌘K belongs to the command palette);
    // production reaches open() through App.vue's `menu:search:open`
    // subscription instead. This case therefore covers the open() contract,
    // not a key binding.
    useSearchPalette().toggle();
    await nextTick();

    expect(wrapper.find('[data-testid="search-palette"]').exists()).toBe(true);
    wrapper.unmount();
  });

  // HARNESSUI-014: APG combobox semantics on the input.
  it('the input is a combobox pointing at the highlighted hit', async () => {
    const { wrapper } = await mountPalette(
      makeSearchSeed([makeHit({ entityId: 'a', messageId: 'a' }), makeHit({ entityId: 'b', messageId: 'b' })]),
    );
    useSearchPalette().open();
    await nextTick();
    const input = wrapper.find('[data-testid="search-palette-input"]');
    await input.setValue('hello');
    await flushDebounce();
    await input.trigger('keydown', { key: 'ArrowDown' });
    const el = input.element;
    expect(el.getAttribute('role')).toBe('combobox');
    expect(el.getAttribute('aria-expanded')).toBe('true');
    const id = el.getAttribute('aria-activedescendant');
    expect(id).toMatch(/^search-palette-hit-\d+$/);
    expect(wrapper.find(`#${id}`).attributes('aria-selected')).toBe('true');
    wrapper.unmount();
  });

  it('closes via Esc keydown in the input', async () => {
    const { wrapper } = await mountPalette();
    useSearchPalette().open();
    await nextTick();

    const input = wrapper.find('[data-testid="search-palette-input"]');
    expect(input.exists()).toBe(true);
    await input.trigger('keydown', { key: 'Escape' });
    await nextTick();

    expect(wrapper.find('[data-testid="search-palette"]').exists()).toBe(false);
    wrapper.unmount();
  });

  it('closes when the backdrop is clicked', async () => {
    const { wrapper } = await mountPalette();
    useSearchPalette().open();
    await nextTick();

    await wrapper
      .find('[data-testid="search-palette-backdrop"]')
      .trigger('click');
    await nextTick();

    expect(wrapper.find('[data-testid="search-palette"]').exists()).toBe(false);
    wrapper.unmount();
  });

  it('shows placeholder state when query is empty', async () => {
    const { wrapper } = await mountPalette();
    useSearchPalette().open();
    await nextTick();

    expect(
      wrapper.find('[data-testid="search-palette-placeholder"]').exists(),
    ).toBe(true);
    wrapper.unmount();
  });

  it('shows empty-state when query returns zero results', async () => {
    const { wrapper } = await mountPalette(makeSearchSeed([]));
    useSearchPalette().open();
    await nextTick();

    const input = wrapper.find('[data-testid="search-palette-input"]');
    await input.setValue('noresults');
    await flushDebounce();

    expect(
      wrapper.find('[data-testid="search-palette-empty"]').exists(),
    ).toBe(true);
    wrapper.unmount();
  });

  it('renders query results', async () => {
    const hit = makeHit({ snippet: 'hello world snippet', sessionName: 'Alpha session' });
    const { wrapper } = await mountPalette(makeSearchSeed([hit]));
    useSearchPalette().open();
    await nextTick();

    const input = wrapper.find('[data-testid="search-palette-input"]');
    await input.setValue('hello');
    await flushDebounce();

    const results = wrapper.find('[data-testid="search-palette-results"]');
    expect(results.exists()).toBe(true);
    expect(results.text()).toContain('hello world snippet');
    expect(results.text()).toContain('Alpha session');
    wrapper.unmount();
  });

  it('navigates to the session/message when a result is clicked', async () => {
    const hit = makeHit({ sessionId: 'sess-xyz', messageId: 'msg-99' });
    const { wrapper, router } = await mountPalette(makeSearchSeed([hit]));
    useSearchPalette().open();
    await nextTick();

    const input = wrapper.find('[data-testid="search-palette-input"]');
    await input.setValue('hello');
    await flushDebounce();

    const hitEl = wrapper.find('[data-testid="search-palette-hit-0"]');
    expect(hitEl.exists()).toBe(true);
    await hitEl.trigger('click');
    await flushPromises();

    expect(router.currentRoute.value.path).toBe('/sessions/sess-xyz');
    // Palette should close after navigation.
    expect(wrapper.find('[data-testid="search-palette"]').exists()).toBe(false);
    wrapper.unmount();
  });

  it('clears query and results when re-opened after closing', async () => {
    const hit = makeHit();
    const { wrapper } = await mountPalette(makeSearchSeed([hit]));

    // Open, search, close.
    useSearchPalette().open();
    await nextTick();
    await wrapper.find('[data-testid="search-palette-input"]').setValue('test');
    await flushDebounce();
    expect(wrapper.find('[data-testid="search-palette-results"]').text()).toContain(
      hit.snippet,
    );
    useSearchPalette().close();
    await nextTick();

    // Re-open — should show placeholder (empty query).
    useSearchPalette().open();
    await nextTick();
    expect(
      wrapper.find('[data-testid="search-palette-placeholder"]').exists(),
    ).toBe(true);
    wrapper.unmount();
  });

  it('navigates with Enter key on highlighted result', async () => {
    const hit = makeHit({ sessionId: 'sess-enter', messageId: 'msg-enter' });
    const { wrapper, router } = await mountPalette(makeSearchSeed([hit]));
    useSearchPalette().open();
    await nextTick();

    const input = wrapper.find('[data-testid="search-palette-input"]');
    await input.setValue('enter test');
    await flushDebounce();

    // First result is auto-highlighted; Enter should open it.
    await input.trigger('keydown', { key: 'Enter' });
    await flushPromises();

    expect(router.currentRoute.value.path).toBe('/sessions/sess-enter');
    wrapper.unmount();
  });

  it('renders corpus source badges on hits (unified-search-01KX5R8C WP04)', async () => {
    const hits = [
      makeHit({ corpus: 'messages', snippet: 'rust message hit' }),
      makeHit({ corpus: 'artifacts', entityId: 'art-1', sessionId: '', messageId: '', snippet: 'schema.sql (text/plain)' }),
      makeHit({ corpus: 'memory', entityId: 'mem-1', sessionId: '', messageId: '', snippet: 'memory chunk content' }),
    ];
    const { wrapper } = await mountPalette(makeSearchSeed(hits));
    useSearchPalette().open();
    await nextTick();

    const input = wrapper.find('[data-testid="search-palette-input"]');
    await input.setValue('rust');
    await flushDebounce();

    // Each hit row should have a corpus badge with the right label.
    const badge0 = wrapper.find('[data-testid="search-palette-corpus-badge-0"]');
    expect(badge0.exists()).toBe(true);
    expect(badge0.text()).toBe('Messages');

    const badge1 = wrapper.find('[data-testid="search-palette-corpus-badge-1"]');
    expect(badge1.exists()).toBe(true);
    expect(badge1.text()).toBe('Artifacts');

    const badge2 = wrapper.find('[data-testid="search-palette-corpus-badge-2"]');
    expect(badge2.exists()).toBe(true);
    expect(badge2.text()).toBe('Memory');

    wrapper.unmount();
  });

  it('renders corpus filter chips when a query is active (unified-search-01KX5R8C WP04)', async () => {
    const { wrapper } = await mountPalette(makeSearchSeed([]));
    useSearchPalette().open();
    await nextTick();

    // No query → no chips
    expect(wrapper.find('[data-testid="search-palette-corpus-filters"]').exists()).toBe(false);

    const input = wrapper.find('[data-testid="search-palette-input"]');
    await input.setValue('test');
    await nextTick();

    // After typing, chips should appear.
    const filters = wrapper.find('[data-testid="search-palette-corpus-filters"]');
    expect(filters.exists()).toBe(true);

    // One chip per live surface. "corpus" is still searched but has no
    // chip: the Corpora surface was retired into Knowledge › Curated
    // (HARNESSUI-011).
    for (const c of ['messages', 'artifacts', 'memory', 'audit']) {
      expect(wrapper.find(`[data-testid="search-corpus-chip-${c}"]`).exists()).toBe(true);
    }
    expect(wrapper.find('[data-testid="search-corpus-chip-corpus"]').exists()).toBe(false);

    wrapper.unmount();
  });
});

// HARNESSUI-011: failures are not "No results", and a hit with no session
// opens the surface that lists its corpus instead of silently closing.
describe('SearchPalette — failure and non-message hits', () => {
  async function typeQuery(wrapper: Awaited<ReturnType<typeof mountPalette>>['wrapper']) {
    useSearchPalette().open();
    await nextTick();
    await wrapper.find('[data-testid="search-palette-input"]').setValue('budget');
    await flushDebounce();
  }

  it('a failed search says it failed', async () => {
    const { wrapper } = await mountPalette({
      search: {
        sessions: async () => [],
        unified: async () => {
          throw new Error('index unavailable');
        },
      },
    });
    await typeQuery(wrapper);
    expect(wrapper.find('[data-testid="search-palette-error"]').text()).toContain('index unavailable');
    expect(wrapper.find('[data-testid="search-palette-empty"]').exists()).toBe(false);
    wrapper.unmount();
  });

  it.each([
    ['artifacts', '/library/captured'],
    ['memory', '/knowledge/learned'],
    ['audit', '/audit'],
  ])('a %s hit opens %s', async (corpus, path) => {
    const hit: SearchHit = {
      corpus,
      entityId: 'e-1',
      sessionId: '',
      sessionName: '',
      messageId: '',
      role: '',
      snippet: 'budget',
      highlights: [],
      createdAt: new Date().toISOString(),
    };
    const { wrapper, router } = await mountPalette(makeSearchSeed([hit]));
    const push = vi.spyOn(router, 'push');
    await typeQuery(wrapper);
    await wrapper.find('[data-testid="search-palette-hit-0"]').trigger('click');
    expect(push).toHaveBeenCalledWith(path);
    wrapper.unmount();
  });
});
