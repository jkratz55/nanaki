import { createContext } from 'react';

/**
 * What the Portal has found wrong with what is in a form, by the name of the field. A form
 * provides it to its fields.
 */
export const ServerErrorsContext = createContext<ReadonlyMap<string, string>>(new Map());
