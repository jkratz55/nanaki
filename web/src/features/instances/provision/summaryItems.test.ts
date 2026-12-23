import { expect, it } from 'vitest';
import { derivedRedis } from '@/test/fixtures/catalog';
import { summaryItems } from './summaryItems';

const texts = (...args: Parameters<typeof summaryItems>) =>
  summaryItems(...args).map(({ label, value }) => `${label}: ${value}`);

it('adds up what Redis takes', () => {
  expect(texts('redis', derivedRedis)).toEqual([
    'Pods: 3, and 2 for the proxy',
    'CPU per pod: 0.5 cores',
    'Memory per pod: 1 GiB',
    'maxmemory: 768 MiB',
    'Storage per pod: 2 GiB',
    'In total: 1.5 cores, 3 GiB of memory, 6 GiB of storage',
  ]);
});

it('adds up what Dragonfly takes', () => {
  const dragonfly = { ...derivedRedis, cpuMillis: 1000, totalPods: 1, proxyPods: 0 };
  expect(texts('dragonfly', { ...dragonfly, tieringStorageGbPerPod: 4 })).toEqual([
    'Pods: 1',
    'CPU per pod: 1 core',
    'Memory per pod: 1 GiB',
    'Storage per pod: 2 GiB',
    'Tiering per pod: 4 GiB',
    'In total: 1 core, 1 GiB of memory, 6 GiB of storage',
  ]);
  expect(texts('dragonfly', { ...dragonfly, storageGbPerPod: null }).slice(-2)).toEqual([
    'Storage per pod: None',
    'In total: 1 core, 1 GiB of memory',
  ]);
});
