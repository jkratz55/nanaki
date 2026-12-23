import LockOutlined from '@mui/icons-material/LockOutlined';
import { Outlet } from 'react-router';
import { EmptyState } from '@/components/EmptyState';
import { useSession } from './useSession';

/**
 * Shows the pages below it to administrators only. This is for orientation; it is the Portal
 * that protects the data.
 */
export function RequireAdmin() {
  const { user } = useSession();
  if (!user.isAdmin) {
    return (
      <EmptyState
        icon={<LockOutlined />}
        title="Only for administrators"
        description="Ask a platform administrator if you need something that is on this page."
      />
    );
  }
  return <Outlet />;
}
