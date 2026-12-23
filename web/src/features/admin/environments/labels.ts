import { splitLines } from '@/lib/splitList';

const prefix = /^[a-z\d]([a-z\d.-]{0,251}[a-z\d])?$/;
const name = /^[A-Za-z\d]([\w.-]{0,61}[A-Za-z\d])?$/;

/** Writes labels with one per line, such as "app=prometheus". */
export function formatLabels(labels: Record<string, string> = {}): string {
  return Object.entries(labels)
    .map(([key, value]) => `${key}=${value}`)
    .join('\n');
}

/** Reads labels that were written with one per line. */
export function parseLabels(text: string): Record<string, string> {
  return Object.fromEntries(splitLines(text).map(split));
}

/** Returns the first line that is no label, or undefined if all are. */
export function findInvalidLabel(text: string): string | undefined {
  return splitLines(text).find((line) => {
    const [key, value] = split(line);
    const parts = key.split('/');
    const own = parts.pop() ?? '';
    const isKey = name.test(own) && parts.length <= 1 && parts.every((each) => prefix.test(each));
    return !line.includes('=') || !isKey || (value !== '' && !name.test(value));
  });
}

function split(line: string): [key: string, value: string] {
  const [key = '', ...value] = line.split('=');
  return [key.trim(), value.join('=').trim()];
}
