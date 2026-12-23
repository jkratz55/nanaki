import Delete from '@mui/icons-material/DeleteOutlined';
import Grid from '@mui/material/Grid';
import IconButton from '@mui/material/IconButton';
import { ChoiceField } from '@/components/form/ChoiceField';
import { NumberField } from '@/components/form/NumberField';
import { TextInput } from '@/components/form/TextInput';
import type { EnvironmentValues } from './environmentValues';
import { useSetting } from './useSetting';

interface TolerationRowProps {
  index: number;
  onRemove: () => void;
}

/** One toleration, in the words of Kubernetes. */
export function TolerationRow({ index, onRemove }: TolerationRowProps) {
  const operator = useSetting(({ scheduling }) => scheduling.tolerations[index]?.operator);
  const effect = useSetting(({ scheduling }) => scheduling.tolerations[index]?.effect);
  const path = `settings.scheduling.tolerations.${index}` as const;
  const label = `Toleration ${index + 1}`;
  return (
    <Grid container spacing={2} role="group" aria-label={label} sx={{ alignItems: 'flex-start' }}>
      <Grid size={{ xs: 12, sm: 6, md: 3 }}>
        <TextInput<EnvironmentValues> name={`${path}.key`} label="Key" isCode />
      </Grid>
      <Grid size={{ xs: 12, sm: 6, md: 2 }}>
        <ChoiceField<EnvironmentValues>
          name={`${path}.operator`}
          label="Operator"
          choices={['Equal', 'Exists'].map((name) => ({ value: name, label: name }))}
        />
      </Grid>
      {operator !== 'Exists' && (
        <Grid size={{ xs: 12, sm: 6, md: 2 }}>
          <TextInput<EnvironmentValues> name={`${path}.value`} label="Value" isCode />
        </Grid>
      )}
      <Grid size={{ xs: 12, sm: 6, md: 2 }}>
        <ChoiceField<EnvironmentValues>
          name={`${path}.effect`}
          label="Effect"
          choices={[
            { value: '', label: 'All' },
            ...['NoSchedule', 'PreferNoSchedule', 'NoExecute'].map((name) => ({
              value: name,
              label: name,
            })),
          ]}
        />
      </Grid>
      {effect === 'NoExecute' && (
        <Grid size={{ xs: 12, sm: 6, md: 2 }}>
          <NumberField<EnvironmentValues>
            name={`${path}.tolerationSeconds`}
            label="For"
            unit="s"
            min={0}
            step={1}
            helperText="Empty means forever"
          />
        </Grid>
      )}
      <Grid size="auto">
        <IconButton aria-label={`Remove toleration ${index + 1}`} onClick={onRemove}>
          <Delete fontSize="small" />
        </IconButton>
      </Grid>
    </Grid>
  );
}
