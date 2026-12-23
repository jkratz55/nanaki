import { screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { DiagnosticResult } from '@/api/generated';
import { downloadText } from '@/lib/downloadText';
import { giveChartsASize } from '@/test/chartSize';
import { renderWithProviders } from '@/test/renderWithProviders';
import { DiagnosticView } from './DiagnosticView';

vi.mock('@/lib/downloadText', () => ({ downloadText: vi.fn() }));

const header = { collectedAt: '2026-07-30T14:05:00Z', pod: 'orders-cache-0' };

const show = (result: DiagnosticResult, event: string | null = null) =>
  renderWithProviders(<DiagnosticView result={result} event={event} />);

const texts = (elements: HTMLElement[]) => elements.map(({ textContent }) => textContent);

describe('DiagnosticView', () => {
  // Otherwise, tables leave out the columns that would not fit.
  beforeEach(giveChartsASize);

  describe('of info', () => {
    const info: DiagnosticResult = {
      ...header,
      kind: 'info',
      data: {
        sections: {
          Server: { redis_version: '8.2.1', uptime_in_days: '3' },
          Memory: { used_memory: '1048576' },
        },
        raw: '# Server\r\nredis_version:8.2.1',
      },
    };

    it('opens one section after the other', async () => {
      const { user } = show(info);
      expect(texts(screen.getAllByRole('button'))).toEqual(['Memory', 'Server']);
      expect(screen.queryByRole('table')).toBeNull();
      await user.click(screen.getByRole('button', { name: 'Server' }));
      expect(screen.getByRole('row', { name: 'redis_version 8.2.1' })).toBeVisible();
      expect(screen.queryByRole('table', { name: 'Memory' })).toBeNull();
      await user.click(screen.getByRole('button', { name: 'Memory' }));
      expect(screen.getAllByRole('table')).toHaveLength(2);
      await user.click(screen.getByRole('button', { name: 'Server' }));
      await waitFor(() => {
        expect(screen.queryByRole('table', { name: 'Server' })).toBeNull();
      });
    });

    it('finds names, values and sections', async () => {
      const { user } = show(info);
      const search = screen.getByRole('searchbox', { name: 'Search' });
      await user.type(search, 'VERSION');
      expect(await screen.findByRole('table', { name: 'Server' })).toBeVisible();
      expect(screen.getAllByRole('row')).toHaveLength(1);
      expect(screen.queryByRole('button', { name: 'Memory' })).toBeNull();
      await user.clear(search);
      await user.type(search, 'server');
      await waitFor(() => {
        expect(screen.getAllByRole('row')).toHaveLength(2);
      });
      await user.clear(search);
      await user.type(search, 'nonsense');
      expect(await screen.findByText('Nothing found.')).toBeVisible();
    });

    it('shows the original', async () => {
      const { user } = show(info);
      await user.click(screen.getByRole('switch', { name: 'As the server wrote it' }));
      expect(screen.getByRole('region', { name: 'info' })).toHaveTextContent(/^# Server/);
      expect(screen.queryByRole('searchbox')).toBeNull();
    });
  });

  it('sorts slow commands by how long they took', async () => {
    const entry = { timestamp: '2026-07-30T14:00:00Z', clientAddr: '10.0.0.1:5000' };
    const { user } = show({
      ...header,
      kind: 'slowlog',
      data: {
        length: 70,
        entries: [
          { ...entry, id: 2, durationMicros: 10_500, command: ['GET', 'b'], clientName: 'web' },
          { ...entry, id: 1, durationMicros: 2_000_000, command: ['KEYS', '*'], clientName: '' },
        ],
      },
    });
    expect(screen.getByText('70 slow commands recorded, 2 shown')).toBeVisible();
    const commands = () => texts(screen.getAllByRole('gridcell', { name: /^(GET|KEYS)/ }));
    expect(commands()).toEqual(['GET b', 'KEYS *']);
    expect(screen.getByRole('gridcell', { name: '10.5 ms' })).toBeVisible();
    expect(screen.getByRole('gridcell', { name: '2,000 ms' })).toBeVisible();
    expect(screen.getByRole('gridcell', { name: 'web · 10.0.0.1:5000' })).toBeVisible();
    await user.click(screen.getByText('Duration'));
    expect(commands()).toEqual(['GET b', 'KEYS *']);
    await user.click(screen.getByText('Duration'));
    expect(commands()).toEqual(['KEYS *', 'GET b']);
  });

  describe('of latency', () => {
    const latency = {
      ...header,
      kind: 'latency',
      data: {
        latest: [{ event: 'fork', timestamp: '2026-07-30T14:00:00Z', latestMs: 12, maxMs: 1500 }],
        doctor: 'Dave, I have observed the system',
        history: null,
      },
    } satisfies DiagnosticResult;

    it('shows the events and the report', () => {
      show(latency);
      expect(screen.getByRole('gridcell', { name: 'fork' })).toBeVisible();
      expect(screen.getByRole('gridcell', { name: '1,500 ms' })).toBeVisible();
      expect(screen.getByRole('region', { name: 'report' })).toHaveTextContent(/^Dave/);
      expect(screen.getByRole('button', { name: 'Wrap long lines' })).toBePressed();
      expect(screen.queryByRole('figure')).toBeNull();
      expect(screen.queryByText(/no history/)).toBeNull();
    });

    it('shows the history of an event', () => {
      const history = [0, 60].map((seconds) => ({
        timestamp: new Date(1_785_420_000_000 + seconds * 1000).toISOString(),
        ms: 10 + seconds,
      }));
      show({ ...latency, data: { ...latency.data, history } }, 'fork');
      expect(screen.getByRole('figure', { name: 'History of fork' })).toBeVisible();
    });

    it('says that there is no history', () => {
      show({ ...latency, data: { ...latency.data, latest: [], history: [] } }, 'typo');
      expect(screen.getByText('There is no history of typo.')).toBeVisible();
      expect(screen.getByText('Redis has recorded nothing')).toBeInTheDocument();
    });
  });

  it('shows what the memory is used for', () => {
    const stats = { 'keys.count': 1200, 'db.0': { 'overhead.hashtable.main': 72 } };
    show({ ...header, kind: 'memory_stats', data: { stats } });
    const table = within(screen.getByRole('table', { name: 'Memory' }));
    expect(texts(table.getAllByRole('row'))).toEqual([
      'db.0',
      'overhead.hashtable.main72',
      'keys.count1,200',
    ]);
  });

  it('shows what Redis thinks about its memory', () => {
    show({ ...header, kind: 'memory_doctor', data: { report: 'Hi Sam, all is well' } });
    expect(screen.getByRole('region', { name: 'report' })).toHaveTextContent('Hi Sam');
    expect(screen.getByRole('button', { name: 'Wrap long lines' })).toBePressed();
  });

  it('finds clients', async () => {
    const client = { id: '1', name: '', ageSeconds: 65, idleSeconds: 0, db: 0, flags: 'N' };
    const { user } = show({
      ...header,
      kind: 'client_list',
      data: {
        clients: [
          { ...client, addr: '10.0.0.1:1', cmd: 'get', name: 'web' },
          { ...client, id: '2', addr: '10.0.0.2:2', cmd: 'client|list' },
        ],
        total: 2,
      },
    });
    expect(screen.getByText('2 clients connected')).toBeVisible();
    expect(screen.getAllByRole('gridcell', { name: '1 min 5 s' })[0]).toBeVisible();
    await user.type(screen.getByRole('searchbox', { name: 'Search' }), 'web');
    expect(await screen.findByText('2 clients connected, 1 shown')).toBeVisible();
    expect(screen.queryByRole('gridcell', { name: '10.0.0.2:2' })).toBeNull();
  });

  it('finds settings', async () => {
    const config = { timeout: '300', maxmemory: '100', save: '' };
    const { user } = show({ ...header, kind: 'config', data: { config } });
    const table = () => within(screen.getByRole('table', { name: 'Configuration' }));
    expect(texts(table().getAllByRole('rowheader'))).toEqual(['maxmemory', 'save', 'timeout']);
    await user.type(screen.getByRole('searchbox', { name: 'Search' }), '300');
    await waitFor(() => {
      expect(texts(table().getAllByRole('rowheader'))).toEqual(['timeout']);
    });
    await user.type(screen.getByRole('searchbox', { name: 'Search' }), 'x');
    expect(await screen.findByText('Nothing found.')).toBeVisible();
  });

  it('shows what Sentinel knows', () => {
    const data = {
      master: { ip: '10.0.0.1', port: '6379', flags: 'master', quorum: '2', 'num-slaves': '2' },
      replicas: [{ ip: '10.0.0.2', port: '6379', flags: 'slave', 'master-link-status': 'ok' }],
      sentinels: [],
      quorumOk: true,
    };
    const { unmount } = show({ ...header, kind: 'sentinel', data });
    expect(screen.getByText('A failover is possible')).toBeVisible();
    const master = screen.getByRole('region', { name: 'Master' });
    expect(master).toHaveTextContent('Address10.0.0.1:6379Statemaster');
    expect(master).toHaveTextContent('Failover timeout (ms)Unknown');
    const replicas = within(screen.getByRole('table', { name: 'Replicas' }));
    expect(replicas.getByRole('row', { name: /^10.0.0.2:6379 slave ok/ })).toBeVisible();
    const sentinels = within(screen.getByRole('table', { name: 'Other Sentinels' }));
    expect(sentinels.getByRole('cell', { name: 'None' })).toBeVisible();
    unmount();
    show({ ...header, kind: 'sentinel', data: { ...data, quorumOk: false } });
    expect(screen.getByText('Too few Sentinels for a failover')).toBeVisible();
  });

  it('shows which pods answer', () => {
    show({
      ...header,
      kind: 'ping',
      data: {
        pods: [
          { pod: 'orders-cache-0', role: 'master', reachable: true, latencyMicros: 1250 },
          { pod: 'orders-cache-1', role: '', reachable: false, latencyMicros: null },
        ],
      },
    });
    expect(texts(screen.getAllByRole('row')).slice(1)).toEqual([
      'orders-cache-0masterAnswers1.25 ms',
      'orders-cache-1Does not answer',
    ]);
  });

  it('highlights warnings of Kubernetes', () => {
    const event = { object: 'Pod/orders-cache-0', message: 'm', count: 3, firstSeen: null };
    const { unmount } = show({
      ...header,
      kind: 'events',
      data: {
        events: [
          { ...event, type: 'Warning', reason: 'BackOff', lastSeen: '2026-07-30T14:00:00Z' },
          { ...event, type: 'Normal', reason: 'Pulled', lastSeen: null },
        ],
      },
    });
    expect(screen.getByText('Warning').parentElement).toHaveClass('MuiChip-colorWarning');
    expect(screen.getByText('Normal').parentElement).toHaveClass('MuiChip-colorDefault');
    expect(screen.getAllByRole('gridcell', { name: 'Pod/orders-cache-0' })).toHaveLength(2);
    unmount();
    show({ ...header, kind: 'events', data: { events: [] } });
    expect(
      screen.getByText('Kubernetes has reported nothing in the last hour'),
    ).toBeInTheDocument();
  });

  it('shows and saves a log', async () => {
    const data = { pod: 'orders-cache-0', container: 'redis', lines: ['one', 'two'] };
    const { user, unmount } = show({
      ...header,
      kind: 'logs',
      data: { ...data, truncated: false },
    });
    expect(screen.getByText('2 lines of redis')).toBeVisible();
    expect(screen.getByRole('region', { name: 'log' }).textContent).toBe('one\ntwo');
    expect(screen.queryByRole('alert')).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Download' }));
    expect(downloadText).toHaveBeenCalledWith('orders-cache-0-redis.log', 'one\ntwo\n');
    unmount();
    show({ ...header, kind: 'logs', data: { ...data, truncated: true, lines: [] } });
    expect(screen.getByRole('alert')).toHaveTextContent('Only its end is shown');
    expect(screen.getByRole('button', { name: 'Download' })).toBeDisabled();
  });
});
