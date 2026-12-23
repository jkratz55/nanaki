import Groups from '@mui/icons-material/Groups';
import Card from '@mui/material/Card';
import Link from '@mui/material/Link';
import { Link as RouterLink } from 'react-router';
import type { Team } from '@/api/generated';
import { useSession } from '@/app/session/useSession';
import { EmptyState } from '@/components/EmptyState';
import { PlainTable, type PlainColumn } from '@/components/PlainTable';
import { StatusChip } from '@/components/StatusChip';
import { roleNames } from './roleNames';

interface TeamsTableProps {
  teams: readonly Team[];
}

const columns: PlainColumn<Team>[] = [
  {
    header: 'Name',
    render: ({ id, name }) => (
      <Link component={RouterLink} to={`/teams/${id}`}>
        {name}
      </Link>
    ),
  },
  { header: 'Identifier', render: ({ slug }) => slug },
  { header: 'Your role', render: ({ myRole }) => (myRole === null ? '–' : roleNames[myRole]) },
  {
    header: 'Default cost center',
    render: ({ defaultCostCenter: center }) =>
      center === null ? '–' : `${center.code} · ${center.name}`,
  },
  { header: 'Members', isNumber: true, render: ({ memberCount }) => memberCount },
  { header: 'Instances', isNumber: true, render: ({ instanceCount }) => instanceCount },
  {
    header: 'Status',
    render: ({ active }) => <StatusChip status={active ? 'active' : 'inactive'} />,
  },
];

/** The teams, one per row. */
export function TeamsTable({ teams }: TeamsTableProps) {
  const { user } = useSession();
  return (
    <Card>
      {teams.length === 0 ? (
        <EmptyState
          icon={<Groups />}
          title={user.isAdmin ? 'There are no teams yet' : 'You are not in a team yet'}
          description={
            user.isAdmin
              ? 'Every instance belongs to a team, whose members can see and change it.'
              : 'Instances belong to teams. Ask an owner of your team or an administrator to add you.'
          }
        />
      ) : (
        <PlainTable label="Teams" columns={columns} rows={teams} keyOf={({ id }) => id} />
      )}
    </Card>
  );
}
