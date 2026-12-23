import Grid from '@mui/material/Grid';
import { NumberField } from '@/components/form/NumberField';
import { EngineSection } from './EngineSection';
import type { EnvironmentValues } from './environmentValues';

interface RedisFieldsProps {
  /** Whether the environment has managed instances of Redis. */
  isInUse: boolean;
}

/** The settings for instances of Redis. */
export function RedisFields({ isInUse }: RedisFieldsProps) {
  const third = { xs: 12, sm: 4 };
  return (
    <EngineSection engine="redis" isInUse={isInUse}>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name="settings.redis.storageFactor"
          label="Volume size"
          unit="× memory"
          step={0.1}
        />
      </Grid>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name="settings.redis.maxMemoryPercent"
          label="Memory for data"
          unit="%"
          step={1}
          helperText="The rest is for buffers and for saving"
        />
      </Grid>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name="settings.redis.proxyReplicas"
          label="HAProxy pods"
          step={1}
        />
      </Grid>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name="settings.redis.cpuRequestMillis"
          label="CPU request"
          unit="m"
          step={1}
          helperText="1000 m are one core"
        />
      </Grid>
      <Grid size={third}>
        <NumberField<EnvironmentValues>
          name="settings.redis.cpuLimitMillis"
          label="CPU limit (optional)"
          unit="m"
          step={1}
          helperText="Empty means no limit"
        />
      </Grid>
    </EngineSection>
  );
}
