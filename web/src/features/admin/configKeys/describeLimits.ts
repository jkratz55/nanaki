import type { ConfigKey } from '@/api/generated';

/** Says which values a setting may have, or returns an empty text if any will do. */
export function describeLimits({ valueType, enumValues, min, max, pattern }: ConfigKey): string {
  if (valueType === 'enum') {
    return enumValues.join(', ');
  }
  if (min !== null && max !== null) {
    return `${min} to ${max}`;
  }
  if (min !== null) {
    return `At least ${min}`;
  }
  return max === null ? (pattern ?? '') : `At most ${max}`;
}
