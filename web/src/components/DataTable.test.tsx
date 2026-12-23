import { screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders } from '@/test/renderWithProviders';
import { DataTable, type TableView } from './DataTable';

const rows = [
  { id: '1', name: 'orders', team: 'Payments' },
  { id: '2', name: 'carts', team: 'Shop' },
];

function show(view: TableView, items = rows, total = 60) {
  const onViewChange = vi.fn();
  const result = renderWithProviders(
    <DataTable
      label="Instances"
      columns={[
        { field: 'name', headerName: 'Name', width: 200 },
        { field: 'team', headerName: 'Team', width: 200, sortable: false },
      ]}
      rows={items}
      total={total}
      view={view}
      onViewChange={onViewChange}
      empty={<p>No instances yet</p>}
    />,
  );
  return { ...result, onViewChange };
}

describe('DataTable', () => {
  it('shows the rows in the order in which the Portal returned them', () => {
    show({ page: 2, pageSize: 25, sort: 'name' });
    const table = within(screen.getByRole('grid', { name: 'Instances' }));
    expect(table.getAllByRole('gridcell', { name: /orders|carts/ })[0]).toHaveTextContent('orders');
    expect(table.getByRole('columnheader', { name: /^Name/ })).toHaveAttribute(
      'aria-sort',
      'ascending',
    );
    expect(screen.getByText('26–50 of 60')).toBeVisible();
  });

  it('asks for another page in the terms of the API', async () => {
    const { onViewChange, user } = show({ page: 2, pageSize: 25, sort: '-name' });
    await user.click(screen.getByRole('button', { name: 'Go to next page' }));
    expect(onViewChange).toHaveBeenLastCalledWith({ page: 3, pageSize: 25, sort: '-name' });
    await user.click(screen.getByRole('button', { name: 'Go to previous page' }));
    expect(onViewChange).toHaveBeenLastCalledWith({ page: 1, pageSize: 25, sort: '-name' });
  });

  it('starts from the first page when the page size or the order changes', async () => {
    const { onViewChange, user } = show({ page: 2, pageSize: 25, sort: 'name' });
    await user.click(screen.getByRole('combobox', { name: 'Rows per page:' }));
    await user.click(screen.getByRole('option', { name: '100' }));
    expect(onViewChange).toHaveBeenLastCalledWith({ page: 1, pageSize: 100, sort: 'name' });
    await user.click(screen.getByText('Name'));
    expect(onViewChange).toHaveBeenLastCalledWith({ page: 1, pageSize: 25, sort: '-name' });
    onViewChange.mockClear();
    await user.click(screen.getByText('Team'));
    expect(onViewChange).not.toHaveBeenCalled();
  });

  it('says what to do if there is nothing', () => {
    show({ page: 1, pageSize: 25 }, [], 0);
    expect(screen.getByText('No instances yet')).toBeVisible();
  });
});
