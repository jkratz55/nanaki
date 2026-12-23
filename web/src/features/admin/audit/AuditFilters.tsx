import Autocomplete from '@mui/material/Autocomplete';
import Chip from '@mui/material/Chip';
import TextField from '@mui/material/TextField';
import { useTeams } from '@/api/hooks/useTeams';
import { SearchField } from '@/components/SearchField';
import { SelectField } from '@/components/SelectField';
import { FilterBar } from '../FilterBar';
import { actionSuggestions, outcomeChoices, targetChoices } from './auditNames';
import type { AuditView } from './auditView';
import { DayField } from './DayField';

interface AuditFiltersProps {
  view: AuditView;
  /** Changes parameters of the address. */
  onChange: (change: Record<string, string | null>) => void;
}

/** Chooses which entries the log shows. */
export function AuditFilters({ view, onChange }: AuditFiltersProps) {
  const teams = useTeams().data?.items ?? [];
  return (
    <FilterBar>
      <SearchField
        label="Who (e-mail)"
        value={view.actor}
        onChange={(actor) => {
          onChange({ actor });
        }}
      />
      <Autocomplete
        freeSolo
        // Whoever has typed an action does not expect to have to press Enter.
        autoSelect
        options={actionSuggestions}
        value={view.action}
        onChange={(_, action) => {
          onChange({ action });
        }}
        sx={{ width: (theme) => theme.spacing(32) }}
        renderInput={(props) => <TextField {...props} label="Action" />}
      />
      <SelectField
        label="About"
        value={view.targetType === '' ? null : view.targetType}
        options={targetChoices}
        onChange={(about) => {
          onChange({ about });
        }}
      />
      <SelectField
        label="Outcome"
        value={view.outcome}
        options={outcomeChoices}
        onChange={(outcome) => {
          onChange({ outcome });
        }}
      />
      <SelectField
        label="Team"
        value={view.teamId}
        options={teams.map(({ id, name }) => ({ value: id, label: name }))}
        onChange={(team) => {
          onChange({ team });
        }}
      />
      <DayField
        label="From (UTC)"
        value={view.from}
        onChange={(from) => {
          onChange({ from });
        }}
      />
      <DayField
        label="Until (UTC)"
        value={view.until}
        onChange={(until) => {
          onChange({ until });
        }}
      />
      {view.instanceId !== null && (
        <Chip
          label="Only one instance"
          onDelete={() => {
            onChange({ instance: null });
          }}
        />
      )}
    </FilterBar>
  );
}
