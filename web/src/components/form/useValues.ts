import { useEffect } from 'react';
import { zodResolver } from '@hookform/resolvers/zod';
import { useForm, useWatch, type DefaultValues, type FieldValues } from 'react-hook-form';
import type { z } from 'zod';

/**
 * Creates a form and returns it with its current values.
 *
 * @param schema The rules. It must stay the same object as long as the rules do.
 * @param initial What the form begins with. Later changes have no effect.
 */
export function useValues<Values extends FieldValues>(
  schema: z.ZodType<Values, Values>,
  initial: Values,
) {
  const form = useForm<Values>({
    defaultValues: initial as DefaultValues<Values>,
    resolver: zodResolver(schema),
  });
  const values = useWatch({ control: form.control, compute: (all: Values) => all });
  const { trigger } = form;
  useEffect(() => {
    // The rules for one field may depend on others.
    void trigger();
  }, [values, schema, trigger]);
  return { form, values };
}
