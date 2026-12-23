import type { ChangeRequest, InstanceDetail } from '@/api/generated';

/** How far a step is. `failed` means that nothing after it will happen. */
export type StepState = 'done' | 'active' | 'failed' | 'waiting';

/** A step on the way from the request to an instance that can be used. */
export interface ProvisioningStep {
  label: string;
  state: StepState;
  /** When it was done, if that is known. */
  at: string | null;
  /** Why it takes long or has failed. */
  message: string;
}

interface Fact {
  label: string;
  isDone: boolean;
  at: string | null;
}

const failedChanges: readonly string[] = ['declined', 'cancelled', 'failed'];

/**
 * Returns the steps that lead to an instance that can be used.
 *
 * @param change The change request that creates it. An instance whose manifest was found in the
 *   fleet repository has none.
 */
export function provisioningSteps(
  instance: InstanceDetail,
  change: ChangeRequest | null,
): ProvisioningStep[] {
  const facts = [...changeFacts(change), ...clusterFacts(instance, change)];
  // A later step proves the earlier ones, even if their own evidence has not arrived.
  const lastDone = facts.findLastIndex(({ isDone }) => isDone);
  const hasFailed =
    instance.status === 'failed' || (change !== null && failedChanges.includes(change.status));
  return facts.map(({ label, at }, index) => {
    if (index <= lastDone) {
      return { label, state: 'done', at, message: '' };
    }
    if (index > lastDone + 1) {
      return { label, state: 'waiting', at: null, message: '' };
    }
    const state = hasFailed ? 'failed' : 'active';
    return { label, state, at: null, message: explain(instance, change) };
  });
}

function changeFacts(change: ChangeRequest | null): Fact[] {
  if (change === null || change.source === 'git') {
    return [
      { label: 'Added to the fleet repository', isDone: true, at: change?.createdAt ?? null },
    ];
  }
  const { createdAt, pullRequest, mergePolicy, approval, mergedAt } = change;
  const approved = { label: 'Approved', isDone: approval !== null, at: approval?.at ?? null };
  return [
    { label: 'Requested', isDone: true, at: createdAt },
    { label: 'Pull request opened', isDone: pullRequest !== null, at: null },
    ...(mergePolicy === 'approval' ? [approved] : []),
    { label: 'Merged', isDone: mergedAt !== null, at: mergedAt },
  ];
}

function clusterFacts(instance: InstanceDetail, change: ChangeRequest | null): Fact[] {
  const { observedAt, readyReplicas, replicas, firstReadyAt } = instance;
  const appliedAt = change?.appliedAt ?? null;
  return [
    {
      label: 'Synced to the cluster',
      isDone: appliedAt !== null || observedAt !== null,
      at: appliedAt,
    },
    { label: 'Pods started', isDone: readyReplicas >= replicas, at: null },
    { label: 'Ready', isDone: firstReadyAt !== null, at: firstReadyAt },
  ];
}

function explain(instance: InstanceDetail, change: ChangeRequest | null): string {
  if (instance.observedAt !== null) {
    return instance.statusMessage;
  }
  switch (change?.status) {
    case 'declined':
      return change.error ?? 'The request was declined.';
    case 'cancelled':
      return 'The request was cancelled.';
    case 'failed':
      return change.error ?? 'The request failed.';
    case 'awaiting_approval':
      return 'An administrator has to approve it.';
    case 'merged':
      return change.applyDelayed
        ? 'This takes longer than usual. Check whether Argo CD can apply it.'
        : '';
    default:
      return change?.mergeBlockedReason ?? '';
  }
}
