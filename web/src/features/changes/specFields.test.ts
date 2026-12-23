import { expect, it } from 'vitest';
import { formatValue, labelOf } from './specFields';

it.each<[string, unknown, string, string]>([
  ['engine', 'dragonfly', 'Engine', 'Dragonfly'],
  ['memoryMb', 1536, 'Memory per pod', '1.5 GiB'],
  ['replicas', 3, 'Replicas', '3'],
  ['tls', true, 'TLS', 'On'],
  ['tls', false, 'TLS', 'Off'],
  ['redis.storageGb', 4, 'Storage per pod', '4 GiB'],
  ['dragonfly.snapshot.cron', '', 'Snapshot schedule', 'On shutdown only'],
  ['dragonfly.snapshot.cron', '0 3 * * *', 'Snapshot schedule', 'Every day at 03:00 UTC'],
  ['dragonfly.snapshot.cron', '0 3 1 * *', 'Snapshot schedule', '0 3 1 * * (UTC)'],
  ['dragonfly.tiering.storageGb', null, 'Tiering storage per pod', 'None'],
  ['config.timeout', '300', 'timeout', '300'],
  ['config.timeout', null, 'timeout', 'Default'],
  ['config.notify-keyspace-events', '', 'notify-keyspace-events', '(empty)'],
  ['somethingNew', 5, 'somethingNew', '5'],
])('describes %s %o', (field, value, label, text) => {
  expect(labelOf(field)).toBe(label);
  expect(formatValue(field, value)).toBe(text);
});
