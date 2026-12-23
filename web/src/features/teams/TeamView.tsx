import Edit from '@mui/icons-material/Edit';
import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import { Link as RouterLink } from 'react-router';
import type { TeamDetail } from '@/api/generated';
import { useSession } from '@/app/session/useSession';
import { DetailCard } from '@/components/DetailCard';
import { KeyValueGrid } from '@/components/KeyValueGrid';
import { PageHeader } from '@/components/PageHeader';
import { StatusChip } from '@/components/StatusChip';
import { useDialog } from '@/lib/useDialog';
import { MembersCard } from './MembersCard';
import { roleNames } from './roleNames';
import { TeamDialog } from './TeamDialog';

interface TeamViewProps {
  team: TeamDetail;
}

/** Everything about a team. */
export function TeamView({ team }: TeamViewProps) {
  const { user } = useSession();
  const editing = useDialog();
  const { id, slug, name, active, defaultCostCenter, instanceCount, myRole } = team;
  return (
    <>
      <PageHeader
        title={name}
        breadcrumbs={[{ label: 'Teams', to: '/teams' }]}
        actions={
          user.isAdmin && (
            <Button
              variant="outlined"
              startIcon={<Edit />}
              onClick={() => {
                editing.open();
              }}
            >
              Edit
            </Button>
          )
        }
      >
        {!active && <StatusChip status="inactive" />}
      </PageHeader>
      <Stack sx={{ gap: 2 }}>
        <DetailCard title="Details">
          <KeyValueGrid
            items={[
              { label: 'Identifier', value: slug },
              { label: 'Your role', value: myRole === null ? 'None' : roleNames[myRole] },
              {
                label: 'Default cost center',
                value:
                  defaultCostCenter === null
                    ? 'None'
                    : `${defaultCostCenter.code} · ${defaultCostCenter.name}`,
              },
              {
                label: 'Instances',
                value: (
                  <Link component={RouterLink} to={`/instances?team=${id}`}>
                    {instanceCount}
                  </Link>
                ),
              },
            ]}
          />
        </DetailCard>
        <MembersCard team={team} canManage={user.isAdmin || myRole === 'owner'} />
      </Stack>
      <TeamDialog team={team} isOpen={editing.isOpen} onClose={editing.close} />
    </>
  );
}
