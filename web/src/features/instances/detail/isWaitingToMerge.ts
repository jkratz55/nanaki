import type { InstanceDetail } from '@/api/generated';

/** Whether a change is not merged yet. Until then, the Portal accepts no other. */
export function isWaitingToMerge({ openChangeRequest }: InstanceDetail): boolean {
  return openChangeRequest !== null && openChangeRequest.status !== 'merged';
}
