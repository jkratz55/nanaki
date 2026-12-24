import { useMutation } from '@tanstack/react-query';
import { ApiError } from '@/api/ApiError';
import type { FieldError } from '@/api/generated';

interface SubmissionOptions<Request, Result> {
  send: (request: Request) => Promise<Result>;
  onSuccess: (result: Result) => void;
  onError?: (error: Error) => void;
}

/**
 * Sends the request of a form. What went wrong is forgotten as soon as the user changes the
 * request.
 *
 * @param request What the form amounts to now.
 */
export function useSubmission<Request, Result>(
  request: Request | null,
  { send, onSuccess, onError }: SubmissionOptions<Request, Result>,
) {
  const mutation = useMutation({
    mutationFn: send,
    onSuccess,
    ...(onError !== undefined && { onError }),
  });
  const isCurrent = JSON.stringify(mutation.variables) === JSON.stringify(request);
  const error = isCurrent ? mutation.error : null;
  const fields: readonly FieldError[] | null =
    error instanceof ApiError && error.fields.length > 0 ? error.fields : null;
  return {
    submit: () => {
      if (request !== null) {
        mutation.mutate(request);
      }
    },
    // The form stays as it is until the next page has replaced it.
    isPending: mutation.isPending || mutation.isSuccess,
    error,
    /** What is wrong with which field, or null if the Portal has not complained about any. */
    fields,
  };
}
