import type { ReactNode } from 'react';
import Alert from '@mui/material/Alert';
import type { Warning } from '@/api/generated';
import { errorMessage } from '@/lib/errorMessage';

interface FormProblemsProps {
  /** Why the request was refused, or could not be checked. */
  error: Error | null;
  /** What is wrong with something that the form does not contain. */
  others: readonly string[];
  /** What the user should know, although it is no obstacle. */
  warnings: readonly Warning[];
  /** What the user can do about the error. */
  action?: ReactNode;
}

/** What belongs to no field of the form. */
export function FormProblems({ error, others, warnings, action }: FormProblemsProps) {
  return (
    <>
      {error !== null && (
        <Alert severity="error" action={action}>
          {errorMessage(error)}
        </Alert>
      )}
      {others.map((message) => (
        <Alert key={message} severity="error">
          {message}
        </Alert>
      ))}
      {warnings.map(({ code, message }) => (
        <Alert key={code} severity="warning">
          {message}
        </Alert>
      ))}
    </>
  );
}
