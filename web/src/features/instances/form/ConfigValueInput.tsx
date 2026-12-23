import { useId } from 'react';
import FormControlLabel from '@mui/material/FormControlLabel';
import MenuItem from '@mui/material/MenuItem';
import Switch from '@mui/material/Switch';
import TextField from '@mui/material/TextField';
import type { CatalogConfigKey } from '@/api/generated';
import { useInstanceField } from './useInstanceField';

interface ConfigValueInputProps {
  index: number;
  /** The setting. */
  name: string;
  /** What the catalog knows about it. Without that, the value stays as it is. */
  entry: CatalogConfigKey | undefined;
}

/** The value of a setting, with the input that suits its type. */
export function ConfigValueInput({ index, name, entry }: ConfigValueInputProps) {
  const id = useId();
  const { field, error, choose } = useInstanceField(`config.${index}.value`);
  if (entry?.valueType === 'bool') {
    return (
      <FormControlLabel
        label={field.value === 'true' ? 'On' : 'Off'}
        control={
          <Switch
            checked={field.value === 'true'}
            onChange={(_, isOn) => {
              choose(String(isOn));
            }}
            slotProps={{ input: { ref: field.ref, 'aria-label': name } }}
          />
        }
      />
    );
  }
  const isChoice = entry?.valueType === 'enum';
  const { ref, ...input } = field;
  return (
    <TextField
      {...input}
      inputRef={ref}
      id={id}
      fullWidth
      label={`Value of ${name}`}
      select={isChoice}
      disabled={entry === undefined}
      type={entry?.valueType === 'int' ? 'number' : 'text'}
      error={error !== undefined}
      helperText={error ?? describe(entry)}
      slotProps={{
        inputLabel: { shrink: true },
        htmlInput: { autoComplete: 'off', spellCheck: false },
      }}
    >
      {entry?.enumValues.map((value) => (
        <MenuItem key={value} value={value}>
          {value}
        </MenuItem>
      ))}
    </TextField>
  );
}

function describe(entry: CatalogConfigKey | undefined): string {
  const { min = null, max = null } = entry ?? {};
  return min !== null && max !== null ? `${min} to ${max}` : '';
}
