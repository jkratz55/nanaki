import { useState } from 'react';
import TextField from '@mui/material/TextField';
import { isDay } from './auditView';

interface DayFieldProps {
  label: string;
  /** Such as "2026-07-30", or empty. */
  value: string;
  /** Called with a whole day, or an empty text if the user does not care. */
  onChange: (day: string) => void;
}

/** Chooses a day. */
export function DayField({ label, value, onChange }: DayFieldProps) {
  // What is not a sensible day yet, because the user is still typing.
  const [draft, setDraft] = useState<string | null>(null);
  return (
    <TextField
      type="date"
      label={label}
      value={draft ?? value}
      onChange={(event) => {
        const day = event.target.value;
        if (day === '' || isDay(day)) {
          setDraft(null);
          onChange(day);
        } else {
          setDraft(day);
        }
      }}
      slotProps={{ inputLabel: { shrink: true } }}
    />
  );
}
