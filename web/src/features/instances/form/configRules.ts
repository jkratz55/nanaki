import type { CatalogConfigKey } from '@/api/generated';

const maxValueLength = 256;
/** Characters that could begin another line in a configuration file. */
const controlCharacters = /[\p{Cc}\u2028\u2029]/u;

/**
 * Says what is wrong with the value of a setting, or returns null. The Portal applies the same
 * rules (SPEC §6.5, rule V8).
 */
export function checkConfigValue(entry: CatalogConfigKey, value: string): string | null {
  switch (entry.valueType) {
    case 'enum':
      return entry.enumValues.includes(value) ? null : 'Choose a value';
    case 'bool':
      return value === 'true' || value === 'false' ? null : 'Must be on or off';
    case 'int':
      return checkNumber(entry, value);
    case 'string':
      return checkText(entry, value);
  }
}

function checkNumber({ min, max }: CatalogConfigKey, value: string): string | null {
  if (!/^(0|-?[1-9]\d*)$/.test(value)) {
    return 'Must be a whole number';
  }
  if (min !== null && Number(value) < min) {
    return `Must be at least ${min}`;
  }
  return max !== null && Number(value) > max ? `Must be at most ${max}` : null;
}

function checkText({ pattern }: CatalogConfigKey, value: string): string | null {
  if (value.length > maxValueLength) {
    return `Must be at most ${maxValueLength} characters long`;
  }
  if (controlCharacters.test(value)) {
    return 'Must be a single line without control characters';
  }
  return pattern === null || matches(pattern, value) ? null : `Must match ${pattern}`;
}

/** The pattern has to match the whole value. Those of Go that JavaScript lacks count as matched. */
function matches(pattern: string, value: string): boolean {
  try {
    return new RegExp(`^(?:${pattern})$`).test(value);
  } catch {
    return true; // The Portal checks it, too.
  }
}
