import type { MergePolicy } from '@/api/generated';

/** What happens to changes. */
export const mergePolicyNames: Record<MergePolicy, string> = {
  auto: 'Merged at once',
  approval: 'Need an approval',
};
