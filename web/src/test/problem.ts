import { HttpResponse } from 'msw';
import type { ErrorCode, ErrorDetail } from '@/api/generated';

/** An error as the Portal answers it (SPEC §14.1). */
export function problem(
  status: number,
  code: ErrorCode,
  message: string,
  rest: Partial<ErrorDetail> = {},
) {
  return HttpResponse.json({ error: { code, message, requestId: 'req-1', ...rest } }, { status });
}
