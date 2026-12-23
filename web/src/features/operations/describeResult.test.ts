import { describe, expect, it } from 'vitest';
import type { OperationResult } from '@/api/generated';
import { describeResult } from './describeResult';

const rotation = { passwordVersion: 3, finalizeAfter: null, keyVaultSynced: false };
const flush = { masterPod: 'orders-cache-0', db: null, keysBefore: 12_345 };

describe('describeResult', () => {
  it.each<[OperationResult | null, string]>([
    [null, 'It is done.'],
    [{ podsRestarted: 3, durationSeconds: 142 }, '3 pods replaced in 2 min 22 s.'],
    [{ podsRestarted: 1, durationSeconds: 9 }, '1 pod replaced in 9 s.'],
    [flush, 'All databases are empty. Before, there were 12,345 keys on orders-cache-0.'],
    [
      { ...flush, db: 0, keysBefore: 1 },
      'Database 0 is empty. Before, there was 1 key on orders-cache-0.',
    ],
    [
      rotation,
      'Version 3 of the password is in use. The previous one no longer works for new connections.',
    ],
    [
      { ...rotation, finalizeAfter: '2026-07-30T14:20:00Z', keyVaultSynced: true },
      'Version 3 of the password is in use. The previous one works until 2026-07-30 14:20:00 UTC. Azure Key Vault has the new one.',
    ],
    [{ passwordVersion: 3 }, 'The password was revealed.'],
  ])('writes %j as "%s"', (result, expected) => {
    expect(describeResult(result)).toBe(expected);
  });
});
