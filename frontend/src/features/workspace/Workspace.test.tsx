import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type { ReactNode } from 'react';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { afterEach, expect, test, vi } from 'vitest';
import { AuthContext } from '../auth/useAuth';
import { AlertDetails, Alerts, Rules } from './Alerts';
import { Applications, ApplicationDetails } from './Applications';

const application = {
  id: 'app',
  name: 'Web service',
  environment: 'production',
  description: '',
  source: 'manual',
  status: 'healthy',
  total: 1,
  running: 1,
  stopped: 0,
  unhealthy: 0,
  unavailable: 0,
  cpu_percent: 12,
  memory_bytes: null,
  network_rx_bytes_per_second: null,
  network_tx_bytes_per_second: null,
};
const alert = {
  id: 'incident',
  title: 'High CPU',
  description: 'Worker busy',
  host_id: 'host',
  resource_id: 'container',
  resource_type: 'container',
  resource_name: 'worker',
  severity: 'warning',
  state: 'firing',
  triggered_at: '2026-12-05T04:00:00Z',
  history: [],
};
const rule = {
  id: 'rule',
  name: 'CPU guard',
  condition: 'host_cpu',
  description: '',
  enabled: true,
  scope_id: null,
  comparison: 'gt',
  threshold: 80,
  hysteresis: 5,
  duration_seconds: 20,
  cooldown_seconds: 60,
  severity: 'warning',
};
const result = (data: unknown, status = 200) =>
  Response.json({ data }, { status });
const collection = (...items: unknown[]) =>
  result({ items, next_offset: null });

function view(element: ReactNode, path: string, pattern = path) {
  return render(
    <AuthContext.Provider
      value={{
        state: { status: 'anonymous', expired: false },
        refresh: async () => {},
        signIn: async () => {},
        signOut: async () => {},
      }}
    >
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path={pattern} element={element} />
          {pattern === '/applications' && (
            <Route
              path="/applications/app"
              element={<h1>Saved application</h1>}
            />
          )}
        </Routes>
      </MemoryRouter>
    </AuthContext.Provider>,
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test('lists application health and creates a manual application', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(collection(application))
    .mockResolvedValueOnce(result({ id: 'app' }, 201));
  vi.stubGlobal('fetch', fetchApi);
  view(<Applications admin />, '/applications');
  expect(screen.getByText('Loading…')).toBeVisible();
  expect(
    await screen.findByRole('link', { name: 'Web service' }),
  ).toBeVisible();
  expect(screen.getByRole('cell', { name: 'healthy' })).toBeVisible();
  expect(screen.getByText('Unavailable')).toBeVisible();
  await userEvent.click(
    screen.getByRole('button', { name: 'New application' }),
  );
  await userEvent.type(screen.getByLabelText('Name'), 'New group');
  await userEvent.click(
    screen.getByRole('button', { name: 'Create application' }),
  );
  expect(await screen.findByText('Saved application')).toBeVisible();
  expect(JSON.parse(String(fetchApi.mock.calls[1]?.[1]?.body)).name).toBe(
    'New group',
  );
});

test('edits an application and removes a membership without a container action', async () => {
  const member = {
    id: 'member',
    container_id: 'container',
    host_id: 'host',
    host_name: 'Server A',
    host_online: true,
    name: 'worker',
    state: 'running',
    health: 'healthy',
  };
  const current = { ...application, members: [member] };
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(result(current))
    .mockResolvedValueOnce(result({ id: 'app' }))
    .mockResolvedValueOnce(result({ ...current, name: 'Renamed' }))
    .mockResolvedValueOnce(new Response(null, { status: 204 }))
    .mockResolvedValueOnce(
      result({ ...current, name: 'Renamed', members: [] }),
    );
  vi.stubGlobal('fetch', fetchApi);
  view(<ApplicationDetails admin />, '/applications/app', '/applications/:id');
  expect(await screen.findByRole('link', { name: 'worker' })).toHaveAttribute(
    'href',
    '/containers/container',
  );
  await userEvent.click(
    screen.getByRole('button', { name: 'Edit application' }),
  );
  await userEvent.clear(screen.getByLabelText('Name'));
  await userEvent.type(screen.getByLabelText('Name'), 'Renamed');
  await userEvent.click(
    screen.getByRole('button', { name: 'Save application' }),
  );
  expect(await screen.findByRole('heading', { name: 'Renamed' })).toBeVisible();
  await userEvent.click(screen.getByRole('button', { name: 'Remove worker' }));
  expect(
    await screen.findByText('No containers in this application.'),
  ).toBeVisible();
  expect(String(fetchApi.mock.calls[3]?.[0])).toContain(
    '/applications/app/members/member',
  );
  expect(fetchApi.mock.calls[3]?.[1]?.method).toBe('DELETE');
});

test('uses SSE invalidation to refresh the filtered alert list', async () => {
  const now = vi.spyOn(Date, 'now');
  const initially = Date.now();
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(collection())
    .mockResolvedValueOnce(collection(alert));
  vi.stubGlobal('fetch', fetchApi);
  view(
    <Alerts admin={false} />,
    '/alerts?state=active&severity=warning',
    '/alerts',
  );
  expect(
    await screen.findByText('No active alerts match these filters.'),
  ).toBeVisible();
  now.mockReturnValue(initially + 4000);
  window.dispatchEvent(new Event('cw-infrastructure'));
  expect(await screen.findByRole('link', { name: 'High CPU' })).toBeVisible();
  expect(String(fetchApi.mock.calls[1]?.[0])).toContain('severity=warning');
  expect(screen.queryByText('Manage alert rules')).toBeNull();
});

test('acknowledges an alert and replaces its state and history', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(result(alert))
    .mockResolvedValueOnce(new Response(null, { status: 204 }))
    .mockResolvedValueOnce(
      result({
        ...alert,
        state: 'acknowledged',
        history: [
          {
            state: 'acknowledged',
            reason: 'manual',
            created_at: alert.triggered_at,
          },
        ],
      }),
    );
  vi.stubGlobal('fetch', fetchApi);
  view(<AlertDetails role="operator" />, '/alerts/incident', '/alerts/:id');
  await userEvent.click(
    await screen.findByRole('button', { name: 'Acknowledge' }),
  );
  expect(await screen.findByText('manual')).toBeVisible();
  expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
  expect(screen.queryByRole('button', { name: 'Resolve alert' })).toBeNull();
});

