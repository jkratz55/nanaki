import { useFormContext, useWatch } from 'react-hook-form';
import type { EnvironmentValues, SettingsValues } from './environmentValues';

/** Returns something about the settings that are in the form at the moment. */
export function useSetting<T>(select: (settings: SettingsValues) => T): T {
  const { control } = useFormContext<EnvironmentValues>();
  return useWatch({ control, compute: ({ settings }: EnvironmentValues) => select(settings) });
}
