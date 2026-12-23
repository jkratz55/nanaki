import { useId, type ReactNode } from 'react';
import MenuItem from '@mui/material/MenuItem';
import TextField from '@mui/material/TextField';
import type { FieldPathByValue } from 'react-hook-form';
import type { InstanceValues } from './instanceValues';
import { useInstanceField } from './useInstanceField';

/** Something that can be chosen. */
export interface Choice {
  value: string;
  label: string;
  isDisabled?: boolean;
}

interface ChoiceFieldProps {
  name: FieldPathByValue<InstanceValues, string>;
  label: string;
  choices: readonly Choice[];
  /** Shown as long as nothing is wrong. */
  helperText?: ReactNode;
  isDisabled?: boolean;
  /** Called instead of changing just this field. */
  onChoose?: (value: string) => void;
}

/** Chooses one of several values. */
export function ChoiceField({
  name,
  label,
  choices,
  helperText,
  isDisabled = false,
  onChoose,
}: ChoiceFieldProps) {
  const id = useId();
  const { field, error, choose } = useInstanceField(name);
  return (
    <TextField
      select
      fullWidth
      id={id}
      label={label}
      name={name}
      value={field.value}
      onChange={(event) => {
        (onChoose ?? choose)(event.target.value);
      }}
      onBlur={field.onBlur}
      inputRef={field.ref}
      disabled={isDisabled}
      error={error !== undefined}
      helperText={error ?? helperText}
    >
      {choices.map((choice) => (
        <MenuItem key={choice.value} value={choice.value} disabled={choice.isDisabled ?? false}>
          {choice.label}
        </MenuItem>
      ))}
    </TextField>
  );
}
