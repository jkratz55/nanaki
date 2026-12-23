import { useNavigate } from 'react-router';
import { removeTeamMember, type TeamDetail, type TeamMember } from '@/api/generated';
import { useSession } from '@/app/session/useSession';
import { ConfirmRequestDialog } from '@/components/ConfirmRequestDialog';
import { personName } from '@/lib/personName';
import { useAfterMemberChange } from './hooks/useAfterMemberChange';

interface RemoveMemberDialogProps {
  team: TeamDetail;
  member: TeamMember;
  isOpen: boolean;
  onClose: () => void;
}

/** Removes a member from a team, once the user has agreed. */
export function RemoveMemberDialog({ team, member, isOpen, onClose }: RemoveMemberDialogProps) {
  const { user } = useSession();
  const name = personName(member);
  const navigate = useNavigate();
  const afterChange = useAfterMemberChange();
  const losesAccess = member.userId === user.id && !user.isAdmin;
  return (
    <ConfirmRequestDialog
      isOpen={isOpen}
      onClose={onClose}
      title={`Remove ${name} from ${team.name}?`}
      action="Remove member"
      isDestructive
      send={() => removeTeamMember({ path: { id: team.id, userId: member.userId } })}
      onDone={() => {
        if (losesAccess) {
          // This page no longer exists for the user.
          void navigate('/teams');
        }
        afterChange(`Removed ${name} from ${team.name}`);
      }}
    >
      {losesAccess
        ? 'This is you: you will no longer see the team and its instances.'
        : 'They will no longer see the instances of the team, unless another team gives them access.'}
    </ConfirmRequestDialog>
  );
}
