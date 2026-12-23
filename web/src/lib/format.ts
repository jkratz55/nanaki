const mibPerGib = 1024;
const number = new Intl.NumberFormat('en', { maximumFractionDigits: 2 });
const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 });
const percent = new Intl.NumberFormat('en', { style: 'percent', maximumFractionDigits: 1 });
const byteUnits = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
const bytesPerKib = 1024;

/** Writes an amount of memory, such as "512 MiB" or "1.5 GiB". */
export function formatMemory(mib: number): string {
  return mib < mibPerGib ? `${number.format(mib)} MiB` : `${number.format(mib / mibPerGib)} GiB`;
}

/** Writes a number of bytes, such as "1.5 MiB". */
export function formatBytes(bytes: number): string {
  const power = bytes < 1 ? 0 : Math.floor(Math.log2(bytes) / 10);
  const unit = Math.min(power, byteUnits.length - 1);
  return `${number.format(bytes / bytesPerKib ** unit)} ${byteUnits[unit] ?? ''}`;
}

/** Writes a number for people, such as "12,345.68". */
export function formatNumber(value: number): string {
  return number.format(value);
}

/** Writes a number where there is little space, such as "12.3K". Small ones stay exact. */
export function formatCompact(value: number): string {
  return Math.abs(value) < 1000 ? number.format(value) : compact.format(value);
}

/** Writes a part of a whole, such as "99.5%" for 0.995. */
export function formatPercent(fraction: number): string {
  return percent.format(fraction);
}

/** Counts something, such as "1 pod" or "3 pods". */
export function formatCount(count: number, noun: string): string {
  return `${number.format(count)} ${noun}${count === 1 ? '' : 's'}`;
}

/** Turns an identifier into words, such as "RolloutComplete" into "Rollout complete". */
export function toWords(identifier: string): string {
  const words = identifier.replaceAll(/([a-z\d])([A-Z])/g, '$1 $2').toLowerCase();
  return words.charAt(0).toUpperCase() + words.slice(1);
}
