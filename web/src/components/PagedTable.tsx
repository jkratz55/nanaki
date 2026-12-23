import type { ReactNode } from 'react';
import type { GridColDef, GridValidRowModel } from '@mui/x-data-grid';
import { DataTable, type TableView } from './DataTable';
import { QueryBoundary, type Loadable } from './QueryBoundary';

interface PagedTableProps<Row extends GridValidRowModel> {
  /** What the table contains, for screen readers. */
  label: string;
  /** Only those with `sortable` can be sorted by, which the API has to support. */
  columns: readonly GridColDef<Row>[];
  /** The request for the current page. */
  query: Loadable<{ items: Row[]; total: number }> & { isPlaceholderData: boolean };
  view: TableView;
  onViewChange: (view: TableView) => void;
  /** Shown if there are no rows. */
  empty: ReactNode;
}

/** A table with the result of a query that returns one page of a list. */
export function PagedTable<Row extends GridValidRowModel & { id: string }>({
  columns,
  query,
  empty,
  ...table
}: PagedTableProps<Row>) {
  const all = columns.map((column) => ({ sortable: false, ...column }));
  return (
    <QueryBoundary
      query={query}
      skeleton={<DataTable {...table} columns={all} rows={[]} total={0} isLoading empty={null} />}
    >
      {({ items, total }) => (
        <DataTable
          {...table}
          columns={all}
          rows={items}
          total={total}
          isLoading={query.isPlaceholderData}
          empty={empty}
        />
      )}
    </QueryBoundary>
  );
}
