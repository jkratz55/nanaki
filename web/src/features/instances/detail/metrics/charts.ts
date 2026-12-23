import type { InstanceMetrics } from '@/api/generated';
import { formatBytes, formatCompact, formatPercent } from '@/lib/format';

type SeriesName = keyof InstanceMetrics['series'];

/** What a chart shows. */
export interface MetricChart {
  title: string;
  series: readonly { name: SeriesName; label: string; isLimit?: boolean }[];
  formatValue: (value: number) => string;
  kind?: 'bytes' | 'count' | 'fraction';
  isStepped?: boolean;
}

const perSecond = (format: (value: number) => string) => (value: number) => `${format(value)}/s`;

/** Whether the instance could be reached. It explains the gaps in the other charts. */
export const availabilityChart: MetricChart = {
  title: 'Availability',
  series: [{ name: 'reachable', label: 'Reachable' }],
  formatValue: formatPercent,
  kind: 'fraction',
  isStepped: true,
};

/** The other charts, the most important first (SPEC §15.7.3). */
export const charts: readonly MetricChart[] = [
  {
    title: 'Memory',
    series: [
      { name: 'usedMemoryBytes', label: 'Used by data' },
      { name: 'rssBytes', label: 'Used by the process' },
      { name: 'maxMemoryBytes', label: 'Limit for data', isLimit: true },
    ],
    formatValue: formatBytes,
    kind: 'bytes',
  },
  {
    title: 'Operations',
    series: [{ name: 'opsPerSec', label: 'Operations' }],
    formatValue: perSecond(formatCompact),
  },
  {
    title: 'Connected clients',
    series: [{ name: 'connectedClients', label: 'Clients' }],
    formatValue: formatCompact,
    kind: 'count',
  },
  {
    title: 'Hit rate',
    series: [{ name: 'hitRate', label: 'Reads that found a key' }],
    formatValue: formatPercent,
    kind: 'fraction',
  },
  {
    title: 'Keys',
    series: [{ name: 'keys', label: 'Keys' }],
    formatValue: formatCompact,
    kind: 'count',
  },
  {
    title: 'Evictions and expirations',
    series: [
      { name: 'evictedKeysPerSec', label: 'Evicted, for lack of memory' },
      { name: 'expiredKeysPerSec', label: 'Expired' },
    ],
    formatValue: perSecond(formatCompact),
  },
  {
    title: 'Network',
    series: [
      { name: 'netInputBytesPerSec', label: 'In' },
      { name: 'netOutputBytesPerSec', label: 'Out' },
    ],
    formatValue: perSecond(formatBytes),
    kind: 'bytes',
  },
  {
    title: 'CPU cores used',
    series: [{ name: 'cpuCoresUsed', label: 'Cores' }],
    formatValue: formatCompact,
  },
  {
    title: 'Replication lag',
    series: [{ name: 'maxReplicationLagBytes', label: 'Furthest replica' }],
    formatValue: formatBytes,
    kind: 'bytes',
  },
  {
    title: 'Rejected connections',
    series: [{ name: 'rejectedConnectionsPerSec', label: 'Rejected' }],
    formatValue: perSecond(formatCompact),
  },
];

/** Reports whether nothing at all is known about the time. */
export function isWithoutSamples({ series }: InstanceMetrics): boolean {
  return Object.values(series).every((values) => values.every((value) => value === null));
}
