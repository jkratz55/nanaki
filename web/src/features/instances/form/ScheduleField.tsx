import { useId, useState } from 'react';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import { describeCron } from '@/lib/cron';
import { useInstanceField } from './useInstanceField';

const custom = 'custom';
const presets = [
  { cron: '', label: 'On shutdown only' },
  { cron: '0 * * * *', label: 'Every hour' },
  { cron: '0 */6 * * *', label: 'Every 6 hours' },
  { cron: '0 3 * * *', label: 'Every day at 03:00 UTC' },
];

/** When Dragonfly saves its data: one of the usual schedules, or any cron expression. */
export function ScheduleField() {
  const id = useId();
  const { field, error, choose } = useInstanceField('snapshotCron');
  const [isCustom, setIsCustom] = useState(() => presets.every(({ cron }) => cron !== field.value));
  return (
    <Stack direction={{ xs: 'column', sm: 'row' }} sx={{ gap: 2 }}>
      <TextField
        select
        fullWidth
        id={id}
        label="Schedule"
        value={isCustom ? custom : field.value}
        onChange={(event) => {
          const chosen = event.target.value;
          setIsCustom(chosen === custom);
          if (chosen !== custom) {
            choose(chosen);
          }
        }}
        helperText="Data is also saved whenever a pod stops, and loaded when it starts"
        slotProps={{ inputLabel: { shrink: true }, select: { displayEmpty: true } }}
      >
        {presets.map(({ cron, label }) => (
          <MenuItem key={cron} value={cron}>
            {label}
          </MenuItem>
        ))}
        <MenuItem value={custom}>Custom</MenuItem>
      </TextField>
      {isCustom && (
        <TextField
          {...field}
          fullWidth
          id={`${id}-cron`}
          label="Cron expression"
          placeholder="0 */6 * * *"
          error={error !== undefined}
          helperText={
            error ?? describeCron(field.value) ?? 'Minute, hour, day, month, weekday, in UTC'
          }
          slotProps={{
            inputLabel: { shrink: true },
            htmlInput: { autoComplete: 'off', spellCheck: false },
          }}
        />
      )}
    </Stack>
  );
}
