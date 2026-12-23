import { updateUser, type User } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { ConfirmRequestDialog } from '@/components/ConfirmRequestDialog';
import { useAfterChange } from '@/components/useAfterChange';
import { personName } from '@/lib/personName';

interface ChangeAdminDialogProps {
  /** The user as they were when the dialog was opened. */
  user: User;
  isOpen: boolean;
  onClose: () => void;
}

/** Makes somebody an administrator, or no longer one, once the user has agreed. */
export function ChangeAdminDialog({ user, isOpen, onClose }: ChangeAdminDialogProps) {
  const afterChange = useAfterChange();
  const { id, email } = user;
  const name = personName(user);
  const isAdmin = !user.isAdmin;
  return (
    <ConfirmRequestDialog
      isOpen={isOpen}
      onClose={onClose}
      title={isAdmin ? `Make ${name} an administrator?` : `Remove ${name} as an administrator?`}
      action={isAdmin ? 'Make administrator' : 'Remove administrator'}
      isDestructive={!isAdmin}
      send={() => updateUser({ path: { id }, body: { isAdmin } })}
      onDone={() => {
        afterChange(`${name} is ${isAdmin ? 'now' : 'no longer'} an administrator`, [
          queryKeys.admin.users.all,
        ]);
      }}
    >
      {isAdmin
        ? `${email} will be able to see and change all instances, including their passwords, and to approve changes.`
        : `${email} will only see the instances of their own teams. Whoever the configuration of the Portal names as an administrator becomes one again with the next sign-in.`}
    </ConfirmRequestDialog>
  );
}
