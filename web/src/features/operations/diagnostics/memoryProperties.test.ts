import { expect, it } from 'vitest';
import { memoryProperties } from './memoryProperties';

it('turns nested statistics into a tree', () => {
  const stats = { 'peak.allocated': 1234567, 'db.0': { overhead: { main: 72 } }, note: 'none' };
  expect(memoryProperties(stats)).toEqual([
    { name: 'db.0', value: null, depth: 0 },
    { name: 'overhead', value: null, depth: 1 },
    { name: 'main', value: '72', depth: 2 },
    { name: 'note', value: 'none', depth: 0 },
    { name: 'peak.allocated', value: '1,234,567', depth: 0 },
  ]);
});
