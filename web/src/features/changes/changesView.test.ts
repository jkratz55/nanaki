import { describe, expect, it } from 'vitest';
import {
  formatChangesView,
  isFiltered,
  noFilters,
  parseChangesView,
  toChangesQuery,
} from './changesView';

const team = '01a2a330-0000-7000-8000-0000000000aa';
const environment = '01a2a330-0000-7000-8000-0000000000e1';
const parse = (address: string, hasApprovals = false) =>
  parseChangesView(new URLSearchParams(address), hasApprovals);

describe('the view of the changes', () => {
  it.each([
    `status=pending&status=failed&environment=${environment}&team=${team}`,
    'mine=only&approval=needed&sort=createdAt&page=2&pageSize=50',
    'approval=any',
  ])('survives a round trip: %s', (address) => {
    expect(formatChangesView(parse(address)).toString()).toBe(address);
  });

  it('ignores what makes no sense', () => {
    const view = parse('status=ready&environment=prod&mine=x&approval=x&sort=name');
    expect(view).toEqual({ ...parse(''), ...noFilters });
    expect(isFiltered(view)).toBe(false);
  });

  it('begins with what needs approval, unless the address says something else', () => {
    expect(parse('', true).needsApproval).toBe(true);
    expect(parse('approval=any', true).needsApproval).toBe(false);
    expect(parse('status=failed', true).needsApproval).toBe(false);
    // Turning the filter off must not lead back to the beginning.
    const all = formatChangesView({ ...parse('', true), ...noFilters });
    expect(parseChangesView(all, true).needsApproval).toBe(false);
  });

  it('becomes a query', () => {
    expect(toChangesQuery(parse(''))).toEqual({ page: 1, pageSize: 25, sort: '-createdAt' });
    const address = `status=failed&environment=${environment}&team=${team}&mine=only&approval=needed&sort=createdAt`;
    expect(toChangesQuery(parse(address))).toEqual({
      page: 1,
      pageSize: 25,
      sort: 'createdAt',
      status: ['failed'],
      environmentId: environment,
      teamId: team,
      requestedByMe: true,
      needsApproval: true,
    });
  });

  it.each([
    'status=failed',
    `environment=${environment}`,
    `team=${team}`,
    'mine=only',
    'approval=needed',
  ])('is filtered with %s', (address) => {
    expect(isFiltered(parse(address))).toBe(true);
  });
});
