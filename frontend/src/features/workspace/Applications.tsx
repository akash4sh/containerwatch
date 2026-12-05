import { useCallback, useState } from 'react';
import {
  Link,
  useNavigate,
  useParams,
  useSearchParams,
} from 'react-router-dom';
import { Notice } from '../../components/ui';
import { useResource } from '../hosts/useResource';
import { telemetryApi } from '../telemetry/api';
import { workspaceApi } from './api';
import type { Application } from './api';
import { Badge, Confirm, LoadNotice, Pager, useMutation } from './shared';

const measurement = (value: number | null, unit: string) =>
  value === null
    ? 'Unavailable'
    : value.toLocaleString(undefined, { maximumFractionDigits: 1 }) + unit;
const mb = (value: number | null) =>
  value === null ? null : value / (1 << 20);

function AppEditor({
  app,
  done,
}: {
  app?: Application;
  done: (id: string) => void;
}) {
  const mutation = useMutation();
  return (
    <form
      className="panel operation-panel"
      aria-label={app ? 'Edit application' : 'Create application'}
      onSubmit={(event) => {
        event.preventDefault();
        const values = new FormData(event.currentTarget);
        void mutation.run(
          async () => {
            const result = await workspaceApi.saveApplication(
              {
                name: String(values.get('name')),
                description: String(values.get('description')),
                environment: String(values.get('environment')),
              },
              app?.id,
            );
            return done(result.id);
          },
          () => {},
        );
      }}
    >
      <label className="field">
        Name
        <input name="name" required maxLength={100} defaultValue={app?.name} />
      </label>
      <label className="field">
        Description
        <textarea
          name="description"
          maxLength={1000}
          defaultValue={app?.description}
        />
      </label>
      <label className="field">
        Environment
        <input
          name="environment"
          maxLength={100}
          defaultValue={app?.environment}
        />
      </label>
      {mutation.error && <Notice error>{mutation.error}</Notice>}
      <div className="host-actions">
        <button className="button button-primary" disabled={mutation.pending}>
          {app ? 'Save application' : 'Create application'}
        </button>
      </div>
    </form>
  );
}

