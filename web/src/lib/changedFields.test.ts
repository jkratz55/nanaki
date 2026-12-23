import { expect, it } from 'vitest';
import { changedFields } from './changedFields';
import { splitLines, splitList } from './splitList';
import { trimStrings } from './trimStrings';

it('returns only what is not as before', () => {
  const before = { name: 'a', list: [1, 2], limit: null as number | null };
  expect(changedFields(before, { ...before })).toEqual({});
  expect(changedFields(before, { name: 'b', list: [1, 2], limit: 0 })).toEqual({
    name: 'b',
    limit: 0,
  });
  expect(changedFields(before, { ...before, list: [2, 1] })).toEqual({ list: [2, 1] });
});

it('trims texts at any depth and leaves everything else alone', () => {
  const value = { a: ' x ', b: [' y', 3, null], c: { d: 'z z ', e: true } };
  expect(trimStrings(value)).toEqual({ a: 'x', b: ['y', 3, null], c: { d: 'z z', e: true } });
});

it('splits lists, and leaves commas in lines', () => {
  expect(splitList(' a, b\n,c ')).toEqual(['a', 'b', 'c']);
  expect(splitLines('a, b\n\n c ')).toEqual(['a, b', 'c']);
  expect(splitList('')).toEqual([]);
});
