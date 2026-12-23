import { use } from 'react';
import { useController } from 'react-hook-form';
import { ServerErrorsContext } from './ServerErrorsContext';

/**
 * Connects an input with a field of the form around it. Whoever calls it knows the type of the
 * field's value.
 *
 * Returns `error` only when it helps: not for what the user has not come to yet, and not
 * while they are typing it for the first time. `choose` is for inputs that change in one go,
 * such as a switch: afterwards, the user is done with the field.
 */
export function useFormField<Value>(name: string) {
  const serverErrors = use(ServerErrorsContext);
  const { field, fieldState, formState } = useController({ name });
  const { isTouched, isDirty, error } = fieldState;
  const value = field.value as Value;
  const isEmpty = value === '' || value === null || value === false;
  const isShown = isTouched || formState.isSubmitted || (!isDirty && !isEmpty);
  return {
    field: { ...field, value },
    // The Portal has the last word.
    error: isShown ? (serverErrors.get(name) ?? error?.message) : undefined,
    choose: (chosen: Value) => {
      field.onChange(chosen);
      field.onBlur();
    },
  };
}
