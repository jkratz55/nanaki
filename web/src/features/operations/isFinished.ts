import type { Operation, OperationStatus } from '@/api/generated';

const finalStatuses: readonly OperationStatus[] = ['succeeded', 'failed', 'timed_out'];

/** Reports whether nothing more will happen with an operation. */
export function isFinished({ status }: Pick<Operation, 'status'>): boolean {
  return finalStatuses.includes(status);
}
