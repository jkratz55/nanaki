import type { Engine } from '@/api/generated';
import { engineNames } from '@/components/engineNames';

/** The engines to choose from. */
export const engineChoices = [
  { value: 'redis', label: engineNames.redis },
  { value: 'dragonfly', label: engineNames.dragonfly },
] satisfies { value: Engine; label: string }[];

/** Reads an engine from the address. What makes no sense there is ignored. */
export function parseEngine(params: URLSearchParams): Engine | null {
  return engineChoices.find(({ value }) => value === params.get('engine'))?.value ?? null;
}
