import Grid from '@mui/material/Grid';
import { useFormContext } from 'react-hook-form';
import { ChoiceField } from '@/components/form/ChoiceField';
import { defaultCostCenter } from './fitValues';
import { useInstanceForm } from './InstanceFormContext';
import type { InstanceValues } from './instanceValues';

interface OwnerFieldsProps {
  /** Those that an existing instance has. They may no longer be offered. */
  current?: { team: string | undefined; costCenter: string | undefined };
}

/** Who is responsible for the instance and who pays for it. */
export function OwnerFields({ current }: OwnerFieldsProps) {
  const { catalog, before } = useInstanceForm();
  const { getValues, setValue } = useFormContext<InstanceValues>();
  const half = { xs: 12, sm: 6 };

  const chooseTeam = (teamId: string) => {
    const options = { shouldDirty: true, shouldTouch: true };
    const usual = defaultCostCenter(catalog, getValues('teamId'));
    const costCenterId = getValues('costCenterId');
    setValue('teamId', teamId, options);
    // Whoever has chosen another cost center than the usual one means it.
    if (before === undefined && (costCenterId === '' || costCenterId === usual)) {
      setValue('costCenterId', defaultCostCenter(catalog, teamId));
    }
  };

  return (
    <Grid container spacing={3}>
      <Grid size={half}>
        <ChoiceField<InstanceValues>
          name="teamId"
          label="Team"
          choices={withCurrent(
            catalog.teams.map(({ id, name }) => ({ value: id, label: name })),
            before?.teamId,
            current?.team,
          )}
          helperText="Its members can see and change the instance"
          onChoose={chooseTeam}
        />
      </Grid>
      <Grid size={half}>
        <ChoiceField<InstanceValues>
          name="costCenterId"
          label="Cost center"
          choices={withCurrent(
            catalog.costCenters.map(({ id, code, name }) => ({
              value: id,
              label: `${code} · ${name}`,
            })),
            before?.costCenterId,
            current?.costCenter,
          )}
        />
      </Grid>
    </Grid>
  );
}

function withCurrent(
  choices: { value: string; label: string }[],
  value: string | undefined,
  label: string | undefined,
) {
  const isMissing = value !== undefined && value !== '' && choices.every((c) => c.value !== value);
  return isMissing ? [{ value, label: label ?? value }, ...choices] : choices;
}
