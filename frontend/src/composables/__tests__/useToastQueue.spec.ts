/**
 * useToastQueue.spec.ts — covers WP01 toast queue: push, dismiss,
 * auto-dismiss timer, undo callback flow.
 */
import { describe, it, expect, beforeEach, vi } from 'vitest';
import {
  push,
  dismiss,
  invokeUndo,
  useToastQueue,
  pause,
  resume,
  _resetToastQueue,
} from '@/composables/useToastQueue';
import { mount } from '@vue/test-utils';
import ToastRoot from '@/components/ui/ToastRoot.vue';

describe('useToastQueue', () => {
  beforeEach(() => {
    _resetToastQueue();
    vi.useFakeTimers();
  });

  it('push appends a toast and returns its id', () => {
    const id = push('hello');
    expect(id).toBeGreaterThan(0);
    const { toasts } = useToastQueue();
    expect(toasts.length).toBe(1);
    expect(toasts[0].message).toBe('hello');
  });

  it('auto-dismisses after durationMs', () => {
    push('vanish', { durationMs: 5000 });
    const { toasts } = useToastQueue();
    expect(toasts.length).toBe(1);
    vi.advanceTimersByTime(5001);
    expect(toasts.length).toBe(0);
  });

  it('manual dismiss removes immediately', () => {
    const id = push('x', { durationMs: 60000 });
    const { toasts } = useToastQueue();
    expect(toasts.length).toBe(1);
    dismiss(id);
    expect(toasts.length).toBe(0);
  });

  it('invokeUndo runs callback and removes the toast', async () => {
    const fn = vi.fn();
    const id = push('save', { undoFn: fn });
    await invokeUndo(id);
    expect(fn).toHaveBeenCalledOnce();
    const { toasts } = useToastQueue();
    expect(toasts.length).toBe(0);
  });

  it('invokeUndo on missing id is a no-op', async () => {
    await invokeUndo(99999);
    // no throw
  });

  // HARNESSUI-021 — WCAG 2.2 SC 2.2.1 Timing Adjustable.
  it('a toast with Undo stays until dismissed, whatever duration was asked', () => {
    push('saved', { undoFn: () => {}, durationMs: 7000 });
    vi.advanceTimersByTime(60_000);
    expect(useToastQueue().toasts.length).toBe(1);
  });

  it('a toast with actions stays until dismissed', () => {
    push('merge?', { actions: [{ label: 'Merge now', perform: () => {} }], durationMs: 10_000 });
    vi.advanceTimersByTime(60_000);
    expect(useToastQueue().toasts.length).toBe(1);
  });

  it('pause holds a plain toast; resume restarts it with the time left', () => {
    const id = push('plain', { durationMs: 5000 });
    vi.advanceTimersByTime(3000);
    pause(id);
    vi.advanceTimersByTime(60_000);
    expect(useToastQueue().toasts.length).toBe(1);
    resume(id);
    vi.advanceTimersByTime(1999);
    expect(useToastQueue().toasts.length).toBe(1);
    vi.advanceTimersByTime(2);
    expect(useToastQueue().toasts.length).toBe(0);
  });

  it('ToastRoot pauses a toast while the pointer is over it', async () => {
    const w = mount(ToastRoot);
    const id = push('hover me', { durationMs: 5000 });
    await w.vm.$nextTick();
    await w.find(`[data-testid="toast-${id}"]`).trigger('mouseenter');
    vi.advanceTimersByTime(30_000);
    expect(useToastQueue().toasts.length).toBe(1);
    await w.find(`[data-testid="toast-${id}"]`).trigger('mouseleave');
    vi.advanceTimersByTime(5000);
    expect(useToastQueue().toasts.length).toBe(0);
    w.unmount();
  });
});
