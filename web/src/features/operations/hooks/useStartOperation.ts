import { useMutation, useQueryClient } from '@tanstack/react-query';
import { createOperation, type CreateOperationRequest } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';

/** Starts an operation on an instance. `useOperation` tells how it goes on. */
export function useStartOperation(instanceId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: CreateOperationRequest) =>
      createOperation({ path: { id: instanceId }, body }),
    onSuccess: (operation) => {
      // Outdated from the beginning: it may have ended before this answer has arrived.
      queryClient.setQueryData(queryKeys.operations.detail(operation.id), operation, {
        updatedAt: 0,
      });
      void queryClient.invalidateQueries({ queryKey: queryKeys.operations.lists });
      void queryClient.invalidateQueries({ queryKey: queryKeys.instances.detail(instanceId) });
      void queryClient.invalidateQueries({ queryKey: queryKeys.instances.activities });
    },
  });
}
