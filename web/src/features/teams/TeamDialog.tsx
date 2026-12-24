import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { z } from 'zod';
import { catalogQueries } from '@/api/catalogQueries';
import { createTeam, updateTeam, type Team } from '@/api/generated';
import { queryKeys } from '@/api/queryKeys';
import { ChoiceField } from '@/components/form/ChoiceField';
import { FormDialog } from '@/components/form/FormDialog';
import { SwitchField } from '@/components/form/SwitchField';
import { TextInput } from '@/components/form/TextInput';
import { useAfterChange } from '@/components/useAfterChange';
import { changedFields } from '@/lib/changedFields';
import { displayName, slug } from '@/lib/fieldRules';

interface TeamDialogProps {
  /** The team to change. Without it, a new one is created. */
  team?: Team;
  isOpen: boolean;
  onClose: () => void;
}

const schema = z.object({
  slug: slug('Enter an identifier'),
  name: displayName(),
  defaultCostCenterId: z.string(),
  active: z.boolean(),
});

type TeamValues = z.infer<typeof schema>;

/** Creates a team or changes one, which only administrators can do. */
export function TeamDialog({ team, isOpen, onClose }: TeamDialogProps) {
  const afterChange = useAfterChange();
  const costCenters = useQuery(catalogQueries.costCenters).data?.items ?? [];
  const initial = useMemo(() => valuesOf(team), [team]);
  const current = team?.defaultCostCenter;
  // The one that the team has may be retired.
  const choices =
    current && costCenters.every(({ id }) => id !== current.id)
      ? [current, ...costCenters]
      : costCenters;
  return (
    <FormDialog
      isOpen={isOpen}
      onClose={onClose}
      title={team === undefined ? 'New team' : `Edit ${team.name}`}
      action={team === undefined ? 'Create team' : 'Save'}
      schema={schema}
      initial={initial}
      isEdit={team !== undefined}
      send={(values, before) =>
        team === undefined
          ? createTeam({ body: toCreation(values) })
          : updateTeam({ path: { id: team.id }, body: toChange(before, values) })
      }
      onSaved={({ name }) => {
        afterChange(team === undefined ? `Created the team ${name}` : `Saved the team ${name}`, [
          queryKeys.teams.all,
          queryKeys.session,
          queryKeys.instances.all,
        ]);
      }}
    >
      <TextInput<TeamValues> name="name" label="Name" hasFocus />
      <TextInput<TeamValues>
        name="slug"
        label="Identifier"
        isCode
        isDisabled={team !== undefined}
        helperText={
          team === undefined
            ? 'Such as payments-api. It becomes a label of all pods and cannot be changed later.'
            : 'Cannot be changed, because it is a label of all pods'
        }
      />
      <ChoiceField<TeamValues>
        name="defaultCostCenterId"
        label="Default cost center"
        helperText="Suggested for new instances of the team"
        choices={[
          { value: '', label: 'None' },
          ...choices.map(({ id, code, name }) => ({ value: id, label: `${code} · ${name}` })),
        ]}
      />
      {team !== undefined && (
        <SwitchField<TeamValues>
          name="active"
          label="Active"
          helperText="An inactive team cannot get instances. It must not have any."
        />
      )}
    </FormDialog>
  );
}

function valuesOf(team: Team | undefined): TeamValues {
  return {
    slug: team?.slug ?? '',
    name: team?.name ?? '',
    defaultCostCenterId: team?.defaultCostCenter?.id ?? '',
    active: team?.active ?? true,
  };
}

function toCreation({ slug, name, defaultCostCenterId }: TeamValues) {
  return { slug, name, defaultCostCenterId: orNull(defaultCostCenterId) };
}

function toChange(before: TeamValues, after: TeamValues) {
  const { defaultCostCenterId, ...change } = changedFields(before, after);
  return {
    ...change,
    ...(defaultCostCenterId !== undefined && {
      defaultCostCenterId: orNull(defaultCostCenterId),
    }),
  };
}

function orNull(id: string): string | null {
  return id === '' ? null : id;
}
