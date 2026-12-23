import Chip from '@mui/material/Chip';
import Stack from '@mui/material/Stack';
import type { ClusterCapabilities } from '@/api/generated';

interface CapabilityChipsProps {
  /** Null until an Agent has connected. */
  capabilities: ClusterCapabilities | null;
}

/** What is installed in a cluster, and therefore possible there. */
export function CapabilityChips({ capabilities }: CapabilityChipsProps) {
  if (capabilities === null) {
    return 'Unknown';
  }
  const { redisInstanceCrd, dragonflyCrd, certManagerCrd } = capabilities;
  const installed = [
    ...(redisInstanceCrd ? ['Redis'] : []),
    ...(dragonflyCrd ? ['Dragonfly'] : []),
    ...(certManagerCrd ? ['Certificates'] : []),
  ];
  return installed.length === 0 ? (
    'Nothing'
  ) : (
    <Stack
      component="span"
      direction="row"
      sx={{
        flexWrap: 'wrap',
        alignItems: 'center',
        alignContent: 'center',
        gap: 0.5,
        height: '100%',
      }}
    >
      {installed.map((label) => (
        <Chip key={label} component="span" label={label} variant="outlined" />
      ))}
    </Stack>
  );
}
