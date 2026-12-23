import { updateTeamMember, type TeamDetail, type TeamMember } from '@/api/generated';
import { useSession } from '@/app/session/useSession';
import { ConfirmRequestDialog } from '@/components/ConfirmRequestDialog';
import { personName } from '@/lib/personName';
import { useAfterMemberChange } from './hooks/useAfterMemberChange';
import { otherRole } from './roleNames';

interface ChangeRoleDialogProps {
  team: TeamDetail;
  /** The member as they were when the dialog was opened. */
  member: TeamMember;
  isOpen: boolean;
  onClose: () => void;
}

/** Makes an owner of a member, or the other way round, once the user has agreed. */
export function ChangeRoleDialog({ team, member, isOpen, onClose }: ChangeRoleDialogProps) {
  const { user } = useSession();
  const name = personName(member);
  const afterChange = useAfterMemberChange();
  const role = otherRole[member.role];
  const isOwner = role === 'owner';
  const givesUpControl = !isOwner && member.userId === user.id && !user.isAdmin;
  return (
    <ConfirmRequestDialog
      isOpen={isOpen}
      onClose={onClose}
      title={isOwner ? 'Make this member an owner?' : 'Make this owner a member?'}
      action={isOwner ? 'Make owner' : 'Make member'}
      send={() =>
        updateTeamMember({ path: { id: team.id, userId: member.userId }, body: { role } })
      }
      onDone={() => {
        afterChange(`${name} is now ${isOwner ? 'an owner' : 'a member'} of ${team.name}`);
      }}
    >
      {isOwner
        ? `${name} will be able to add and remove members, and to cancel everybody’s changes.`
        : `${name} will no longer be able to add and remove members.`}
      {givesUpControl && ' This is you: only another owner can undo it.'}
    </ConfirmRequestDialog>
  );
}
