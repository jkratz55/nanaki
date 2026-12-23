import OpenInNew from '@mui/icons-material/OpenInNew';
import SearchOffOutlined from '@mui/icons-material/SearchOffOutlined';
import Button from '@mui/material/Button';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import { Link, useParams } from 'react-router';
import { ApiError } from '@/api/ApiError';
import { DetailCard } from '@/components/DetailCard';
import { EmptyState } from '@/components/EmptyState';
import { EngineLabel } from '@/components/EngineLabel';
import { PageHeader } from '@/components/PageHeader';
import { ProgressSteps } from '@/components/ProgressSteps';
import { QueryBoundary } from '@/components/QueryBoundary';
import { StatusChip } from '@/components/StatusChip';
import { ApprovalActions } from './ApprovalActions';
import { ChangeAlerts } from './ChangeAlerts';
import { changeTypes } from './changeActions';
import { changeSteps } from './changeSteps';
import { useChangeRequest } from './hooks/useChangeRequest';
import { SpecDiff } from './SpecDiff';

/** Shows a change request and what the user can do about it (SPEC §15.7.4). */
export default function ChangeRequestPage() {
  const { id = '' } = useParams();
  const query = useChangeRequest(id);
  if (query.error instanceof ApiError && query.error.status === 404) {
    return (
      <EmptyState
        icon={<SearchOffOutlined />}
        title="Change not found"
        description="It does not exist, or it belongs to a team that you are not a member of."
        action={
          <Button component={Link} to="/changes" variant="contained">
            Go to the changes
          </Button>
        }
      />
    );
  }
  return (
    <QueryBoundary
      query={query}
      skeleton={<Skeleton variant="rounded" sx={{ height: (theme) => theme.spacing(60) }} />}
    >
      {(change) => {
        const { instance, type, status, pullRequest, reason } = change;
        return (
          <article>
            <PageHeader
              title={`${changeTypes[type]} of ${instance.name}`}
              breadcrumbs={[{ label: 'Changes', to: '/changes' }]}
              actions={
                <>
                  {pullRequest !== null && (
                    <Button
                      size="small"
                      href={pullRequest.url}
                      target="_blank"
                      rel="noopener"
                      startIcon={<OpenInNew />}
                    >
                      {`Pull request ${pullRequest.id}`}
                    </Button>
                  )}
                  <Button size="small" component={Link} to={`/instances/${instance.id}`}>
                    Show the instance
                  </Button>
                  <ApprovalActions change={change} />
                </>
              }
            >
              <StatusChip status={status} />
              <EngineLabel engine={instance.engine} />
            </PageHeader>
            <ChangeAlerts change={change} />
            <Stack sx={{ gap: 2 }}>
              <DetailCard title="Progress">
                <ProgressSteps
                  label="Steps until the change is applied"
                  steps={changeSteps(change)}
                />
              </DetailCard>
              {reason !== '' && <DetailCard title="Reason">{reason}</DetailCard>}
              <DetailCard title={type === 'create' ? 'New instance' : 'What changes'}>
                <SpecDiff change={change} />
              </DetailCard>
            </Stack>
          </article>
        );
      }}
    </QueryBoundary>
  );
}
