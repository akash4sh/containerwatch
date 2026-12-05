import { Server } from 'lucide-react';
import { useCallback, useState } from 'react';
import type { FormEvent, ReactNode } from 'react';
import { Link, useParams } from 'react-router-dom';
import { EmptyState, Notice } from '../../components/ui';
import { describeError, isUnauthorized } from '../../lib/api';
import { HostTelemetry } from '../telemetry/Telemetry';
import { useAuth } from '../auth/useAuth';
import { hostsApi } from './api';
import type { Enrollment, Host, HostStatus } from './api';
import { useResource } from './useResource';

const labels: Record<HostStatus, string> = {
  online: 'Online',
  offline: 'Offline',
  pending: 'Awaiting heartbeat',
  revoked: 'Access revoked',
  expired: 'Access expired',
};

function StatusBadge({ status }: { status: HostStatus }) {
  return (
    <span className="badge">
      <span className={`status-dot ${status}`} aria-hidden="true" />
      {labels[status]}
    </span>
  );
}

function formatDate(value: string | null) {
  return value ? new Date(value).toLocaleString() : 'Unavailable';
}

function Result({
  error,
  loading,
  retry,
  children,
}: {
  error: unknown;
  loading: boolean;
  retry: () => void;
  children: ReactNode;
}) {
  if (error !== undefined)
    return (
      <Notice error>
        {describeError(error)}{' '}
        <button className="text-link" onClick={retry}>
          Retry
        </button>
      </Notice>
    );
  if (loading) return <Notice>Loading…</Notice>;
  return children;
}

function EnrollmentPanel({
  enrollment,
  dismiss,
}: {
  enrollment: Enrollment;
  dismiss: () => void;
}) {
  const [copied, setCopied] = useState(false);
  return (
    <section className="panel host-form" aria-labelledby="enroll-agent-heading">
      <h2 id="enroll-agent-heading" className="font-semibold">
        Enroll the agent
      </h2>
      <p>
        Copy this one-time token before closing this panel. Store it securely.
        It expires at {formatDate(enrollment.expires_at)}.
      </p>
      <div className="field">
        <label htmlFor="host-enrollment-token">Enrollment token</label>
        <input
          readOnly
          id="host-enrollment-token"
          value={enrollment.token}
          onFocus={(event) => event.target.select()}
        />
      </div>
      <div className="host-actions">
        {navigator.clipboard && (
          <button
            className="button"
            onClick={() =>
              void navigator.clipboard.writeText(enrollment.token).then(
                () => setCopied(true),
                () => setCopied(false),
              )
            }
          >
            {copied ? 'Copied' : 'Copy token'}
          </button>
        )}
        <button className="button" onClick={dismiss}>
          Done
        </button>
        <Link className="text-link" to={`/hosts/${enrollment.host_id}`}>
          Host details
        </Link>
      </div>
      <p className="muted">
        On the Linux host, install the ContainerWatch agent, set its backend URL
        and private state directory, then enter the token when prompted.
      </p>
      <pre className="setup-code">
        <code>{`export CW_AGENT_BACKEND_URL=https://your-containerwatch.example
export CW_AGENT_STATE_DIR="$HOME/.local/state/containerwatch-agent"
read -r -s -p 'Enrollment token: ' CW_AGENT_ENROLLMENT_TOKEN
printf '\\n'
export CW_AGENT_ENROLLMENT_TOKEN
containerwatch-agent enroll
unset CW_AGENT_ENROLLMENT_TOKEN
containerwatch-agent run`}</code>
      </pre>
      <p className="muted">
        For a private certificate authority, set <code>CW_AGENT_CA_FILE</code>{' '}
        to its PEM certificate before enrolling.
      </p>
    </section>
  );
}

function NameForm({
  title,
  initial,
  submit,
  close,
}: {
  title: string;
  initial?: string;
  submit: (name: string) => Promise<void>;
  close: () => void;
}) {
  const { refresh } = useAuth();
  const [error, setError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const name = String(
      new FormData(event.currentTarget).get('display_name') ?? '',
    ).trim();
    if (!name || new TextEncoder().encode(name).length > 100) {
      setError(new Error('Enter a display name of up to 100 bytes.'));
      return;
    }
    setBusy(true);
    setError(undefined);
    try {
      await submit(name);
    } catch (error) {
      setError(error);
      if (isUnauthorized(error)) void refresh();
    } finally {
      setBusy(false);
    }
  }
  return (
    <form className="panel host-form" onSubmit={(event) => void save(event)}>
      <h2 className="font-semibold">{title}</h2>
      <div className="field">
        <label htmlFor="display-name">Display name</label>
        <input
          id="display-name"
          name="display_name"
          required
          maxLength={100}
          defaultValue={initial}
        />
      </div>
      {error !== undefined && (
        <Notice error>
          {initial === undefined &&
          error instanceof Error &&
          error.message.startsWith('Enter a display name')
            ? error.message
            : describeError(error)}
        </Notice>
      )}
      <div className="host-actions">
        <button className="button button-primary" disabled={busy}>
          {busy
            ? 'Saving…'
            : initial === undefined
              ? 'Create enrollment token'
              : 'Save name'}
        </button>
        <button
          className="button"
          type="button"
          disabled={busy}
          onClick={close}
        >
          Cancel
        </button>
      </div>
    </form>
  );
}

