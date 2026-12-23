import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import type { TeamMember } from '@/api/generated';

interface MemberActionsProps {
  member: TeamMember;
  onChangeRole: () => void;
  onRemove: () => void;
}

/** What can be done about a member. */
export function MemberActions({ member, onChangeRole, onRemove }: MemberActionsProps) {
  const { email, role } = member;
  const change = role === 'owner' ? 'Make member' : 'Make owner';
  return (
    <Stack direction="row" sx={{ gap: 1 }}>
      <Button size="small" aria-label={`${change}: ${email}`} onClick={onChangeRole}>
        {change}
      </Button>
      <Button size="small" color="error" aria-label={`Remove: ${email}`} onClick={onRemove}>
        Remove
      </Button>
    </Stack>
  );
}
