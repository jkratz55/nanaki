/** Removes the spaces around every text in a value, however deep it is. */
export function trimStrings<T>(value: T): T {
  return trim(value) as T;
}

function trim(value: unknown): unknown {
  if (typeof value === 'string') {
    return value.trim();
  }
  if (Array.isArray(value)) {
    return value.map(trim);
  }
  if (typeof value === 'object' && value !== null) {
    return Object.fromEntries(Object.entries(value).map(([key, each]) => [key, trim(each)]));
  }
  return value;
}
