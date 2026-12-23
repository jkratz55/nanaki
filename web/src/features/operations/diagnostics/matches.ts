/** Reports whether one of the texts contains what the user searches for, in any case. */
export function matches(search: string, ...texts: string[]): boolean {
  const wanted = search.trim().toLowerCase();
  return texts.some((text) => text.toLowerCase().includes(wanted));
}
