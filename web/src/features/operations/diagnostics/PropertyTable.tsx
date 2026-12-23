import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableRow from '@mui/material/TableRow';

interface PropertyTableProps {
  /** What the properties belong to, for screen readers. */
  label: string;
  /** Names, how they are nested, and values. A group has no value. */
  properties: readonly { name: string; value: string | null; depth?: number }[];
}

/** Properties and their values as a server names them. */
export function PropertyTable({ label, properties }: PropertyTableProps) {
  return (
    <Table size="small" aria-label={label} sx={{ tableLayout: 'fixed' }}>
      <TableBody>
        {properties.map(({ name, value, depth = 0 }, index) => (
          <TableRow key={`${index}-${name}`}>
            <TableCell
              component="th"
              scope="row"
              sx={{
                color: value === null ? 'text.primary' : 'text.secondary',
                overflowWrap: 'anywhere',
                pl: 2 + 3 * depth,
              }}
            >
              {name}
            </TableCell>
            <TableCell
              sx={{
                fontFamily: (theme) => theme.typography.fontFamilyCode,
                overflowWrap: 'anywhere',
              }}
            >
              {value}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
