import { expect, test, vi } from 'vitest';
import { createApiClient } from './api';

const identity = (value: unknown) => value;

test('uses the configured API prefix, includes cookies, and passes cancellation', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValue(
      Response.json({ data: { ok: true }, request_id: 'id-example' }),
    );
  vi.stubGlobal('fetch', fetchApi);
  const { signal } = new AbortController();
  const request = createApiClient('/api/v1/');
  await expect(request('/auth/me', identity, { signal })).resolves.toEqual({
    ok: true,
  });
  expect(fetchApi).toHaveBeenCalledWith(
    window.location.origin + '/api/v1/auth/me',
    expect.objectContaining({
      credentials: 'include',
      redirect: 'error',
      signal,
    }),
  );
});

test('retains the API error status, code, and request ID', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn<typeof fetch>().mockResolvedValue(
      Response.json(
        {
          error: { code: 'rate_limited', message: 'Try later.' },
          request_id: 'example',
        },
        { status: 429 },
      ),
    ),
  );
  await expect(
    createApiClient()('/auth/login', identity),
  ).rejects.toMatchObject({
    status: 429,
    code: 'rate_limited',
    message: 'Try later.',
    requestId: 'example',
  });
});

test('turns a non-JSON gateway error into an unavailable error', async () => {
  vi.stubGlobal(
    'fetch',
    vi
      .fn<typeof fetch>()
      .mockResolvedValue(new Response('gateway error', { status: 502 })),
  );
  await expect(createApiClient()('/auth/me', identity)).rejects.toMatchObject({
    status: 502,
    code: 'http_error',
    message: expect.stringContaining('unavailable'),
  });
});

test('rejects malformed success responses and cross-origin configuration', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn<typeof fetch>().mockResolvedValue(Response.json({})),
  );
  await expect(createApiClient()('/auth/me', identity)).rejects.toMatchObject({
    code: 'invalid_response',
  });
  expect(() => createApiClient('https://other.example/api/v1')).toThrow(
    /same-origin/,
  );
});
