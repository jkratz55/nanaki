import type { ConfigValueType } from '@/api/generated';

/** What the types of settings are called. */
export const valueTypeNames: Record<ConfigValueType, string> = {
  string: 'Text',
  int: 'Whole number',
  bool: 'On or off',
  enum: 'One of several values',
};
