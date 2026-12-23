import { useMutation, useQueryClient } from '@tanstack/react-query';
import {
  approveChangeRequest,
  cancelChangeRequest,
  rejectChangeRequest,
  retryChangeRequest,
  type ChangeRequest,
} from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import type { ChangeAction } from '../changeActions';

interface ActionRequest {
  action: ChangeAction;
  comment: string;
}

/** Decides about a change request, cancels it or tries it again. */
export function useChangeAction(id: string, onSuccess: (change: ChangeRequest) => void) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ action, comment }: ActionRequest) => send(id, action, comment.trim()),
    onSuccess: (change) => {
      // Trying again returns another change request.
      queryClient.setQueryData(queryKeys.changes.detail(change.id), change);
      void queryClient.invalidateQueries({ queryKey: queryKeys.changes.lists });
      void queryClient.invalidateQueries({ queryKey: queryKeys.instances.all });
      onSuccess(change);
    },
  });
}

function send(id: string, action: ChangeAction, comment: string): Promise<ChangeRequest> {
  const path = { id };
  switch (action) {
    case 'approve':
      return approveChangeRequest({ path, body: comment === '' ? {} : { comment } });
    case 'reject':
      return rejectChangeRequest({ path, body: { comment } });
    case 'cancel':
      return cancelChangeRequest({ path });
    case 'retry':
      return retryChangeRequest({ path });
  }
}
