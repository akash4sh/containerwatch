import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ReactNode } from 'react';
import { afterEach, expect, test, vi } from 'vitest';
import { AuthContext } from '../auth/useAuth';
import { ContainerActions } from './ContainerActions';
import { LogExplorer } from './LogExplorer';

const container = {
  id: 'container',
  host_id: 'host',
  name: 'Test service',
  state: 'running',
  stale: false,
};

function view(
  child: ReactNode,
  role: 'admin' | 'operator' | 'viewer' = 'viewer',
) {
  const refresh = vi.fn(async () => {});
  const result = render(
    <AuthContext.Provider
      value={{
        state: {
          status: 'authenticated',
          user: {
            id: 'user',
            email: 'tester@example.test',
            display_name: 'Tester',
            role,
          },
        },
        refresh,
        signIn: async () => {},
        signOut: async () => {},
      }}
    >
      {child}
    </AuthContext.Provider>,
  );
  return { ...result, refresh };
}

const entries =
  'event: entries\ndata: ' +
  JSON.stringify([
    {
      timestamp: '2026-12-04T12:00:00Z',
      stream: 'stdout',
      text: 'Service started',
    },
    {
      timestamp: '2026-12-04T12:00:01Z',
      stream: 'stderr',
      text: 'Worker exited',
    },
  ]) +
  '\n\n';
const ok = 'event: end\ndata: "ok"\n\n';

function excerpt(result: string) {
  return new Response(result, {
    headers: { 'Content-Type': 'text/event-stream' },
  });
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test('renders timestamped log streams and filters the visible excerpt', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(excerpt(entries + ok))
    .mockResolvedValueOnce(excerpt(ok));
  vi.stubGlobal('fetch', fetchApi);
  view(<LogExplorer id="container" host="host" />);
  expect(await screen.findByText('Worker exited')).toBeVisible();
  expect(screen.getByText('2026-12-04T12:00:01Z')).toBeVisible();
  await userEvent.selectOptions(screen.getByLabelText('Stream'), 'stderr');
  expect(screen.queryByText('Service started')).toBeNull();
  await userEvent.type(screen.getByLabelText('Filter visible logs'), 'unknown');
  expect(screen.getByText('No lines match the current filters.')).toBeVisible();
  await userEvent.selectOptions(screen.getByLabelText('Recent lines'), '25');
  expect(await screen.findByText('No log entries yet.')).toBeVisible();
  const [url, options] = fetchApi.mock.calls[1]!;
  expect(String(url)).toContain('host_id=host');
  expect(String(url)).toContain('tail=25');
  expect(options?.credentials).toBe('include');
});

test('follows incrementally, pauses and resumes from the last timestamp, and aborts on unmount', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(excerpt(ok))
    .mockImplementation(
      async (_, options) =>
        new Response(
          new ReadableStream<Uint8Array>({
            start(controller) {
              controller.enqueue(new TextEncoder().encode(entries));
              options?.signal?.addEventListener(
                'abort',
                () => controller.close(),
                { once: true },
              );
            },
          }),
          { headers: { 'Content-Type': 'text/event-stream' } },
        ),
    );
  vi.stubGlobal('fetch', fetchApi);
  const ui = view(<LogExplorer id="container" host="host" />);
  await screen.findByText('Complete');
  await userEvent.click(screen.getByLabelText('Live stream'));
  expect(await screen.findByText('Worker exited')).toBeVisible();
  const signal = fetchApi.mock.calls[1]?.[1]?.signal;
  expect(signal?.aborted).toBe(false);
  await userEvent.click(screen.getByRole('button', { name: 'Pause' }));
  expect(signal?.aborted).toBe(true);
  expect(screen.getByText('Paused')).toBeVisible();
  expect(screen.getByText('Service started')).toBeVisible();
  await userEvent.click(screen.getByRole('button', { name: 'Resume' }));
  await waitFor(() => expect(fetchApi).toHaveBeenCalledTimes(3));
  const resumedURL = new URL(String(fetchApi.mock.calls[2]?.[0]));
  expect(resumedURL.searchParams.get('since')).toBe('2026-12-04T12:00:01Z');
  expect(resumedURL.searchParams.get('follow')).toBe('true');
  ui.unmount();
  expect(fetchApi.mock.calls[2]?.[1]?.signal?.aborted).toBe(true);
});

test('shows offline errors and refreshes authentication after a rejected session', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(
      Response.json(
        { error: { code: 'agent_unavailable', message: 'Host offline.' } },
        { status: 503 },
      ),
    )
    .mockResolvedValueOnce(
      Response.json({ error: { code: 'unauthenticated' } }, { status: 401 }),
    );
  vi.stubGlobal('fetch', fetchApi);
  const ui = view(<LogExplorer id="container" host="host" />);
  expect(await screen.findByText('Host offline.')).toBeVisible();
  await userEvent.click(screen.getByRole('button', { name: 'Refresh logs' }));
  await waitFor(() => expect(ui.refresh).toHaveBeenCalledTimes(1));
});

test('hides lifecycle actions from viewers and disables them when the host is offline', () => {
  view(<ContainerActions container={container} online reload={() => {}} />);
  expect(screen.queryByRole('button', { name: 'restart' })).toBeNull();
  view(
    <ContainerActions container={container} online={false} reload={() => {}} />,
    'admin',
  );
  expect(screen.getByRole('button', { name: 'restart' })).toBeDisabled();
});

test('requires confirmation, suppresses duplicates, and refreshes the state after an action', async () => {
  let complete: (result: Response) => void = () => {};
  const response = new Promise<Response>((resolve) => {
    complete = resolve;
  });
  const fetchApi = vi.fn<typeof fetch>().mockReturnValue(response);
  const reload = vi.fn();
  vi.stubGlobal('fetch', fetchApi);
  view(
    <ContainerActions container={container} online reload={reload} />,
    'operator',
  );

  expect(screen.getByRole('button', { name: 'start' })).toBeDisabled();
  const restart = screen.getByRole('button', { name: 'restart' });
  const dialog = screen.getByRole<HTMLDialogElement>('dialog', {
    hidden: true,
  });
  // jsdom does not implement the native modal methods.
  dialog.showModal = () => {
    dialog.open = true;
  };
  dialog.close = () => {
    dialog.open = false;
  };
  await userEvent.click(restart);
  expect(fetchApi).not.toHaveBeenCalled();
  await userEvent.click(
    within(screen.getByRole('dialog')).getByRole('button', { name: 'Cancel' }),
  );
  expect(fetchApi).not.toHaveBeenCalled();
  await userEvent.click(restart);
  await userEvent.click(
    within(screen.getByRole('dialog')).getByRole('button', { name: 'restart' }),
  );
  expect(
    screen.getByText('Waiting for the agent to confirm restart…'),
  ).toBeVisible();
  expect(restart).toBeDisabled();
  expect(fetchApi).toHaveBeenCalledTimes(1);
  const options = fetchApi.mock.calls[0]?.[1];
  expect(options?.method).toBe('POST');
  expect(JSON.parse(String(options?.body))).toEqual({
    action: 'restart',
    host_id: 'host',
  });
  complete(Response.json({ data: { outcome: 'succeeded' } }));
  expect(
    await screen.findByText('The agent confirmed the container action.'),
  ).toBeVisible();
  expect(reload).toHaveBeenCalledTimes(1);
});
