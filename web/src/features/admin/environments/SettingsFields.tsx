import Grid from '@mui/material/Grid';
import { ChoiceField } from '@/components/form/ChoiceField';
import { FormSection } from '@/components/form/FormSection';
import { SwitchField } from '@/components/form/SwitchField';
import { DragonflyFields } from './DragonflyFields';
import type { EnvironmentValues } from './environmentValues';
import { KeyVaultFields } from './KeyVaultFields';
import { NetworkFields } from './NetworkFields';
import { RedisFields } from './RedisFields';
import { SchedulingFields } from './SchedulingFields';
import { TlsFields } from './TlsFields';
import { useEnginesInUse } from './useEnginesInUse';

interface SettingsFieldsProps {
  /** An existing environment, some settings of which cannot change while it has instances. */
  environmentId: string | undefined;
}

/** Every setting of SPEC §6.12 as a field. */
export function SettingsFields({ environmentId }: SettingsFieldsProps) {
  const inUse = useEnginesInUse(environmentId);
  const half = { xs: 12, sm: 6 };
  return (
    <>
      <FormSection title="General">
        <Grid container spacing={3}>
          <Grid size={half}>
            <SwitchField<EnvironmentValues>
              name="settings.production"
              label="Production"
              helperText="Marks the environment as PROD wherever it appears"
            />
          </Grid>
          <Grid size={half}>
            <ChoiceField<EnvironmentValues>
              name="settings.mergePolicy"
              label="Changes"
              choices={[
                { value: 'auto', label: 'Are merged at once' },
                { value: 'approval', label: 'Need the approval of an administrator' },
              ]}
            />
          </Grid>
        </Grid>
      </FormSection>
      <NetworkFields />
      <TlsFields />
      <KeyVaultFields />
      <SchedulingFields />
      <RedisFields isInUse={inUse.redis} />
      <DragonflyFields isInUse={inUse.dragonfly} />
    </>
  );
}
