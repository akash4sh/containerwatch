type ApiOptions = {
  method?: 'GET' | 'POST' | 'PATCH' | 'DELETE';
  body?: unknown;
  signal?: AbortSignal;
};

export class ApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code: string,
    readonly requestId?: string,
  ) {
    super(message);
    this.name = 'ApiError';
  }
}

export function isUnauthorized(error: unknown): boolean {
  return error instanceof ApiError && error.status === 401;
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

export function createApiClient(base = '/api/v1') {
  const origin = window.location.origin;
  const url = new URL(base, origin);
  if (
    url.origin !== origin ||
    url.username ||
    url.password ||
    url.search ||
    url.hash
  ) {
    throw new Error('VITE_API_BASE_URL must point to a same-origin API path');
  }
  const prefix = url.pathname.replace(/\/+$/, '');

  return async function request<T>(
    path: string,
    decode: (value: unknown) => T,
    { method = 'GET', body, signal }: ApiOptions = {},
  ): Promise<T> {
    const headers = new Headers({ Accept: 'application/json' });
    if (body !== undefined) {
      headers.set('Content-Type', 'application/json');
    }
    let response: Response;
    try {
      response = await fetch(url.origin + prefix + path, {
        method,
        headers,
        credentials: 'include',
        redirect: 'error',
        signal,
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch (error) {
      if (signal?.aborted) throw error;
      throw new ApiError(
        'Could not reach the ContainerWatch API.',
        0,
        'network_error',
      );
    }
    if (response.status === 204) return decode(undefined);

    let envelope: unknown;
    try {
      envelope = await response.json();
    } catch (error) {
      if (signal?.aborted) throw error;
    }

    const payload = isObject(envelope) ? envelope : {};
    const requestId =
      typeof payload.request_id === 'string'
        ? payload.request_id
        : (response.headers.get('X-Request-ID') ?? undefined);

    if (!response.ok) {
      const problem = isObject(payload.error) ? payload.error : {};
      const message =
        response.status >= 500
          ? 'The ContainerWatch API is temporarily unavailable.'
          : typeof problem.message === 'string'
            ? problem.message
            : 'The ContainerWatch API rejected the request.';
      throw new ApiError(
        message,
        response.status,
        typeof problem.code === 'string' ? problem.code : 'http_error',
        requestId,
      );
    }

    try {
      if (!('data' in payload)) throw new Error('Missing response data');
      return decode(payload.data);
    } catch {
      throw new ApiError(
        'The ContainerWatch API returned an unexpected response.',
        response.status,
        'invalid_response',
        requestId,
      );
    }
  };
}

export const apiBase = import.meta.env.VITE_API_BASE_URL || '/api/v1';
export const api = createApiClient(apiBase);

export function describeError(error: unknown): string {
  return error instanceof ApiError
    ? error.message
    : 'Something went wrong. Please try again.';
}
