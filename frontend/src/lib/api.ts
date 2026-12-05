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

function createTransport(base: string) {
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

  return async function request(
    path: string,
    { method = 'GET', body, signal }: ApiOptions = {},
    accept = 'application/json',
  ): Promise<Response> {
    const headers = new Headers({ Accept: accept });
    if (body !== undefined) {
      headers.set('Content-Type', 'application/json');
    }
    try {
      return await fetch(url.origin + prefix + path, {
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
  };
}

async function readEnvelope(response: Response, signal?: AbortSignal) {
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
    const code = typeof problem.code === 'string' ? problem.code : 'http_error';
    const operationErrors = [
      'outcome_uncertain',
      'agent_unavailable',
      'docker_error',
    ];
    const message =
      response.status >= 500 && !operationErrors.includes(code)
        ? 'The ContainerWatch API is temporarily unavailable.'
        : typeof problem.message === 'string'
          ? problem.message
          : 'The ContainerWatch API rejected the request.';
    throw new ApiError(message, response.status, code, requestId);
  }
  return { payload, requestId };
}

export function createApiClient(base = '/api/v1') {
  const transport = createTransport(base);
  return async function request<T>(
    path: string,
    decode: (value: unknown) => T,
    options: ApiOptions = {},
  ): Promise<T> {
    const response = await transport(path, options);
    if (response.status === 204) return decode(undefined);

    const { payload, requestId } = await readEnvelope(response, options.signal);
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

const streamTransport = createTransport(apiBase);

export async function apiStream(path: string, signal: AbortSignal) {
  const response = await streamTransport(path, { signal }, 'text/event-stream');
  if (!response.ok) await readEnvelope(response, signal);
  if (!response.headers.get('Content-Type')?.startsWith('text/event-stream')) {
    void response.body?.cancel().catch(() => {});
    throw new ApiError(
      'The ContainerWatch API returned an unexpected log response.',
      response.status,
      'invalid_response',
    );
  }
  if (
    !response.headers.get('Content-Type')?.startsWith('text/event-stream') ||
    !response.body
  ) {
    throw new ApiError(
      'The API returned an invalid log stream.',
      response.status,
      'invalid_response',
    );
  }
  return response.body;
}
