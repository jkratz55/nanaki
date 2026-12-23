import { DataGrid, type GridColDef, type GridValidRowModel } from '@mui/x-data-grid';

interface ResultTableProps<Row extends GridValidRowModel> {
  /** What the table contains, for screen readers. */
  label: string;
  columns: readonly GridColDef<Row>[];
  /** They stay in this order until the user sorts them. */
  rows: readonly Row[];
  /** Shown if there are no rows. */
  empty: string;
}

const smallestPage = 25;
const pageSizes = [smallestPage, 50, 100];

/** A table of which all rows are here already, so the browser sorts them. */
export function ResultTable<Row extends GridValidRowModel & { id: string | number }>({
  label,
  columns,
  rows,
  empty,
}: ResultTableProps<Row>) {
  return (
    <DataGrid
      aria-label={label}
      columns={columns}
      rows={rows}
      density="compact"
      // Long commands and messages need several lines.
      getRowHeight={() => 'auto'}
      initialState={{ pagination: { paginationModel: { pageSize: smallestPage } } }}
      pageSizeOptions={pageSizes}
      hideFooter={rows.length <= smallestPage}
      disableColumnFilter
      disableColumnMenu
      disableRowSelectionOnClick
      autoHeight
      localeText={{ noRowsLabel: empty }}
      sx={{ '& .MuiDataGrid-cell': { py: 0.75, overflowWrap: 'anywhere' } }}
    />
  );
}
