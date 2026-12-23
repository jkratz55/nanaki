import type { InstanceDetail } from '@/api/generated';
import { Diagnostics } from '@/features/operations';

interface DiagnosticsTabProps {
  instance: InstanceDetail;
}

/** Looks into the instance, as an administrator of the cluster would do with a console. */
export function DiagnosticsTab({ instance }: DiagnosticsTabProps) {
  return <Diagnostics instance={instance} />;
}
