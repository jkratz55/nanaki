const mibPerGib = 1024;
const number = new Intl.NumberFormat('en', { maximumFractionDigits: 2 });

/** Writes an amount of memory, such as "512 MiB" or "1.5 GiB". */
export function formatMemory(mib: number): string {
  return mib < mibPerGib ? `${number.format(mib)} MiB` : `${number.format(mib / mibPerGib)} GiB`;
}

/** Turns an identifier into words, such as "RolloutComplete" into "Rollout complete". */
export function toWords(identifier: string): string {
  const words = identifier.replaceAll(/([a-z\d])([A-Z])/g, '$1 $2').toLowerCase();
  return words.charAt(0).toUpperCase() + words.slice(1);
}
