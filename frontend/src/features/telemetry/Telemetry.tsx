import { Box } from 'lucide-react';
import { lazy, Suspense, useCallback, useEffect } from 'react';
import type { FormEvent, ReactNode } from 'react';
import {
  Link,
  useLocation,
  useParams,
  useSearchParams,
} from 'react-router-dom';
import { EmptyState, Notice } from '../../components/ui';
import { describeError } from '../../lib/api';
import { useAuth } from '../auth/useAuth';
import { hostsApi } from '../hosts/api';
import {
  canManageContainers,
  ContainerActions,
} from '../operations/ContainerActions';
import { LogExplorer } from '../operations/LogExplorer';
import { useResource } from '../hosts/useResource';
import { telemetryApi } from './api';

const unavailable = 'Unavailable';
const History = lazy(() => import('../history/History'));

function bytes(value: number | null | undefined, unit = '') {
  if (value == null) return unavailable;
  let size = value;
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let index = 0;
  while (size >= 1024 && index < units.length - 1) {
    size /= 1024;
    index++;
  }
  return (
    size.toLocaleString(undefined, { maximumFractionDigits: 1 }) +
    ' ' +
    units[index] +
    unit
  );
}

function number(value: number | null | undefined, suffix = '') {
  return value == null
    ? unavailable
    : value.toLocaleString(undefined, { maximumFractionDigits: 2 }) + suffix;
}

function date(value: string | null) {
  return value ? new Date(value).toLocaleString() : unavailable;
}

function Loading({ error, retry }: { error: unknown; retry: () => void }) {
  return error === undefined ? (
    <Notice>Loading telemetry…</Notice>
  ) : (
    <Notice error>
      {describeError(error)}{' '}
      <button className="text-link" onClick={retry}>
        Retry
      </button>
    </Notice>
  );
}

function Fields({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <dl className="panel host-metadata">
      {rows.map(([label, value]) => (
        <div key={label}>
          <dt className="muted">{label}</dt>
          <dd>{value ?? unavailable}</dd>
        </div>
      ))}
    </dl>
  );
}

function Status({ value }: { value: string }) {
  const tone = value === 'exited' || value === 'dead' ? 'stopped' : value;
  return (
    <span className="badge">
      <span className={`status-dot ${tone}`} aria-hidden="true" />
      {value}
    </span>
  );
}

