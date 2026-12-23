import { useMemo } from 'react';
import { useValues } from '@/components/form/useValues';
import type { FormCatalog } from './formCatalog';
import { instanceSchema } from './instanceSchema';
import type { InstanceValues } from './instanceValues';

/** Creates a form for an instance and returns it with its current values. */
export function useInstanceValues(
  catalog: FormCatalog,
  defaultValues: InstanceValues,
  before?: InstanceValues,
) {
  const schema = useMemo(() => instanceSchema(catalog, before), [catalog, before]);
  return useValues<InstanceValues>(schema, defaultValues);
}
