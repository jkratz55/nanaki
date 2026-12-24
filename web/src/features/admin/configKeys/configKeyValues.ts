import { z } from 'zod';
import type { ConfigKey, CreateConfigKeyRequest } from '@/api/generated';
import { splitLines } from '@/lib/splitList';
import { text } from '@/lib/fieldRules';

const maxKeyLength = 64;
const maxPatternLength = 500;
const maxDescriptionLength = 500;
const keyPatterns = { redis: /^[a-z][a-z\d-]*$/, dragonfly: /^[a-z][a-z\d_]*$/ };

const shape = z.object({
  engine: z.enum(['redis', 'dragonfly']),
  key: z.string(),
  valueType: z.enum(['string', 'int', 'bool', 'enum']),
  /** One per line. */
  enumValues: z.string(),
  min: z.number().int('Must be a whole number').nullable(),
  max: z.number().int('Must be a whole number').nullable(),
  pattern: text(maxPatternLength),
  description: text(maxDescriptionLength),
  isActive: z.boolean(),
  /** Whether the user is sure that Dragonfly knows the flag. */
  isConfirmed: z.boolean(),
});

/** What the form for a setting contains. */
export type ConfigKeyValues = z.infer<typeof shape>;

/** Returns what the form begins with. */
export function configKeyValues(configKey: ConfigKey | undefined): ConfigKeyValues {
  return {
    engine: configKey?.engine ?? 'redis',
    key: configKey?.key ?? '',
    valueType: configKey?.valueType ?? 'string',
    enumValues: configKey?.enumValues.join('\n') ?? '',
    min: configKey?.min ?? null,
    max: configKey?.max ?? null,
    pattern: configKey?.pattern ?? '',
    description: configKey?.description ?? '',
    isActive: configKey === undefined || configKey.status === 'active',
    isConfirmed: false,
  };
}

/**
 * Whether the user has to make sure that every active version of Dragonfly knows the flag: when
 * they begin to allow it.
 *
 * @param before What an existing setting is like.
 */
export function needsConfirmation(
  { engine, isActive }: ConfigKeyValues,
  before: ConfigKeyValues | undefined,
): boolean {
  return engine === 'dragonfly' && isActive && before?.isActive !== true;
}

/** Builds the rules for the form. The Portal knows more settings that cannot be allowed. */
export function configKeySchema(before: ConfigKeyValues | undefined) {
  return shape.superRefine((values, context) => {
    const report = (field: keyof ConfigKeyValues, message: string) => {
      context.addIssue({ code: 'custom', path: [field], message });
    };
    const key = values.key.trim();
    if (key.length > maxKeyLength || !keyPatterns[values.engine].test(key)) {
      const separator = values.engine === 'redis' ? 'hyphens' : 'underscores';
      report('key', `1 to 64 lowercase letters, digits and ${separator}, beginning with a letter`);
    }
    if (values.valueType === 'bool' && values.engine === 'redis') {
      report('valueType', 'Redis has yes and no instead: choose one of several values');
    }
    if (values.valueType === 'enum' && splitLines(values.enumValues).length === 0) {
      report('enumValues', 'Enter at least one value');
    }
    if (values.min !== null && values.max !== null && values.max < values.min) {
      report('max', 'Must not be less than the minimum');
    }
    if (needsConfirmation(values, before) && !values.isConfirmed) {
      report('isConfirmed', 'Confirm this first');
    }
  });
}

/** Translates the form into a request. Limits that do not belong to the type are left out. */
export function toConfigKeyRequest(values: ConfigKeyValues) {
  const { engine, key, valueType, min, max, pattern, description, isActive } = values;
  return {
    engine,
    key,
    valueType,
    enumValues: valueType === 'enum' ? splitLines(values.enumValues) : [],
    min: valueType === 'int' ? min : null,
    max: valueType === 'int' ? max : null,
    pattern: valueType === 'string' && pattern !== '' ? pattern : null,
    description,
    status: isActive ? 'active' : 'disabled',
  } satisfies CreateConfigKeyRequest;
}
