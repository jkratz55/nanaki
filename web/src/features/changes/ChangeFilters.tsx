import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import { useEnvironments } from '@/api/hooks/useEnvironments';
import { useTeams } from '@/api/hooks/useTeams';
import { useSession } from '@/app/session/useSession';
import { SelectField } from '@/components/SelectField';
import { StatusFilter } from '@/components/StatusFilter';
import { changeStatuses, type ChangesView } from './changesView';

interface ChangeFiltersProps {
  view: ChangesView;
  onChange: (change: Partial<ChangesView>) => void;
}

/** Chooses which changes the list shows. */
export function ChangeFilters({ view, onChange }: ChangeFiltersProps) {
  const { user } = useSession();
  const environments = useEnvironments().data?.items ?? [];
  const teams = useTeams().data?.items ?? [];
  return (
    <Stack
      component="search"
      direction="row"
      sx={{ flexWrap: 'wrap', alignItems: 'center', gap: 2, mb: 2 }}
    >
      <StatusFilter
        value={view.statuses}
        options={changeStatuses}
        onChange={(statuses) => {
          onChange({ statuses });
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
      <FormControlLabel
        label="Requested by me"
        control={
          <Switch
            checked={view.isMine}
            onChange={(_, isMine) => {
              onChange({ isMine });
            }}
          />
        }
      />
      {user.isAdmin && (
        <FormControlLabel
          label="Needs approval"
          control={
            <Switch
              checked={view.needsApproval}
              onChange={(_, needsApproval) => {
                onChange({ needsApproval });
              }}
            />
          }
        />
      )}
    </Stack>
  );
}
