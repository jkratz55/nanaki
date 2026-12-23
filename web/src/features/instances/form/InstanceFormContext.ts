import { createContext, use } from 'react';
import type { CatalogEnvironment, DerivedSpec } from '@/api/generated';
import type { FormCatalog } from './formCatalog';
import type { InstanceValues } from './instanceValues';

/** What the fields need to know apart from their own values. */
export interface InstanceForm {
  catalog: FormCatalog;
  /** The chosen environment. */
  environment: CatalogEnvironment | undefined;
  /** What the instance is like now, or undefined if it does not exist yet. */
  before: InstanceValues | undefined;
  /** What the Portal makes of the request. */
  derived: DerivedSpec | null;
  /** What the Portal has found wrong, by field of the form. */
  serverErrors: ReadonlyMap<string, string>;
}

/** Provided by the forms for new and for existing instances. */
export const InstanceFormContext = createContext<InstanceForm | null>(null);

/** Returns what the fields need to know apart from their own values. */
export function useInstanceForm(): InstanceForm {
  const form = use(InstanceFormContext);
  if (form === null) {
    throw new Error('useInstanceForm needs an InstanceFormContext');
  }
  return form;
}
