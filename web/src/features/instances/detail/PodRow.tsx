import Chip from '@mui/material/Chip';
import Stack from '@mui/material/Stack';
import TableCell from '@mui/material/TableCell';
import TableRow from '@mui/material/TableRow';
import Typography from '@mui/material/Typography';
import type { InstancePod } from '@/api/generated';
import { RelativeTime } from '@/components/RelativeTime';

interface PodRowProps {
  pod: InstancePod;
}

/** One pod in the table of pods. */
export function PodRow({ pod }: PodRowProps) {
  const { name, role, ready, upToDate, waitingReason, restarts, node, startedAt } = pod;
  return (
    <TableRow>
      <TableCell sx={{ fontFamily: (theme) => theme.typography.fontFamilyCode }}>{name}</TableCell>
      <TableCell>
        {role === 'master' && <Chip label="Master" color="primary" />}
        {role === 'replica' && <Chip label="Replica" variant="outlined" />}
      </TableCell>
      <TableCell>
        <Stack direction="row" sx={{ alignItems: 'center', gap: 1 }}>
          <Chip
            label={ready ? 'Ready' : 'Not ready'}
            color={ready ? 'success' : 'warning'}
            variant="outlined"
          />
          {!upToDate && <Chip label="To be replaced" variant="outlined" />}
          {waitingReason !== '' && <Typography variant="body2">{waitingReason}</Typography>}
        </Stack>
      </TableCell>
      <TableCell>{restarts}</TableCell>
      <TableCell>{node === '' ? 'Not assigned' : node}</TableCell>
      <TableCell>{startedAt === null ? '–' : <RelativeTime at={startedAt} />}</TableCell>
    </TableRow>
  );
}
