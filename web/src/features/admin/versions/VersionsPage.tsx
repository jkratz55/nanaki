import { useMemo } from 'react';
import Inventory from '@mui/icons-material/Inventory2Outlined';
import Chip from '@mui/material/Chip';
import type { GridColDef } from '@mui/x-data-grid';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { listVersions, type Version } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { EmptyState } from '@/components/EmptyState';
import { EngineLabel } from '@/components/EngineLabel';
import { engineNames } from '@/components/engineNames';
import { PagedTable } from '@/components/PagedTable';
import { PageHeader } from '@/components/PageHeader';
import { SelectField } from '@/components/SelectField';
import { StatusChip } from '@/components/StatusChip';
import { useAddress } from '@/lib/useAddress';
import { useDialog } from '@/lib/useDialog';
import { EditRowButton } from '../EditRowButton';
import { engineChoices, parseEngine } from '../engineFilter';
import { FilterBar } from '../FilterBar';
import { NewButton } from '../NewButton';
import { VersionDialog } from './VersionDialog';

/** Manages the versions of the engines that can be chosen (SPEC §15.7.6). */
export default function VersionsPage() {
  const { params, view, update, setView } = useAddress();
  const { open, ...dialog } = useDialog<Version>();
  const engine = parseEngine(params);
  const query = { ...view, ...(engine !== null && { engine }) };
  const versions = useQuery({
    queryKey: queryKeys.admin.versions.list(query),
    queryFn: ({ signal }) => listVersions({ query, signal }),
    placeholderData: keepPreviousData,
  });
  const columns = useMemo(
    () => [
      ...dataColumns,
      {
        field: 'actions',
        headerName: 'Actions',
        width: 90,
        renderCell: ({ row }) => (
          <EditRowButton
            name={`${engineNames[row.engine]} ${row.version}`}
            onClick={() => {
              open(row);
            }}
          />
        ),
      } satisfies GridColDef<Version>,
    ],
    [open],
  );
  return (
    <>
      <PageHeader
        title="Versions"
        actions={
          <NewButton
            label="New version"
            onClick={() => {
              open();
            }}
          />
        }
      />
      <FilterBar>
        <SelectField
          label="Engine"
          value={engine}
          options={engineChoices}
          onChange={(chosen) => {
            update({ engine: chosen });
          }}
        />
      </FilterBar>
      <PagedTable
        label="Versions"
        columns={columns}
        query={versions}
        view={view}
        onViewChange={setView}
        empty={
          <EmptyState
            icon={<Inventory />}
            title="There are no versions"
            description="Without an active version, nothing can be provisioned."
          />
        }
      />
      <VersionDialog version={dialog.target} isOpen={dialog.isOpen} onClose={dialog.close} />
    </>
  );
}

const dataColumns: GridColDef<Version>[] = [
  {
    field: 'engine',
    headerName: 'Engine',
    width: 130,
    renderCell: ({ row }) => <EngineLabel engine={row.engine} />,
  },
  { field: 'version', headerName: 'Version', width: 110 },
  {
    field: 'status',
    headerName: 'Status',
    width: 130,
    renderCell: ({ row }) => <StatusChip status={row.status} />,
  },
  {
    field: 'isDefault',
    headerName: 'Default',
    width: 100,
    renderCell: ({ row }) => row.isDefault && <Chip label="Default" color="primary" />,
  },
  { field: 'image', headerName: 'Image', flex: 1, minWidth: 260 },
  { field: 'licenseNote', headerName: 'License', width: 170 },
  {
    field: 'countsTowardVcpuLimit',
    headerName: 'vCPU limit',
    width: 110,
    valueGetter: (_, row) => (row.countsTowardVcpuLimit ? 'Counts' : '–'),
  },
];
