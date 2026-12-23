import Add from '@mui/icons-material/Add';
import Button from '@mui/material/Button';
import { useTeams } from '@/api/hooks/useTeams';
import { useSession } from '@/app/session/useSession';
import { LoadingPage } from '@/components/LoadingPage';
import { PageHeader } from '@/components/PageHeader';
import { QueryBoundary } from '@/components/QueryBoundary';
import { useDialog } from '@/lib/useDialog';
import { TeamDialog } from './TeamDialog';
import { TeamsTable } from './TeamsTable';

/** Lists the user's teams, or all teams if they are an administrator (SPEC §15.7.5). */
export default function TeamsPage() {
  const { user } = useSession();
  const teams = useTeams();
  const creation = useDialog();
  return (
    <>
      <PageHeader
        title="Teams"
        actions={
          user.isAdmin && (
            <Button
              variant="contained"
              startIcon={<Add />}
              onClick={() => {
                creation.open();
              }}
            >
              New team
            </Button>
          )
        }
      />
      <QueryBoundary query={teams} skeleton={<LoadingPage />}>
        {({ items }) => <TeamsTable teams={items} />}
      </QueryBoundary>
      <TeamDialog isOpen={creation.isOpen} onClose={creation.close} />
    </>
  );
}
