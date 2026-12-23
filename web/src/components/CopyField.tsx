import InputAdornment from '@mui/material/InputAdornment';
import TextField from '@mui/material/TextField';
import { CopyButton } from './CopyButton';

interface CopyFieldProps {
  label: string;
  value: string;
}

/** A value to copy, such as a host name. A long one is wrapped, because its end may matter most. */
export function CopyField({ label, value }: CopyFieldProps) {
  return (
    <TextField
      label={label}
      value={value}
      fullWidth
      multiline
      slotProps={{
        input: {
          readOnly: true,
          sx: { fontFamily: (theme) => theme.typography.fontFamilyCode },
          endAdornment: (
            <InputAdornment position="end">
              <CopyButton text={value} label={label.toLowerCase()} />
            </InputAdornment>
          ),
        },
      }}
    />
  );
}
