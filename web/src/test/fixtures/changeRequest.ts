import type { ChangeRequest } from '@/api/generated';
import { redisInstance } from './instance';
import { developer } from './session';

const { id, name, engine } = redisInstance;

/** The request that creates `redisInstance`. It is waiting for approval. */
export const creation: ChangeRequest = {
  id: '01a2a330-0000-7000-8000-000000000201',
  instance: { id, name, engine },
  type: 'create',
  source: 'portal',
  mergePolicy: 'approval',
  status: 'awaiting_approval',
  pendingAction: null,
  requestedBy: developer.user,
  reason: '',
  diff: [],
  consequences: [],
  specBefore: null,
  specAfter: null,
  pullRequest: { id: 7, url: 'https://git.example.com/pull-requests/7' },
  approval: null,
  mergeBlockedReason: null,
  error: null,
  applyDelayed: false,
  permissions: { approve: false, reject: false, cancel: true, retry: false },
  createdAt: '2026-07-30T13:55:00Z',
  updatedAt: '2026-07-30T13:56:00Z',
  mergedAt: null,
  appliedAt: null,
};
