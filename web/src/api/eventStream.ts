let isOpen = false;

/** Remembers whether the Portal reports changes at the moment. */
export function setEventStreamOpen(value: boolean): void {
  isOpen = value;
}

/**
 * Reports whether the Portal reports changes at the moment. If it does not, those who wait for
 * something have to ask.
 */
export function isEventStreamOpen(): boolean {
  return isOpen;
}
