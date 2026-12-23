import type { ChangeRequest, ChangeRequestStatus } from '@/api/generated';
import type { Step } from '@/components/ProgressSteps';

interface Fact {
  label: string;
  isDone: boolean;
  at: string | null;
  message: string;
}

/** How a change can end without having been applied. */
const endings: Partial<Record<ChangeRequestStatus, string>> = {
  declined: 'Declined',
  cancelled: 'Cancelled',
  failed: 'Failed',
  superseded: 'Superseded by a later change',
};

/** Returns what has happened to a change request, and what is still to come. */
export function changeSteps(change: ChangeRequest): Step[] {
  const { source, requestedBy, createdAt, updatedAt, pullRequest, mergePolicy, approval } = change;
  const facts: Fact[] = [
    {
      label: source === 'git' ? 'Changed in Git' : 'Requested',
      isDone: true,
      at: createdAt,
      message: requestedBy?.name ?? '',
    },
  ];
  if (source === 'portal') {
    facts.push(fact('Pull request opened', pullRequest !== null, null));
    if (mergePolicy === 'approval') {
      facts.push(
        fact('Approved', approval !== null, approval?.at ?? null, approval ? by(approval) : ''),
      );
    }
    facts.push(fact('Merged', change.mergedAt !== null, change.mergedAt));
  }
  facts.push(fact('Applied', change.appliedAt !== null, change.appliedAt));

  // A later step proves the earlier ones, even if their own evidence is missing.
  const lastDone = facts.findLastIndex(({ isDone }) => isDone);
  const done = facts.slice(0, lastDone + 1).map(({ label, at, message }): Step => {
    return { label, state: 'done', at, message };
  });
  const ending = endings[change.status];
  if (ending !== undefined) {
    return [...done, { label: ending, state: 'failed', at: updatedAt, message: '' }];
  }
  const rest = facts.slice(lastDone + 1).map(({ label }, index): Step => {
    return { label, state: index === 0 ? 'active' : 'waiting', at: null, message: '' };
  });
  return [...done, ...rest];
}

function fact(label: string, isDone: boolean, at: string | null, message = ''): Fact {
  return { label, isDone, at, message };
}

function by({ by: name, source }: NonNullable<ChangeRequest['approval']>): string {
  return source === 'bitbucket' ? `${name}, in Bitbucket` : name;
}
