import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import type { GridColDef } from '@mui/x-data-grid';
import type { SlowlogDiagnostic, SlowlogEntry } from '@/api/generated';
import { RelativeTime } from '@/components/RelativeTime';
import { formatCount, formatNumber } from '@/lib/format';
import { ResultTable } from './ResultTable';

const columns: GridColDef<SlowlogEntry>[] = [
  {
    field: 'timestamp',
    headerName: 'Time',
    width: 140,
    renderCell: ({ row }) => <RelativeTime at={row.timestamp} />,
  },
  {
    field: 'durationMicros',
    headerName: 'Duration',
    type: 'number',
    width: 120,
    valueFormatter: (value: number) => `${formatNumber(value / 1000)} ms`,
  },
  {
    field: 'command',
    headerName: 'Command',
    flex: 1,
    minWidth: 240,
    sortable: false,
    renderCell: ({ row }) => (
      <Box component="code" sx={{ fontFamily: (theme) => theme.typography.fontFamilyCode }}>
        {row.command.join(' ')}
      </Box>
    ),
  },
  {
    field: 'clientAddr',
    headerName: 'Client',
    width: 220,
    valueGetter: (_, { clientName, clientAddr }) =>
      [clientName, clientAddr].filter((text) => text !== '').join(' · '),
  },
];

/** The commands that took long, the latest first. */
export function SlowlogView({ length, entries }: SlowlogDiagnostic['data']) {
  return (
    <div>
      <Typography variant="body2" sx={{ mb: 1 }}>
        {`${formatCount(length, 'slow command')} recorded, ${formatNumber(entries.length)} shown`}
      </Typography>
      <ResultTable
        label="Slow commands"
        columns={columns}
        rows={entries}
        empty="No command has taken long"
      />
    </div>
  );
}
