import { useWatch } from 'react-hook-form';
import { FormSection } from '@/components/form/FormSection';
import { NumberField } from '@/components/form/NumberField';
import { SwitchField } from '@/components/form/SwitchField';
import { useInstanceForm } from './InstanceFormContext';
import { defaultTieringStorageGb, type InstanceValues } from './instanceValues';
import { ScheduleField } from './ScheduleField';

/** What Dragonfly keeps on disk. The volumes themselves cannot be changed later. */
export function DurabilityFields() {
  const { environment, before, derived } = useInstanceForm();
  const [hasSnapshots, hasTiering, memoryMb] = useWatch<
    InstanceValues,
    ['hasSnapshots', 'hasTiering', 'memoryMb']
  >({ name: ['hasSnapshots', 'hasTiering', 'memoryMb'] });
  const isExisting = before !== undefined;
  const fixed = 'Cannot be changed without recreating the instance';
  const snapshotDefault = derived?.storageGbPerPod ?? undefined;
  const maxTiering = environment?.dragonfly.maxTieringStorageGb ?? Infinity;
  const tieringDefault =
    memoryMb === null ? undefined : defaultTieringStorageGb(memoryMb, maxTiering);
  return (
    <FormSection title="Durability">
      <SwitchField<InstanceValues>
        name="hasSnapshots"
        label="Snapshots"
        isDisabled={isExisting}
        helperText={explainSnapshots(isExisting, hasSnapshots)}
      />
      {hasSnapshots && (
        <>
          <ScheduleField />
          <NumberField<InstanceValues>
            name="snapshotStorageGb"
            label="Snapshot storage per pod"
            unit="GiB"
            min={1}
            fallback={snapshotDefault}
            isDisabled={isExisting}
            helperText={isExisting ? fixed : explainSize(snapshotDefault)}
          />
        </>
      )}
      {(isExisting ? hasTiering : environment?.dragonfly.tieringEnabled === true) && (
        <SwitchField<InstanceValues>
          name="hasTiering"
          label="Tiering"
          isDisabled={isExisting}
          helperText={isExisting ? fixed : 'Moves values that are rarely used to disk'}
        />
      )}
      {hasTiering && (
        <NumberField<InstanceValues>
          name="tieringStorageGb"
          label="Tiering storage per pod"
          unit="GiB"
          min={1}
          max={environment?.dragonfly.maxTieringStorageGb}
          fallback={tieringDefault}
          isDisabled={isExisting}
          helperText={isExisting ? fixed : explainSize(tieringDefault)}
        />
      )}
    </FormSection>
  );
}

function explainSnapshots(isExisting: boolean, isOn: boolean): string {
  if (isOn) {
    return isExisting
      ? 'Cannot be turned off without recreating the instance'
      : 'Each pod gets a volume, to which Dragonfly saves its data';
  }
  return 'Snapshots cannot be enabled later without recreating the instance';
}

function explainSize(gib: number | undefined): string {
  const usual = gib === undefined ? '' : `Leave it empty for ${gib} GiB. `;
  return `${usual}Cannot be changed later.`;
}
