import { describe, expect, it } from 'vitest';
import { displayName, slug, slugRules, text } from './fieldRules';

const messageOf = (result: { error?: { issues: { message: string }[] } | undefined }) =>
  result.error?.issues.map(({ message }) => message);

describe('slug', () => {
  const rule = slug('Enter one');

  it.each(['a', 'payments', 'team-7', ' payments ', 'a'.repeat(63)])('accepts %j', (value) => {
    expect(rule.safeParse(value).success).toBe(true);
  });

  it.each(['Payments', '-a', 'a-', 'a_b', 'a b', 'a'.repeat(64)])('refuses %j', (value) => {
    expect(messageOf(rule.safeParse(value))).toEqual([slugRules]);
  });

  it('asks for one that is missing', () => {
    expect(messageOf(rule.safeParse(' '))).toEqual(['Enter one']);
  });
});

it('limits texts and asks for names', () => {
  expect(text(3).safeParse('abc').success).toBe(true);
  expect(messageOf(text(3).safeParse('abcd'))).toEqual(['Must be at most 3 characters long']);
  expect(messageOf(displayName().safeParse('  '))).toEqual(['Enter a name']);
  expect(displayName().safeParse('a'.repeat(101)).success).toBe(false);
});
