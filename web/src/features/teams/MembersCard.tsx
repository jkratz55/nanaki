import PersonAdd from '@mui/icons-material/PersonAdd';
import Button from '@mui/material/Button';
import Chip from '@mui/material/Chip';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import type { TeamDetail, TeamMember } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { PlainTable, type PlainColumn } from '@/components/PlainTable';
import { useDialog } from '@/lib/useDialog';
import { personName } from '@/lib/personName';
import { AddMemberDialog } from './AddMemberDialog';
import { ChangeRoleDialog } from './ChangeRoleDialog';
import { MemberActions } from './MemberActions';
import { RemoveMemberDialog } from './RemoveMemberDialog';
import { roleNames } from './roleNames';

interface MembersCardProps {
  team: TeamDetail;
  /** Whether the user can add, change and remove members. */
  canManage: boolean;
}

const columns: PlainColumn<TeamMember>[] = [
  {
    header: 'Name',
    render: ({ pending, ...person }) => (
      <Stack direction="row" sx={{ alignItems: 'center', gap: 1 }}>
        {personName(person)}
        {pending && (
          <Tooltip title="Has never signed in">
            <Chip label="Pending" variant="outlined" />
          </Tooltip>
        )}
      </Stack>
    ),
  },
  { header: 'E-mail', render: ({ email }) => email },
  { header: 'Role', render: ({ role }) => roleNames[role] },
];

/** The members of a team, with what can be done about them. */
export function MembersCard({ team, canManage }: MembersCardProps) {
  const adding = useDialog();
  const changing = useDialog<TeamMember>();
  const removing = useDialog<TeamMember>();
  const actions: PlainColumn<TeamMember> = {
    header: 'Actions',
    render: (member) => (
      <MemberActions
        member={member}
        onChangeRole={() => {
          changing.open(member);
        }}
        onRemove={() => {
          removing.open(member);
        }}
      />
    ),
  };
  return (
    <DetailCard title="Members">
      <PlainTable
        label="Members"
        columns={canManage ? [...columns, actions] : columns}
        rows={team.members}
        keyOf={({ userId }) => userId}
      />
      {canManage && (
        <>
          <Button
            startIcon={<PersonAdd />}
            sx={{ mt: 2 }}
            onClick={() => {
              adding.open();
            }}
          >
            Add member
          </Button>
          <AddMemberDialog team={team} isOpen={adding.isOpen} onClose={adding.close} />
          {changing.target !== undefined && (
            <ChangeRoleDialog
              team={team}
              member={changing.target}
              isOpen={changing.isOpen}
              onClose={changing.close}
            />
          )}
          {removing.target !== undefined && (
            <RemoveMemberDialog
              team={team}
              member={removing.target}
              isOpen={removing.isOpen}
              onClose={removing.close}
            />
          )}
        </>
      )}
    </DetailCard>
  );
}
