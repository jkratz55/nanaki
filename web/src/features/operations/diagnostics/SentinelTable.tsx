import { useId } from 'react';
import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableContainer from '@mui/material/TableContainer';
import TableHead from '@mui/material/TableHead';
import TableRow from '@mui/material/TableRow';
import Typography from '@mui/material/Typography';

interface SentinelTableProps {
  title: string;
  /** The names that Sentinel uses, with what to call them. */
  columns: Record<string, string>;
  rows: readonly Record<string, string>[];
}

/** Servers as Sentinel describes them. */
export function SentinelTable({ title, columns, rows }: SentinelTableProps) {
  const id = useId();
  return (
    <div>
      <Typography id={id} component="h3" variant="subtitle2">
        {title}
      </Typography>
      <TableContainer>
        <Table size="small" aria-labelledby={id}>
          <TableHead>
            <TableRow>
              {['Address', ...Object.values(columns)].map((heading) => (
                <TableCell key={heading}>{heading}</TableCell>
              ))}
            </TableRow>
          </TableHead>
          <TableBody>
            {rows.length === 0 && (
              <TableRow>
                <TableCell colSpan={Object.keys(columns).length + 1}>None</TableCell>
              </TableRow>
            )}
            {rows.map((row, index) => (
              <TableRow key={index}>
                <TableCell component="th" scope="row">
                  {`${row['ip'] ?? '?'}:${row['port'] ?? '?'}`}
                </TableCell>
                {Object.keys(columns).map((name) => (
                  <TableCell key={name}>{row[name] ?? ''}</TableCell>
                ))}
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </TableContainer>
    </div>
  );
}
