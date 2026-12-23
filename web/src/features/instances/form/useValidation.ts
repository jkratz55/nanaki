import { keepPreviousData, useQuery } from '@tanstack/react-query';
import type { ValidationResult } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { useDebounced } from '@/lib/useDebounced';

const delayMs = 400;

/**
 * Asks the Portal what would come of a request, as soon as the user pauses. Until there is an
 * answer, the previous one stays, and `isOutdated` is true.
 *
 * @param request What to ask about, or null if there is nothing yet.
 * @param validate Sends the request. It must depend on nothing else.
 */
export function useValidation<T>(
  request: T | null,
  validate: (request: T, signal: AbortSignal) => Promise<ValidationResult>,
) {
  // Equal requests are the same one, although each rendering makes a new object.
  const current = JSON.stringify(request);
  const settled = useDebounced(current, delayMs);
  const { data, error, isPlaceholderData } = useQuery({
    queryKey: queryKeys.validations(settled),
    queryFn: ({ signal }) => validate(JSON.parse(settled) as T, signal),
    enabled: request !== null && settled !== 'null',
    placeholderData: keepPreviousData,
    // Somebody else may take the name in the meantime.
    staleTime: 0,
    gcTime: 0,
  });
  return { data, error, isOutdated: isPlaceholderData || settled !== current };
}
