import { useMemo } from 'react';
import AccountBalance from '@mui/icons-material/AccountBalance';
import type { GridColDef } from '@mui/x-data-grid';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { listCostCenters, type CostCenter } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { EmptyState } from '@/components/EmptyState';
import { PagedTable } from '@/components/PagedTable';
import { PageHeader } from '@/components/PageHeader';
import { StatusChip } from '@/components/StatusChip';
import { useAddress } from '@/lib/useAddress';
import { useDialog } from '@/lib/useDialog';
import { EditRowButton } from '../EditRowButton';
import { NewButton } from '../NewButton';
import { CostCenterDialog } from './CostCenterDialog';

/** Manages the cost centers that instances can be charged to (SPEC §15.7.6). */
export default function CostCentersPage() {
  const { view, setView } = useAddress();
  const { open, ...dialog } = useDialog<CostCenter>();
  const costCenters = useQuery({
    queryKey: queryKeys.admin.costCenters.list(view),
    queryFn: ({ signal }) => listCostCenters({ query: view, signal }),
    placeholderData: keepPreviousData,
  });
  const columns = useMemo<GridColDef<CostCenter>[]>(
    () => [
      { field: 'code', headerName: 'Code', width: 220 },
      { field: 'name', headerName: 'Name', flex: 1, minWidth: 200 },
      {
        field: 'active',
        headerName: 'Status',
        width: 130,
        renderCell: ({ row }) => <StatusChip status={row.active ? 'active' : 'inactive'} />,
      },
      {
        field: 'actions',
        headerName: 'Actions',
        width: 90,
        renderCell: ({ row }) => (
          <EditRowButton
            name={row.code}
            onClick={() => {
              open(row);
            }}
          />
        ),
      },
    ],
    [open],
  );
  return (
    <>
      <PageHeader
        title="Cost centers"
        actions={
          <NewButton
            label="New cost center"
            onClick={() => {
              open();
            }}
          />
        }
      />
      <PagedTable
        label="Cost centers"
        columns={columns}
        query={costCenters}
        view={view}
        onViewChange={setView}
        empty={
          <EmptyState
            icon={<AccountBalance />}
            title="There are no cost centers yet"
            description="Every instance needs one, so nothing can be provisioned before."
          />
        }
      />
      <CostCenterDialog costCenter={dialog.target} isOpen={dialog.isOpen} onClose={dialog.close} />
    </>
  );
}
