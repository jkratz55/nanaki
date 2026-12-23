import type { ChangeRequestStatus, ChangeRequestType, InstanceDetail } from '@/api/generated';
import { formatDateTime } from '@/lib/time';

/** Something about an instance that the user should know before anything else. */
export interface Banner {
  key: string;
  severity: 'info' | 'warning' | 'error';
  text: string;
  /** Where to read more or to do something about it. */
  links: { label: string; to: string; isExternal: boolean }[];
  /** The change request that waits for a decision. */
  decidesOn?: string;
}

const maxBanners = 2;

const changes: Record<ChangeRequestType, string> = {
  create: 'The creation of this instance',
  update: 'A change to this instance',
  delete: 'The deletion of this instance',
};

const progress: Partial<Record<ChangeRequestStatus, string>> = {
  pending: 'is being prepared.',
  pr_open: 'is waiting for its pull request to be merged.',
  awaiting_approval: 'is waiting for approval.',
  merged: 'has been merged and is being applied.',
};

/** Returns the most important things to know, the most important first. */
export function bannersOf(instance: InstanceDetail): Banner[] {
  const {
    openChangeRequest: change,
    links,
    manifestDrift,
    rollout,
    status,
    credentials,
  } = instance;
  const banners: Banner[] = [];
  if (change !== null) {
    banners.push({
      key: 'change',
      severity: change.status === 'awaiting_approval' ? 'warning' : 'info',
      text: `${changes[change.type]} ${progress[change.status] ?? 'is in progress.'}`,
      links: [
        { label: 'Show the change', to: `/changes/${change.id}`, isExternal: false },
        ...(links.pullRequest === null
          ? []
          : [{ label: 'Pull request', to: links.pullRequest, isExternal: true }]),
      ],
      ...(change.status === 'awaiting_approval' && { decidesOn: change.id }),
    });
  }
  if (manifestDrift) {
    banners.push({
      key: 'drift',
      severity: 'warning',
      text: 'This instance’s manifest was edited outside Nanaki. The next change made here will overwrite those edits.',
      links:
        links.gitFile === null
          ? []
          : [{ label: 'Show the file', to: links.gitFile, isExternal: true }],
    });
  }
  if (rollout.stalled) {
    banners.push({
      key: 'stalled',
      severity: 'error',
      text: `Replacing the pods has come to a halt. ${rollout.message}`.trim(),
      links: [],
    });
  }
  if (status === 'missing') {
    banners.push({
      key: 'missing',
      severity: 'warning',
      text: 'The resource is in Git but not in the cluster. Argo CD should recreate it.',
      links: [],
    });
  }
  if (credentials.rotationFinalizeAfter !== null) {
    banners.push({
      key: 'rotation',
      severity: 'info',
      text: `The previous password stops working after ${formatDateTime(credentials.rotationFinalizeAfter)}.`,
      links: [],
    });
  }
  return banners.slice(0, maxBanners);
}
