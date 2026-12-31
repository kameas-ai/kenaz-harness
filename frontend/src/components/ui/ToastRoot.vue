<script setup lang="ts">
/**
 * ToastRoot — fixed-position toast stack mounted near the App root.
 *
 * Sources:
 *   1. Direct push via `useToastQueue().push(...)` (in-tree callers).
 *   2. `md-toast` CustomEvent dispatched on `document` (CodeBlock and
 *      other components mounted via `createApp(...).mount(host)` —
 *      they are outside the Vue tree and can't import the composable
 *      reactive state, so they fire an event instead).
 *
 * Visuals stay deliberately neutral: a small, low-contrast pill with
 * the toast message and an optional Undo link. A plain toast leaves
 * after 5s, paused while the pointer is over it or focus is inside it;
 * one with Undo or actions stays until dismissed (useToastQueue).
 */

import { onBeforeUnmount, onMounted } from 'vue';
import {
  push,
  dismiss,
  invokeUndo,
  invokeAction,
  pause,
  resume,
  useToastQueue,
} from '@/composables/useToastQueue';

const { toasts } = useToastQueue();

/** Resume only when focus has left the toast, not moved within it. */
function onFocusOut(id: number, evt: FocusEvent) {
  const to = evt.relatedTarget as Node | null;
  if (to && (evt.currentTarget as HTMLElement).contains(to)) return;
  resume(id);
}

/** Leaving with the pointer does not restart the timer while focus is inside. */
function onMouseLeave(id: number, evt: MouseEvent) {
  if ((evt.currentTarget as HTMLElement).contains(document.activeElement)) return;
  resume(id);
}

interface MdToastDetail {
  message: string;
  undoFn?: () => void | Promise<void>;
}

function onMdToast(evt: Event) {
  const detail = (evt as CustomEvent<MdToastDetail>).detail;
  if (!detail || typeof detail.message !== 'string') return;
  push(detail.message, { undoFn: detail.undoFn });
}

onMounted(() => {
  document.addEventListener('md-toast', onMdToast as EventListener);
});

onBeforeUnmount(() => {
  document.removeEventListener('md-toast', onMdToast as EventListener);
});
</script>

<template>
  <div class="toast-root" aria-live="polite" aria-atomic="false">
    <div
      v-for="t in toasts"
      :key="t.id"
      class="toast"
      :data-testid="`toast-${t.id}`"
      role="status"
      @mouseenter="pause(t.id)"
      @mouseleave="onMouseLeave(t.id, $event)"
      @focusin="pause(t.id)"
      @focusout="onFocusOut(t.id, $event)"
    >
      <span class="toast-msg">{{ t.message }}</span>
      <button
        v-if="t.undoFn"
        type="button"
        class="toast-undo"
        :data-testid="`toast-undo-${t.id}`"
        @click="invokeUndo(t.id)"
      >
        Undo
      </button>
      <template v-if="t.actions">
        <button
          v-for="action in t.actions"
          :key="action.label"
          type="button"
          class="toast-action"
          :data-testid="`toast-action-${t.id}-${action.label}`"
          @click="invokeAction(t.id, action.label)"
        >
          {{ action.label }}
        </button>
      </template>
      <button
        type="button"
        class="toast-close"
        aria-label="Dismiss"
        :data-testid="`toast-close-${t.id}`"
        @click="dismiss(t.id)"
      >
        ×
      </button>
    </div>
  </div>
</template>

<style scoped>
.toast-root {
  position: fixed;
  bottom: 1rem;
  right: 1rem;
  display: flex;
  flex-direction: column;
  gap: var(--space-8);
  z-index: 9999;
  pointer-events: none;
}

.toast {
  pointer-events: auto;
  display: inline-flex;
  align-items: center;
  gap: var(--space-10);
  padding: var(--space-8) var(--space-12);
  background: var(--surface-3);
  border: 1px solid var(--border-muted);
  border-radius: var(--radius-sm);
  font-family: var(--font-ui);
  font-size: var(--type-small-size);
  color: var(--ink);
  box-shadow: 0 2px 8px var(--modal-shadow);
  max-width: 28rem;
}

.toast-msg {
  flex: 1 1 auto;
  overflow: hidden;
  text-overflow: ellipsis;
}

.toast-undo {
  background: transparent;
  border: 0;
  color: var(--accent-text);
  font-family: inherit;
  font-size: inherit;
  cursor: pointer;
  padding: 0 var(--space-4);
}

.toast-undo:hover {
  text-decoration: underline;
}

.toast-action {
  background: transparent;
  border: 0;
  color: var(--accent-text);
  font-family: inherit;
  font-size: inherit;
  cursor: pointer;
  padding: 0 var(--space-4);
}

.toast-action:hover {
  text-decoration: underline;
}

.toast-close {
  background: transparent;
  border: 0;
  color: var(--ink-muted);
  font-family: inherit;
  font-size: var(--type-body-size);
  line-height: 1;
  cursor: pointer;
  padding: 0 var(--space-4);
}

.toast-close:hover {
  color: var(--ink);
}
</style>
