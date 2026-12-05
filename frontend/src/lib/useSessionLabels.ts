/**
 * useSessionLabels — names the session a prompt belongs to.
 *
 * Approval prompts are app-level: a background session, a scheduled
 * chat or a Workflows "Run now" can ask while the user looks at another
 * chat (HARNESSUI-005 / HARNESSUI-023). A prompt that does not say who
 * is asking reads as the chat in front of the user. This resolves a
 * session id to its name (falling back to a short id when the list is
 * unavailable) so every prompt can name its asker; the same rule
 * ConfirmToolModal uses.
 */
import { ref } from 'vue';
import type { HarnessClient } from './harnessClient';

export function shortSessionID(id: string): string {
  return id.length <= 12 ? id : `${id.slice(0, 8)}…${id.slice(-3)}`;
}

export function useSessionLabels(client: HarnessClient) {
  const names = ref<Record<string, string>>({});
  let inFlight: Promise<void> | null = null;

  async function hydrate(ids: string[]): Promise<void> {
    const missing = ids.filter((id) => id && names.value[id] === undefined);
    if (missing.length === 0) return;
    if (inFlight) return inFlight;
    inFlight = (async () => {
      try {
        const sessions = await client.sessions.list();
        const next = { ...names.value };
        for (const s of sessions) {
          if (s?.id) next[s.id] = s.name;
        }
        names.value = next;
      } catch {
        // Short ids remain: the label is less readable, never absent.
      } finally {
        inFlight = null;
      }
    })();
    return inFlight;
  }

  function label(id: string | undefined): string {
    if (!id) return 'unknown session';
    return names.value[id] || shortSessionID(id);
  }

  return { names, hydrate, label };
}
