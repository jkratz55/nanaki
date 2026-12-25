import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableContainer from '@mui/material/TableContainer';
import TableHead from '@mui/material/TableHead';
import TableRow from '@mui/material/TableRow';
import Typography from '@mui/material/Typography';
import type { ChangeRequest } from '@/api/generated';
import { ChangeConsequences } from './ChangeConsequences';
import { formatValue, labelOf } from './specFields';

interface SpecDiffProps {
  change: ChangeRequest;
}

/** What a change request changes: before and after, or everything about a new instance. */
export function SpecDiff({ change }: SpecDiffProps) {
  return (
    <Stack sx={{ gap: 2 }}>
      <Differences change={change} />
      <ChangeConsequences change={change} />
    </Stack>
  );
}

function Differences({ change: { type, diff, consequences, instance } }: SpecDiffProps) {
  if (type === 'delete') {
    return (
      <Alert severity="error">
        {`${instance.name} will be deleted, with all its data and volumes. This cannot be undone.`}
      </Alert>
    );
  }
  if (diff.length === 0) {
    return (
      <Typography variant="body2" color="textSecondary">
        {consequences.some(({ code }) => code === 'manual_edits_overwritten')
          ? 'The configuration stays the same. The manifests are written anew: with the current settings of the environment, and without what was edited in the fleet repository by hand.'
          : 'The configuration stays the same. The manifests are written anew, with the current settings of the environment.'}
      </Typography>
    );
  }
  const isUpdate = type === 'update';
  return (
    <TableContainer>
      <Table size="small" aria-label="What changes">
        <TableHead>
          <TableRow>
            <TableCell>Field</TableCell>
            {isUpdate && <TableCell>Before</TableCell>}
            <TableCell>{isUpdate ? 'After' : 'Value'}</TableCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {diff.map(({ field, from, to }) => (
            <TableRow key={field}>
              <TableCell component="th" scope="row">
                {labelOf(field)}
              </TableCell>
              {isUpdate && (
                <TableCell sx={{ color: 'text.secondary' }}>{formatValue(field, from)}</TableCell>
              )}
              <TableCell>
                <Box
                  component="span"
                  sx={{ fontWeight: isUpdate ? 'fontWeightMedium' : undefined }}
                >
                  {formatValue(field, to)}
                </Box>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </TableContainer>
  );
}
