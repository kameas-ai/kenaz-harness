/**
 * TextPromptDialog — the in-app replacement for window.prompt used by
 * "Save as artifact" (HARNESSUI-010).
 */
import { describe, it, expect, afterEach } from 'vitest';
import { mount, flushPromises } from '@vue/test-utils';
import TextPromptDialog from '@/components/ui/TextPromptDialog.vue';

afterEach(() => {
  document.body.innerHTML = '';
});

function q<T extends Element = HTMLElement>(id: string): T {
  return document.querySelector(`[data-testid="${id}"]`) as T;
}

describe('TextPromptDialog', () => {
  it('prefills the suggestion and emits the edited value on Save', async () => {
    const w = mount(TextPromptDialog, {
      attachTo: document.body,
      props: { open: true, title: 'Save as artifact', label: 'Title', initialValue: 'suggested' },
    });
    await flushPromises();
    const input = q<HTMLInputElement>('text-prompt-input');
    expect(input.value).toBe('suggested');
    input.value = 'My title';
    input.dispatchEvent(new Event('input'));
    q<HTMLButtonElement>('text-prompt-confirm').click();
    await flushPromises();
    expect(w.emitted('confirm')?.[0]).toEqual(['My title']);
    w.unmount();
  });

  it('Cancel emits cancel and no value', async () => {
    const w = mount(TextPromptDialog, {
      attachTo: document.body,
      props: { open: true, title: 'Save as artifact', label: 'Title' },
    });
    await flushPromises();
    q<HTMLButtonElement>('text-prompt-cancel').click();
    await flushPromises();
    expect(w.emitted('cancel')).toBeTruthy();
    expect(w.emitted('confirm')).toBeFalsy();
    w.unmount();
  });
});
