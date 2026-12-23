import { z } from 'zod';

const slugPattern = /^[a-z\d]([a-z\d-]{0,61}[a-z\d])?$/;
const maxNameLength = 100;

/** What an identifier has to look like that becomes part of labels and addresses. */
export const slugRules =
  '1 to 63 lowercase letters, digits and hyphens, beginning and ending with a letter or digit';

/** A text with a maximum length, which may be empty. */
export function text(maxLength: number) {
  return z.string().max(maxLength, `Must be at most ${maxLength} characters long`);
}

/** A text that must not be missing. The message says what to enter. */
export function requiredText(maxLength: number, message: string) {
  return text(maxLength).refine((value) => value.trim() !== '', message);
}

/** A name for people. */
export function displayName(message = 'Enter a name') {
  return requiredText(maxNameLength, message);
}

/** An identifier such as "payments-api". The message says what to enter. */
export function slug(message: string) {
  return z
    .string()
    .refine((value) => value.trim() !== '', { error: message, abort: true })
    .refine((value) => slugPattern.test(value.trim()), slugRules);
}
