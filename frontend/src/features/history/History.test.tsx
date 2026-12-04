import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, test, vi } from 'vitest';
import { AuthContext } from '../auth/useAuth';
import History from './History';

const auth = {
  state: { status: 'anonymous' as const, expired: false },
  refresh: async () => {},
  signIn: async () => {},
  signOut: async () => {},
};

function historyView() {
  render(
    <AuthContext.Provider value={auth}>
      <History kind="host" id="example" />
    </AuthContext.Provider>,
  );
}

const time = '2026-12-03T10:00:00Z';
const response = (
  points: { time: string; values: Record<string, number | null> }[],
) =>
  Response.json({
    data: { from: time, to: time, interval_seconds: 15, points },
  });

test('renders real zero and missing metrics and requests a newly selected range', async () => {
  const fetchApi = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(
      response([{ time, values: { cpu_percent: 0, memory_percent: null } }]),
    )
    .mockResolvedValueOnce(response([]));
  vi.stubGlobal('fetch', fetchApi);
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
    },
  );

  historyView();
  expect(screen.getByText('Loading history…')).toBeVisible();
  expect(
    await screen.findByLabelText('CPU utilization historical chart'),
  ).toBeVisible();
  expect(
    within(
      screen.getByRole('region', { name: 'Memory utilization' }),
    ).getByText('No samples in this range.'),
  ).toBeVisible();
  await userEvent.selectOptions(screen.getByLabelText('Time range'), '30 days');
  expect(await screen.findAllByText('No samples in this range.')).toHaveLength(
    4,
  );
  const request = new URL(String(fetchApi.mock.calls[1]?.[0]));
  expect(
    Date.parse(request.searchParams.get('to')!) -
      Date.parse(request.searchParams.get('from')!),
  ).toBe(30 * 24 * 3600 * 1000);
  expect(request.searchParams.getAll('metric')).toContain(
    'filesystem_percent:/',
  );
});

test('shows the API error and supports retry', async () => {
  vi.stubGlobal(
    'fetch',
    vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        Response.json({ error: { message: 'Server busy' } }, { status: 429 }),
      )
      .mockResolvedValueOnce(response([])),
  );
  historyView();
  expect(await screen.findByRole('alert')).toHaveTextContent('Server busy');
  await userEvent.click(screen.getByRole('button', { name: 'Retry' }));
  expect(await screen.findAllByText('No samples in this range.')).toHaveLength(
    4,
  );
});
