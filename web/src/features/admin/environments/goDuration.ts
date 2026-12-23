const hoursPerUnit: Record<string, number> = { h: 1, m: 1 / 60, s: 1 / 3600 };

/**
 * Reads a duration in the syntax of Go, such as "8760h" or "1h30m". Returns null if it is none,
 * which includes "365d".
 */
export function goDurationHours(text: string): number | null {
  const duration = text.trim();
  if (!/^(\d+(\.\d+)?[hms])+$/.test(duration)) {
    return null;
  }
  return [...duration.matchAll(/([\d.]+)([hms])/g)].reduce(
    (hours, [, amount, unit = '']) => hours + Number(amount) * (hoursPerUnit[unit] ?? 0),
    0,
  );
}
