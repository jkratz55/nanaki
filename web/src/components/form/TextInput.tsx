import { useId, type ReactNode } from 'react';
import TextField from '@mui/material/TextField';
import type { FieldPathByValue, FieldValues } from 'react-hook-form';
import { useFormField } from './useFormField';

interface TextInputProps<Values extends FieldValues> {
  name: FieldPathByValue<Values, string>;
  label: string;
  /** Shown as long as nothing is wrong. */
  helperText?: ReactNode;
  placeholder?: string;
  /** Whether there may be several lines. */
  isMultiline?: boolean;
  /** Whether it is something technical, such as a host or a pattern. */
  isCode?: boolean;
  isDisabled?: boolean;
  hasFocus?: boolean;
}

/** A text. */
export function TextInput<Values extends FieldValues>({
  name,
  label,
  helperText,
  placeholder,
  isMultiline = false,
  isCode = false,
  isDisabled = false,
  hasFocus = false,
}: TextInputProps<Values>) {
  const id = useId();
  const { field, error } = useFormField<string>(name);
  return (
    <TextField
      id={id}
      label={label}
      name={name}
      value={field.value}
      onChange={field.onChange}
      onBlur={field.onBlur}
      inputRef={field.ref}
      disabled={isDisabled}
      error={error !== undefined}
      helperText={error ?? helperText}
      placeholder={placeholder}
      multiline={isMultiline}
      autoFocus={hasFocus}
      fullWidth
      // Not the whole frame: its gap for the label has the width of the label in this font.
      {...(isCode && {
        sx: {
          '& .MuiInputBase-input': { fontFamily: (theme) => theme.typography.fontFamilyCode },
        },
      })}
      slotProps={{
        ...(placeholder !== undefined && { inputLabel: { shrink: true } }),
        htmlInput: {
          autoComplete: 'off',
          ...(isCode && { autoCapitalize: 'off', spellCheck: false }),
        },
      }}
    />
  );
}
