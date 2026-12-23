import Typography from '@mui/material/Typography';
import type { InstanceDetail } from '@/api/generated';
import { engineNames } from '@/components/engineNames';
import { FormSection } from '@/components/form/FormSection';
import { KeyValueGrid } from '@/components/KeyValueGrid';

interface FixedFieldsProps {
  instance: InstanceDetail;
}

/** What cannot be changed, and why. */
export function FixedFields({ instance }: FixedFieldsProps) {
  const { name, engine, environment, cluster } = instance;
  return (
    <FormSection title="Basics">
      <KeyValueGrid
        items={[
          { label: 'Name', value: name },
          { label: 'Engine', value: engineNames[engine] },
          { label: 'Environment', value: environment?.displayName ?? cluster.name },
        ]}
      />
      <Typography variant="body2" color="textSecondary">
        These cannot be changed: the names of the instance’s services and volumes depend on them.
        Create another instance instead.
      </Typography>
    </FormSection>
  );
}
