import { useId } from 'react';
import TextField from '@mui/material/TextField';
import type { CatalogEnvironment, Engine } from '@/api/generated';
import { engineNames } from '@/components/engineNames';
import { ChoiceField } from '@/components/form/ChoiceField';
import { FormSection } from '@/components/form/FormSection';
import { useInstanceForm } from '../form/InstanceFormContext';
import { nameRules } from '../form/instanceSchema';
import type { InstanceValues } from '../form/instanceValues';
import { OwnerFields } from '../form/OwnerFields';
import { useInstanceField } from '../form/useInstanceField';

interface BasicsFieldsProps {
  engine: Engine;
  onEnvironmentChange: (id: string) => void;
}

/** What the instance is called, where it runs and whose it is. */
export function BasicsFields({ engine, onEnvironmentChange }: BasicsFieldsProps) {
  const id = useId();
  const { catalog, environment } = useInstanceForm();
  const { field, error } = useInstanceField('name');
  const { ref, ...input } = field;
  return (
    <FormSection title="Basics">
      <TextField
        {...input}
        inputRef={ref}
        id={id}
        label="Name"
        fullWidth
        error={error !== undefined}
        helperText={error ?? `${nameRules}. It cannot be changed later.`}
        slotProps={{
          htmlInput: { autoComplete: 'off', autoCapitalize: 'off', spellCheck: false },
        }}
      />
      <ChoiceField<InstanceValues>
        name="environmentId"
        label="Environment"
        choices={catalog.environments.map((each) => ({
          value: each.id,
          label: describe(each, engine),
          isDisabled: !each[engine].enabled,
        }))}
        helperText={environment && policies[environment.mergePolicy]}
        onChoose={onEnvironmentChange}
      />
      <OwnerFields />
    </FormSection>
  );
}

const policies = {
  auto: 'Changes are applied automatically',
  approval: 'Changes need approval by Platform Engineering',
};

function describe(environment: CatalogEnvironment, engine: Engine): string {
  const { displayName, production } = environment;
  const name = production ? `PROD · ${displayName}` : displayName;
  return environment[engine].enabled ? name : `${name} (no ${engineNames[engine]})`;
}
