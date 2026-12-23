import { useId } from 'react';
import FormControl from '@mui/material/FormControl';
import FormControlLabel from '@mui/material/FormControlLabel';
import FormHelperText from '@mui/material/FormHelperText';
import Switch from '@mui/material/Switch';
import type { FieldPathByValue } from 'react-hook-form';
import type { InstanceValues } from './instanceValues';
import { useInstanceField } from './useInstanceField';

interface SwitchFieldProps {
  name: FieldPathByValue<InstanceValues, boolean>;
  label: string;
  /** Shown as long as nothing is wrong. */
  helperText: string;
  isDisabled?: boolean;
}

/** Something that is on or off. */
export function SwitchField({ name, label, helperText, isDisabled = false }: SwitchFieldProps) {
  const id = useId();
  const { field, error, choose } = useInstanceField(name);
  return (
    <FormControl error={error !== undefined} disabled={isDisabled}>
      <FormControlLabel
        label={label}
        control={
          <Switch
            name={name}
            checked={field.value}
            onChange={(_, isOn) => {
              choose(isOn);
            }}
            slotProps={{ input: { ref: field.ref, 'aria-describedby': id } }}
          />
        }
      />
      <FormHelperText id={id} sx={{ mx: 0 }}>
        {error ?? helperText}
      </FormHelperText>
    </FormControl>
  );
}
