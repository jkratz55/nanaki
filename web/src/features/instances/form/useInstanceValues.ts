import { useEffect, useMemo } from 'react';
import { zodResolver } from '@hookform/resolvers/zod';
import { useForm, useWatch } from 'react-hook-form';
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
  const form = useForm<InstanceValues>({ defaultValues, resolver: zodResolver(schema) });
  const values = useWatch({ control: form.control, compute: (all: InstanceValues) => all });
  const { trigger } = form;
  useEffect(() => {
    // The rules for one field depend on others: more shards need more memory.
    void trigger();
  }, [values, schema, trigger]);
  return { form, values };
}
