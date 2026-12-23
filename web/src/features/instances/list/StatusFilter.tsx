import { useId } from 'react';
import Checkbox from '@mui/material/Checkbox';
import FormControl from '@mui/material/FormControl';
import InputLabel from '@mui/material/InputLabel';
import ListItemText from '@mui/material/ListItemText';
import MenuItem from '@mui/material/MenuItem';
import Select from '@mui/material/Select';
import type { InstanceStatus } from '@/api/generated';
import { statuses } from '@/components/statuses';

interface StatusFilterProps {
  value: readonly InstanceStatus[];
  options: readonly InstanceStatus[];
  onChange: (value: InstanceStatus[]) => void;
}

/** Chooses any number of statuses. None means all. */
export function StatusFilter({ value, options, onChange }: StatusFilterProps) {
  const id = useId();
  return (
    <FormControl
      size="small"
      sx={(theme) => ({ minWidth: theme.spacing(20), maxWidth: theme.spacing(35) })}
    >
      <InputLabel id={id} shrink>
        Status
      </InputLabel>
      <Select
        multiple
        displayEmpty
        notched
        labelId={id}
        label="Status"
        value={[...value]}
        onChange={(event) => {
          const chosen = event.target.value;
          onChange(options.filter((status) => chosen.includes(status)));
        }}
        renderValue={(chosen) =>
          chosen.length === 0 ? 'All' : chosen.map((status) => statuses[status].label).join(', ')
        }
      >
        {options.map((status) => (
          <MenuItem key={status} value={status} dense>
            <Checkbox checked={value.includes(status)} size="small" edge="start" tabIndex={-1} />
            <ListItemText primary={statuses[status].label} />
          </MenuItem>
        ))}
      </Select>
    </FormControl>
  );
}
