const second = 1_000;
const minute = 60 * second;
const hour = 60 * minute;
const day = 24 * hour;

const units: [size: number, unit: Intl.RelativeTimeFormatUnit][] = [
  [365 * day, 'year'],
  [30 * day, 'month'],
  [day, 'day'],
  [hour, 'hour'],
  [minute, 'minute'],
];

const relative = new Intl.RelativeTimeFormat('en', { numeric: 'always' });

/** Says how long ago a time is, or how far ahead, such as "3 minutes ago". */
export function formatRelative(at: string, now: number): string {
  const distance = Date.parse(at) - now;
  for (const [size, unit] of units) {
    if (Math.abs(distance) >= size) {
      return relative.format(Math.trunc(distance / size), unit);
    }
  }
  return 'just now';
}

/** Says how long something took, such as "2 min 22 s". */
export function formatDuration(milliseconds: number): string {
  const seconds = Math.floor(Math.max(milliseconds, 0) / second);
  const [hours, minutes] = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60];
  if (hours > 0) {
    return `${hours} h ${minutes} min`;
  }
  return minutes > 0 ? `${minutes} min ${seconds % 60} s` : `${seconds} s`;
}

/** Writes a time as "2026-07-30 14:05:09 UTC", which is the same for everybody. */
export function formatDateTime(at: string): string {
  return `${new Date(at).toISOString().slice(0, 19).replace('T', ' ')} UTC`;
}