test('validates rule editing flow and toggles the enabled flag', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(collection(rule))
    .mockResolvedValueOnce(result({ id: 'rule' }))
    .mockResolvedValueOnce(collection({ ...rule, enabled: false }));
  vi.stubGlobal('fetch', fetchApi);
  view(<Rules />, '/alerts/rules');
  await userEvent.click(await screen.findByRole('button', { name: 'Edit' }));
  expect(screen.getByLabelText('Evaluation duration (seconds)')).toHaveValue(
    20,
  );
  expect(screen.getByLabelText('Threshold (%)')).toHaveValue(80);
  await userEvent.click(screen.getByRole('button', { name: 'Close editor' }));
  await userEvent.click(screen.getByRole('button', { name: 'Disable' }));
  await waitFor(() =>
    expect(screen.getByRole('button', { name: 'Enable' })).toBeVisible(),
  );
  const request = JSON.parse(String(fetchApi.mock.calls[1]?.[1]?.body));
  expect(request.enabled).toBe(false);
  expect(request.threshold).toBe(80);
});

test('shows an API error and can retry an unavailable list', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(
      Response.json({ error: { code: 'internal_error' } }, { status: 503 }),
    )
    .mockResolvedValueOnce(collection());
  vi.stubGlobal('fetch', fetchApi);
  view(<Applications admin={false} />, '/applications');
  expect(
    await screen.findByText(
      'The ContainerWatch API is temporarily unavailable.',
    ),
  ).toBeVisible();
  await userEvent.click(screen.getByRole('button', { name: 'Retry' }));
  expect(
    await screen.findByText('No applications match your filters.'),
  ).toBeVisible();
});
