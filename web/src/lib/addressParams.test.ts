import { expect, it } from 'vitest';
import { parseId, parsePaging } from './addressParams';

it.each([
  ['', 1, 25],
  ['page=3&pageSize=50', 3, 50],
  ['page=0&pageSize=30', 1, 25],
  ['page=1.5&pageSize=x', 1, 25],
  ['page=1000000', 1, 25],
])('reads the part of the list from "%s"', (address, page, pageSize) => {
  expect(parsePaging(new URLSearchParams(address))).toEqual({ page, pageSize });
});

it('accepts nothing but IDs', () => {
  const id = '01a2a330-0000-7000-8000-0000000000aa';
  expect(parseId(id)).toBe(id);
  expect(parseId(`${id}0`)).toBeNull();
  expect(parseId(null)).toBeNull();
});
