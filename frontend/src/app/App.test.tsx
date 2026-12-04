import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { expect, test, vi } from 'vitest';
import type { Role } from '../features/auth/api';
import { AuthProvider } from '../features/auth/AuthProvider';
import { App } from './App';

const unauthorized = () =>
  Response.json(
    {
      error: {
        code: 'unauthenticated',
        message: 'Invalid credentials or session.',
      },
      request_id: 'test-id',
    },
    { status: 401 },
  );

function account(role: Role) {
  return Response.json({
    data: {
      id: 'user-id',
      email: 'demo@example.test',
      display_name: 'Test account',
      role,
    },
    request_id: 'test-id',
  });
}

function start(path: string) {
  render(
    <MemoryRouter initialEntries={[path]}>
      <AuthProvider>
        <App />
      </AuthProvider>
    </MemoryRouter>,
  );
}

test('a protected deep link redirects to sign in and resumes after authentication', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(unauthorized())
    .mockResolvedValueOnce(account('admin'))
    .mockResolvedValueOnce(
      Response.json({ data: { items: [], next_offset: null } }),
    );
  vi.stubGlobal('fetch', fetchApi);
  const user = userEvent.setup();
  start('/hosts');

  await screen.findByRole('heading', { name: 'Sign in' });
  await user.click(screen.getByRole('button', { name: 'Sign in' }));
  expect(screen.getByText('Enter a valid email address.')).toBeVisible();
  expect(screen.getByText('Enter your password.')).toBeVisible();
  expect(fetchApi).toHaveBeenCalledTimes(1);

  await user.type(screen.getByLabelText('Email address'), 'demo@example.test');
  await user.type(
    screen.getByLabelText('Password', { exact: true }),
    'test form input',
  );
  await user.click(screen.getByRole('button', { name: 'Sign in' }));
  expect(await screen.findByRole('heading', { name: 'Hosts' })).toBeVisible();
  expect(fetchApi).toHaveBeenCalledWith(
    expect.stringMatching(/\/api\/v1\/auth\/login$/),
    expect.objectContaining({ credentials: 'include', method: 'POST' }),
  );
});

test('authenticated overview renders unavailable data and logs out through the API', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(account('admin'))
    .mockResolvedValueOnce(
      Response.json({
        data: {
          total_hosts: 2,
          online_hosts: 1,
          offline_hosts: 1,
          other_hosts: 0,
          inventory_hosts: 1,
          stale_inventories: 1,
          partial_inventories: 0,
          total_containers: 0,
          running_containers: 0,
          stopped_containers: 0,
          unhealthy_containers: 0,
          other_containers: 0,
          cpu_percent: 0,
          memory_percent: 37.5,
          cpu_hosts: 1,
          memory_hosts: 1,
          collected_at: null,
          host_resources: [],
          activity: [],
        },
      }),
    )
    .mockResolvedValueOnce(new Response(null, { status: 204 }));
  vi.stubGlobal('fetch', fetchApi);
  const user = userEvent.setup();
  start('/overview');

  await screen.findByRole('heading', { name: 'Overview' });
  await screen.findByText('37.5%');
  expect(screen.getByText('Total Hosts').parentElement).toHaveTextContent('2');
  expect(screen.getByText('Total Containers').parentElement).toHaveTextContent(
    '0',
  );
  expect(screen.getByText('Active Alerts').parentElement).toHaveTextContent(
    'Unavailable',
  );
  expect(screen.getByText(/1 stale and 0 partial inventories/)).toBeVisible();
  expect(
    screen.getByRole('heading', { name: 'Host availability' }),
  ).toBeVisible();
  const navigation = screen.getByRole('navigation', {
    name: 'Main navigation',
  });
  expect(
    within(navigation).getByRole('link', { name: 'Settings' }),
  ).toBeVisible();
  expect(
    within(navigation).getByRole('link', { name: 'Audit logs' }),
  ).toBeVisible();
  await user.click(screen.getByRole('button', { name: 'Collapse sidebar' }));
  expect(screen.getByRole('button', { name: 'Expand sidebar' })).toBeVisible();

  await user.click(screen.getByRole('button', { name: 'Sign out' }));
  expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeVisible();
  expect(fetchApi).toHaveBeenLastCalledWith(
    expect.stringMatching(/\/api\/v1\/auth\/logout$/),
    expect.objectContaining({ credentials: 'include', method: 'POST' }),
  );
});

