import { useMemo } from 'react';
import Person from '@mui/icons-material/PersonOutlined';
import Chip from '@mui/material/Chip';
import type { GridColDef } from '@mui/x-data-grid';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { listUsers, type User } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { EmptyState } from '@/components/EmptyState';
import { PagedTable } from '@/components/PagedTable';
import { PageHeader } from '@/components/PageHeader';
import { RelativeTime } from '@/components/RelativeTime';
import { SearchField } from '@/components/SearchField';
import { SelectField } from '@/components/SelectField';
import { useAddress } from '@/lib/useAddress';
import { useDialog } from '@/lib/useDialog';
import { personName } from '@/lib/personName';
import { FilterBar } from '../FilterBar';
import { AdminSwitch } from './AdminSwitch';
import { ChangeAdminDialog } from './ChangeAdminDialog';

type Kind = 'admin' | 'other';

const kinds: { value: Kind; label: string }[] = [
  { value: 'admin', label: 'Administrators' },
  { value: 'other', label: 'Everybody else' },
];

/** Shows who uses Nanaki, and decides who administers it (SPEC §15.7.6). */
export default function UsersPage() {
  const { params, view, update, setView } = useAddress();
  const { open, ...dialog } = useDialog<User>();
  const search = params.get('q') ?? '';
  const kind = kinds.find(({ value }) => value === params.get('kind'))?.value ?? null;
  const query = {
    ...view,
    ...(search !== '' && { q: search }),
    ...(kind !== null && { isAdmin: kind === 'admin' }),
  };
  const users = useQuery({
    queryKey: queryKeys.admin.users.list(query),
    queryFn: ({ signal }) => listUsers({ query, signal }),
    placeholderData: keepPreviousData,
  });
  const columns = useMemo(
    () => [
      ...dataColumns,
      {
        field: 'isAdmin',
        headerName: 'Administrator',
        width: 130,
        renderCell: ({ row }) => (
          <AdminSwitch
            user={row}
            onChange={() => {
              open(row);
            }}
          />
        ),
      } satisfies GridColDef<User>,
    ],
    [open],
  );
  return (
    <>
      <PageHeader title="Users" />
      <FilterBar>
        <SearchField
          label="Name or e-mail"
          value={search}
          onChange={(q) => {
            update({ q });
          }}
        />
        <SelectField
          label="Show"
          value={kind}
          options={kinds}
          onChange={(chosen) => {
            update({ kind: chosen });
          }}
        />
      </FilterBar>
      <PagedTable
        label="Users"
        columns={columns}
        query={users}
        view={view}
        onViewChange={setView}
        empty={<EmptyState icon={<Person />} title="No user matches" />}
      />
      {dialog.target !== undefined && (
        <ChangeAdminDialog user={dialog.target} isOpen={dialog.isOpen} onClose={dialog.close} />
      )}
    </>
  );
}

const dataColumns: GridColDef<User>[] = [
  {
    field: 'name',
    headerName: 'Name',
    flex: 1,
    minWidth: 180,
    valueGetter: (_, user) => personName(user),
  },
  { field: 'email', headerName: 'E-mail', flex: 1, minWidth: 220 },
  { field: 'teamCount', headerName: 'Teams', type: 'number', width: 90 },
  {
    field: 'lastLoginAt',
    headerName: 'Last sign-in',
    width: 160,
    renderCell: ({ row: { lastLoginAt } }) =>
      lastLoginAt === null ? (
        <Chip label="Never" variant="outlined" />
      ) : (
        <RelativeTime at={lastLoginAt} />
      ),
  },
];
