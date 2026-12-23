import type { ReactNode } from 'react';
import Alert from '@mui/material/Alert';
import Stack from '@mui/material/Stack';
import type { GitOpsStatus } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { KeyValueGrid } from '@/components/KeyValueGrid';
import { RelativeTime } from '@/components/RelativeTime';

interface RepositoryCardProps {
  status: GitOpsStatus;
}

const providers: Record<string, string> = {
  'bitbucket-datacenter': 'Bitbucket Data Center',
  local: 'A directory, for development only',
};

/** Which repository it is and how up to date the Portal is. */
export function RepositoryCard({ status }: RepositoryCardProps) {
  const { head, indexedCommit, indexedAt, lastError, webhookEnabled, lastVetoReason } = status;
  const isReading = indexedCommit === null;
  return (
    <DetailCard title="Repository">
      <Stack sx={{ gap: 2 }}>
        {lastError !== null && (
          <Alert severity="error">The Portal could not look for changes: {lastError}</Alert>
        )}
        {isReading && lastError === null && (
          <Alert severity="info">The Portal is reading the whole repository.</Alert>
        )}
        {lastVetoReason !== null && status.lastVetoAt !== null && (
          <Alert severity="warning">
            The Git server last refused to merge <RelativeTime at={status.lastVetoAt} />:{' '}
            {lastVetoReason}
          </Alert>
        )}
        <KeyValueGrid
          items={[
            { label: 'Kind', value: providers[status.provider] ?? status.provider },
            { label: 'Repository', value: status.repository },
            { label: 'Branch', value: status.branch === '' ? 'The default one' : status.branch },
            { label: 'Latest commit', value: head ?? 'Unknown' },
            { label: 'The Portal knows', value: describeProgress(head, indexedCommit) },
            { label: 'Last looked for changes', value: timeOrNever(indexedAt) },
            { label: 'Last change by Nanaki', value: timeOrNever(status.lastSuccessfulPushAt) },
            {
              label: 'Last webhook',
              value: webhookEnabled ? timeOrNever(status.lastWebhookAt) : 'Webhooks are off',
            },
          ]}
        />
      </Stack>
    </DetailCard>
  );
}

function timeOrNever(at: string | null): ReactNode {
  return at === null ? 'Never' : <RelativeTime at={at} />;
}

function describeProgress(head: string | null, indexed: string | null): string {
  if (indexed === null) {
    return 'Nothing yet';
  }
  return indexed === head ? 'This commit' : `An earlier commit, ${indexed}`;
}
