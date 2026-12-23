import CheckCircle from '@mui/icons-material/CheckCircle';
import ErrorIcon from '@mui/icons-material/Error';
import Chip from '@mui/material/Chip';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { SentinelDiagnostic } from '@/api/generated';
import { KeyValueGrid } from '@/components/KeyValueGrid';
import { SentinelTable } from './SentinelTable';

const masterProperties = {
  flags: 'State',
  'num-slaves': 'Replicas',
  'num-other-sentinels': 'Other Sentinels',
  quorum: 'Quorum',
  'down-after-milliseconds': 'Down after (ms)',
  'failover-timeout': 'Failover timeout (ms)',
};

/** What a Sentinel knows about the instance: the master, its replicas and the other Sentinels. */
export function SentinelView({
  master,
  replicas,
  sentinels,
  quorumOk,
}: SentinelDiagnostic['data']) {
  return (
    <Stack sx={{ gap: 3 }}>
      <div>
        <Chip
          variant="outlined"
          color={quorumOk ? 'success' : 'error'}
          icon={quorumOk ? <CheckCircle /> : <ErrorIcon />}
          label={quorumOk ? 'A failover is possible' : 'Too few Sentinels for a failover'}
        />
      </div>
      <section aria-label="Master">
        <Typography component="h3" variant="subtitle2" sx={{ mb: 1 }}>
          Master
        </Typography>
        <KeyValueGrid
          items={[
            { label: 'Address', value: `${master['ip'] ?? '?'}:${master['port'] ?? '?'}` },
            ...Object.entries(masterProperties).map(([name, label]) => ({
              label,
              value: master[name] ?? 'Unknown',
            })),
          ]}
        />
      </section>
      <SentinelTable
        title="Replicas"
        columns={{
          flags: 'State',
          'master-link-status': 'Link to the master',
          'slave-repl-offset': 'Offset',
          'slave-priority': 'Priority',
        }}
        rows={replicas}
      />
      <SentinelTable
        title="Other Sentinels"
        columns={{ flags: 'State', 'last-ok-ping-reply': 'Last answer (ms ago)' }}
        rows={sentinels}
      />
    </Stack>
  );
}
