/**
 * newSessionRequest — one way to ask for the new-session dialog
 * (HARNESSUI-013).
 *
 * Callers: the command palette's "New Session", the OS menu's
 * File → New Session (⌘N, `menu:new-session`), and a navigation to the
 * legacy `/sessions/new` path. The dialog lives in the left rail, which
 * may not have mounted yet (a cold start straight onto `/sessions/new`),
 * so a request also leaves a pending flag the rail consumes on mount.
 */
export const NEW_SESSION_EVENT = 'kenaz:open-new-session';

let pending = false;

export function requestNewSessionDialog(): void {
  pending = true;
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent(NEW_SESSION_EVENT));
  }
}

/** Returns whether a request is outstanding, and clears it. */
export function takePendingNewSessionRequest(): boolean {
  const was = pending;
  pending = false;
  return was;
}
