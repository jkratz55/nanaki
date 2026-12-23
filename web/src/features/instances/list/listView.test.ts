import { describe, expect, it } from 'vitest';
import { defaultView, formatView, isFiltered, parseView, toQuery, type ListView } from './listView';

const environmentId = '01a2a330-0000-7000-8000-0000000000e1';
const teamId = '01a2a330-0000-7000-8000-0000000000aa';

const everything: ListView = {
  q: 'orders cache',
  engine: 'dragonfly',
  environmentId,
  teamId,
  statuses: ['ready', 'deleted'],
  showsUnmanaged: false,
  showsDeleted: true,
  page: 3,
  pageSize: 50,
  sort: '-memoryMb',
};

describe('listView', () => {
  it('survives the way through the address', () => {
    expect(parseView(new URLSearchParams(formatView(everything).toString()))).toEqual(everything);
  });

  it('leaves what is as usual out of the address', () => {
    expect(formatView(defaultView).toString()).toBe('');
    expect(parseView(new URLSearchParams())).toEqual(defaultView);
    // The table can be sorted by nothing, which means the usual order.
    expect(formatView({ ...defaultView, sort: undefined }).toString()).toBe('');
  });

  it.each([
    'engine=memcached',
    'environment=prod',
    'team=1',
    'status=broken',
    'page=0',
    'page=-1',
    'page=1.5',
    'page=x',
    'page=1e30',
    'page=1000000',
    'pageSize=26',
    'sort=team',
    'unmanaged=x',
    'deleted=x',
  ])('ignores %s, which the Portal would refuse', (address) => {
    expect(parseView(new URLSearchParams(address))).toEqual(defaultView);
  });

  it('knows deleted instances only if they are shown', () => {
    const { statuses } = parseView(new URLSearchParams('status=deleted&status=ready'));
    expect(statuses).toEqual(['ready']);
  });

  it('asks the Portal for what the user wants to see', () => {
    expect(toQuery(everything)).toEqual({
      page: 3,
      pageSize: 50,
      sort: '-memoryMb',
      q: 'orders cache',
      engine: 'dragonfly',
      environmentId,
      teamId,
      status: ['ready', 'deleted'],
      managed: true,
      includeDeleted: true,
    });
    expect(toQuery({ ...defaultView, q: ' ' })).toEqual({ page: 1, pageSize: 25, sort: 'name' });
  });

  it.each<[Partial<ListView>, boolean]>([
    [{}, false],
    [{ page: 2, pageSize: 50, sort: 'status' }, false],
    [{ showsDeleted: true }, false],
    [{ q: ' ' }, false],
    [{ q: 'a' }, true],
    [{ engine: 'redis' }, true],
    [{ environmentId }, true],
    [{ teamId }, true],
    [{ statuses: ['ready'] }, true],
    [{ showsUnmanaged: false }, true],
  ])('says whether %o hides instances: %s', (change, expected) => {
    expect(isFiltered({ ...defaultView, ...change })).toBe(expected);
  });
});
