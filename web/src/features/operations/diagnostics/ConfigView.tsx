import { useState } from 'react';
import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { ConfigDiagnostic } from '@/api/generated';
import { SearchField } from '@/components/SearchField';
import { matches } from './matches';
import { PropertyTable } from './PropertyTable';
import { sortedEntries } from './sortedEntries';

/** What a server is configured with. */
export function ConfigView({ config }: ConfigDiagnostic['data']) {
  const [search, setSearch] = useState('');
  const properties = sortedEntries(config)
    .filter(([name, value]) => matches(search, name, value))
    .map(([name, value]) => ({ name, value }));
  return (
    <Stack sx={{ gap: 2 }}>
      <Box>
        <SearchField label="Search" value={search} onChange={setSearch} />
      </Box>
      {properties.length === 0 ? (
        <Typography variant="body2" color="textSecondary">
          Nothing found.
        </Typography>
      ) : (
        <PropertyTable label="Configuration" properties={properties} />
      )}
    </Stack>
  );
}
