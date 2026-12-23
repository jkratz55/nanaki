import type { FieldPath, FieldPathValue } from 'react-hook-form';
import { useFormField } from '@/components/form/useFormField';
import type { InstanceValues } from './instanceValues';

/** Connects an input with a field of the form for an instance. See `useFormField`. */
export function useInstanceField<Name extends FieldPath<InstanceValues>>(name: Name) {
  return useFormField<FieldPathValue<InstanceValues, Name>>(name);
}
