import Chip from '@mui/material/Chip';
import type { InstanceEnvironment } from '@/api/generated';

interface EnvironmentChipProps {
  environment: InstanceEnvironment;
}

/** An environment. Production stands out, because mistakes are expensive there. */
export function EnvironmentChip({ environment }: EnvironmentChipProps) {
  const { displayName, production } = environment;
  return production ? (
    <Chip label={`PROD · ${displayName}`} color="secondary" />
  ) : (
    <Chip label={displayName} variant="outlined" />
  );
}
