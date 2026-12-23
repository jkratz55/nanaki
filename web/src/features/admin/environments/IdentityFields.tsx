import Grid from '@mui/material/Grid';
import { useQuery } from '@tanstack/react-query';
import { listClusters, type Environment } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { ChoiceField } from '@/components/form/ChoiceField';
import { FormSection } from '@/components/form/FormSection';
import { NumberField } from '@/components/form/NumberField';
import { SwitchField } from '@/components/form/SwitchField';
import { TextInput } from '@/components/form/TextInput';
import type { EnvironmentValues } from './environmentValues';

interface IdentityFieldsProps {
  /** An existing environment. */
  environment: Environment | undefined;
}

const allClusters = { page: 1, pageSize: 100, sort: 'name' } as const;

/** What an environment is called and which cluster it is. */
export function IdentityFields({ environment }: IdentityFieldsProps) {
  const isEdit = environment !== undefined;
  const clusters = useQuery({
    queryKey: queryKeys.clusters.list(allClusters),
    queryFn: ({ signal }) => listClusters({ query: allClusters, signal }),
    enabled: !isEdit,
  });
  // A cluster has at most one environment.
  const free = clusters.data?.items.filter((cluster) => cluster.environment === null) ?? [];
  const choices = isEdit
    ? [{ value: environment.cluster.id, label: environment.cluster.name }]
    : free.map(({ id, name, displayName }) => ({ value: id, label: `${displayName} (${name})` }));
  const half = { xs: 12, sm: 6 };
  return (
    <FormSection title="Environment">
      <Grid container spacing={3}>
        <Grid size={half}>
          <TextInput<EnvironmentValues>
            name="displayName"
            label="Name"
            helperText="Shown to users"
            hasFocus={!isEdit}
          />
        </Grid>
        <Grid size={half}>
          <TextInput<EnvironmentValues>
            name="name"
            label="Identifier"
            isCode
            isDisabled={isEdit}
            helperText={isEdit ? 'Cannot be changed' : 'Such as prod. Cannot be changed later.'}
          />
        </Grid>
        <Grid size={half}>
          <ChoiceField<EnvironmentValues>
            name="clusterId"
            label="Cluster"
            choices={choices}
            isDisabled={isEdit}
            helperText={
              isEdit
                ? 'Cannot be changed'
                : clusters.data !== undefined && free.length === 0
                  ? 'Every cluster has an environment already. Add another cluster first.'
                  : 'Only clusters without an environment. Cannot be changed later.'
            }
          />
        </Grid>
        <Grid size={half}>
          <NumberField<EnvironmentValues>
            name="sortOrder"
            label="Position"
            step={1}
            helperText="Environments with a lower number come first"
          />
        </Grid>
        <Grid size={half}>
          <SwitchField<EnvironmentValues>
            name="active"
            label="Active"
            helperText="Nothing new can be provisioned in an inactive environment. Existing instances keep working."
          />
        </Grid>
      </Grid>
    </FormSection>
  );
}
