import { useId } from 'react';
import InputAdornment from '@mui/material/InputAdornment';
import TextField from '@mui/material/TextField';
import type { FieldPathByValue, FieldValues } from 'react-hook-form';
import { useFormField } from './useFormField';

interface NumberFieldProps<Values extends FieldValues> {
  name: FieldPathByValue<Values, number | null>;
  label: string;
  unit?: string;
  min?: number | undefined;
  max?: number | undefined;
  step?: number | undefined;
  /** What applies if the field is empty. */
  fallback?: number | undefined;
  /** Shown as long as nothing is wrong. */
  helperText?: string;
  isDisabled?: boolean;
}

/** A number, or null while the field is empty. */
export function NumberField<Values extends FieldValues>({
  name,
  label,
  unit,
  min,
  max,
  step,
  fallback,
  helperText,
  isDisabled = false,
}: NumberFieldProps<Values>) {
  const id = useId();
  const { field, error } = useFormField<number | null>(name);
  return (
    <TextField
      type="number"
      id={id}
      label={label}
      name={name}
      value={field.value ?? ''}
      onChange={(event) => {
        const text = event.target.value;
        field.onChange(text === '' ? null : Number(text));
      }}
      onBlur={field.onBlur}
      inputRef={field.ref}
      disabled={isDisabled}
      error={error !== undefined}
      helperText={error ?? helperText}
      placeholder={fallback?.toString()}
      slotProps={{
        inputLabel: { shrink: true },
        htmlInput: { min, max, step },
        ...(unit !== undefined && {
          input: { endAdornment: <InputAdornment position="end">{unit}</InputAdornment> },
        }),
      }}
    />
  );
}
