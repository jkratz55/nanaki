import { describe, expect, it } from 'vitest';
import { ApiError } from '@/api/ApiError';
import { errorMessage } from './errorMessage';

const error = (status: number, requestId?: string) =>
  new ApiError({
    status,
    code: 'internal',
    message: 'It failed.',
    ...(requestId !== undefined && { requestId }),
  });

describe('errorMessage', () => {
  it('names the request only if the Portal is at fault', () => {
    expect(errorMessage(error(500, 'req-1'))).toBe('It failed. (request req-1)');
    expect(errorMessage(error(409, 'req-1'))).toBe('It failed.');
    expect(errorMessage(error(502))).toBe('It failed.');
  });

  it('keeps technical details to itself', () => {
    expect(errorMessage(new TypeError('x is undefined'))).not.toContain('undefined');
  });
});