export function HostTelemetry({ hostID }: { hostID: string }) {
  const load = useCallback(
    (signal: AbortSignal) => telemetryApi.host(hostID, signal),
    [hostID],
  );
  const { data, error, reload } = useResource(load, 10_000);
  if (!data) return <Loading error={error} retry={reload} />;
  const sample = data.sample;
  if (!sample)
    return (
      <Notice>Waiting for the first resource sample from this host.</Notice>
    );
  const { metrics: m } = sample;
  const memoryUsed =
    m.memory_total_bytes == null || m.memory_available_bytes == null
      ? null
      : m.memory_total_bytes - m.memory_available_bytes;
  return (
    <section className="dashboard-page" aria-label="Host resources">
      <header className="page-heading">
        <h2 className="text-xl font-semibold">Host resources</h2>
        <p className="muted">
          Sampled {date(sample.collected_at)} {sample.stale && '· Stale sample'}
        </p>
      </header>
      {sample.docker !== 'available' && (
        <Notice>
          Docker is unavailable. The last known inventory is retained.
        </Notice>
      )}
      {sample.docker === 'available' && !sample.complete && (
        <Notice>Only the first 256 containers are shown for this host.</Notice>
      )}
      <Fields
        rows={[
          ['CPU', number(m.cpu_percent, '%')],
          ['CPU cores', m.cpu_cores],
          ['Memory used', bytes(memoryUsed)],
          ['Memory available', bytes(m.memory_available_bytes)],
          ['Memory total', bytes(m.memory_total_bytes)],
          [
            'Uptime',
            m.uptime_seconds == null
              ? unavailable
              : number(m.uptime_seconds / 3600, ' h'),
          ],
          [
            'Load average (1 / 5 / 15 min)',
            m.load?.map((v) => number(v)).join(' / ') || unavailable,
          ],
          ['Kernel', m.kernel || unavailable],
          ['Docker Engine', sample.docker_version || unavailable],
        ]}
      />
      <h3 className="font-semibold">Filesystems</h3>
      {m.filesystems?.length ? (
        <div className="panel host-table">
          <table>
            <thead>
              <tr>
                <th>Mount</th>
                <th>Used</th>
                <th>Available</th>
                <th>Total</th>
              </tr>
            </thead>
            <tbody>
              {m.filesystems.map((fs) => (
                <tr key={fs.mount}>
                  <td>{fs.mount}</td>
                  <td>{bytes(fs.used_bytes)}</td>
                  <td>{bytes(fs.available_bytes)}</td>
                  <td>{bytes(fs.total_bytes)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <p className="muted">Filesystem usage unavailable.</p>
      )}
      <Link
        className="text-link"
        to={'/containers?host_id=' + encodeURIComponent(hostID)}
      >
        View containers on this host
      </Link>
      <Suspense fallback={<Notice>Loading history…</Notice>}>
        <History
          kind="host"
          id={hostID}
          mounts={m.filesystems?.map((fs) => fs.mount)}
        />
      </Suspense>
    </section>
  );
}

export function ContainersPage() {
  const { state: auth } = useAuth();
  const canManage =
    auth.status === 'authenticated' && canManageContainers(auth.user.role);
  const [query, setQuery] = useSearchParams();
  const load = useCallback(
    (signal: AbortSignal) => telemetryApi.list(query, signal),
    [query],
  );
  const { data, error, reload } = useResource(load, 10_000);
  const offset = Number(query.get('offset') || '0');

  function filter(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const filters = new URLSearchParams();
    const host = query.get('host_id');
    if (host) filters.set('host_id', host);
    for (const [key, value] of new FormData(event.currentTarget)) {
      if (typeof value === 'string' && value.trim())
        filters.set(key, value.trim());
    }
    setQuery(filters);
  }

  function page(next: number) {
    const params = new URLSearchParams(query);
    params.set('offset', String(next));
    setQuery(params);
  }

  return (
    <div className="dashboard-page">
      <header className="page-heading">
        <h1>Containers</h1>
        <p className="muted">Latest Docker inventory and resource samples.</p>
      </header>
      <form
        className="panel host-form"
        onSubmit={filter}
        key={query.toString()}
      >
        <div className="host-actions">
          <label className="field">
            Search
            <input
              name="search"
              defaultValue={query.get('search') ?? ''}
              placeholder="Name, image or ID"
              maxLength={256}
            />
          </label>
          <label className="field">
            State
            <select name="state" defaultValue={query.get('state') ?? ''}>
              <option value="">All states</option>
              {[
                'running',
                'exited',
                'created',
                'restarting',
                'paused',
                'dead',
                'unknown',
              ].map((v) => (
                <option key={v}>{v}</option>
              ))}
            </select>
          </label>
          <label className="field">
            Health
            <select name="health" defaultValue={query.get('health') ?? ''}>
              <option value="">All health states</option>
              {['healthy', 'unhealthy', 'starting', 'none', 'unknown'].map(
                (v) => (
                  <option key={v}>{v}</option>
                ),
              )}
            </select>
          </label>
          <label className="field">
            Compose project
            <input
              name="project"
              defaultValue={query.get('project') ?? ''}
              maxLength={128}
            />
          </label>
          <label className="field">
            Sort
            <select name="sort" defaultValue={query.get('sort') ?? 'name'}>
              {['name', 'state', 'cpu', 'memory', 'restarts'].map((v) => (
                <option key={v}>{v}</option>
              ))}
            </select>
          </label>
        </div>
        <div className="host-actions">
          <button className="button button-primary">Apply filters</button>
          {query.size > 0 && (
            <Link className="text-link" to="/containers">
              Clear filters
            </Link>
          )}
        </div>
      </form>
      {!data ? (
        <Loading error={error} retry={reload} />
      ) : data.items.length === 0 ? (
        <div className="panel">
          <EmptyState
            icon={Box}
            title="No containers to display"
            description="Check your filters or wait for an enrolled agent to report Docker inventory."
          />
        </div>
      ) : (
        <div className="panel host-table">
          <table>
            <thead>
              <tr>
                <th>Container</th>
                <th>Host</th>
                <th>State</th>
                <th>Health</th>
                <th>CPU</th>
                <th>Memory</th>
                <th>Restarts</th>
                <th>Sampled</th>
                {canManage && <th>Actions</th>}
              </tr>
            </thead>
            <tbody>
              {data.items.map((c) => (
                <tr key={c.id}>
                  <td>
                    <Link className="text-link" to={'/containers/' + c.id}>
                      {c.name}
                    </Link>
                    <p className="muted">{c.image}</p>
                  </td>
                  <td>
                    <Link className="text-link" to={'/hosts/' + c.host_id}>
                      {c.host_name}
                    </Link>
                  </td>
                  <td>
                    <Status value={c.state} />
                  </td>
                  <td>
                    <Status value={c.health} />
                  </td>
                  <td>{number(c.stats?.cpu_percent, '%')}</td>
                  <td>{bytes(c.stats?.memory_bytes)}</td>
                  <td>{number(c.restart_count)}</td>
                  <td>
                    {date(c.collected_at)}
                    {c.stale && <p className="muted">Stale sample</p>}
                  </td>
                  {canManage && (
                    <td>
                      <Link
                        className="text-link"
                        to={'/containers/' + c.id + '#container-actions'}
                      >
                        Manage
                      </Link>
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {data && (offset > 0 || data.next_offset !== null) && (
        <div className="host-actions">
          <button
            className="button"
            disabled={offset <= 0}
            onClick={() => page(Math.max(0, offset - 50))}
          >
            Previous
          </button>
          <button
            className="button"
            disabled={data.next_offset === null}
            onClick={() => {
              if (data.next_offset !== null) page(data.next_offset);
            }}
          >
            Next
          </button>
        </div>
      )}
    </div>
  );
}

export function ContainerDetail() {
  const { containerID = '' } = useParams();
  return <ContainerDetailContent key={containerID} containerID={containerID} />;
}

function ContainerDetailContent({ containerID }: { containerID: string }) {
  const load = useCallback(
    (signal: AbortSignal) => telemetryApi.container(containerID, signal),
    [containerID],
  );
  const { data: c, error, reload } = useResource(load, 10_000);
  if (!c) return <Loading error={error} retry={reload} />;
  const stats = c.stats;
  const percent =
    stats?.memory_bytes != null && stats.memory_limit_bytes
      ? (100 * stats.memory_bytes) / stats.memory_limit_bytes
      : null;
  return (
    <div className="dashboard-page">
      <Link className="text-link" to="/containers">
        All containers
      </Link>
      <header className="page-heading">
        <h1>{c.name}</h1>
        <div className="host-actions">
          <Status value={c.state} />
          <Status value={c.health} />
          <Link className="text-link" to={'/hosts/' + c.host_id}>
            {c.host_name}
          </Link>
        </div>
        <p className="muted">
          Sampled {date(c.collected_at)} {c.stale && '· Stale sample'}
        </p>
      </header>
      <ContainerOperationControls container={c} reload={reload} />
      <LogExplorer id={c.id} host={c.host_id} />
      <h2 className="font-semibold">Resources</h2>
      <Fields
        rows={[
          ['CPU', number(stats?.cpu_percent, '%')],
          ['Memory used', bytes(stats?.memory_bytes)],
          ['Memory limit', bytes(stats?.memory_limit_bytes)],
          ['Memory utilization', number(percent, '%')],
          ['Network received', bytes(stats?.network_rx_bytes)],
          ['Network sent', bytes(stats?.network_tx_bytes)],
          [
            'Network receive rate',
            bytes(stats?.network_rx_bytes_per_second, '/s'),
          ],
          [
            'Network send rate',
            bytes(stats?.network_tx_bytes_per_second, '/s'),
          ],
          ['Block read', bytes(stats?.block_read_bytes)],
          ['Block written', bytes(stats?.block_write_bytes)],
          ['Block read rate', bytes(stats?.block_read_bytes_per_second, '/s')],
          [
            'Block write rate',
            bytes(stats?.block_write_bytes_per_second, '/s'),
          ],
        ]}
      />
      <Suspense fallback={<Notice>Loading history…</Notice>}>
        <History kind="container" id={containerID} />
      </Suspense>
      <h2 className="font-semibold">Configuration</h2>
      <Fields
        rows={[
          ['Docker ID', c.docker_id],
          ['Image', c.image],
          ['Image ID', c.image_id],
          ['Image digest', c.image_digest],
          ['Created', date(c.created_at)],
          ['Started', date(c.started_at)],
          ['Finished', date(c.finished_at)],
          ['Exit code', c.exit_code],
          ['Restarts', c.restart_count],
          ['Configured memory', bytes(c.configured_memory_bytes)],
          ['Configured CPU cores', number(c.configured_cpu_cores)],
          ['Compose project', c.labels?.['com.docker.compose.project']],
          ['Compose service', c.labels?.['com.docker.compose.service']],
        ]}
      />
      <h2 className="font-semibold">Ports and mounts</h2>
      <Fields
        rows={[
          [
            'Ports',
            c.ports
              ?.map(
                (p) =>
                  `${p.public ? (p.ip ? p.ip + ':' : '') + p.public + ' → ' : ''}${p.private}/${p.protocol}`,
              )
              .join(', ') || unavailable,
          ],
          [
            'Mounts',
            c.mounts
              ?.map(
                (m) =>
                  `${m.destination} (${m.volume_name ?? m.type}, ${m.writable ? 'writable' : 'read-only'})`,
              )
              .join(', ') || unavailable,
          ],
        ]}
      />
    </div>
  );
}

function ContainerOperationControls({
  container,
  reload,
}: {
  container: import('./api').Container;
  reload: () => void;
}) {
  const { state } = useAuth();
  if (state.status !== 'authenticated' || !canManageContainers(state.user.role))
    return null;
  if (container.actions_enabled !== true)
    return (
      <section id="container-actions" className="panel operation-panel">
        <h2 className="font-semibold">Container actions</h2>
        <p className="muted">
          Container actions are disabled on this installation.
        </p>
      </section>
    );
  return <ConnectedContainerActions container={container} reload={reload} />;
}

function ConnectedContainerActions({
  container,
  reload,
}: {
  container: import('./api').Container;
  reload: () => void;
}) {
  const load = useCallback(
    (signal: AbortSignal) => hostsApi.get(container.host_id, signal),
    [container.host_id],
  );
  const { data: host } = useResource(load, 15_000);
  const { hash } = useLocation();
  useEffect(() => {
    if (hash === '#container-actions')
      document.getElementById('container-actions')?.scrollIntoView?.();
  }, [container.id, hash]);
  return (
    <ContainerActions
      container={container}
      online={host?.status === 'online'}
      reload={reload}
    />
  );
}
