import SearchOffOutlined from '@mui/icons-material/SearchOffOutlined';
import Button from '@mui/material/Button';
import { Link } from 'react-router';
import { EmptyState } from '@/components/EmptyState';

/** Shown for addresses that do not exist. */
export default function NotFoundPage() {
  return (
    <EmptyState
      icon={<SearchOffOutlined />}
      title="Page not found"
      description="The address may be mistyped, or what was here is gone."
      action={
        <Button component={Link} to="/" variant="contained">
          Go to the instances
        </Button>
      }
    />
  );
}
