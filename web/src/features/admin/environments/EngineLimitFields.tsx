import Grid from '@mui/material/Grid';
import type { Engine } from '@/api/generated';
import { NumberField } from '@/components/form/NumberField';
import { TextInput } from '@/components/form/TextInput';
import type { EnvironmentValues } from './environmentValues';

interface EngineLimitFieldsProps {
  engine: Engine;
}

/** What both engines have in common: storage, memory, pods and dashboards. */
export function EngineLimitFields({ engine }: EngineLimitFieldsProps) {
  const path = `settings.${engine}` as const;
  const half = { xs: 12, sm: 6 };
  const third = { xs: 12, sm: 4 };
  return (
    <>
      <Grid size={half}>
        <TextInput<EnvironmentValues>
          name={`${path}.storageClassName`}
          label="Storage class"
          isCode
          helperText="For new instances. Existing ones keep theirs."
        />
      </Grid>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name={`${path}.minMemoryMb`}
          label="Least memory per pod"
          unit="MiB"
          step={1}
        />
      </Grid>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name={`${path}.maxMemoryMb`}
          label="Most memory per pod"
          unit="MiB"
          step={1}
        />
      </Grid>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name={`${path}.memoryStepMb`}
          label="In steps of"
          unit="MiB"
          step={1}
        />
      </Grid>
      <Grid size={half}>
        <TextInput<EnvironmentValues>
          name={`${path}.allowedReplicas`}
          label="Possible numbers of pods"
          helperText={
            engine === 'redis'
              ? 'Separated by commas. Sentinel needs an odd number: 3, 5 or 7.'
              : 'Separated by commas, such as 1, 2, 3'
          }
        />
      </Grid>
      <Grid size={half}>
        <NumberField<EnvironmentValues>
          name={`${path}.defaultReplicas`}
          label="Suggested number of pods"
          step={1}
        />
      </Grid>
      <Grid size={12}>
        <TextInput<EnvironmentValues>
          name={`${path}.grafanaUrlTemplate`}
          label="Grafana dashboard (optional)"
          isCode
          placeholder="https://grafana.example.com/d/abc?var-namespace={{namespace}}&var-instance={{name}}"
          helperText="Linked from every instance. {{namespace}} and {{name}} are filled in."
        />
      </Grid>
    </>
  );
}
