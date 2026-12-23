import type { Capabilities, DiagnosticResult, InstanceMetrics, Operation } from '@/api/generated';
import { redisInstance } from './instance';

/** A restart that has just been requested. */
export const restart: Operation = {
  id: '01a2a330-0000-7000-8000-000000000301',
  instanceId: redisInstance.id,
  kind: 'restart',
  params: {},
  status: 'queued',
  errorCode: null,
  errorMessage: null,
  result: null,
  progress: [],
  requestedBy: {
    id: '01a2a330-0000-7000-8000-000000000001',
    email: 'dev@example.com',
    name: 'Dana Developer',
  },
  createdAt: '2026-07-30T14:05:00Z',
  startedAt: null,
  finishedAt: null,
  deadline: '2026-07-30T14:35:00Z',
};

/** The same restart, a while later. */
export const finishedRestart: Operation = {
  ...restart,
  status: 'succeeded',
  startedAt: '2026-07-30T14:05:01Z',
  finishedAt: '2026-07-30T14:07:23Z',
  progress: [{ at: '2026-07-30T14:06:10Z', message: '1/3 pods restarted' }],
  result: { podsRestarted: 3, durationSeconds: 142 },
};

/** A diagnostic that has found something. */
export function diagnosticOf(result: DiagnosticResult): Operation {
  return {
    ...restart,
    id: '01a2a330-0000-7000-8000-000000000302',
    kind: 'diagnostic',
    params: { diagnostic: result.kind },
    status: 'succeeded',
    finishedAt: '2026-07-30T14:05:01Z',
    result,
  };
}

/** What the Portal says that each engine can do (SPEC §6.11). */
export const capabilities: Capabilities = {
  engines: {
    redis: {
      diagnostics: [
        'info',
        'slowlog',
        'latency',
        'memory_stats',
        'memory_doctor',
        'client_list',
        'config',
        'sentinel',
        'ping',
        'events',
        'logs',
      ],
    },
    dragonfly: {
      diagnostics: [
        'info',
        'slowlog',
        'memory_stats',
        'client_list',
        'config',
        'ping',
        'events',
        'logs',
      ],
    },
  },
  resourceKinds: {},
};

const values = [1, 2, null, 4, 5];

/** Five minutes, in one of which nothing was measured. */
export const metrics: InstanceMetrics = {
  from: '2026-07-30T14:00:00Z',
  to: '2026-07-30T14:05:00Z',
  stepSeconds: 60,
  timestamps: values.map((_, index) => 1_785_420_000 + 60 * index),
  series: {
    usedMemoryBytes: values,
    usedMemoryBytesMax: values,
    maxMemoryBytes: [9, 9, null, 9, 9],
    rssBytes: values,
    connectedClients: values,
    connectedClientsMax: values,
    blockedClients: values,
    opsPerSec: values,
    hitRate: [0.5, 0.5, null, 1, 1],
    keys: values,
    evictedKeysPerSec: values,
    expiredKeysPerSec: values,
    netInputBytesPerSec: values,
    netOutputBytesPerSec: values,
    cpuCoresUsed: values,
    maxReplicationLagBytes: values,
    maxReplicationLagBytesMax: values,
    connectedReplicas: values,
    rejectedConnectionsPerSec: values,
    memFragmentationRatio: values,
    reachable: [1, 1, null, 0.5, 1],
  },
};
