import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useFormContext } from 'react-hook-form';
import { z } from 'zod';
import { catalogQueries } from '@/api/catalogQueries';
import { assignInstance, type InstanceDetail } from '@/api/generated';
import { useTeams } from '@/api/hooks/useTeams';
import { queryKeys } from '@/api/queryKeys';
import { ChoiceField, type Choice } from '@/components/form/ChoiceField';
import { FormDialog } from '@/components/form/FormDialog';
import { useAfterChange } from '@/components/useAfterChange';
import { changedFields } from '@/lib/changedFields';

interface AssignTeamDialogProps {
  instance: InstanceDetail;
  isOpen: boolean;
  onClose: () => void;
}

const schema = z.object({ teamId: z.string(), costCenterId: z.string() });
type OwnerValues = z.infer<typeof schema>;

/**
 * Says to whom an instance belongs that Nanaki does not manage. That is kept in the Portal, so
 * nothing happens in the cluster.
 */
export function AssignTeamDialog({ instance, isOpen, onClose }: AssignTeamDialogProps) {
  const afterChange = useAfterChange();
  const { id, name, team, costCenter } = instance;
  const initial = useMemo(
    () => ({ teamId: team?.id ?? '', costCenterId: costCenter?.id ?? '' }),
    [team?.id, costCenter?.id],
  );
  return (
    <FormDialog
      isOpen={isOpen}
      onClose={onClose}
      title={`Assign ${name} to a team`}
      action="Assign"
      schema={schema}
      initial={initial}
      isEdit
      send={(values, before) =>
        assignInstance({ path: { id }, body: changedFields(toRequest(before), toRequest(values)) })
      }
      onSaved={(saved) => {
        const owner = saved.team === null ? 'nobody' : saved.team.name;
        afterChange(`${name} belongs to ${owner} now`, [
          queryKeys.instances.all,
          queryKeys.teams.all,
        ]);
      }}
    >
      <OwnerChoices instance={instance} />
    </FormDialog>
  );
}

/** Lets the user choose a team, and suggests the cost center that it usually has. */
function OwnerChoices({ instance: { team, costCenter } }: Pick<AssignTeamDialogProps, 'instance'>) {
  const teams = useTeams().data?.items ?? [];
  const costCenters = useQuery(catalogQueries.costCenters).data?.items ?? [];
  const { getValues, setValue } = useFormContext<OwnerValues>();
  return (
    <>
      <ChoiceField<OwnerValues>
        name="teamId"
        label="Team"
        helperText="Its members can see the instance and work with it"
        choices={withCurrent(
          { value: '', label: 'Nobody, unless the instance has a label that says so' },
          teams
            .filter(({ active }) => active)
            .map((each) => ({ value: each.id, label: each.name })),
          team && { value: team.id, label: team.name },
        )}
        onChoose={(teamId) => {
          setValue('teamId', teamId, { shouldDirty: true });
          const usual = teams.find((each) => each.id === teamId)?.defaultCostCenter;
          if (usual && getValues('costCenterId') === '') {
            setValue('costCenterId', usual.id, { shouldDirty: true });
          }
        }}
      />
      <ChoiceField<OwnerValues>
        name="costCenterId"
        label="Cost center"
        choices={withCurrent(
          { value: '', label: 'None' },
          costCenters.map((each) => ({ value: each.id, label: `${each.code} · ${each.name}` })),
          costCenter && { value: costCenter.id, label: `${costCenter.code} · ${costCenter.name}` },
        )}
      />
    </>
  );
}

/** Adds what the instance has now, which may still be loading or no longer be offered. */
function withCurrent(none: Choice, choices: readonly Choice[], current: Choice | null): Choice[] {
  const isMissing = current !== null && choices.every(({ value }) => value !== current.value);
  return isMissing ? [none, current, ...choices] : [none, ...choices];
}

function toRequest({ teamId, costCenterId }: OwnerValues) {
  return {
    teamId: teamId === '' ? null : teamId,
    costCenterId: costCenterId === '' ? null : costCenterId,
  };
}
