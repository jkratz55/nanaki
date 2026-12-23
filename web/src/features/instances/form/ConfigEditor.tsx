import { useState } from 'react';
import ExpandMore from '@mui/icons-material/ExpandMore';
import Accordion from '@mui/material/Accordion';
import AccordionDetails from '@mui/material/AccordionDetails';
import AccordionSummary from '@mui/material/AccordionSummary';
import Autocomplete from '@mui/material/Autocomplete';
import ListItemText from '@mui/material/ListItemText';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { useFieldArray, useFormState } from 'react-hook-form';
import type { CatalogConfigKey, Engine } from '@/api/generated';
import { engineNames } from '@/components/engineNames';
import { ConfigRow } from './ConfigRow';
import { configKeysOf } from './formCatalog';
import { useInstanceForm } from './InstanceFormContext';
import type { InstanceValues } from './instanceValues';

interface ConfigEditorProps {
  engine: Engine;
}

/** Settings of the engine. Each of those that are allowed can be added once. */
export function ConfigEditor({ engine }: ConfigEditorProps) {
  const { catalog } = useInstanceForm();
  const { fields, append, remove } = useFieldArray<InstanceValues, 'config'>({ name: 'config' });
  const { errors, isSubmitted } = useFormState<InstanceValues>({ name: 'config' });
  const [isOpen, setIsOpen] = useState(fields.length > 0);
  const [search, setSearch] = useState('');
  const known = configKeysOf(catalog, engine);
  const used = new Set(fields.map(({ key }) => key));
  const count = fields.length === 0 ? '' : ` (${fields.length})`;
  return (
    <Accordion
      // Nobody could find a mistake in a closed section.
      expanded={isOpen || (isSubmitted && errors.config !== undefined)}
      onChange={(_, open) => {
        setIsOpen(open);
      }}
      variant="outlined"
      disableGutters
    >
      <AccordionSummary expandIcon={<ExpandMore />} sx={{ px: 3 }}>
        <Typography variant="subtitle1" component="span">
          {`Advanced configuration${count}`}
        </Typography>
      </AccordionSummary>
      <AccordionDetails sx={{ px: 3, pb: 3 }}>
        <Stack sx={{ gap: 2 }}>
          {fields.map(({ id, key }, index) => (
            <ConfigRow
              key={id}
              index={index}
              name={key}
              entry={known.get(key)}
              onRemove={() => {
                remove(index);
              }}
            />
          ))}
          <Autocomplete
            // It only adds rows, and forgets what was chosen.
            value={null}
            inputValue={search}
            onInputChange={(_, text, reason) => {
              setSearch(reason === 'input' ? text : '');
            }}
            onChange={(_, entry) => {
              if (entry !== null) {
                append({ key: entry.key, value: firstValue(entry) }, { shouldFocus: false });
              }
            }}
            options={[...known.values()].filter(({ key }) => !used.has(key))}
            getOptionLabel={({ key }) => key}
            renderOption={({ key, ...props }, entry) => (
              <li key={key} {...props}>
                <ListItemText primary={entry.key} secondary={entry.description} />
              </li>
            )}
            noOptionsText="No such setting"
            renderInput={(params) => (
              <TextField
                {...params}
                label="Add a setting"
                helperText={`Everything else keeps the default of ${engineNames[engine]} or Nanaki`}
              />
            )}
          />
        </Stack>
      </AccordionDetails>
    </Accordion>
  );
}

/** A switch has no state for "not chosen yet", unlike the other inputs. */
function firstValue({ valueType }: CatalogConfigKey): string {
  return valueType === 'bool' ? 'true' : '';
}
