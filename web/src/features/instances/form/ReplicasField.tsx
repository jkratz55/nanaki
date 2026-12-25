import { useId } from 'react';
import FormControl from '@mui/material/FormControl';
import FormHelperText from '@mui/material/FormHelperText';
import FormLabel from '@mui/material/FormLabel';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import type { Engine } from '@/api/generated';
import { useInstanceField } from './useInstanceField';

interface ReplicasFieldProps {
  engine: Engine;
  /** The numbers that can be chosen. */
  allowed: readonly number[];
}

/** How many pods hold the data. */
export function ReplicasField({ engine, allowed }: ReplicasFieldProps) {
  const id = useId();
  const { field, error, choose } = useInstanceField('replicas');
  return (
    <FormControl error={error !== undefined}>
      <FormLabel id={id} sx={{ typography: 'body2', mb: 1 }}>
        Replicas
      </FormLabel>
      <ToggleButtonGroup
        exclusive
        size="small"
        aria-labelledby={id}
        value={field.value}
        onChange={(_, replicas: number | null) => {
          // Null if the current one is clicked again.
          if (replicas !== null) {
            choose(replicas);
          }
        }}
      >
        {allowed.map((replicas) => (
          <ToggleButton key={replicas} value={replicas} sx={{ px: 3 }}>
            {replicas}
          </ToggleButton>
        ))}
      </ToggleButtonGroup>
      <FormHelperText sx={{ mx: 0 }}>{error ?? explain(engine, field.value)}</FormHelperText>
    </FormControl>
  );
}

function explain(engine: Engine, replicas: number): string {
  if (replicas === 0) {
    return 'Choose an environment to see what is possible';
  }
  if (replicas === 1) {
    return engine === 'redis'
      ? 'One pod: the instance is unavailable whenever it is replaced'
      : 'One pod: the instance is unavailable whenever it is replaced, and loses all its data then unless it has snapshots';
  }
  const others = replicas === 2 ? '1 replica' : `${replicas - 1} replicas`;
  const failover = engine === 'redis' ? 'Sentinel promotes' : 'the operator promotes';
  return `1 primary and ${others}: ${failover} a replica if the primary fails`;
}
