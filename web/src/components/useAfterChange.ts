import { useQueryClient, type QueryKey } from '@tanstack/react-query';
import { useNotify } from './useNotify';

/** Returns a function that says that something was changed, and fetches again what shows it. */
export function useAfterChange() {
  const queryClient = useQueryClient();
  const notify = useNotify();
  return (message: string, outdated: readonly QueryKey[]) => {
    for (const queryKey of outdated) {
      void queryClient.invalidateQueries({ queryKey });
    }
    notify.success(message);
  };
}
