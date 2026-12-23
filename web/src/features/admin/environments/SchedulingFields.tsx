import Add from '@mui/icons-material/Add';
import Button from '@mui/material/Button';
import Typography from '@mui/material/Typography';
import { useFieldArray } from 'react-hook-form';
import { FormSection } from '@/components/form/FormSection';
import { TextInput } from '@/components/form/TextInput';
import type { EnvironmentValues } from './environmentValues';
import { TolerationRow } from './TolerationRow';

/** On which nodes the pods of instances run. */
export function SchedulingFields() {
  const { fields, append, remove } = useFieldArray<
    EnvironmentValues,
    'settings.scheduling.tolerations'
  >({ name: 'settings.scheduling.tolerations' });
  return (
    <FormSection title="Scheduling">
      <TextInput<EnvironmentValues>
        name="settings.scheduling.nodeSelector"
        label="Node labels"
        isCode
        isMultiline
        placeholder="workload=cache"
        helperText="Pods only run on nodes with these labels, one per line. Empty means any node."
      />
      <div>
        <Typography component="h3" variant="body2">
          Tolerations
        </Typography>
        <Typography variant="body2" color="textSecondary">
          Let pods run on nodes with a taint that keeps others away
        </Typography>
      </div>
      {fields.map(({ id }, index) => (
        <TolerationRow
          key={id}
          index={index}
          onRemove={() => {
            remove(index);
          }}
        />
      ))}
      <Button
        startIcon={<Add />}
        sx={{ alignSelf: 'flex-start' }}
        onClick={() => {
          append({ key: '', operator: 'Equal', value: '', effect: '', tolerationSeconds: null });
        }}
      >
        Add a toleration
      </Button>
    </FormSection>
  );
}
