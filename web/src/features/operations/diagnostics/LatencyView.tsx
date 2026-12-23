import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { GridColDef } from '@mui/x-data-grid';
import type { LatencyDiagnostic } from '@/api/generated';
import { CodeBlock } from '@/components/CodeBlock';
import { RelativeTime } from '@/components/RelativeTime';
import { TimeSeriesChart } from '@/components/TimeSeriesChart';
import { formatNumber } from '@/lib/format';
import { ResultTable } from './ResultTable';

type Latest = LatencyDiagnostic['data']['latest'][number] & { id: string };

type LatencyViewProps = LatencyDiagnostic['data'] & {
  /** The event of the history. */
  event: string | null;
};

const milliseconds = (value: number) => `${formatNumber(value)} ms`;

const columns: GridColDef<Latest>[] = [
  { field: 'event', headerName: 'Event', flex: 1, minWidth: 160 },
  {
    field: 'timestamp',
    headerName: 'Last seen',
    width: 160,
    renderCell: ({ row }) => <RelativeTime at={row.timestamp} />,
  },
  {
    field: 'latestMs',
    headerName: 'Latest',
    type: 'number',
    width: 120,
    valueFormatter: milliseconds,
  },
  {
    field: 'maxMs',
    headerName: 'Longest',
    type: 'number',
    width: 120,
    valueFormatter: milliseconds,
  },
];

/** What has held up a Redis server, for how long, and what it advises. */
export function LatencyView({ latest, doctor, history, event }: LatencyViewProps) {
  return (
    <Stack sx={{ gap: 2 }}>
      <ResultTable
        label="Latest events"
        columns={columns}
        rows={latest.map((entry) => ({ ...entry, id: entry.event }))}
        // By default, it records nothing. The report says so.
        empty="Redis has recorded nothing"
      />
      {history !== null && history.length > 0 && (
        <TimeSeriesChart
          title={`History of ${event ?? 'the event'}`}
          timestamps={history.map(({ timestamp }) => Date.parse(timestamp) / 1000)}
          series={[{ label: 'Duration', values: history.map(({ ms }) => ms) }]}
          formatValue={milliseconds}
        />
      )}
      {history?.length === 0 && (
        <Typography variant="body2" color="textSecondary">
          {`There is no history of ${event ?? 'the event'}.`}
        </Typography>
      )}
      <CodeBlock label="report" code={doctor} isProse />
    </Stack>
  );
}
