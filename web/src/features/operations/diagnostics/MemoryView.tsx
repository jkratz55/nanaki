import type { MemoryStatsDiagnostic } from '@/api/generated';
import { memoryProperties } from './memoryProperties';
import { PropertyTable } from './PropertyTable';

/** What the memory of a server is used for. */
export function MemoryView({ stats }: MemoryStatsDiagnostic['data']) {
  return <PropertyTable label="Memory" properties={memoryProperties(stats)} />;
}
