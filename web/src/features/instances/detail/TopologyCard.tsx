import { Fragment } from 'react';
import Chip from '@mui/material/Chip';
import LinearProgress from '@mui/material/LinearProgress';
import Stack from '@mui/material/Stack';
import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableContainer from '@mui/material/TableContainer';
import TableHead from '@mui/material/TableHead';
import TableRow from '@mui/material/TableRow';
import Typography from '@mui/material/Typography';
import type { InstanceDetail } from '@/api/generated';
import { DetailCard } from '@/components/DetailCard';
import { engineNames } from '@/components/engineNames';
import { toWords } from '@/lib/format';
import { PodRow } from './PodRow';

interface TopologyCardProps {
  instance: InstanceDetail;
}

const headings = ['Pod', 'Role', 'State', 'Restarts', 'Node', 'Started'];

/** The pods of the instance, and how far their replacement is. */
export function TopologyCard({ instance }: TopologyCardProps) {
  const { pods, engine, rollout } = instance;
  const groups = [
    { name: engineNames[engine], pods: pods.filter(({ component }) => component === 'engine') },
    { name: 'HAProxy', pods: pods.filter(({ component }) => component === 'proxy') },
  ].filter((group) => group.pods.length > 0);
  return (
    <DetailCard title="Pods">
      {rollout.inProgress && (
        <Stack role="status" sx={{ gap: 0.5, mb: 2 }}>
          <Typography variant="body2">
            {`Replacing pods: ${rollout.message === '' ? toWords(rollout.step) : rollout.message}`}
          </Typography>
          {!rollout.stalled && <LinearProgress aria-label="Replacing pods" />}
        </Stack>
      )}
      {groups.length === 0 ? (
        <Typography variant="body2" color="textSecondary">
          There are no pods.
        </Typography>
      ) : (
        <TableContainer>
          <Table size="small" aria-label="Pods">
            <TableHead>
              <TableRow>
                {headings.map((heading) => (
                  <TableCell key={heading}>{heading}</TableCell>
                ))}
              </TableRow>
            </TableHead>
            <TableBody>
              {groups.map((group) => (
                <Fragment key={group.name}>
                  <TableRow>
                    <TableCell component="th" scope="rowgroup" colSpan={headings.length}>
                      <Stack direction="row" sx={{ alignItems: 'center', gap: 1 }}>
                        {group.name}
                        <Chip
                          label={`${group.pods.filter(({ ready }) => ready).length} of ${group.pods.length} ready`}
                        />
                      </Stack>
                    </TableCell>
                  </TableRow>
                  {group.pods.map((pod) => (
                    <PodRow key={pod.name} pod={pod} />
                  ))}
                </Fragment>
              ))}
            </TableBody>
          </Table>
        </TableContainer>
      )}
    </DetailCard>
  );
}
