import MenuItem from '@mui/material/MenuItem';
import TextField from '@mui/material/TextField';
import type { InstancePod } from '@/api/generated';

interface PodFieldProps {
  pods: readonly InstancePod[];
  /** Whether a pod has to be chosen. Otherwise, there is an option for the current master. */
  isRequired: boolean;
  /** The name of a pod, or empty for the master. */
  value: string;
  onChange: (pod: string) => void;
}

/** Chooses the pod to look at. */
export function PodField({ pods, isRequired, value, onChange }: PodFieldProps) {
  // The pod may have been replaced by one with another name.
  const isKnown = value === '' || pods.some(({ name }) => name === value);
  return (
    <TextField
      select
      label="Pod"
      value={value}
      onChange={(event) => {
        onChange(event.target.value);
      }}
      sx={{ minWidth: (theme) => theme.spacing(28) }}
      slotProps={{ inputLabel: { shrink: true }, select: { displayEmpty: true } }}
    >
      {isRequired ? (
        pods.length === 0 && <MenuItem value="">There are no pods</MenuItem>
      ) : (
        <MenuItem value="">The master</MenuItem>
      )}
      {!isKnown && <MenuItem value={value}>{value}</MenuItem>}
      {pods.map(({ name, role }) => (
        <MenuItem key={name} value={name}>
          {role === null ? name : `${name} (${role})`}
        </MenuItem>
      ))}
    </TextField>
  );
}
