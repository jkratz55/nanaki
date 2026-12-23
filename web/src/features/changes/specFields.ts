import { engineNames } from '@/components/engineNames';
import { describeCron } from '@/lib/cron';
import { formatMemory } from '@/lib/format';

interface SpecField {
  label: string;
  format?: (value: unknown) => string;
}

const gib = (value: unknown) => `${text(value)} GiB`;

/** The fields of a spec, by the path that the Portal uses in a diff. */
const fields: Record<string, SpecField> = {
  engine: {
    label: 'Engine',
    format: (value) => (value === 'redis' || value === 'dragonfly' ? engineNames[value] : '?'),
  },
  name: { label: 'Name' },
  environment: { label: 'Environment' },
  team: { label: 'Team' },
  costCenter: { label: 'Cost center' },
  version: { label: 'Version' },
  memoryMb: { label: 'Memory per pod', format: (value) => formatMemory(Number(value)) },
  replicas: { label: 'Replicas' },
  tls: { label: 'TLS', format: (value) => (value === true ? 'On' : 'Off') },
  'redis.storageGb': { label: 'Storage per pod', format: gib },
  'redis.storageClassName': { label: 'Storage class' },
  'dragonfly.shards': { label: 'Shards' },
  'dragonfly.snapshot.cron': {
    label: 'Snapshot schedule',
    format: (value) =>
      value === '' ? 'On shutdown only' : (describeCron(text(value)) ?? `${text(value)} (UTC)`),
  },
  'dragonfly.snapshot.storageGb': { label: 'Snapshot storage per pod', format: gib },
  'dragonfly.snapshot.storageClassName': { label: 'Snapshot storage class' },
  'dragonfly.tiering.storageGb': { label: 'Tiering storage per pod', format: gib },
  'dragonfly.tiering.storageClassName': { label: 'Tiering storage class' },
};
const configPrefix = 'config.';

/** Returns what people call a field of a spec. Settings of the engine keep their name. */
export function labelOf(field: string): string {
  return fields[field]?.label ?? field.replace(configPrefix, '');
}

/** Writes the value of a field of a spec for people. */
export function formatValue(field: string, value: unknown): string {
  if (value === null || value === undefined) {
    return field.startsWith(configPrefix) ? 'Default' : 'None';
  }
  return fields[field]?.format?.(value) ?? (text(value) || '(empty)');
}

function text(value: unknown): string {
  return typeof value === 'string' ? value : JSON.stringify(value);
}
