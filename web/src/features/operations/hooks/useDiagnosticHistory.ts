import { useQuery } from '@tanstack/react-query';
import { listInstanceOperations } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

const query = { kind: 'diagnostic', pageSize: 50 } as const;

/** Fetches the latest diagnostics of an instance, the latest first. */
export function useDiagnosticHistory(instanceId: string, isEnabled: boolean) {
  return useQuery({
    queryKey: queryKeys.operations.list(instanceId, query),
    queryFn: ({ signal }) => listInstanceOperations({ path: { id: instanceId }, query, signal }),
    enabled: isEnabled,
  });
}
