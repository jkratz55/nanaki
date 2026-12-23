import { useMemo } from 'react';
import { z } from 'zod';
import { addTeamMember, type TeamDetail } from '@/api/generated';
import { ChoiceField } from '@/components/form/ChoiceField';
import { FormDialog } from '@/components/form/FormDialog';
import { TextInput } from '@/components/form/TextInput';
import { useAfterMemberChange } from './hooks/useAfterMemberChange';
import { roleNames } from './roleNames';

interface AddMemberDialogProps {
  team: TeamDetail;
  isOpen: boolean;
  onClose: () => void;
}

interface MemberValues {
  email: string;
  role: 'member' | 'owner';
}

const maxEmailLength = 254;
const emailPattern = /^[^@\s]+@[^@\s]+$/;
const initial: MemberValues = { email: '', role: 'member' };

/** Adds somebody to a team by their e-mail address. */
export function AddMemberDialog({ team, isOpen, onClose }: AddMemberDialogProps) {
  const afterChange = useAfterMemberChange();
  const schema = useMemo(() => memberSchema(team.members.map(({ email }) => email)), [team]);
  return (
    <FormDialog
      isOpen={isOpen}
      onClose={onClose}
      title={`Add a member to ${team.name}`}
      action="Add member"
      schema={schema}
      initial={initial}
      send={(body) => addTeamMember({ path: { id: team.id }, body })}
      onSaved={({ email }) => {
        afterChange(`Added ${email} to ${team.name}`);
      }}
    >
      <TextInput<MemberValues>
        name="email"
        label="E-mail address"
        helperText="Whoever has never signed in is shown as pending until they do"
        hasFocus
      />
      <ChoiceField<MemberValues>
        name="role"
        label="Role"
        helperText="Members work with the instances. Owners also decide who is in the team."
        choices={[
          { value: 'member', label: roleNames.member },
          { value: 'owner', label: roleNames.owner },
        ]}
      />
    </FormDialog>
  );
}

function memberSchema(present: readonly string[]) {
  const taken = new Set(present.map((email) => email.toLowerCase()));
  return z.object({
    email: z.string().superRefine((value, context) => {
      const email = value.trim();
      if (!emailPattern.test(email) || email.length > maxEmailLength) {
        context.addIssue({ code: 'custom', message: 'Enter an e-mail address' });
      } else if (taken.has(email.toLowerCase())) {
        // The Portal would change their role.
        context.addIssue({ code: 'custom', message: 'Is in the team already' });
      }
    }),
    role: z.enum(['member', 'owner']),
  });
}
