import type { ChangeRequest, ChangeRequestType } from '@/api/generated';

/** What can be done with a change request. */
export type ChangeAction = keyof ChangeRequest['permissions'];

/** What a change request does, as a noun. */
export const changeTypes: Record<ChangeRequestType, string> = {
  create: 'Creation',
  update: 'Change',
  delete: 'Deletion',
};

interface ActionTexts {
  /** The button that opens the dialog. */
  label: string;
  title: string;
  /** What happens if the user agrees. */
  text: string;
  /** The button in the dialog. */
  confirm: string;
  /** Said afterwards. */
  done: string;
  /** Whether the user can or must say why. */
  comment: 'none' | 'optional' | 'required';
  isDestructive: boolean;
}

/** What the dialogs say. */
export const changeActions: Record<ChangeAction, ActionTexts> = {
  approve: {
    label: 'Approve',
    title: 'Approve this change?',
    text: 'The pull request will be merged, and the change applied to the cluster.',
    confirm: 'Approve',
    done: 'Approved. The change will be merged in a moment.',
    comment: 'optional',
    isDestructive: false,
  },
  reject: {
    label: 'Reject',
    title: 'Reject this change?',
    text: 'The pull request will be declined. Whoever requested the change can read your comment there.',
    confirm: 'Reject',
    done: 'Rejected. The pull request will be declined in a moment.',
    comment: 'required',
    isDestructive: true,
  },
  cancel: {
    label: 'Cancel change',
    title: 'Cancel this change?',
    text: 'The pull request will be declined, and nothing happens to the instance.',
    confirm: 'Cancel change',
    done: 'The change will be cancelled in a moment.',
    comment: 'none',
    isDestructive: true,
  },
  retry: {
    label: 'Try again',
    title: 'Try this change again?',
    text: 'The same change will be requested again, based on what the instance is like now.',
    confirm: 'Try again',
    done: 'The change was requested again.',
    comment: 'none',
    isDestructive: false,
  },
};
