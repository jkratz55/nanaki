import { expect, it } from 'vitest';
import { catalogForTest } from '@/test/fixtures/catalog';
import { initialValues } from './fitValues';
import { toServerErrors } from './serverErrors';

const values = {
  ...initialValues(catalogForTest, 'dragonfly'),
  name: 'orders',
  config: [
    { key: 'cache_mode', value: 'true' },
    { key: 'other', value: '' },
  ],
};
const problem = (field: string, message = 'must be different') => ({ field, message, code: 'x' });

it('assigns problems to the fields of the form', () => {
  const { fields, others } = toServerErrors(
    [
      problem('name', 'is taken'),
      problem('dragonfly.shards'),
      problem('dragonfly.snapshot.cron'),
      problem('dragonfly.snapshot.storageGb'),
      problem('dragonfly.tieringStorageGb'),
      problem('config.cache_mode'),
    ],
    { ...values, snapshotCron: 'x' },
  );
  expect(Object.fromEntries(fields)).toEqual({
    name: 'Is taken',
    shards: 'Must be different',
    snapshotCron: 'Must be different',
    snapshotStorageGb: 'Must be different',
    tieringStorageGb: 'Must be different',
    'config.0.value': 'Must be different',
  });
  expect(others).toEqual([]);
});

it('keeps what belongs to no field', () => {
  const { fields, others } = toServerErrors(
    [problem('config', 'must have at most 32 settings'), problem('config.gone'), problem('new')],
    values,
  );
  expect(fields.size).toBe(0);
  expect(others).toEqual([
    'config must have at most 32 settings',
    'config.gone must be different',
    'new must be different',
  ]);
});

it('does not complain about what the user has not entered yet', () => {
  const problems = [problem('name'), problem('config.other')];
  expect(toServerErrors(problems, { ...values, name: '' })).toEqual({
    fields: new Map(),
    others: [],
  });
});
