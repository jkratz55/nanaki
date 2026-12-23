import { useMemo } from 'react';
import Tune from '@mui/icons-material/Tune';
import type { GridColDef } from '@mui/x-data-grid';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { listConfigKeys, type ConfigKey } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { EmptyState } from '@/components/EmptyState';
import { EngineLabel } from '@/components/EngineLabel';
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
import { ConfigKeyDialog } from './ConfigKeyDialog';
import { describeLimits } from './describeLimits';
import { valueTypeNames } from './valueTypeNames';

/** Manages the settings of the engines that users can change (SPEC §15.7.6). */
export default function ConfigKeysPage() {
  const { params, view, update, setView } = useAddress();
  const { open, ...dialog } = useDialog<ConfigKey>();
  const engine = parseEngine(params);
  const query = { ...view, ...(engine !== null && { engine }) };
  const configKeys = useQuery({
    queryKey: queryKeys.admin.configKeys.list(query),
    queryFn: ({ signal }) => listConfigKeys({ query, signal }),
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
            name={row.key}
            onClick={() => {
              open(row);
            }}
          />
        ),
      } satisfies GridColDef<ConfigKey>,
    ],
    [open],
  );
  return (
    <>
      <PageHeader
        title="Settings allowed"
        actions={
          <NewButton
            label="Allow a setting"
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
        label="Settings allowed"
        columns={columns}
        query={configKeys}
        view={view}
        onViewChange={setView}
        empty={
          <EmptyState
            icon={<Tune />}
            title="No settings are allowed"
            description="Instances have the settings that Nanaki gives them, and nobody can change any."
          />
        }
      />
      <ConfigKeyDialog configKey={dialog.target} isOpen={dialog.isOpen} onClose={dialog.close} />
    </>
  );
}

const dataColumns: GridColDef<ConfigKey>[] = [
  {
    field: 'engine',
    headerName: 'Engine',
    width: 130,
    renderCell: ({ row }) => <EngineLabel engine={row.engine} />,
  },
  { field: 'key', headerName: 'Setting', width: 230 },
  {
    field: 'valueType',
    headerName: 'Type',
    width: 170,
    valueGetter: (_, row) => valueTypeNames[row.valueType],
  },
  {
    field: 'limits',
    headerName: 'Values',
    flex: 1,
    minWidth: 180,
    valueGetter: (_, row) => describeLimits(row),
  },
  { field: 'description', headerName: 'Description', flex: 1, minWidth: 180 },
  {
    field: 'status',
    headerName: 'Status',
    width: 120,
    renderCell: ({ row }) => <StatusChip status={row.status} />,
  },
];
