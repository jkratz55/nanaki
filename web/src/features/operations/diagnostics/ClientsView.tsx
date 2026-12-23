import { useState } from 'react';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { GridColDef } from '@mui/x-data-grid';
import type { ClientConnection, ClientListDiagnostic } from '@/api/generated';
import { SearchField } from '@/components/SearchField';
import { formatCount, formatNumber } from '@/lib/format';
import { formatDuration } from '@/lib/time';
import { matches } from './matches';
import { ResultTable } from './ResultTable';

const seconds = (value: number) => formatDuration(value * 1000);

const columns: GridColDef<ClientConnection>[] = [
  { field: 'addr', headerName: 'Address', flex: 1, minWidth: 180 },
  { field: 'name', headerName: 'Name', flex: 1, minWidth: 140 },
  {
    field: 'ageSeconds',
    headerName: 'Connected for',
    type: 'number',
    width: 140,
    valueFormatter: seconds,
  },
  {
    field: 'idleSeconds',
    headerName: 'Idle for',
    type: 'number',
    width: 120,
    valueFormatter: seconds,
  },
  { field: 'db', headerName: 'Database', type: 'number', width: 90 },
  { field: 'cmd', headerName: 'Last command', width: 130 },
  { field: 'flags', headerName: 'Flags', width: 70 },
];

/** Who is connected to a server. */
export function ClientsView({ clients, total }: ClientListDiagnostic['data']) {
  const [search, setSearch] = useState('');
  const found = clients.filter(({ addr, name, cmd }) => matches(search, addr, name, cmd));
  return (
    <Stack sx={{ gap: 2 }}>
      <Stack direction="row" sx={{ flexWrap: 'wrap', alignItems: 'center', gap: 2 }}>
        <SearchField label="Search" value={search} onChange={setSearch} />
        <Typography variant="body2">
          {`${formatCount(total, 'client')} connected`}
          {found.length < total && `, ${formatNumber(found.length)} shown`}
        </Typography>
      </Stack>
      <ResultTable label="Clients" columns={columns} rows={found} empty="No clients found" />
    </Stack>
  );
}
