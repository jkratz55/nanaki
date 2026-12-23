import { queryKeys } from '@/api/queryKeys';
import { useAfterChange } from '@/components/useAfterChange';

/** Returns a function that says that a member was changed, and fetches again what shows it. */
export function useAfterMemberChange() {
  const afterChange = useAfterChange();
  return (message: string) => {
    // The user may have changed their own role.
    afterChange(message, [queryKeys.teams.all, queryKeys.session, queryKeys.admin.users.all]);
  };
}
