import type { OperationResult } from '@/api/generated';
import { formatCount, formatNumber } from '@/lib/format';
import { formatDateTime, formatDuration } from '@/lib/time';

/** Says what an operation has done. Diagnostics have a view of their own instead. */
export function describeResult(result: OperationResult | null): string {
  if (result === null || 'data' in result) {
    return 'It is done.';
  }
  if ('podsRestarted' in result) {
    const duration = formatDuration(result.durationSeconds * 1000);
    return `${formatCount(result.podsRestarted, 'pod')} replaced in ${duration}.`;
  }
  if ('keysBefore' in result) {
    const { db, keysBefore, masterPod } = result;
    const what = db === null ? 'All databases are' : `Database ${db} is`;
    return `${what} empty. Before, there ${keysBefore === 1 ? 'was' : 'were'} ${formatCount(keysBefore, 'key')} on ${masterPod}.`;
  }
  if ('finalizeAfter' in result) {
    const { passwordVersion, finalizeAfter, keyVaultSynced } = result;
    return [
      `Version ${formatNumber(passwordVersion)} of the password is in use.`,
      finalizeAfter === null
        ? 'The previous one no longer works for new connections.'
        : `The previous one works until ${formatDateTime(finalizeAfter)}.`,
      ...(keyVaultSynced ? ['Azure Key Vault has the new one.'] : []),
    ].join(' ');
  }
  return 'The password was revealed.';
}
