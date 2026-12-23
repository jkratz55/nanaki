import { useState } from 'react';
import ExpandMore from '@mui/icons-material/ExpandMore';
import Accordion from '@mui/material/Accordion';
import AccordionDetails from '@mui/material/AccordionDetails';
import AccordionSummary from '@mui/material/AccordionSummary';
import Box from '@mui/material/Box';
import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import Typography from '@mui/material/Typography';
import type { InfoDiagnostic } from '@/api/generated';
import { CodeBlock } from '@/components/CodeBlock';
import { SearchField } from '@/components/SearchField';
import { matches } from './matches';
import { PropertyTable } from './PropertyTable';
import { sortedEntries } from './sortedEntries';

/** What a server says about itself, by section. */
export function InfoView({ sections, raw }: InfoDiagnostic['data']) {
  const [search, setSearch] = useState('');
  const [isRaw, setIsRaw] = useState(false);
  const [open, setOpen] = useState<readonly string[]>([]);
  const isSearching = search.trim() !== '';
  const found = sortedEntries(sections)
    .map(([name, values]) => ({
      name,
      properties: sortedEntries(values)
        // Whoever searches for a section wants all of it.
        .filter(([key, value]) => matches(search, name, key, value))
        .map(([key, value]) => ({ name: key, value })),
    }))
    .filter(({ properties }) => !isSearching || properties.length > 0);
  return (
    <Stack sx={{ gap: 2 }}>
      <Stack direction="row" sx={{ flexWrap: 'wrap', alignItems: 'center', gap: 2 }}>
        {!isRaw && <SearchField label="Search" value={search} onChange={setSearch} />}
        <FormControlLabel
          label="As the server wrote it"
          control={
            <Switch
              checked={isRaw}
              onChange={(event) => {
                setIsRaw(event.target.checked);
              }}
            />
          }
        />
      </Stack>
      {isRaw ? (
        <CodeBlock label="info" code={raw} />
      ) : (
        <Box>
          {found.length === 0 && (
            <Typography variant="body2" color="textSecondary">
              Nothing found.
            </Typography>
          )}
          {found.map(({ name, properties }) => (
            <Accordion
              key={name}
              variant="outlined"
              disableGutters
              expanded={isSearching || open.includes(name)}
              onChange={(_, isOpen) => {
                setOpen(isOpen ? [...open, name] : open.filter((each) => each !== name));
              }}
              slotProps={{ transition: { unmountOnExit: true } }}
            >
              <AccordionSummary expandIcon={<ExpandMore />}>{name}</AccordionSummary>
              <AccordionDetails sx={{ p: 0 }}>
                <PropertyTable label={name} properties={properties} />
              </AccordionDetails>
            </Accordion>
          ))}
        </Box>
      )}
    </Stack>
  );
}