test.each(['viewer', 'operator'] as const)(
  'role %s cannot open an administrator section',
  async (role) => {
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>().mockResolvedValue(account(role)),
    );
    start('/settings');

    expect(
      await screen.findByRole('heading', { name: 'Access restricted' }),
    ).toBeVisible();
    const navigation = screen.getByRole('navigation', {
      name: 'Main navigation',
    });
    expect(
      within(navigation).queryByRole('link', { name: 'Settings' }),
    ).not.toBeInTheDocument();
    expect(
      within(navigation).queryByRole('link', { name: 'Audit logs' }),
    ).not.toBeInTheDocument();
    expect(
      within(navigation).getByRole('link', { name: 'Containers' }),
    ).toBeVisible();
  },
);

test('an expired session is detected when returning to the tab', async () => {
  vi.stubGlobal(
    'fetch',
    vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(account('viewer'))
      .mockResolvedValueOnce(Response.json({}, { status: 500 }))
      .mockResolvedValueOnce(unauthorized()),
  );
  start('/overview');
  await screen.findByRole('heading', { name: 'Overview' });

  await act(async () => window.dispatchEvent(new Event('focus')));
  expect(await screen.findByText(/Your session expired/)).toBeVisible();
});

test('an unavailable backend shows a retry action and setup remains accessible', async () => {
  vi.stubGlobal(
    'fetch',
    vi
      .fn<typeof fetch>()
      .mockRejectedValueOnce(new TypeError('offline'))
      .mockResolvedValueOnce(unauthorized()),
  );
  const user = userEvent.setup();
  start('/overview');

  expect(
    await screen.findByRole('heading', { name: 'Connection unavailable' }),
  ).toBeVisible();
  await user.click(screen.getByRole('button', { name: 'Retry connection' }));
  await screen.findByRole('heading', { name: 'Sign in' });
  await user.click(
    screen.getByRole('link', { name: 'Set up an administrator' }),
  );
  expect(
    screen.getByRole('heading', { name: 'Set up an administrator' }),
  ).toBeVisible();
  expect(
    screen.getByText(/go run .\/cmd\/server bootstrap-admin/),
  ).toBeVisible();
});

test('an administrator can create and dismiss a single-view enrollment token', async () => {
  const hostPage = () =>
    Response.json({ data: { items: [], next_offset: null } });
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(account('admin'))
    .mockResolvedValueOnce(hostPage())
    .mockResolvedValueOnce(
      Response.json(
        {
          data: {
            host_id: 'new-host',
            token: 'one-time-test-token',
            expires_at: '2026-12-01T12:15:00Z',
          },
        },
        { status: 201 },
      ),
    )
    .mockResolvedValueOnce(hostPage());
  vi.stubGlobal('fetch', fetchApi);
  const user = userEvent.setup();
  start('/hosts');
  await screen.findByText('No hosts on this page');
  await user.click(screen.getByRole('button', { name: 'Add host' }));
  await user.type(screen.getByLabelText('Display name'), 'Linux host');
  await user.click(
    screen.getByRole('button', { name: 'Create enrollment token' }),
  );
  expect(await screen.findByLabelText('Enrollment token')).toHaveValue(
    'one-time-test-token',
  );
  expect(fetchApi).toHaveBeenCalledWith(
    expect.stringMatching(/\/api\/v1\/hosts\/enrollment$/),
    expect.objectContaining({
      method: 'POST',
      body: '{"display_name":"Linux host"}',
    }),
  );
  await user.click(screen.getByRole('button', { name: 'Done' }));
  expect(screen.queryByLabelText('Enrollment token')).not.toBeInTheDocument();
});
