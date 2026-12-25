import type { UpdateInstanceRequest } from '@/api/generated';
import type { Acknowledgements } from '../form/instanceValues';

/** Completes a change with what the user has agreed to and why they want it. */
export function withAcknowledgements(
  change: UpdateInstanceRequest,
  { tlsChange, overwrite, dataLoss }: Acknowledgements,
  reason: string,
): UpdateInstanceRequest {
  const text = reason.trim();
  return {
    ...change,
    ...(tlsChange && change.tls !== undefined && { acknowledgeTlsChange: true }),
    ...(overwrite && { overwriteManualEdits: true }),
    ...(dataLoss && { acknowledgeDataLoss: true }),
    ...(text !== '' && { reason: text }),
  };
}
