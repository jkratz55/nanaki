import { useMemo, type ReactNode } from 'react';
import {
  DataGrid,
  type GridColDef,
  type GridSortModel,
  type GridValidRowModel,
} from '@mui/x-data-grid';

/** Which part of a list is shown, in the terms of the API (SPEC §14.1). */
export interface TableView {
  /** Starts at 1. */
  page: number;
  pageSize: number;
  /** The field to sort by, with a "-" in front for descending. */
  sort?: string | undefined;
}

interface DataTableProps<Row extends GridValidRowModel> {
  /** What the table contains, for screen readers. */
  label: string;
  /** Only columns that the API can sort by may be `sortable`; the others need `false`. */
  columns: readonly GridColDef<Row>[];
  /** The rows of the current page. */
  rows: readonly Row[];
  /**
   * How many rows all pages have together. The table leaves a page that does not exist for the
   * last one that does.
   */
  total: number;
  view: TableView;
  onViewChange: (view: TableView) => void;
  isLoading?: boolean;
  /** Shown if there are no rows. */
  empty: ReactNode;
}

const pageSizes = [25, 50, 100];

/** A table of which the Portal sorts the rows and returns one page at a time. */
export function DataTable<Row extends GridValidRowModel & { id: string }>({
  label,
  columns,
  rows,
  total,
  view,
  onViewChange,
  isLoading = false,
  empty,
}: DataTableProps<Row>) {
  const { page, pageSize, sort } = view;
  // The grid takes another array for another order, for which it goes to the first page.
  const sortModel = useMemo(() => toSortModel(sort), [sort]);
  const paginationModel = useMemo(() => ({ page: page - 1, pageSize }), [page, pageSize]);
  return (
    <DataGrid
      aria-label={label}
      columns={columns}
      rows={rows}
      rowCount={total}
      loading={isLoading}
      paginationMode="server"
      pageSizeOptions={pageSizes}
      paginationModel={paginationModel}
      onPaginationModelChange={(next) => {
        // The rows of one page are elsewhere if the pages have another size.
        onViewChange({
          ...view,
          page: next.pageSize === pageSize ? next.page + 1 : 1,
          pageSize: next.pageSize,
        });
      }}
      sortingMode="server"
      sortModel={sortModel}
      onSortModelChange={(model) => {
        onViewChange({ ...view, page: 1, sort: toSort(model) });
      }}
      disableColumnFilter
      disableColumnMenu
      disableRowSelectionOnClick
      autoHeight
      // Without rows, the table would be too low for what it says instead.
      sx={{ '--DataGrid-overlayHeight': (theme) => theme.spacing(40) }}
      slots={{ noRowsOverlay: () => empty }}
      slotProps={{ loadingOverlay: { variant: 'linear-progress', noRowsVariant: 'skeleton' } }}
    />
  );
}

function toSortModel(sort: string | undefined): GridSortModel {
  if (sort === undefined) {
    return [];
  }
  return sort.startsWith('-')
    ? [{ field: sort.slice(1), sort: 'desc' }]
    : [{ field: sort, sort: 'asc' }];
}

function toSort([first]: GridSortModel): string | undefined {
  return first && (first.sort === 'desc' ? `-${first.field}` : first.field);
}
