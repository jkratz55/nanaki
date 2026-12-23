import { describe, expect, it } from 'vitest';
import type { ChangeRequest, InstanceDetail } from '@/api/generated';
import { creation } from '@/test/fixtures/changeRequest';
import { redisInstance } from '@/test/fixtures/instance';
import { provisioningSteps } from './provisioningSteps';

const requested: InstanceDetail = {
  ...redisInstance,
  status: 'requested',
  statusMessage: '',
  observedAt: null,
  firstReadyAt: null,
  readyReplicas: 0,
};
const observed: InstanceDetail = {
  ...requested,
  status: 'provisioning',
  statusMessage: 'Waiting for the volume',
  observedAt: '2026-07-30T14:00:00Z',
};
const automatic: ChangeRequest = { ...creation, mergePolicy: 'auto', status: 'pr_open' };
const merged: ChangeRequest = {
  ...creation,
  status: 'merged',
  approval: { source: 'portal', by: 'Ada', at: '2026-07-30T13:58:00Z' },
  mergedAt: '2026-07-30T13:59:00Z',
};

/** Returns the step that is not simply done or waiting. */
function current(instance: InstanceDetail, change: ChangeRequest | null) {
  const step = provisioningSteps(instance, change).find(
    ({ state }) => state === 'active' || state === 'failed',
  );
  return step && `${step.label}: ${step.state}${step.message && `, ${step.message}`}`;
}

describe('provisioningSteps', () => {
  it('names all steps, and the approval only where one is needed', () => {
    const labels = (change: ChangeRequest | null) =>
      provisioningSteps(requested, change).map(({ label }) => label);
    const inCluster = ['Synced to the cluster', 'Pods started', 'Ready'];
    const before = ['Requested', 'Pull request opened'];
    expect(labels(creation)).toEqual([...before, 'Approved', 'Merged', ...inCluster]);
    expect(labels(automatic)).toEqual([...before, 'Merged', ...inCluster]);
    expect(labels({ ...creation, source: 'git' })).toEqual([
      'Added to the fleet repository',
      ...inCluster,
    ]);
    expect(labels(null)).toEqual(['Added to the fleet repository', ...inCluster]);
  });

  it.each<[string, InstanceDetail, ChangeRequest | null]>([
    [
      'Pull request opened: active',
      requested,
      { ...creation, status: 'pending', pullRequest: null },
    ],
    ['Approved: active, An administrator has to approve it.', requested, creation],
    [
      'Merged: active, A build is running',
      requested,
      { ...automatic, mergeBlockedReason: 'A build is running' },
    ],
    ['Synced to the cluster: active', requested, merged],
    [
      'Synced to the cluster: active, This takes longer than usual. Check whether Argo CD can apply it.',
      requested,
      { ...merged, applyDelayed: true },
    ],
    ['Pods started: active, Waiting for the volume', observed, merged],
    ['Ready: active, Waiting for the volume', { ...observed, readyReplicas: 3 }, merged],
    [
      'Approved: failed, Too much memory',
      { ...requested, status: 'rejected' },
      { ...creation, status: 'declined', error: 'Too much memory' },
    ],
    [
      'Approved: failed, The request was declined.',
      { ...requested, status: 'rejected' },
      { ...creation, status: 'declined' },
    ],
    [
      'Approved: failed, The request was cancelled.',
      { ...requested, status: 'rejected' },
      { ...creation, status: 'cancelled' },
    ],
    ['Pods started: failed, Waiting for the volume', { ...observed, status: 'failed' }, merged],
    ['Synced to the cluster: active', requested, null],
  ])('says %s', (expected, instance, change) => {
    expect(current(instance, change)).toBe(expected);
  });

  it('takes a later step as proof of the earlier ones', () => {
    // The instance is reported before the change has been seen as merged.
    const steps = provisioningSteps(observed, creation);
    expect(steps.map(({ state }) => state)).toEqual([
      'done',
      'done',
      'done',
      'done',
      'done',
      'active',
      'waiting',
    ]);
  });

  it('says when each step was done', () => {
    const change = { ...merged, appliedAt: '2026-07-30T14:00:00Z' };
    expect(provisioningSteps(redisInstance, change).map(({ at }) => at)).toEqual([
      creation.createdAt,
      null,
      '2026-07-30T13:58:00Z',
      '2026-07-30T13:59:00Z',
      '2026-07-30T14:00:00Z',
      null,
      redisInstance.firstReadyAt,
    ]);
  });
});
