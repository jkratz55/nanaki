import InputAdornment from '@mui/material/InputAdornment';
import TextField from '@mui/material/TextField';
import { CopyButton } from './CopyButton';

interface CopyFieldProps {
  label: string;
  value: string;
}

/** A value to copy, such as a host name. */
export function CopyField({ label, value }: CopyFieldProps) {
  return (
    <TextField
      label={label}
      value={value}
      fullWidth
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
