import { useId, useState, type ReactNode } from 'react';
import Button from '@mui/material/Button';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogTitle from '@mui/material/DialogTitle';
import Stack from '@mui/material/Stack';
import { FormProvider, type FieldValues } from 'react-hook-form';
import type { z } from 'zod';
import { trimStrings } from '@/lib/trimStrings';
import { assignErrors } from './assignErrors';
import { FormProblems } from './FormProblems';
import { ServerErrorsContext } from './ServerErrorsContext';
import { useSubmission } from './useSubmission';
import { useValues } from './useValues';

interface FormDialogProps<Values extends FieldValues, Result> {
  isOpen: boolean;
  title: string;
  /** What the button says, such as "Create team". */
  action: string;
  /** The rules. It must stay the same object as long as the rules do. */
  schema: z.ZodType<Values, Values>;
  /** What the form contains when the dialog opens. */
  initial: Values;
  /** Whether it changes something, which is pointless as long as everything is as before. */
  isEdit?: boolean;
  /**
   * Sends the request. Gets the values without spaces around them, and what the form began with.
   * An edit has to compare with that and not with what is there now: otherwise it would undo what
   * somebody else has changed while the dialog was open. The query client remembers the result,
   * so it must not contain a secret.
   */
  send: (values: Values, before: Values) => Promise<Result>;
  /** Called before the dialog closes. */
  onSaved?: (result: Result) => void;
  onClose: () => void;
  /** The fields. They find their values by themselves. */
  children: ReactNode;
}

/** Creates or changes something with a form. What the Portal refuses is shown at its field. */
export function FormDialog<Values extends FieldValues, Result>({
  isOpen,
  title,
  ...content
}: FormDialogProps<Values, Result>) {
  const id = useId();
  return (
    // Only its buttons close it: a click next to it would throw away what was entered.
    <Dialog open={isOpen} aria-labelledby={id}>
      <DialogTitle id={id}>{title}</DialogTitle>
      <Content {...content} />
    </Dialog>
  );
}

/** Exists only while the dialog is open, so that it always begins with the initial values. */
function Content<Values extends FieldValues, Result>({
  action,
  schema,
  initial,
  isEdit = false,
  send,
  onSaved,
  onClose,
  children,
}: Omit<FormDialogProps<Values, Result>, 'isOpen' | 'title'>) {
  const [before] = useState(initial);
  const { form, values } = useValues(schema, before);
  const submission = useSubmission(trimStrings(values), {
    send: (request) => send(request, before),
    onSuccess: (result) => {
      onSaved?.(result);
      onClose();
    },
  });
  const problems = assignErrors(submission.fields ?? [], values);
  // The message about the fields as a whole says nothing that they do not say themselves.
  const error = submission.fields === null ? submission.error : null;
  return (
    <FormProvider {...form}>
      <ServerErrorsContext value={problems.fields}>
        <form
          noValidate
          onSubmit={(event) => {
            void form.handleSubmit(submission.submit)(event);
          }}
          // Between the dialog and its content, which scrolls.
          style={{ display: 'contents' }}
        >
          <DialogContent dividers>
            <Stack sx={{ gap: 3 }}>
              {children}
              <FormProblems error={error} others={problems.others} warnings={[]} />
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
              disabled={isEdit && !form.formState.isDirty}
            >
              {action}
            </Button>
          </DialogActions>
        </form>
      </ServerErrorsContext>
    </FormProvider>
  );
}
