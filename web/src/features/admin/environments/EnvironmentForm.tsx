import { useState } from 'react';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import FormControlLabel from '@mui/material/FormControlLabel';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import { useQueryClient } from '@tanstack/react-query';
import { FormProvider } from 'react-hook-form';
import { ApiError } from '@/api/ApiError';
import { createEnvironment, updateEnvironment, type Environment } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { assignErrors } from '@/components/form/assignErrors';
import { FormProblems } from '@/components/form/FormProblems';
import { ServerErrorsContext } from '@/components/form/ServerErrorsContext';
import { useSubmission } from '@/components/form/useSubmission';
import { useValues } from '@/components/form/useValues';
import { useAfterChange } from '@/components/useAfterChange';
import { trimStrings } from '@/lib/trimStrings';
import { environmentSchema } from './environmentSchema';
import { toSettings, type EnvironmentValues } from './environmentValues';
import { IdentityFields } from './IdentityFields';
import { JsonSettings } from './JsonSettings';
import { SettingsFields } from './SettingsFields';

interface EnvironmentFormProps {
  /** The one to change. Without it, a new one is created. */
  environment?: Environment;
  initial: EnvironmentValues;
  onSaved: (environment: Environment) => void;
}

/** The form for an environment. Its settings can be edited as fields or as JSON. */
export function EnvironmentForm({ environment, initial, onSaved }: EnvironmentFormProps) {
  const afterChange = useAfterChange();
  const queryClient = useQueryClient();
  const { form, values } = useValues(environmentSchema, initial);
  const [isJson, setIsJson] = useState(false);
  /** Why the JSON cannot be read. The form keeps the values from before meanwhile. */
  const [jsonError, setJsonError] = useState<string | null>(null);
  const isEdit = environment !== undefined;

  const submission = useSubmission(toRequest(trimStrings(values)), {
    send: ({ name, clusterId, ...body }) =>
      isEdit
        ? updateEnvironment({
            path: { id: environment.id },
            body,
            headers: { 'If-Match': environment.etag },
          })
        : createEnvironment({ body: { name, clusterId, ...body } }),
    onSuccess: (saved) => {
      queryClient.setQueryData(queryKeys.admin.environments.detail(saved.id), saved);
      afterChange(`${isEdit ? 'Saved' : 'Created'} the environment ${saved.displayName}`, [
        queryKeys.admin.environments.all,
        queryKeys.catalog.environments,
        queryKeys.clusters.all,
        queryKeys.instances.all,
      ]);
      onSaved(saved);
    },
    onError: (error) => {
      if (isEdit && error instanceof ApiError && error.status === 412) {
        // Then the page offers to begin again with what somebody else has saved.
        void queryClient.invalidateQueries({
          queryKey: queryKeys.admin.environments.detail(environment.id),
        });
      }
    },
  });
  const problems = assignErrors(submission.fields ?? [], values);
  const { isDirty, isSubmitted } = form.formState;

  return (
    <FormProvider {...form}>
      <ServerErrorsContext value={problems.fields}>
        <form
          noValidate
          aria-label={isEdit ? 'Environment' : 'New environment'}
          onSubmit={(event) => {
            if (jsonError === null) {
              void form.handleSubmit(submission.submit)(event);
            } else {
              event.preventDefault();
            }
          }}
        >
          <Stack sx={{ gap: 2 }}>
            {/* Afterwards the form begins again with what was saved, so that whatever is entered
            meanwhile would be lost. Some fields are not native, and only know "inert". */}
            <Box
              component="fieldset"
              disabled={submission.isPending}
              inert={submission.isPending}
              sx={{ display: 'contents' }}
            >
              <IdentityFields environment={environment} />
              <FormControlLabel
                label="Edit the settings as JSON"
                control={
                  <Switch
                    checked={isJson}
                    // The fields could not show what cannot be read.
                    disabled={jsonError !== null}
                    onChange={(_, isOn) => {
                      setIsJson(isOn);
                    }}
                  />
                }
              />
              {isJson ? (
                <JsonSettings
                  error={jsonError}
                  onError={setJsonError}
                  hasProblems={isSubmitted}
                  serverErrors={problems.fields}
                />
              ) : (
                <SettingsFields environmentId={environment?.id} />
              )}
            </Box>
            <FormProblems
              error={submission.fields === null ? submission.error : null}
              others={problems.others}
              warnings={[]}
            />
            <Button
              type="submit"
              variant="contained"
              sx={{ alignSelf: 'flex-start' }}
              loading={submission.isPending}
              disabled={jsonError !== null || (isEdit && !isDirty)}
            >
              {isEdit ? 'Save' : 'Create environment'}
            </Button>
          </Stack>
        </form>
      </ServerErrorsContext>
    </FormProvider>
  );
}

function toRequest({ settings, sortOrder, ...values }: EnvironmentValues) {
  return { ...values, sortOrder: sortOrder ?? 0, settings: toSettings(settings) };
}
