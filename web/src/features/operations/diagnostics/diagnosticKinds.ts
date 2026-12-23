import type { DiagnosticKind } from '@/api/generated';

/** What each diagnostic is called and what it shows. */
export const diagnosticKinds: Record<DiagnosticKind, { label: string; description: string }> = {
  info: { label: 'Info', description: 'What the server says about itself: INFO.' },
  slowlog: { label: 'Slow log', description: 'The latest commands that took long: SLOWLOG.' },
  latency: { label: 'Latency', description: 'When the server was held up, and by what: LATENCY.' },
  memory_stats: { label: 'Memory', description: 'What the memory is used for: MEMORY STATS.' },
  memory_doctor: {
    label: 'Memory doctor',
    description: 'What Redis thinks about its use of memory: MEMORY DOCTOR.',
  },
  client_list: { label: 'Clients', description: 'Who is connected: CLIENT LIST.' },
  config: {
    label: 'Configuration',
    description: 'What the server is configured with, without passwords: CONFIG GET.',
  },
  sentinel: { label: 'Sentinel', description: 'What the Sentinels know about the instance.' },
  ping: { label: 'Ping', description: 'Whether each pod answers, and how fast.' },
  events: {
    label: 'Events',
    description: 'What Kubernetes has reported about the instance in the last hour.',
  },
  logs: { label: 'Logs', description: 'The end of the log of one container.' },
};
