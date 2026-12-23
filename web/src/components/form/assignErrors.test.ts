import { expect, it } from 'vitest';
import { assignErrors } from './assignErrors';

const values = { settings: { names: 'a, b', limit: null } };
const problem = (field: string, message: string) => ({ field, code: 'invalid', message });

it('assigns problems to fields, however deep they are', () => {
  const { fields, others } = assignErrors([problem('settings.limit', 'is required')], values);
  expect([...fields]).toEqual([['settings.limit', 'Is required']]);
  expect(others).toEqual([]);
});

it('shows what is wrong with the entries of a list at the list', () => {
  const problems = [
    problem('settings.names[0]', '"A" is not valid'),
    problem('settings.names[2]', '"B" is not valid'),
  ];
  expect([...assignErrors(problems, values).fields]).toEqual([
    ['settings.names', '"A" is not valid; "B" is not valid'],
  ]);
});

it('leaves over what no single field can show', () => {
  const problems = [problem('settings', 'is too long'), problem('colour', 'is unknown')];
  const { fields, others } = assignErrors(problems, values);
  expect(fields.size).toBe(0);
  expect(others).toEqual(['settings is too long', 'colour is unknown']);
});
