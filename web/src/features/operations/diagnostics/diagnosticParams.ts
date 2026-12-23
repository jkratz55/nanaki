import type { DiagnosticKind, OperationParams } from '@/api/generated';

/** What the user has entered. Empty means the default. */
export interface DiagnosticValues {
  pod: string;
  count: string;
  event: string;
  container: string;
  tailLines: string;
  previous: boolean;
}

/** Which parameters each diagnostic has. */
export const fieldsOf: Record<DiagnosticKind, readonly (keyof DiagnosticValues)[]> = {
  info: ['pod'],
  slowlog: ['pod', 'count'],
  latency: ['pod', 'event'],
  memory_stats: ['pod'],
  memory_doctor: ['pod'],
  client_list: ['pod'],
  config: ['pod'],
  sentinel: [],
  ping: [],
  events: [],
  logs: ['pod', 'container', 'tailLines', 'previous'],
};

/** The largest numbers that the Portal accepts. The smallest is always 1. */
export const limits = { count: 128, tailLines: 1000 };

/** What the fields say before the user has changed anything. */
export const defaultValues: DiagnosticValues = {
  pod: '',
  count: '50',
  event: '',
  container: '',
  tailLines: '200',
  previous: false,
};

/** Reports whether a text is a whole number from 1 to a limit. */
export function isCount(text: string, limit: number): boolean {
  const value = Number(text);
  return text.trim() !== '' && Number.isInteger(value) && value >= 1 && value <= limit;
}

/** Returns the parameters for the Portal, or null if something is missing or makes no sense. */
export function toParams(kind: DiagnosticKind, values: DiagnosticValues): OperationParams | null {
  const has = (field: keyof DiagnosticValues) => fieldsOf[kind].includes(field);
  if (
    (has('count') && !isCount(values.count, limits.count)) ||
    (has('tailLines') && !isCount(values.tailLines, limits.tailLines)) ||
    (kind === 'logs' && values.pod === '')
  ) {
    return null;
  }
  const [event, container] = [values.event.trim(), values.container.trim()];
  return {
    diagnostic: kind,
    ...(has('pod') && values.pod !== '' && { pod: values.pod }),
    ...(has('count') && { count: Number(values.count) }),
    ...(has('event') && event !== '' && { event }),
    ...(has('container') && container !== '' && { container }),
    ...(has('tailLines') && { tailLines: Number(values.tailLines) }),
    ...(has('previous') && values.previous && { previous: true }),
  };
}
