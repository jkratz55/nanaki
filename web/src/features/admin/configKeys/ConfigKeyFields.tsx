import Alert from '@mui/material/Alert';
import AlertTitle from '@mui/material/AlertTitle';
import Stack from '@mui/material/Stack';
import { useQuery } from '@tanstack/react-query';
import { useFormContext, useWatch } from 'react-hook-form';
import { catalogQueries } from '@/api/catalogQueries';
import { CheckboxField } from '@/components/form/CheckboxField';
import { ChoiceField } from '@/components/form/ChoiceField';
import { NumberField } from '@/components/form/NumberField';
import { SwitchField } from '@/components/form/SwitchField';
import { TextInput } from '@/components/form/TextInput';
import { engineChoices } from '../engineFilter';
import { needsConfirmation, type ConfigKeyValues } from './configKeyValues';
import { valueTypeNames } from './valueTypeNames';

interface ConfigKeyFieldsProps {
  /** What an existing setting is like. */
  before: ConfigKeyValues | undefined;
}

/** The fields of a setting. Which limits there are depends on its type. */
export function ConfigKeyFields({ before }: ConfigKeyFieldsProps) {
  const { control } = useFormContext<ConfigKeyValues>();
  const values = useWatch({ control, compute: (all: ConfigKeyValues) => all });
  const { valueType } = values;
  const isEdit = before !== undefined;
  return (
    <>
      <ChoiceField<ConfigKeyValues>
        name="engine"
        label="Engine"
        choices={engineChoices}
        isDisabled={isEdit}
      />
      <TextInput<ConfigKeyValues>
        name="key"
        label="Setting"
        isCode
        isDisabled={isEdit}
        hasFocus={!isEdit}
        helperText={
          isEdit
            ? 'Engine, setting and type cannot be changed'
            : 'As the engine calls it. Those that Nanaki sets itself cannot be allowed.'
        }
      />
      <ChoiceField<ConfigKeyValues>
        name="valueType"
        label="Type"
        choices={(['string', 'int', 'bool', 'enum'] as const).map((type) => ({
          value: type,
          label: valueTypeNames[type],
          isDisabled: type === 'bool' && values.engine === 'redis',
        }))}
        isDisabled={isEdit}
      />
      {valueType === 'enum' && (
        <TextInput<ConfigKeyValues>
          name="enumValues"
          label="Values"
          isMultiline
          isCode
          helperText="One per line"
        />
      )}
      {valueType === 'int' && (
        <Stack direction="row" sx={{ gap: 2, '& > *': { flex: 1 } }}>
          <NumberField<ConfigKeyValues> name="min" label="Minimum (optional)" step={1} />
          <NumberField<ConfigKeyValues> name="max" label="Maximum (optional)" step={1} />
        </Stack>
      )}
      {valueType === 'string' && (
        <TextInput<ConfigKeyValues>
          name="pattern"
          label="Pattern (optional)"
          isCode
          helperText="A regular expression for the whole value, such as ^[a-z]{1,16}$"
        />
      )}
      <TextInput<ConfigKeyValues>
        name="description"
        label="Description (optional)"
        isMultiline
        helperText="Shown to whoever chooses the setting"
      />
      <SwitchField<ConfigKeyValues>
        name="isActive"
        label="Allowed"
        helperText="Instances that have the setting already keep it when it is no longer allowed"
      />
      {needsConfirmation(values, before) && <FlagWarning />}
    </>
  );
}

/** Warns that a mistake keeps instances from starting (SPEC §6.8). */
function FlagWarning() {
  const versions = useQuery(catalogQueries.versions).data?.items ?? [];
  const active = versions
    .filter(({ engine, status }) => engine === 'dragonfly' && status === 'active')
    .map(({ version }) => version);
  return (
    <Alert severity="warning">
      <AlertTitle>Dragonfly does not start with a flag that it does not know</AlertTitle>
      Check that the flag exists in every active version
      {active.length > 0 && `: ${active.join(', ')}`}.
      <CheckboxField<ConfigKeyValues>
        name="isConfirmed"
        label="Every active version has this flag"
      />
    </Alert>
  );
}
