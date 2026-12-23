import type { FieldError } from '@/api/generated';
import type { InstanceValues } from './instanceValues';

/** What the Portal has found wrong. */
export interface ServerErrors {
  /** By the name of the field in the form. */
  fields: ReadonlyMap<string, string>;
  /** What belongs to no field of the form. */
  others: readonly string[];
}

/** The names in the form of those fields that are called something else in requests. */
const formFields: Record<string, string> = {
  'dragonfly.shards': 'shards',
  'dragonfly.snapshot.cron': 'snapshotCron',
  'dragonfly.snapshotCron': 'snapshotCron',
  'dragonfly.snapshot.storageGb': 'snapshotStorageGb',
  'dragonfly.tieringStorageGb': 'tieringStorageGb',
};
const configPrefix = 'config.';

/** Assigns the problems that the Portal reports to the fields of the form. */
export function toServerErrors(
  problems: readonly FieldError[],
  values: InstanceValues,
): ServerErrors {
  const fields = new Map<string, string>();
  const others: string[] = [];
  for (const { field, message } of problems) {
    const name = toFormField(field, values);
    if (name === null) {
      others.push(`${field} ${message}`);
    } else if (!isBlank(name, values)) {
      fields.set(name, toSentence(message));
    }
  }
  return { fields, others };
}

function toFormField(field: string, values: InstanceValues): string | null {
  if (field.startsWith(configPrefix)) {
    const key = field.slice(configPrefix.length);
    const index = values.config.findIndex((entry) => entry.key === key);
    return index < 0 ? null : `${configPrefix}${index}.value`;
  }
  const name = formFields[field] ?? field;
  return name in values && name !== 'config' ? name : null;
}

/** The form itself says what is missing, but only when the user has been there. */
function isBlank(name: string, values: InstanceValues): boolean {
  const inputs: [string, unknown][] = [
    ...Object.entries(values),
    ...values.config.map(({ value }, index): [string, string] => [
      `${configPrefix}${index}.value`,
      value,
    ]),
  ];
  return inputs.some(([field, value]) => field === name && value === '');
}

/** The Portal's messages continue the name of the field. */
function toSentence(message: string): string {
  return message.charAt(0).toUpperCase() + message.slice(1);
}
