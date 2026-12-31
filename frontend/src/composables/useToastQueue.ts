/**
 * useToastQueue — minimal singleton toast queue for one-shot status
 * surfaces (e.g. "Saved as artifact: <title>" with Undo).
 *
 * Behaviour:
 *   - push(message, opts?) appends a toast and returns its id.
 *   - Toasts auto-dismiss after `durationMs` (default 5000), except that
 *     a toast with Undo or actions stays until the user dismisses it: a
 *     control that vanishes on a timer fails WCAG 2.2 SC 2.2.1 Timing
 *     Adjustable (HARNESSUI-021).
 *   - The timer pauses while a toast is hovered or holds focus
 *     (pause/resume, called by ToastRoot) and restarts with the time
 *     that was left.
 *   - Optional `undoFn` shows an "Undo" link; invoking it removes the
 *     toast immediately and runs the callback.
 *   - Optional `actions` array provides labeled action buttons beyond
 *     the Undo shortcut — e.g. "Merge now", "View details".
 *   - dismiss(id) removes a toast manually.
 *
 * Mounted by `ToastRoot.vue` near the App root. `CodeBlock.vue` (and
 * other emitters) push directly via this composable; the `md-toast`
 * `CustomEvent` previously dispatched on `document` is also relayed
 * into this queue by `ToastRoot.vue` so callers mounted outside the
 * Vue tree (the `createApp(...).mount(host)` path) keep working.
 *
 * WP02: extended with `actions` + `level` to support migrated bespoke
 * toast components (CostThresholdToast, MergeSuggestionToast, etc.).
 */
import { reactive, readonly } from 'vue';

/** An action button shown inside a toast alongside the dismiss button. */
export interface ToastAction {
  label: string;
  /** Called when the action button is clicked. */
  perform: () => void | Promise<void>;
  /** When true, clicking the action also dismisses the toast. Default true. */
  dismissAfter?: boolean;
}

export interface ToastEntry {
  id: number;
  message: string;
  undoFn?: () => void | Promise<void>;
  /** Additional labeled action buttons rendered after the message. */
  actions?: ToastAction[];
  /** ms until auto-dismiss; 0 disables auto-dismiss. */
  durationMs: number;
  /** Severity hint for styling: 'info' | 'warn' | 'error'. Default 'info'. */
  level?: 'info' | 'warn' | 'error';
}

interface ToastState {
  toasts: ToastEntry[];
}

const state = reactive<ToastState>({ toasts: [] });
const timers = new Map<number, ReturnType<typeof setTimeout>>();
/** For a running timer, when it fires; for a paused one, the ms left. */
const deadlines = new Map<number, number>();
const remaining = new Map<number, number>();
let nextId = 1;

function arm(id: number, ms: number) {
  clearTimer(id);
  deadlines.set(id, Date.now() + ms);
  timers.set(id, setTimeout(() => dismiss(id), ms));
}

function clearTimer(id: number) {
  const t = timers.get(id);
  if (t) {
    clearTimeout(t);
    timers.delete(id);
  }
  deadlines.delete(id);
}

/** Stop a toast's timer (pointer over it, or focus inside it). */
export function pause(id: number) {
  const due = deadlines.get(id);
  if (due === undefined) return;
  clearTimer(id);
  remaining.set(id, Math.max(0, due - Date.now()));
}

/** Restart a paused toast's timer with the time it had left. */
export function resume(id: number) {
  const left = remaining.get(id);
  if (left === undefined) return;
  remaining.delete(id);
  if (!state.toasts.some((t) => t.id === id)) return;
  // A toast that was nearly out gets a moment to be read again.
  arm(id, Math.max(left, 1000));
}

export function dismiss(id: number) {
  clearTimer(id);
  remaining.delete(id);
  const idx = state.toasts.findIndex((t) => t.id === id);
  if (idx >= 0) state.toasts.splice(idx, 1);
}

export function push(
  message: string,
  opts: {
    undoFn?: () => void | Promise<void>;
    actions?: ToastAction[];
    durationMs?: number;
    level?: 'info' | 'warn' | 'error';
  } = {},
): number {
  const id = nextId++;
  const actionable = !!opts.undoFn || (opts.actions?.length ?? 0) > 0;
  const entry: ToastEntry = {
    id,
    message,
    undoFn: opts.undoFn,
    actions: opts.actions,
    durationMs: actionable ? 0 : (opts.durationMs ?? 5000),
    level: opts.level ?? 'info',
  };
  state.toasts.push(entry);
  if (entry.durationMs > 0) arm(id, entry.durationMs);
  return id;
}

/**
 * invokeAction calls the named action on a toast by label and optionally
 * dismisses it. Used by ToastRoot.vue to handle action button clicks.
 */
export async function invokeAction(id: number, label: string) {
  const entry = state.toasts.find((t) => t.id === id);
  if (!entry?.actions) return;
  const action = entry.actions.find((a) => a.label === label);
  if (!action) return;
  const shouldDismiss = action.dismissAfter !== false;
  if (shouldDismiss) dismiss(id);
  try {
    await action.perform();
  } catch {
    // Swallow — action failures are best-effort.
  }
}

export async function invokeUndo(id: number) {
  const entry = state.toasts.find((t) => t.id === id);
  if (!entry) return;
  const fn = entry.undoFn;
  dismiss(id);
  if (fn) {
    try {
      await fn();
    } catch {
      // Swallow — undo is best-effort.
    }
  }
}

/** Reset state — test-only helper. */
export function _resetToastQueue() {
  for (const id of Array.from(timers.keys())) clearTimer(id);
  remaining.clear();
  state.toasts.length = 0;
  nextId = 1;
}

export function useToastQueue() {
  return {
    toasts: readonly(state.toasts),
    push,
    dismiss,
    invokeUndo,
    invokeAction,
    pause,
    resume,
  };
}
