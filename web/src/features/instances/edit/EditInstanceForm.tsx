import { useMemo, useState } from 'react';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Stack from '@mui/material/Stack';
import { useQueryClient } from '@tanstack/react-query';
import { FormProvider } from 'react-hook-form';
import { ApiError } from '@/api/ApiError';
import {
  updateInstance,
  validateInstanceUpdate,
  type InstanceDetail,
  type UpdateInstanceRequest,
} from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { FormProblems } from '@/components/form/FormProblems';
import { FormSection } from '@/components/form/FormSection';
import { ServerErrorsContext } from '@/components/form/ServerErrorsContext';
import { useSubmission } from '@/components/form/useSubmission';
import { useNotify } from '@/components/useNotify';
import { ConfigEditor } from '../form/ConfigEditor';
import { DurabilityFields } from '../form/DurabilityFields';
import type { FormCatalog } from '../form/formCatalog';
import { InstanceFormContext, type InstanceForm } from '../form/InstanceFormContext';
import {
  toUpdateRequest,
  type Acknowledgements,
  type InstanceValues,
} from '../form/instanceValues';
import { OwnerFields } from '../form/OwnerFields';
import { ReasonField } from '../form/ReasonField';
import { SecurityFields } from '../form/SecurityFields';
import { toServerErrors } from '../form/serverErrors';
import { SizingFields } from '../form/SizingFields';
import { useInstanceValues } from '../form/useInstanceValues';
import { useValidation } from '../form/useValidation';
import { Consequences } from './Consequences';
import { FixedFields } from './FixedFields';
import { withAcknowledgements } from './withAcknowledgements';

interface EditInstanceFormProps {
  /** What the change is based on. */
  instance: InstanceDetail;
  /** The same as the form contains it. */
  before: InstanceValues;
  catalog: FormCatalog;
  /** Begins again with what the instance is like now. */
  onReload: () => void;
  onClose: () => void;
}

/** The form for changes to an instance, with what they bring about. */
export function EditInstanceForm({
  instance,
  before,
  catalog,
  onReload,
  onClose,
}: EditInstanceFormProps) {
  const { id, name, desiredSpecEtag, manifestDrift } = instance;
  const notify = useNotify();
  const queryClient = useQueryClient();
  const { form, values } = useInstanceValues(catalog, before, before);
  const [acknowledged, setAcknowledged] = useState<Acknowledgements>({
    tlsChange: false,
    overwrite: false,
    dataLoss: false,
  });
  const environment = catalog.environments.find((each) => each.id === values.environmentId);

  const change = toUpdateRequest(before, values);
  // Manual edits can also be undone without changing anything else.
  const hasChanged = change !== null && (Object.keys(change).length > 0 || manifestDrift);
  const validate = useMemo(
    () => (body: UpdateInstanceRequest, signal: AbortSignal) =>
      validateInstanceUpdate({ path: { id }, body, signal }),
    [id],
  );
  const validation = useValidation(hasChanged ? change : null, validate);
  const result = hasChanged ? validation.data : undefined;
  const derived = result?.derived ?? null;

  const request = change && withAcknowledgements(change, acknowledged, values.reason);
  const submission = useSubmission(request, {
    send: (body: UpdateInstanceRequest) =>
      updateInstance({
        path: { id },
        body,
        ...(desiredSpecEtag !== null && { headers: { 'If-Match': desiredSpecEtag } }),
      }),
    onSuccess: ({ instance: updated, changeRequest }) => {
      queryClient.setQueryData(queryKeys.instances.detail(id), updated);
      void queryClient.invalidateQueries({ queryKey: queryKeys.instances.lists });
      void queryClient.invalidateQueries({ queryKey: queryKeys.instances.activities });
      void queryClient.invalidateQueries({ queryKey: queryKeys.changes.lists });
      notify.success(
        changeRequest === null
          ? `${name} is already like that`
          : `The change to ${name} is on its way`,
      );
      onClose();
    },
  });
  const problems = toServerErrors(submission.fields ?? result?.fields ?? [], values);
  const context: InstanceForm = {
    catalog,
    environment,
    before,
    derived,
  };
  const isOutdated = submission.error instanceof ApiError && submission.error.status === 412;
  const consequences = derived?.changes.map(({ code }) => code) ?? [];
  const isMissingConsent =
    (consequences.includes('tls_protocol_change') && !acknowledged.tlsChange) ||
    (consequences.includes('manual_edits_overwritten') && !acknowledged.overwrite) ||
    (consequences.includes('data_loss') && !acknowledged.dataLoss);

  return (
    <FormProvider {...form}>
      <InstanceFormContext value={context}>
        <ServerErrorsContext value={problems.fields}>
          <form
            noValidate
            aria-label={`Edit ${name}`}
            onSubmit={(event) => {
              void form.handleSubmit(submission.submit)(event);
            }}
            // Between the dialog and its content, which scrolls.
            style={{ display: 'contents' }}
          >
            <DialogContent dividers>
              <Stack sx={{ gap: 2 }}>
                <FixedFields instance={instance} />
                <SizingFields engine={values.engine} />
                {values.engine === 'dragonfly' && <DurabilityFields />}
                <SecurityFields />
                <ConfigEditor engine={values.engine} />
                <FormSection title="Ownership">
                  <OwnerFields
                    current={{
                      team: instance.team?.name,
                      costCenter:
                        instance.costCenter === null
                          ? undefined
                          : `${instance.costCenter.code} · ${instance.costCenter.name}`,
                    }}
                  />
                </FormSection>
                <FormSection title="Reason">
                  <ReasonField />
                </FormSection>
                <Consequences
                  derived={derived}
                  acknowledged={acknowledged}
                  onAcknowledge={setAcknowledged}
                />
                <FormProblems
                  error={submission.error ?? validation.error}
                  others={problems.others}
                  warnings={result?.warnings ?? []}
                  action={
                    isOutdated && (
                      <Button color="inherit" size="small" onClick={onReload}>
                        Reload
                      </Button>
                    )
                  }
                />
              </Stack>
            </DialogContent>
            <DialogActions>
              <Button onClick={onClose} disabled={submission.isPending}>
                Cancel
              </Button>
              <Button
                type="submit"
                variant="contained"
                loading={submission.isPending}
                // What must be agreed to is known only when the Portal has answered.
                disabled={
                  derived === null ||
                  validation.isOutdated ||
                  isMissingConsent ||
                  problems.fields.size + problems.others.length > 0
                }
              >
                Submit change
              </Button>
            </DialogActions>
          </form>
        </ServerErrorsContext>
      </InstanceFormContext>
    </FormProvider>
  );
}
