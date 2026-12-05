/**
 * LIVE-HARNESS-001 (with HARNESSUI-022's accessible-name part): below the
 * two-col breakpoint (960px, e.g. a workbench iframe narrowed by the agent
 * feed) the rail is 56px wide. Text labels that stayed visible there were
 * clipped mid-word ("PROJE", "No sessio / yet"). They are now visible only
 * at two-col and up, and stay available to screen readers; icon-only
 * session and project buttons carry an accessible name.
 *
 * happy-dom does not apply media queries, so this pins the classes that
 * implement the rule.
 */
import { describe, it, expect } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import { createMemoryHistory, createRouter } from 'vue-router';
import { defineComponent, h, nextTick } from 'vue';
import LeftRail from '@/shell/LeftRail.vue';
import { provideFakeClient } from '@/lib/harnessClientContext';
import { createFakeHarnessClient } from '@/lib/harnessClient';
import type { Session } from '@/lib/types';

const Stub = defineComponent({ render: () => h('div') });

async function mountRail(sessions: Session[]) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/sessions/:id?', name: 'sessions', component: Stub },
      { path: '/:pathMatch(.*)*', component: Stub },
    ],
  });
  await router.push('/sessions');
  await router.isReady();
  const base = createFakeHarnessClient();
  const w = mount(LeftRail, {
    global: {
      plugins: [
        router,
        {
          install(app) {
            provideFakeClient(app, { sessions: { ...base.sessions, list: async () => sessions } });
          },
        },
      ],
    },
  });
  await flushPromises();
  await nextTick();
  return w;
}

function narrowHidden(el: Element | null): boolean {
  return !!el && el.classList.contains('sr-only') && el.classList.contains('two-col:not-sr-only');
}

describe('LeftRail at the collapsed (56px) width', () => {
  it('"Projects" and the empty state are screen-reader-only below two-col', async () => {
    const w = await mountRail([]);
    const projects = w.find('[data-testid="projects-label"] span');
    expect(projects.text()).toBe('Projects');
    expect(narrowHidden(projects.element)).toBe(true);
    const empty = w.find('[data-testid="rail-empty"] span');
    expect(empty.text()).toBe('No sessions yet');
    expect(narrowHidden(empty.element)).toBe(true);
  });

  it('session rows name themselves even when the row is too narrow to read', async () => {
    const w = await mountRail([
      { id: 's1', name: 'Quarterly plan', createdAt: '', updatedAt: '' },
      { id: 's2', name: '', createdAt: '', updatedAt: '' },
    ]);
    const named = w.find('[data-testid="open-session-s1"]');
    expect(named.attributes('aria-label') ?? named.text()).toContain('Quarterly plan');
    expect(named.attributes('title')).toBe('Quarterly plan');
    expect(w.find('[data-testid="open-session-s2"]').attributes('title')).toBe('Untitled session');
  });
});
