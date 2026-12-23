import CheckCircle from '@mui/icons-material/CheckCircle';
import ErrorIcon from '@mui/icons-material/Error';
import Chip from '@mui/material/Chip';
import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableContainer from '@mui/material/TableContainer';
import TableHead from '@mui/material/TableHead';
import TableRow from '@mui/material/TableRow';
import type { PingDiagnostic } from '@/api/generated';
import { formatNumber } from '@/lib/format';

/** Whether each pod answers, and how fast. */
export function PingView({ pods }: PingDiagnostic['data']) {
  return (
    <TableContainer>
      <Table size="small" aria-label="Pods">
        <TableHead>
          <TableRow>
            <TableCell>Pod</TableCell>
            <TableCell>Role</TableCell>
            <TableCell>State</TableCell>
            <TableCell align="right">Time to answer</TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {pods.map(({ pod, role, reachable, latencyMicros }) => (
            <TableRow key={pod}>
              <TableCell component="th" scope="row">
                {pod}
              </TableCell>
              <TableCell>{role}</TableCell>
              <TableCell>
                <Chip
                  variant="outlined"
                  color={reachable ? 'success' : 'error'}
                  icon={reachable ? <CheckCircle /> : <ErrorIcon />}
                  label={reachable ? 'Answers' : 'Does not answer'}
                />
              </TableCell>
              <TableCell align="right">
                {latencyMicros !== null && `${formatNumber(latencyMicros / 1000)} ms`}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </TableContainer>
  );
}
