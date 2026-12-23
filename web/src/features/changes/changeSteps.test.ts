import { describe, expect, it } from 'vitest';
import type { ChangeRequest } from '@/api/generated';
import { creation } from '@/test/fixtures/changeRequest';
import { changeSteps } from './changeSteps';

function steps(changed: Partial<ChangeRequest>) {
  return changeSteps({ ...creation, ...changed }).map(({ label, state }) => `${label}: ${state}`);
}

describe('changeSteps', () => {
  it('shows what the change is waiting for', () => {
    expect(steps({})).toEqual([
      'Requested: done',
      'Pull request opened: done',
      'Approved: active',
      'Merged: waiting',
      'Applied: waiting',
    ]);
  });

  it('needs no approval where changes are merged automatically', () => {
    expect(steps({ mergePolicy: 'auto', status: 'pending', pullRequest: null })).toEqual([
      'Requested: done',
      'Pull request opened: active',
      'Merged: waiting',
      'Applied: waiting',
    ]);
  });

  it('says who did what and when', () => {
    const applied = changeSteps({
      ...creation,
      status: 'applied',
      approval: { source: 'bitbucket', by: 'ada', at: '2026-07-30T14:00:00Z' },
      mergedAt: '2026-07-30T14:01:00Z',
      appliedAt: '2026-07-30T14:02:00Z',
    });
    expect(applied.every(({ state }) => state === 'done')).toBe(true);
    expect(applied.map(({ at, message }) => [at, message])).toEqual([
      [creation.createdAt, 'Devin Developer'],
      [null, ''],
      ['2026-07-30T14:00:00Z', 'ada, in Bitbucket'],
      ['2026-07-30T14:01:00Z', ''],
      ['2026-07-30T14:02:00Z', ''],
    ]);
  });

  it('takes a merge as proof of an approval', () => {
    expect(steps({ status: 'merged', mergedAt: '2026-07-30T14:01:00Z' })).toEqual([
      'Requested: done',
      'Pull request opened: done',
      'Approved: done',
      'Merged: done',
      'Applied: active',
    ]);
  });

  it.each([
    ['declined', 'Declined'],
    ['cancelled', 'Cancelled'],
    ['failed', 'Failed'],
    ['superseded', 'Superseded by a later change'],
  ] as const)('ends with %s', (status, label) => {
    const all = changeSteps({ ...creation, status });
    expect(all).toHaveLength(3);
    expect(all.at(-1)).toMatchObject({ label, state: 'failed', at: creation.updatedAt });
  });

  it('knows changes that were made in Git', () => {
    expect(steps({ source: 'git', requestedBy: null, pullRequest: null })).toEqual([
      'Changed in Git: done',
      'Applied: active',
    ]);
  });
});
