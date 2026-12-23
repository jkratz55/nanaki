/** Splits what somebody has entered with commas or line breaks in between. */
export function splitList(text: string): string[] {
  return split(text, /[,\n]/);
}

/** Splits what somebody has entered with one entry per line. */
export function splitLines(text: string): string[] {
  return split(text, '\n');
}

function split(text: string, separator: string | RegExp): string[] {
  return text
    .split(separator)
    .map((entry) => entry.trim())
    .filter((entry) => entry !== '');
}