function Pager({
  offset,
  next,
  change,
}: {
  offset: number;
  next: number | null;
  change: (offset: number) => void;
}) {
  if (offset === 0 && next === null) return null;
  return (
    <div className="host-actions">
      <button
        className="button"
        disabled={!offset}
        onClick={() => change(Math.max(0, offset - 50))}
      >
        Previous
      </button>
      <button
        className="button"
        disabled={next === null}
        onClick={() => {
          if (next !== null) change(next);
        }}
      >
        Next
      </button>
    </div>
  );
}

export function HostsPage({ admin }: { admin: boolean }) {
  const [offset, setOffset] = useState(0);
  const [form, setForm] = useState(false);
  const [enrollment, setEnrollment] = useState<Enrollment>();
  const load = useCallback(
    (signal: AbortSignal) => hostsApi.list(offset, signal),
    [offset],
  );
  const { data, error, reload } = useResource(load, 10_000);
  return (
    <div className="dashboard-page">
      <header className="page-heading overview-heading">
        <div>
          <h1>Hosts</h1>
          <p className="muted">
            Registered Docker hosts and agent connection status.
          </p>
        </div>
        {admin && !form && !enrollment && (
          <button
            className="button button-primary"
            onClick={() => setForm(true)}
          >
            Add host
          </button>
        )}
      </header>
      {form && (
        <NameForm
          title="Add host"
          close={() => setForm(false)}
          submit={async (name) => {
            const token = await hostsApi.create(name);
            setEnrollment(token);
            setForm(false);
            setOffset(0);
            reload();
          }}
        />
      )}
      {enrollment && (
        <EnrollmentPanel
          enrollment={enrollment}
          dismiss={() => setEnrollment(undefined)}
        />
      )}
      <Result error={error} loading={!data} retry={reload}>
        {data &&
          (data.items.length ? (
            <section className="panel host-table">
              <table>
                <thead>
                  <tr>
                    <th>Display name</th>
                    <th>Hostname</th>
                    <th>Status</th>
                    <th>Platform</th>
                    <th>Agent version</th>
                    <th>Last seen</th>
                  </tr>
                </thead>
                <tbody>
                  {data.items.map((host) => (
                    <tr key={host.id}>
                      <td>
                        <Link className="text-link" to={`/hosts/${host.id}`}>
                          {host.display_name}
                        </Link>
                      </td>
                      <td>{host.hostname ?? 'Unavailable'}</td>
                      <td>
                        <StatusBadge status={host.status} />
                      </td>
                      <td>
                        {[host.os, host.architecture]
                          .filter(Boolean)
                          .join(' / ') || 'Unavailable'}
                      </td>
                      <td>{host.agent_version ?? 'Unavailable'}</td>
                      <td>{formatDate(host.last_seen_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </section>
          ) : (
            <div className="panel">
              <EmptyState
                icon={Server}
                title="No hosts on this page"
                description={
                  admin
                    ? 'Add a host and enroll its agent to see its connection status.'
                    : 'An administrator can add a host and enroll its agent.'
                }
              />
            </div>
          ))}
        {data && (
          <Pager offset={offset} next={data.next_offset} change={setOffset} />
        )}
      </Result>
    </div>
  );
}

function HostMetadata({ host }: { host: Host }) {
  const fields = [
    ['Host ID', host.id],
    ['Hostname', host.hostname],
    ['Operating system', host.os],
    ['Architecture', host.architecture],
    ['Agent version', host.agent_version],
    ['Last reported health', host.agent_health],
    ['Registered', formatDate(host.registered_at)],
    ['Last seen', formatDate(host.last_seen_at)],
  ];
  return (
    <dl className="panel host-metadata">
      {fields.map(([label, value]) => (
        <div key={label}>
          <dt className="muted">{label}</dt>
          <dd>{value ?? 'Unavailable'}</dd>
        </div>
      ))}
    </dl>
  );
}

export function HostDetail({ admin }: { admin: boolean }) {
  const { hostID = '' } = useParams();
  const { refresh } = useAuth();
  const load = useCallback(
    (signal: AbortSignal) => hostsApi.get(hostID, signal),
    [hostID],
  );
  const { data: host, error, reload } = useResource(load, 10_000);
  const [rename, setRename] = useState(false);
  const [action, setAction] = useState<'rotate' | 'revoke'>();
  const [actionError, setActionError] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const [enrollment, setEnrollment] = useState<Enrollment>();

  async function confirm() {
    setBusy(true);
    setActionError(undefined);
    try {
      if (action === 'rotate') setEnrollment(await hostsApi.rotate(hostID));
      else await hostsApi.revoke(hostID);
      setAction(undefined);
      reload();
    } catch (error) {
      setActionError(error);
      if (isUnauthorized(error)) void refresh();
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="dashboard-page">
      <Link className="text-link" to="/hosts">
        All hosts
      </Link>
      <header className="page-heading overview-heading">
        <h1>{host?.display_name ?? 'Host details'}</h1>
        {host && <StatusBadge status={host.status} />}
      </header>
      <Result error={error} loading={!host} retry={reload}>
        {host && <HostMetadata host={host} />}
        {host && <HostTelemetry hostID={hostID} />}
        {admin && host && !action && !rename && !enrollment && (
          <div className="host-actions">
            <button className="button" onClick={() => setRename(true)}>
              Edit display name
            </button>
            <button className="button" onClick={() => setAction('rotate')}>
              Rotate credential
            </button>
            {host.status !== 'revoked' && (
              <button className="button" onClick={() => setAction('revoke')}>
                Revoke access
              </button>
            )}
          </div>
        )}
        {rename && host && (
          <NameForm
            title="Edit display name"
            initial={host.display_name}
            close={() => setRename(false)}
            submit={async (name) => {
              await hostsApi.rename(hostID, name);
              setRename(false);
              reload();
            }}
          />
        )}
        {action && (
          <section className="panel host-form">
            <h2 className="font-semibold">
              {action === 'rotate'
                ? 'Rotate the agent credential?'
                : 'Revoke agent access?'}
            </h2>
            <p>
              The current credential and unused enrollment token will be
              invalidated immediately.{' '}
              {action === 'rotate' &&
                'Enroll the agent again using the new token.'}
            </p>
            {actionError !== undefined && (
              <Notice error>{describeError(actionError)}</Notice>
            )}
            <div className="host-actions">
              <button
                className="button button-primary"
                disabled={busy}
                onClick={() => void confirm()}
              >
                {busy ? 'Saving…' : 'Confirm'}
              </button>
              <button
                className="button"
                disabled={busy}
                onClick={() => {
                  setAction(undefined);
                  setActionError(undefined);
                }}
              >
                Cancel
              </button>
            </div>
          </section>
        )}
      </Result>
      {enrollment && (
        <EnrollmentPanel
          enrollment={enrollment}
          dismiss={() => setEnrollment(undefined)}
        />
      )}
    </div>
  );
}

export function AuditPage() {
  const [offset, setOffset] = useState(0);
  const load = useCallback(
    (signal: AbortSignal) => hostsApi.audit(offset, signal),
    [offset],
  );
  const { data, error, reload } = useResource(load);
  return (
    <div className="dashboard-page">
      <header className="page-heading">
        <h1>Audit logs</h1>
        <p className="muted">
          Host, container, application, and alert activity.
        </p>
      </header>
      <Result error={error} loading={!data} retry={reload}>
        {data &&
          (data.items.length ? (
            <div className="panel host-table">
              <table>
                <thead>
                  <tr>
                    <th>Event</th>
                    <th>Host</th>
                    <th>Resource ID</th>
                    <th>Actor</th>
                    <th>Outcome</th>
                    <th>Request ID</th>
                    <th>Time</th>
                  </tr>
                </thead>
                <tbody>
                  {data.items.map((event) => (
                    <tr key={event.id}>
                      <td>{event.event_type.replaceAll('_', ' ')}</td>
                      <td>
                        {event.host_id ? (
                          <Link
                            className="text-link"
                            to={`/hosts/${event.host_id}`}
                          >
                            {event.host_id}
                          </Link>
                        ) : (
                          '—'
                        )}
                      </td>
                      <td>{event.container_id ?? event.resource_id ?? '—'}</td>
                      <td>{event.actor_user_id ?? 'Agent'}</td>
                      <td>
                        {event.outcome}
                        {event.reason && (
                          <p className="muted">
                            {event.reason.replaceAll('_', ' ')}
                          </p>
                        )}
                      </td>
                      <td>{event.request_id ?? '—'}</td>
                      <td>{formatDate(event.created_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : (
            <div className="panel">
              <EmptyState
                icon={Server}
                title="No audit events"
                description="Host registration and agent lifecycle events will appear here."
              />
            </div>
          ))}
        {data && (
          <Pager offset={offset} next={data.next_offset} change={setOffset} />
        )}
      </Result>
    </div>
  );
}
