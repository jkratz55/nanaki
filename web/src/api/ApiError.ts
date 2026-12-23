import type { ErrorCode, ErrorResponse, FieldError } from './generated';

/**
 * What went wrong with a request: a code of the Portal, `unreachable` if there was no answer,
 * or `unexpected` if the answer was not one of the Portal's, such as a gateway's error page.
 */
export type ApiErrorCode = ErrorCode | 'unreachable' | 'unexpected';

interface Details {
  status: number;
  code: ApiErrorCode;
  message: string;
  fields?: FieldError[];
  requestId?: string;
}

/** A request that failed. The message can be shown to the user. */
export class ApiError extends Error {
  override readonly name = 'ApiError';
  /** The HTTP status, or 0 if there was no answer. */
  readonly status: number;
  readonly code: ApiErrorCode;
  /** What is wrong with which input, for the code `validation_failed`. */
  readonly fields: readonly FieldError[];
  /** Finds the request in the Portal's log. */
  readonly requestId: string | undefined;

  constructor(details: Details, options?: ErrorOptions) {
    super(details.message, options);
    this.status = details.status;
    this.code = details.code;
    this.fields = details.fields ?? [];
    this.requestId = details.requestId;
  }

  /** Whether the same request may succeed a moment later. */
  get isTransient(): boolean {
    return this.status === 0 || this.status >= 500;
  }

  /**
   * Turns whatever the HTTP client caught into an ApiError.
   *
   * @param cause The body of the answer, or what was thrown.
   * @param response The answer, if there was one.
   */
  static from(cause: unknown, response: Response | undefined): ApiError {
    if (response === undefined) {
      const message = 'Nanaki cannot be reached. Check your connection and try again.';
      return new ApiError({ status: 0, code: 'unreachable', message }, { cause });
    }
    if (isErrorResponse(cause)) {
      return new ApiError({ status: response.status, ...cause.error });
    }
    const message = `Nanaki gave an unexpected answer (HTTP ${response.status}). Try again in a moment.`;
    return new ApiError({ status: response.status, code: 'unexpected', message }, { cause });
  }
}

function isErrorResponse(value: unknown): value is ErrorResponse {
  if (typeof value !== 'object' || value === null || !('error' in value)) {
    return false;
  }
  const { error } = value;
  return typeof error === 'object' && error !== null && 'code' in error && 'message' in error;
}
