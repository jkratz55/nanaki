/** Returns names and values in alphabetical order. The database of the Portal keeps none. */
export function sortedEntries<T>(values: Readonly<Record<string, T>>): [string, T][] {
  return Object.entries(values).toSorted(([one], [other]) => one.localeCompare(other));
}
