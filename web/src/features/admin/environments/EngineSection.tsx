import type { ReactNode } from 'react';
import Grid from '@mui/material/Grid';
import type { Engine } from '@/api/generated';
import { engineNames } from '@/components/engineNames';
import { FormSection } from '@/components/form/FormSection';
import { SwitchField } from '@/components/form/SwitchField';
import { TextInput } from '@/components/form/TextInput';
import { EngineLimitFields } from './EngineLimitFields';
import type { EnvironmentValues } from './environmentValues';
import { useSetting } from './useSetting';

interface EngineSectionProps {
  engine: Engine;
  /** Whether the environment has managed instances of the engine. */
  isInUse: boolean;
  /** Fields that only this engine has. */
  children: ReactNode;
}

/** The settings for the instances of one engine. */
export function EngineSection({ engine, isInUse, children }: EngineSectionProps) {
  const isEnabled = useSetting((settings) => settings[engine].enabled);
  const half = { xs: 12, sm: 6 };
  return (
    <FormSection title={engineNames[engine]}>
      <Grid container spacing={3}>
        <Grid size={12}>
          <SwitchField<EnvironmentValues>
            name={`settings.${engine}.enabled`}
            label={`Offer ${engineNames[engine]}`}
            helperText="Otherwise no new instances can be provisioned. Existing ones keep working."
          />
        </Grid>
        <Grid size={half}>
          <TextInput<EnvironmentValues>
            name={`settings.${engine}.namespace`}
            label="Namespace"
            isCode
            isDisabled={isInUse}
            helperText={
              isInUse
                ? `Cannot be changed while the environment has managed instances of ${engineNames[engine]}`
                : 'For all instances of the engine. It has to exist in the cluster.'
            }
          />
        </Grid>
        {isEnabled && (
          <>
            <EngineLimitFields engine={engine} />
            {children}
          </>
        )}
      </Grid>
    </FormSection>
  );
}
