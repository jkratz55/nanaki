import type { Engine } from '@/api/generated';
import { FormSection } from '@/components/form/FormSection';
import { NumberField } from '@/components/form/NumberField';
import { limitsOf } from './formCatalog';
import { useInstanceForm } from './InstanceFormContext';
import type { InstanceValues } from './instanceValues';
import { MemoryField } from './MemoryField';
import { ReplicasField } from './ReplicasField';
import { VersionField } from './VersionField';

interface SizingFieldsProps {
  engine: Engine;
}

/** Which version the instance has and how big it is. */
export function SizingFields({ engine }: SizingFieldsProps) {
  const { environment, before } = useInstanceForm();
  const limits = limitsOf(environment, engine);
  const allowed = new Set(limits?.allowedReplicas);
  if (before !== undefined) {
    allowed.add(before.replicas);
  }
  return (
    <FormSection title="Sizing">
      <VersionField engine={engine} />
      <MemoryField limits={limits} />
      <ReplicasField engine={engine} allowed={[...allowed].sort((a, b) => a - b)} />
      {engine === 'dragonfly' && (
        <NumberField<InstanceValues>
          name="shards"
          label="Shards"
          min={1}
          max={environment?.dragonfly.maxShards}
          step={1}
          helperText="CPU cores and threads per pod"
        />
      )}
    </FormSection>
  );
}
