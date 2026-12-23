import { useController, type FieldPath, type FieldPathValue } from 'react-hook-form';
import { useInstanceForm } from './InstanceFormContext';
import type { InstanceValues } from './instanceValues';

/**
 * Connects an input with a field of the form.
 *
 * Returns `error` only when it helps: not for what the user has not come to yet, and not
 * while they are typing it for the first time. `choose` is for inputs that change in one go,
 * such as a switch: afterwards, the user is done with the field.
 */
export function useInstanceField<Name extends FieldPath<InstanceValues>>(name: Name) {
  const { serverErrors } = useInstanceForm();
  const { field, fieldState, formState } = useController<InstanceValues, Name>({ name });
  const { isTouched, isDirty, error } = fieldState;
  const isEmpty = field.value === '' || field.value === null;
  const isShown = isTouched || formState.isSubmitted || (!isDirty && !isEmpty);
  return {
    field,
    // The Portal has the last word.
    error: isShown ? (serverErrors.get(name) ?? error?.message) : undefined,
    choose: (value: FieldPathValue<InstanceValues, Name>) => {
      field.onChange(value);
      field.onBlur();
    },
  };
}
