/**
 * permissionOverflow — the one way a permission modal turns away a
 * request it has no room to queue (HARNESSUI-007).
 *
 * The queue is capped (5 per family, matching the registry's
 * PromptQueueCap). A request past the cap is denied, which is the safe
 * direction, but it must not be denied silently: the user is told which
 * family and which resource was refused, so a tool failure that follows
 * is explicable.
 */
import type { HarnessClient } from './harnessClient';
import type { PermissionRequest } from './types';
import { push as pushToast } from '@/composables/useToastQueue';

const FAMILY_LABELS: Record<string, string> = {
  bash: 'Bash command',
  fs: 'Filesystem',
  cred: 'Credential',
  tool: 'Tool',
};

export function denyOverflow(client: HarnessClient, req: PermissionRequest): void {
  const family = FAMILY_LABELS[req.family] ?? 'Permission';
  const resource = req.resource_display ? `: ${req.resource_display}` : '';
  void client.permissions
    .resolve(req.request_id, 'deny')
    .catch(() => {
      // Already resolved elsewhere, or the harness restarted: either way
      // nothing was approved, which is what the toast below says.
    })
    .finally(() => {
      pushToast(
        `${family} request denied${resource}. Five ${family.toLowerCase()} requests were already waiting for an answer.`,
        { level: 'warn', durationMs: 10000 },
      );
    });
}
