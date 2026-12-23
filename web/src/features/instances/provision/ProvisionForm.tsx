import { useMemo } from 'react';
import Button from '@mui/material/Button';
import Grid from '@mui/material/Grid';
import Stack from '@mui/material/Stack';
import { useQueryClient } from '@tanstack/react-query';
import { FormProvider } from 'react-hook-form';
import { useNavigate } from 'react-router';
import {
  createInstance,
  validateNewInstance,
  type CreateInstanceRequest,
  type Engine,
} from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { FormProblems } from '@/components/form/FormProblems';
import { FormSection } from '@/components/form/FormSection';
import { ServerErrorsContext } from '@/components/form/ServerErrorsContext';
import { useSubmission } from '@/components/form/useSubmission';
import { ConfigEditor } from '../form/ConfigEditor';
import { DurabilityFields } from '../form/DurabilityFields';
import { fitValues, initialValues } from '../form/fitValues';
import type { FormCatalog } from '../form/formCatalog';
import { InstanceFormContext, type InstanceForm } from '../form/InstanceFormContext';
import { toCreateRequest, type InstanceValues } from '../form/instanceValues';
import { ReasonField } from '../form/ReasonField';
import { SecurityFields } from '../form/SecurityFields';
import { toServerErrors } from '../form/serverErrors';
import { SizingFields } from '../form/SizingFields';
import { useInstanceValues } from '../form/useInstanceValues';
import { useValidation } from '../form/useValidation';
import { BasicsFields } from './BasicsFields';
import { EnginePicker } from './EnginePicker';
import { ProvisionSummary } from './ProvisionSummary';

interface ProvisionFormProps {
  catalog: FormCatalog;
  /** The engine that is chosen at first. */
  engine: Engine;
}

const validate = (body: CreateInstanceRequest, signal: AbortSignal) =>
  validateNewInstance({ body, signal });

/** The form for a new instance, with a summary of what the user will get. */
export function ProvisionForm({ catalog, engine: firstEngine }: ProvisionFormProps) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const defaults = useMemo(() => initialValues(catalog, firstEngine), [catalog, firstEngine]);
  const { form, values } = useInstanceValues(catalog, defaults);
  const { engine } = values;
  const environment = catalog.environments.find(({ id }) => id === values.environmentId);

  const request = toCreateRequest(values, environment?.dragonfly.maxTieringStorageGb ?? Infinity);
  const validation = useValidation(request, validate);
  const submission = useSubmission(request, {
    send: (body: CreateInstanceRequest) => createInstance({ body }),
    onSuccess: ({ instance }) => {
      queryClient.setQueryData(queryKeys.instances.detail(instance.id), instance);
      void queryClient.invalidateQueries({ queryKey: queryKeys.instances.lists });
      void queryClient.invalidateQueries({ queryKey: queryKeys.changes.lists });
      void navigate(`/instances/${instance.id}`);
    },
  });
  // What the Portal said about another request does not matter once too much is missing.
  const result = request === null ? undefined : validation.data;
  const problems = toServerErrors(submission.fields ?? result?.fields ?? [], values);
  const context: InstanceForm = {
    catalog,
    environment,
    before: undefined,
    derived: result?.derived ?? null,
  };

  // Another engine or environment offers something else, and this may affect several fields.
  const change = (changed: Partial<InstanceValues>) => {
    form.reset(fitValues({ ...form.getValues(), ...changed }, catalog), {
      keepDefaultValues: true,
      keepDirty: true,
      keepTouched: true,
      keepErrors: true,
      keepIsSubmitted: true,
      keepSubmitCount: true,
    });
  };

  return (
    <FormProvider {...form}>
      <InstanceFormContext value={context}>
        <ServerErrorsContext value={problems.fields}>
          <form
            noValidate
            aria-label="New instance"
            onSubmit={(event) => {
              void form.handleSubmit(submission.submit)(event);
            }}
          >
            <Grid container spacing={3}>
              <Grid size={{ xs: 12, md: 8 }}>
                <Stack sx={{ gap: 2 }}>
                  <EnginePicker
                    value={engine}
                    onChange={(chosen) => {
                      change({ engine: chosen });
                    }}
                  />
                  <BasicsFields
                    engine={engine}
                    onEnvironmentChange={(environmentId) => {
                      change({ environmentId });
                    }}
                  />
                  <SizingFields engine={engine} />
                  {engine === 'dragonfly' && <DurabilityFields />}
                  <SecurityFields />
                  {/* The settings of one engine mean nothing to the other. */}
                  <ConfigEditor key={engine} engine={engine} />
                  <FormSection title="Reason">
                    <ReasonField />
                  </FormSection>
                </Stack>
              </Grid>
              <Grid size={{ xs: 12, md: 4 }}>
                <ProvisionSummary
                  engine={engine}
                  name={values.name}
                  derived={context.derived}
                  isOutdated={validation.isOutdated}
                >
                  <FormProblems
                    error={submission.error ?? validation.error}
                    others={problems.others}
                    warnings={result?.warnings ?? []}
                  />
                  <Button
                    type="submit"
                    variant="contained"
                    size="large"
                    loading={submission.isPending}
                    disabled={problems.fields.size + problems.others.length > 0}
                  >
                    Provision instance
                  </Button>
                </ProvisionSummary>
              </Grid>
            </Grid>
          </form>
        </ServerErrorsContext>
      </InstanceFormContext>
    </FormProvider>
  );
}
