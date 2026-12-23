import Grid from '@mui/material/Grid';
import { NumberField } from '@/components/form/NumberField';
import { SwitchField } from '@/components/form/SwitchField';
import { TextInput } from '@/components/form/TextInput';
import { EngineSection } from './EngineSection';
import type { EnvironmentValues } from './environmentValues';
import { useSetting } from './useSetting';

interface DragonflyFieldsProps {
  /** Whether the environment has managed instances of Dragonfly. */
  isInUse: boolean;
}

/** The settings for instances of Dragonfly. */
export function DragonflyFields({ isInUse }: DragonflyFieldsProps) {
  const hasTiering = useSetting(({ dragonfly }) => dragonfly.tieringEnabled);
  const half = { xs: 12, sm: 6 };
  const third = { xs: 12, sm: 4 };
  return (
    <EngineSection engine="dragonfly" isInUse={isInUse}>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name="settings.dragonfly.snapshotStorageFactor"
          label="Snapshot volume size"
          unit="× memory"
          step={0.1}
        />
      </Grid>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name="settings.dragonfly.maxShards"
          label="Most shards per pod"
          step={1}
          helperText="Each is a thread and needs a CPU"
        />
      </Grid>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name="settings.dragonfly.minMemoryPerShardMb"
          label="Least memory per shard"
          unit="MiB"
          step={1}
        />
      </Grid>
      <Grid size={12}>
        <SwitchField<EnvironmentValues>
          name="settings.dragonfly.tieringEnabled"
          label="Offer tiering"
          helperText="Instances can move data that is hardly used to a disk"
        />
      </Grid>
      {hasTiering && (
        <>
          <Grid size={half}>
            <TextInput<EnvironmentValues>
              name="settings.dragonfly.tieringStorageClassName"
              label="Storage class for tiering"
              isCode
            />
          </Grid>
          <Grid size={half}>
            <NumberField<EnvironmentValues>
              name="settings.dragonfly.maxTieringStorageGb"
              label="Most storage for tiering per pod"
              unit="GiB"
              step={1}
            />
          </Grid>
        </>
      )}
    </EngineSection>
  );
}
