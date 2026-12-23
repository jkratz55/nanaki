import { expect, it } from 'vitest';
import type { InstanceSpec } from '@/api/generated';
import { redisInstance } from '@/test/fixtures/instance';
import { describeSpec } from './describeSpec';

const { desiredSpec } = redisInstance;
const nobody = { environment: null, team: null, costCenter: null };

function texts(
  spec: Partial<InstanceSpec>,
  names = nobody as typeof nobody | typeof redisInstance,
) {
  if (desiredSpec === null) {
    throw new Error('the fixture has no spec');
  }
  const groups = describeSpec({ ...desiredSpec, ...spec }, names);
  return Object.fromEntries(
    groups.map(({ title, items }) => [
      title,
      items.map(({ label, value }) => `${label}: ${value}`),
    ]),
  );
}

it('describes Redis with the names that people know', () => {
  expect(texts({}, redisInstance)).toEqual({
    Basics: [
      'Name: orders-cache',
      'Engine: Redis',
      'Environment: East US',
      'Team: Payments',
      'Cost center: CC-4411 · Payments Platform',
    ],
    Sizing: ['Version: 8.2.1', 'Memory per pod: 1.5 GiB', 'Replicas: 3', 'Storage per pod: 4 GiB'],
    Security: ['TLS: On'],
    'Advanced configuration': ['timeout: 300'],
  });
});

it('describes Dragonfly, and falls back to technical names', () => {
  const { redis, ...rest } = desiredSpec ?? {};
  expect(redis).toBeDefined();
  const dragonfly = {
    shards: 2,
    snapshot: { cron: '0 */6 * * *', storageGb: 3, storageClassName: 's' },
    tiering: { storageGb: 8, storageClassName: 's' },
  };
  const described = texts({ ...rest, engine: 'dragonfly', tls: false, config: {}, dragonfly });
  expect(described['Basics']).toContain('Environment: prod');
  expect(described['Basics']).toContain('Team: payments');
  expect(described['Basics']).toContain('Cost center: CC-4411');
  expect(described['Sizing']).toContain('Shards: 2');
  expect(described['Durability']).toEqual([
    'Snapshots: Every 6 hours (0 */6 * * *)',
    'Snapshot storage per pod: 3 GiB',
    'Tiering: 8 GiB per pod',
  ]);
  expect(described['Security']).toEqual(['TLS: Off']);
  expect(described['Advanced configuration']).toEqual(['Settings: None, the defaults apply']);
  expect(texts({ dragonfly: { shards: 1 } })['Durability']).toEqual([
    'Snapshots: Off',
    'Tiering: Off',
  ]);
});
