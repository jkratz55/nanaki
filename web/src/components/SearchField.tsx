import { useEffect, useEffectEvent, useState } from 'react';
import Search from '@mui/icons-material/Search';
import InputAdornment from '@mui/material/InputAdornment';
import TextField from '@mui/material/TextField';

const delayMs = 300;

interface SearchFieldProps {
  label: string;
  value: string;
  /** Called when the user has stopped typing for a moment. */
  onChange: (value: string) => void;
}

/** A field to search for something. */
export function SearchField({ label, value, onChange }: SearchFieldProps) {
  // What has been typed but not yet passed on.
  const [draft, setDraft] = useState<string | null>(null);
  if (draft === value) {
    setDraft(null);
  }
  const passOn = useEffectEvent(onChange);
  useEffect(() => {
    if (draft === null) {
      return;
    }
    const timer = window.setTimeout(() => {
      passOn(draft);
    }, delayMs);
    return () => {
      window.clearTimeout(timer);
    };
  }, [draft]);
  return (
    <TextField
      type="search"
      label={label}
      value={draft ?? value}
      onChange={(event) => {
        setDraft(event.target.value);
      }}
      slotProps={{
        input: {
          startAdornment: (
            <InputAdornment position="start">
              <Search fontSize="small" />
            </InputAdornment>
          ),
        },
        htmlInput: { maxLength: 100 },
      }}
    />
  );
}
