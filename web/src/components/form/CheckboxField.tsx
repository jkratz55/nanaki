import Checkbox from '@mui/material/Checkbox';
import FormControl from '@mui/material/FormControl';
import FormControlLabel from '@mui/material/FormControlLabel';
import FormHelperText from '@mui/material/FormHelperText';
import type { FieldPathByValue, FieldValues } from 'react-hook-form';
import { useFormField } from './useFormField';

interface CheckboxFieldProps<Values extends FieldValues> {
  name: FieldPathByValue<Values, boolean>;
  /** What the user confirms. */
  label: string;
}

/** Something that the user has to confirm. */
export function CheckboxField<Values extends FieldValues>({
  name,
  label,
}: CheckboxFieldProps<Values>) {
  const { field, error, choose } = useFormField<boolean>(name);
  return (
    <FormControl error={error !== undefined}>
      <FormControlLabel
        label={label}
        control={
          <Checkbox
            name={name}
            checked={field.value}
            onChange={(_, isChecked) => {
              choose(isChecked);
            }}
            slotProps={{ input: { ref: field.ref } }}
          />
        }
      />
      {error !== undefined && <FormHelperText sx={{ mx: 0 }}>{error}</FormHelperText>}
    </FormControl>
  );
}
