import type { OperationKind } from '@/api/generated';

/** What to call each kind of operation, at the beginning of a sentence. */
export const operationNames: Record<OperationKind, string> = {
  restart: 'Restart',
  flush: 'Flush',
  diagnostic: 'Diagnostic',
  reveal_credentials: 'Password reveal',
  rotate_credentials: 'Password rotation',
};
