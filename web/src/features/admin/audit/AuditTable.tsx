import ReceiptLong from '@mui/icons-material/ReceiptLong';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import Table from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableContainer from '@mui/material/TableContainer';
import TableHead from '@mui/material/TableHead';
import TablePagination from '@mui/material/TablePagination';
import TableRow from '@mui/material/TableRow';
import type { AuditEntry } from '@/api/generated';
import { EmptyState } from '@/components/EmptyState';
import { AuditRow } from './AuditRow';
import { isFiltered, type AuditView } from './auditView';

interface AuditTableProps {
  entries: readonly AuditEntry[];
  total: number;
  view: AuditView;
  onViewChange: (view: { page: number; pageSize: number }) => void;
  /** Changes parameters of the address. */
  onChange: (change: Record<string, string | null>) => void;
}

const noFilters = {
  actor: null,
  action: null,
  about: null,
  outcome: null,
  team: null,
  instance: null,
  from: null,
  until: null,
};

/** The entries of the current page, the latest first. Each can be opened. */
export function AuditTable({ entries, total, view, onViewChange, onChange }: AuditTableProps) {
  if (total === 0) {
    return (
      <Card>
        <EmptyState
          icon={<ReceiptLong />}
          title={isFiltered(view) ? 'No entry matches' : 'There are no entries yet'}
          {...(isFiltered(view) && {
            action: (
              <Button
                onClick={() => {
                  onChange(noFilters);
                }}
              >
                Show all entries
              </Button>
            ),
          })}
        />
      </Card>
    );
  }
  return (
    <Card>
      <TableContainer>
        <Table size="small" aria-label="Audit log">
          <TableHead>
            <TableRow>
              <TableCell padding="checkbox" />
              <TableCell>Time</TableCell>
              <TableCell>Who</TableCell>
              <TableCell>Action</TableCell>
              <TableCell>About</TableCell>
              <TableCell>Outcome</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {entries.map((entry) => (
              <AuditRow
                key={entry.id}
                entry={entry}
                onChooseInstance={(instance) => {
                  onChange({ ...noFilters, instance });
                }}
              />
            ))}
          </TableBody>
        </Table>
      </TableContainer>
      <TablePagination
        component="div"
        count={total}
        page={view.page - 1}
        rowsPerPage={view.pageSize}
        rowsPerPageOptions={[25, 50, 100]}
        onPageChange={(_, page) => {
          onViewChange({ page: page + 1, pageSize: view.pageSize });
        }}
        onRowsPerPageChange={(event) => {
          onViewChange({ page: 1, pageSize: Number(event.target.value) });
        }}
      />
    </Card>
  );
}
