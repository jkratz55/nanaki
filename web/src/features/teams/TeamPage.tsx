import { useParams } from 'react-router';
import { LoadingPage } from '@/components/LoadingPage';
import { QueryBoundary } from '@/components/QueryBoundary';
import { useTeam } from './hooks/useTeam';
import { TeamView } from './TeamView';

/** Shows a team and its members (SPEC §15.7.5). */
export default function TeamPage() {
  const { id = '' } = useParams();
  const team = useTeam(id);
  return (
    <QueryBoundary query={team} skeleton={<LoadingPage />}>
      {(loaded) => <TeamView team={loaded} />}
    </QueryBoundary>
  );
}
