import { expect, it } from 'vitest';
import { catalogForTest, productionEnvironment } from '@/test/fixtures/catalog';
import {
  activeVersions,
  configKeysOf,
  limitsOf,
  memoryRange,
  shardMemoryMb,
  usualMemorySizes,
} from './formCatalog';

const { redis } = productionEnvironment;

it('offers only versions that can be chosen, the default first', () => {
  const versions = activeVersions(catalogForTest, 'redis');
  expect(versions.map(({ version }) => version)).toEqual(['8.12.0', '8.2.1']);
});

it('keeps the engines apart', () => {
  expect([...configKeysOf(catalogForTest, 'dragonfly').keys()]).toEqual(['cache_mode']);
  expect(limitsOf(productionEnvironment, 'dragonfly')?.minMemoryMb).toBe(512);
  expect(limitsOf(undefined, 'redis')).toBeUndefined();
});

it('knows the limits that are multiples of the step', () => {
  expect(memoryRange({ ...redis, minMemoryMb: 300, maxMemoryMb: 1000 })).toEqual({
    min: 512,
    max: 768,
  });
});

it('offers usual amounts of memory', () => {
  expect(usualMemorySizes(redis)).toEqual([256, 512, 768, 1024, 1536, 2048, 3072, 4096]);
  expect(usualMemorySizes({ ...redis, minMemoryMb: 1280, maxMemoryMb: 5120 })).toEqual([
    1280, 1536, 2048, 3072, 4096, 5120,
  ]);
  expect(usualMemorySizes({ ...redis, minMemoryMb: 256, maxMemoryMb: 256 })).toEqual([256]);
});

it('never goes below what Dragonfly itself needs', () => {
  expect(shardMemoryMb(productionEnvironment, 3)).toBe(1536);
  const generous = {
    ...productionEnvironment,
    dragonfly: { ...productionEnvironment.dragonfly, minMemoryPerShardMb: 100 },
  };
  expect(shardMemoryMb(generous, 3)).toBe(960);
});
