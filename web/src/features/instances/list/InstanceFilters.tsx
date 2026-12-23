import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import type { Engine } from '@/api/generated';
import { useEnvironments } from '@/api/hooks/useEnvironments';
import { useTeams } from '@/api/hooks/useTeams';
import { SearchField } from '@/components/SearchField';
import { SelectField } from '@/components/SelectField';
import { StatusFilter } from '@/components/StatusFilter';
import { engineNames } from '@/components/engineNames';
import { possibleStatuses, type ListView } from './listView';

interface InstanceFiltersProps {
  view: ListView;
  onChange: (change: Partial<ListView>) => void;
}

const engines = (['redis', 'dragonfly'] satisfies Engine[]).map((value) => ({
  value,
  label: engineNames[value],
}));

/** Chooses which instances the list shows. */
export function InstanceFilters({ view, onChange }: InstanceFiltersProps) {
  const environments = useEnvironments().data?.items ?? [];
  const teams = useTeams().data?.items ?? [];
  return (
    <Stack
      component="search"
      direction="row"
      sx={{ flexWrap: 'wrap', alignItems: 'center', gap: 2, mb: 2 }}
    >
      <SearchField
        label="Search by name"
        value={view.q}
        onChange={(q) => {
          onChange({ q });
        }}
      />
      <SelectField
        label="Engine"
        value={view.engine}
        options={engines}
        onChange={(engine) => {
          onChange({ engine });
        }}
      />
      <SelectField
        label="Environment"
        value={view.environmentId}
        options={environments.map(({ id, displayName }) => ({ value: id, label: displayName }))}
        onChange={(environmentId) => {
          onChange({ environmentId });
        }}
      />
      <SelectField
        label="Team"
        value={view.teamId}
        options={teams.map(({ id, name }) => ({ value: id, label: name }))}
        onChange={(teamId) => {
          onChange({ teamId });
        }}
      />
      <StatusFilter
        value={view.statuses}
        options={possibleStatuses(view.showsDeleted)}
        onChange={(statuses) => {
          onChange({ statuses });
        }}
      />
      <FormControlLabel
        label="Show unmanaged"
        control={
          <Switch
            checked={view.showsUnmanaged}
            onChange={(_, showsUnmanaged) => {
              onChange({ showsUnmanaged });
            }}
          />
        }
      />
      <FormControlLabel
        label="Show deleted"
        control={
          <Switch
            checked={view.showsDeleted}
            onChange={(_, showsDeleted) => {
              onChange({ showsDeleted });
            }}
          />
        }
      />
    </Stack>
  );
}