export function Applications({ admin }: { admin: boolean }) {
  const [params, setParams] = useSearchParams();
  const [create, setCreate] = useState(false);
  const navigate = useNavigate();
  const query = params.toString();
  const load = useCallback(
    (signal: AbortSignal) =>
      workspaceApi.applications(new URLSearchParams(query), signal),
    [query],
  );
  const { data, error, reload } = useResource(load, 15_000);
  return (
    <div className="dashboard-page">
      <header className="page-heading">
        <h1>Applications</h1>
        <p className="muted">
          Docker Compose projects and manual container groups.
        </p>
      </header>
      {admin && (
        <div>
          <button
            className="button button-primary"
            onClick={() => setCreate(!create)}
          >
            {create ? 'Cancel' : 'New application'}
          </button>
        </div>
      )}
      {create && admin && (
        <AppEditor done={(id) => void navigate('/applications/' + id)} />
      )}
      <form
        className="panel operation-panel"
        onSubmit={(event) => {
          event.preventDefault();
          const values = new FormData(event.currentTarget);
          setParams(
            new URLSearchParams({
              search: String(values.get('search')),
              status: String(values.get('status')),
            }),
          );
        }}
      >
        <div className="log-filters">
          <label className="field">
            Search
            <input
              name="search"
              maxLength={100}
              defaultValue={params.get('search') ?? ''}
            />
          </label>
          <label className="field">
            Status
            <select name="status" defaultValue={params.get('status') ?? ''}>
              <option value="">All statuses</option>
              {[
                'healthy',
                'degraded',
                'unhealthy',
                'down',
                'unknown',
                'unavailable',
              ].map((status) => (
                <option key={status}>{status}</option>
              ))}
            </select>
          </label>
        </div>
        <div>
          <button className="button">Apply filters</button>
        </div>
      </form>
      {!data ? (
        <LoadNotice error={error} reload={reload} />
      ) : data.items.length === 0 ? (
        <Notice>No applications match your filters.</Notice>
      ) : (
        <div className="panel host-table">
          <table>
            <thead>
              <tr>
                <th>Application</th>
                <th>Status</th>
                <th>Running / total</th>
                <th>Stopped</th>
                <th>CPU</th>
                <th>Memory</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((app) => (
                <tr key={app.id}>
                  <td>
                    <Link className="text-link" to={'/applications/' + app.id}>
                      {app.name}
                    </Link>
                    <p className="muted">
                      {app.source === 'compose'
                        ? 'Docker Compose'
                        : app.environment || 'Manual'}
                    </p>
                  </td>
                  <td>
                    <Badge value={app.status} />
                  </td>
                  <td>
                    {app.running} / {app.total}
                  </td>
                  <td>{app.stopped}</td>
                  <td>{measurement(app.cpu_percent, '%')}</td>
                  <td>{measurement(mb(app.memory_bytes), ' MiB')}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {data && (
        <Pager
          offset={Number(params.get('offset') ?? 0)}
          next={data.next_offset}
          change={(offset) =>
            setParams((current) => {
              const next = new URLSearchParams(current);
              next.set('offset', String(offset));
              return next;
            })
          }
        />
      )}
    </div>
  );
}

function AddMember({ id, reload }: { id: string; reload: () => void }) {
  const [search, setSearch] = useState('');
  const load = useCallback(
    (signal: AbortSignal) =>
      telemetryApi.list(new URLSearchParams({ search, limit: '50' }), signal),
    [search],
  );
  const { data, error, reload: retry } = useResource(load);
  const mutation = useMutation();
  return (
    <div className="panel operation-panel">
      <form
        className="host-actions"
        onSubmit={(event) => {
          event.preventDefault();
          setSearch(String(new FormData(event.currentTarget).get('search')));
        }}
      >
        <label className="field">
          Find a container
          <input name="search" maxLength={256} />
        </label>
        <button className="button">Search inventory</button>
      </form>
      {!data ? (
        <LoadNotice error={error} reload={retry} />
      ) : data.items.length === 0 ? (
        <Notice>No matching containers.</Notice>
      ) : (
        <form
          className="host-actions"
          onSubmit={(event) => {
            event.preventDefault();
            const selected = data.items.find(
              (item) =>
                item.id === new FormData(event.currentTarget).get('container'),
            );
            if (selected)
              void mutation.run(
                () => workspaceApi.addMember(id, selected.id, selected.host_id),
                reload,
              );
          }}
        >
          <label className="field">
            Container
            <select
              name="container"
              aria-label="Container"
              required
              defaultValue=""
            >
              <option value="">Select a container</option>
              {data.items.map((item) => (
                <option key={item.id} value={item.id}>
                  {item.name} · {item.host_name}
                </option>
              ))}
            </select>
          </label>
          <button className="button button-primary" disabled={mutation.pending}>
            Add container
          </button>
        </form>
      )}
      {mutation.error && <Notice error>{mutation.error}</Notice>}
    </div>
  );
}

export function ApplicationDetails({ admin }: { admin: boolean }) {
  const { id = '' } = useParams();
  const load = useCallback(
    (signal: AbortSignal) => workspaceApi.application(id, signal),
    [id],
  );
  const { data: app, error, reload } = useResource(load, 15_000);
  const [edit, setEdit] = useState(false);
  const [add, setAdd] = useState(false);
  const navigate = useNavigate();
  const mutation = useMutation();
  if (!app) return <LoadNotice error={error} reload={reload} />;
  const manage = admin && app.source === 'manual';
  return (
    <div className="dashboard-page">
      <Link className="text-link" to="/applications">
        All applications
      </Link>
      <header className="page-heading">
        <h1>{app.name}</h1>
        <p className="muted">
          {app.description ||
            (app.source === 'compose'
              ? 'Docker Compose project'
              : 'Manual application')}
        </p>
        {app.environment && <p>{app.environment}</p>}
        <Badge value={app.status} />
      </header>
      {manage && (
        <div className="host-actions">
          <button className="button" onClick={() => setEdit(!edit)}>
            {edit ? 'Cancel editing' : 'Edit application'}
          </button>
          <Confirm
            pending={mutation.pending}
            label="Delete application"
            onConfirm={() =>
              void mutation.run(
                () => workspaceApi.deleteApplication(id),
                () => void navigate('/applications'),
              )
            }
          >
            Delete this application and its associations? Docker containers will
            remain on their hosts.
          </Confirm>
        </div>
      )}
      {manage && edit && (
        <AppEditor
          app={app}
          done={() => {
            setEdit(false);
            reload();
          }}
        />
      )}
      <div className="panel operation-panel">
        <h2 className="font-semibold">Resource summary</h2>
        <p>
          {app.running} running / {app.total} total · {app.stopped} stopped ·{' '}
          {app.unhealthy} unhealthy · {app.unavailable} unavailable
        </p>
        <p className="muted">
          CPU {measurement(app.cpu_percent, '%')} · Memory{' '}
          {measurement(mb(app.memory_bytes), ' MiB')} · RX{' '}
          {measurement(app.network_rx_bytes_per_second, ' B/s')} · TX{' '}
          {measurement(app.network_tx_bytes_per_second, ' B/s')}
        </p>
      </div>
      <div className="host-actions">
        <h2 className="font-semibold">Containers</h2>
        {manage && (
          <button className="button" onClick={() => setAdd(!add)}>
            {add ? 'Close inventory' : 'Add containers'}
          </button>
        )}
      </div>
      {manage && add && <AddMember id={id} reload={reload} />}
      {mutation.error && <Notice error>{mutation.error}</Notice>}
      {!app.members?.length ? (
        <Notice>No containers in this application.</Notice>
      ) : (
        <div className="panel host-table">
          <table>
            <thead>
              <tr>
                <th>Container</th>
                <th>Host</th>
                <th>State</th>
                <th>Health</th>
                {manage && <th>Membership</th>}
              </tr>
            </thead>
            <tbody>
              {app.members.map((member) => (
                <tr key={member.id}>
                  <td>
                    {member.container_id ? (
                      <Link
                        className="text-link"
                        to={'/containers/' + member.container_id}
                      >
                        {member.name}
                      </Link>
                    ) : (
                      member.name
                    )}
                    {member.service && (
                      <p className="muted">{member.service}</p>
                    )}
                  </td>
                  <td>
                    <Link className="text-link" to={'/hosts/' + member.host_id}>
                      {member.host_name}
                    </Link>
                    <p className="muted">
                      {member.host_online ? 'Online' : 'Unavailable'}
                    </p>
                  </td>
                  <td>
                    <Badge value={member.state} />
                  </td>
                  <td>
                    <Badge value={member.health} />
                  </td>
                  {manage && (
                    <td>
                      <button
                        className="button"
                        aria-label={'Remove ' + member.name}
                        disabled={mutation.pending}
                        onClick={() =>
                          void mutation.run(
                            () => workspaceApi.removeMember(id, member.id),
                            reload,
                          )
                        }
                      >
                        Remove
                      </button>
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {app.total > 256 && (
        <Notice>
          Showing the first 256 containers. Totals include the entire project.
        </Notice>
      )}
    </div>
  );
}
