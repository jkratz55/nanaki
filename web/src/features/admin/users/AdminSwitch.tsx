import Switch from '@mui/material/Switch';
import Tooltip from '@mui/material/Tooltip';
import type { User } from '@/api/generated';
import { useSession } from '@/app/session/useSession';

interface AdminSwitchProps {
  user: User;
  /** Called when the opposite is wanted. */
  onChange: () => void;
}

/** Whether somebody is an administrator. Nobody can take that away from themselves. */
export function AdminSwitch({ user, onChange }: AdminSwitchProps) {
  const isSelf = useSession().user.id === user.id;
  const control = (
    <Switch
      checked={user.isAdmin}
      disabled={isSelf && user.isAdmin}
      onChange={onChange}
      slotProps={{ input: { 'aria-label': `${user.email} is an administrator` } }}
    />
  );
  return isSelf ? (
    <Tooltip title="Another administrator has to do this">
      {/* A disabled switch does not notice the mouse. */}
      <span>{control}</span>
    </Tooltip>
  ) : (
    control
  );
}
