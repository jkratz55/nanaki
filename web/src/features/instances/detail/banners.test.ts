import { describe, expect, it } from 'vitest';
import type { ChangeRequestStatus, ChangeRequestType, InstanceDetail } from '@/api/generated';
import { redisInstance } from '@/test/fixtures/instance';
import { bannersOf } from './banners';

const { rollout, credentials, links } = redisInstance;

const troubled: InstanceDetail = {
  ...redisInstance,
  status: 'missing',
  openChangeRequest: { id: 'c1', type: 'update', status: 'awaiting_approval' },
  manifestDrift: true,
  rollout: { ...rollout, inProgress: true, stalled: true, message: 'No replica is in sync' },
  credentials: { ...credentials, rotationFinalizeAfter: '2026-07-30T15:00:00Z' },
  links: { ...links, pullRequest: 'https://git/pr/1', gitFile: 'https://git/file' },
};
const calm: Partial<InstanceDetail> = {
  openChangeRequest: null,
  manifestDrift: false,
  rollout,
  status: 'ready',
};

describe('bannersOf', () => {
  it('says nothing about an instance that is fine', () => {
    expect(bannersOf(redisInstance)).toEqual([]);
  });

  it.each<[ChangeRequestStatus, string | undefined]>([
    ['awaiting_approval', 'c1'],
    ['pr_open', undefined],
    ['merged', undefined],
  ])('asks for a decision only while one is needed: %s', (status, id) => {
    const openChangeRequest = { id: 'c1', type: 'update', status } as const;
    expect(bannersOf({ ...redisInstance, openChangeRequest })[0]?.decidesOn).toBe(id);
  });

  it('shows the two most important', () => {
    const steps: Partial<InstanceDetail>[] = [
      {},
      { openChangeRequest: null },
      { openChangeRequest: null, manifestDrift: false },
      { ...calm, status: 'missing' },
      calm,
    ];
    expect(steps.map((step) => bannersOf({ ...troubled, ...step }).map(({ key }) => key))).toEqual([
      ['change', 'drift'],
      ['drift', 'stalled'],
      ['stalled', 'missing'],
      ['missing', 'rotation'],
      ['rotation'],
    ]);
  });

  it('leads to the change and its pull request', () => {
    expect(bannersOf(troubled)[0]).toMatchObject({
      severity: 'warning',
      links: [
        { to: '/changes/c1', isExternal: false },
        { to: 'https://git/pr/1', isExternal: true },
      ],
    });
    expect(bannersOf({ ...troubled, links })[0]?.links).toHaveLength(1);
  });

  it.each<[ChangeRequestType, ChangeRequestStatus, string]>([
    ['create', 'pending', 'The creation of this instance is being prepared.'],
    [
      'update',
      'pr_open',
      'A change to this instance is waiting for its pull request to be merged.',
    ],
    ['delete', 'awaiting_approval', 'The deletion of this instance is waiting for approval.'],
    ['update', 'merged', 'A change to this instance has been merged and is being applied.'],
  ])('describes a change of type %s that is %s', (type, status, expected) => {
    const openChangeRequest = { id: 'c1', type, status };
    expect(bannersOf({ ...redisInstance, openChangeRequest })[0]?.text).toBe(expected);
  });

  it('says when the previous password ends, and why pods are not replaced', () => {
    expect(bannersOf({ ...troubled, ...calm })[0]?.text).toBe(
      'The previous password stops working after 2026-07-30 15:00:00 UTC.',
    );
    expect(bannersOf({ ...troubled, openChangeRequest: null })[1]?.text).toBe(
      'Replacing the pods has come to a halt. No replica is in sync',
    );
  });
});
