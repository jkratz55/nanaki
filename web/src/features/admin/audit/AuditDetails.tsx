import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import { Link as RouterLink } from 'react-router';
import type { AuditEntry } from '@/api/generated';
import { CodeBlock } from '@/components/CodeBlock';
import { KeyValueGrid } from '@/components/KeyValueGrid';

interface AuditDetailsProps {
  entry: AuditEntry;
  /** Called when only the entries about an instance are wanted. */
  onChooseInstance: (instanceId: string) => void;
}

/** Everything about an entry that the table has no space for. */
export function AuditDetails({ entry, onChooseInstance }: AuditDetailsProps) {
  const { instanceId, teamId, clusterId, targetId, details, requestId, sourceIp } = entry;
  const links = [
    { label: 'Instance', id: instanceId, to: '/instances' },
    { label: 'Team', id: teamId, to: '/teams' },
    { label: 'Cluster', id: clusterId, to: '/admin/clusters' },
  ];
  return (
    <Stack sx={{ gap: 2 }}>
      <KeyValueGrid
        items={[
          ...links
            .filter(({ id }) => id !== null)
            .map(({ label, id, to }) => ({
              label,
              value: (
                <Link component={RouterLink} to={`${to}/${id ?? ''}`}>
                  {id}
                </Link>
              ),
            })),
          ...(targetId !== null && targetId !== instanceId
            ? [{ label: 'ID', value: targetId }]
            : []),
          ...(requestId === null ? [] : [{ label: 'Request', value: requestId }]),
          ...(sourceIp === null ? [] : [{ label: 'Address', value: sourceIp }]),
        ]}
      />
      {Object.keys(details).length > 0 && (
        <CodeBlock label="details" code={JSON.stringify(details, null, 2)} />
      )}
      {instanceId !== null && (
        <Button
          size="small"
          sx={{ alignSelf: 'flex-start' }}
          onClick={() => {
            onChooseInstance(instanceId);
          }}
        >
          Everything about this instance
        </Button>
      )}
    </Stack>
  );
}
