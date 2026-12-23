import type { DiagnosticResult } from '@/api/generated';
import { CodeBlock } from '@/components/CodeBlock';
import { ClientsView } from './ClientsView';
import { ConfigView } from './ConfigView';
import { EventsView } from './EventsView';
import { InfoView } from './InfoView';
import { LatencyView } from './LatencyView';
import { LogsView } from './LogsView';
import { MemoryView } from './MemoryView';
import { PingView } from './PingView';
import { SentinelView } from './SentinelView';
import { SlowlogView } from './SlowlogView';

interface DiagnosticViewProps {
  result: DiagnosticResult;
  /** The event whose history was asked for, if any. */
  event: string | null;
}

/** Shows what a diagnostic has found. */
export function DiagnosticView({ result, event }: DiagnosticViewProps) {
  switch (result.kind) {
    case 'info':
      return <InfoView {...result.data} />;
    case 'slowlog':
      return <SlowlogView {...result.data} />;
    case 'latency':
      return <LatencyView {...result.data} event={event} />;
    case 'memory_stats':
      return <MemoryView {...result.data} />;
    case 'memory_doctor':
      return <CodeBlock label="report" code={result.data.report} isProse />;
    case 'client_list':
      return <ClientsView {...result.data} />;
    case 'config':
      return <ConfigView {...result.data} />;
    case 'sentinel':
      return <SentinelView {...result.data} />;
    case 'ping':
      return <PingView {...result.data} />;
    case 'events':
      return <EventsView {...result.data} />;
    case 'logs':
      return <LogsView {...result.data} />;
  }
}
