import { useId } from 'react';
import MenuItem from '@mui/material/MenuItem';
import TextField from '@mui/material/TextField';

const anyValue = '';

interface SelectFieldProps<T extends string> {
  label: string;
  value: T | null;
  options: readonly { value: T; label: string }[];
  /** Called with null if the user does not care. */
  onChange: (value: T | null) => void;
}

/** Chooses one of several values to filter by, or all of them. */
export function SelectField<T extends string>({
  label,
  value,
  options,
  onChange,
}: SelectFieldProps<T>) {
  const id = useId();
  // The options may still be loading, or the value may no longer exist.
  const isKnown = options.some((option) => option.value === value);
  return (
    <TextField
      select
      id={id}
      label={label}
      value={value ?? anyValue}
      onChange={(event) => {
        onChange(options.find((option) => option.value === event.target.value)?.value ?? null);
      }}
      sx={{ minWidth: (theme) => theme.spacing(20) }}
      slotProps={{ inputLabel: { shrink: true }, select: { displayEmpty: true } }}
    >
      <MenuItem value={anyValue}>All</MenuItem>
      {value !== null && !isKnown && <MenuItem value={value}>…</MenuItem>}
      {options.map((option) => (
        <MenuItem key={option.value} value={option.value}>
          {option.label}
        </MenuItem>
      ))}
    </TextField>
  );
}
