import { get, type FieldValues } from 'react-hook-form';
import type { FieldError } from '@/api/generated';

/** What the Portal has found wrong. */
export interface AssignedErrors {
  /** By the name of the field in the form. */
  fields: ReadonlyMap<string, string>;
  /** What belongs to no field of the form. */
  others: readonly string[];
}

/**
 * Assigns the problems that the Portal reports to the fields of a form, which have the same
 * names as in the request. Only single fields can show one, not a section. An entry of a list, such as `names[1]`, belongs to the list.
 */
export function assignErrors(problems: readonly FieldError[], values: FieldValues): AssignedErrors {
  const fields = new Map<string, string>();
  const others: string[] = [];
  for (const { field, message } of problems) {
    const name = field.replace(/\[\d+\]$/, '');
    const value: unknown = get(values, name);
    if (value === undefined || (typeof value === 'object' && value !== null)) {
      others.push(`${field} ${message}`);
    } else {
      const before = fields.get(name);
      fields.set(name, before === undefined ? toSentence(message) : `${before}; ${message}`);
    }
  }
  return { fields, others };
}

/** The Portal's messages continue the name of the field. */
export function toSentence(message: string): string {
  return message.charAt(0).toUpperCase() + message.slice(1);
}
