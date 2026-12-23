import LogoutOutlined from '@mui/icons-material/LogoutOutlined';
import Button from '@mui/material/Button';
import { EmptyState } from '@/components/EmptyState';
import { loginUrl } from './login';

/** Where signing out ends. It needs no session, and does not start another login by itself. */
export default function SignedOutPage() {
  return (
    <EmptyState
      icon={<LogoutOutlined />}
      title="You have signed out"
      action={
        <Button href={loginUrl('/')} variant="contained">
          Sign in
        </Button>
      }
    />
  );
}
