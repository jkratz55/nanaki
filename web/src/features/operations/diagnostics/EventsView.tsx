import InfoOutlined from '@mui/icons-material/InfoOutlined';
import Warning from '@mui/icons-material/Warning';
import Chip from '@mui/material/Chip';
import type { GridColDef } from '@mui/x-data-grid';
import type { EventsDiagnostic } from '@/api/generated';
import { RelativeTime } from '@/components/RelativeTime';
import { ResultTable } from './ResultTable';

type Event = EventsDiagnostic['data']['events'][number] & { id: number };

const columns: GridColDef<Event>[] = [
  {
    field: 'type',
    headerName: 'Type',
    width: 110,
    renderCell: ({ row: { type } }) => (
      <Chip
        variant="outlined"
        color={type === 'Normal' ? 'default' : 'warning'}
        icon={type === 'Normal' ? <InfoOutlined /> : <Warning />}
        label={type}
      />
    ),
  },
  { field: 'reason', headerName: 'Reason', width: 130 },
  { field: 'object', headerName: 'Object', width: 200 },
  { field: 'message', headerName: 'Message', flex: 1, minWidth: 260, sortable: false },
  { field: 'count', headerName: 'Count', type: 'number', width: 70 },
  {
    field: 'lastSeen',
    headerName: 'Last seen',
    width: 120,
    renderCell: ({ row: { lastSeen } }) => lastSeen !== null && <RelativeTime at={lastSeen} />,
  },
];

/** What Kubernetes has reported, the latest first. */
export function EventsView({ events }: EventsDiagnostic['data']) {
  return (
    <ResultTable
      label="Events"
      columns={columns}
      rows={events.map((event, id) => ({ ...event, id }))}
      empty="Kubernetes has reported nothing in the last hour"
    />
  );
}
