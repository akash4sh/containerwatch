import {
  Activity,
  Bell,
  Boxes,
  CirclePause,
  CirclePlay,
  Clock3,
  Radio,
  Server,
  ShieldAlert,
} from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { Link, useSearchParams } from 'react-router-dom';
import { Notice } from '../../components/ui';
import { api, describeError } from '../../lib/api';
import type { Role } from '../auth/api';
import { useResource } from '../hosts/useResource';
import { useCallback } from 'react';

type Resources = {
  id: string;
  name: string;
  status: string;
  cpu_percent: number | null;
  memory_percent: number | null;
};

type Snapshot = {
  active_alerts: number | null;
  total_hosts: number;
  online_hosts: number;
  offline_hosts: number;
  other_hosts: number;
  inventory_hosts: number;
  stale_inventories: number;
  partial_inventories: number;
  total_containers: number | null;
  running_containers: number | null;
  stopped_containers: number | null;
  unhealthy_containers: number | null;
  other_containers: number | null;
  cpu_percent: number | null;
  memory_percent: number | null;
  cpu_hosts: number;
  memory_hosts: number;
  collected_at: string | null;
  host_resources: Resources[];
  activity:
    | {
        id: string;
        host_id: string | null;
        event_type: string;
        created_at: string;
      }[]
    | null;
};

function decode(value: unknown): Snapshot {
  if (
    !value ||
    typeof value !== 'object' ||
    !('total_hosts' in value) ||
    typeof value.total_hosts !== 'number' ||
    !('host_resources' in value) ||
    !Array.isArray(value.host_resources)
  )
    throw new Error('Invalid infrastructure overview');
  return value as Snapshot;
}

function count(value: number | null | undefined) {
  return value == null ? 'Unavailable' : value.toLocaleString();
}

function percent(value: number | null | undefined) {
  return value == null
    ? 'Unavailable'
    : value.toLocaleString(undefined, { maximumFractionDigits: 1 }) + '%';
}

const cards: [
  label: string,
  metric: keyof Snapshot,
  icon: LucideIcon,
  tone?: string,
][] = [
  ['Total Hosts', 'total_hosts', Server],
  ['Online Hosts', 'online_hosts', Radio, 'online'],
  ['Offline Hosts', 'offline_hosts', Server, 'offline'],
  ['Total Containers', 'total_containers', Boxes],
  ['Running Containers', 'running_containers', CirclePlay, 'running'],
  ['Stopped Containers', 'stopped_containers', CirclePause, 'stopped'],
  ['Unhealthy Containers', 'unhealthy_containers', ShieldAlert, 'unhealthy'],
  ['Active Alerts', 'active_alerts', Bell],
];

function Distribution({
  title,
  rows,
  href,
}: {
  title: string;
  rows: [string, number | null | undefined, string][];
  href: string;
}) {
  return (
    <section className="panel status-panel">
      <header className="panel-heading">
        <h2 className="font-semibold">{title}</h2>
        <Link className="text-link" to={href}>
          View details
        </Link>
      </header>
      <dl className="status-list">
        {rows.map(([label, value, tone]) => (
          <div className="status-row" key={label}>
            <dt>
              <span className={`status-dot ${tone}`} aria-hidden="true" />
              {label}
            </dt>
            <dd>{count(value)}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

function Gauge({
  label,
  value,
  hosts,
}: {
  label: string;
  value: number | null;
  hosts: number;
}) {
  return (
    <div className="panel host-form">
      <h3>{label}</h3>
      <strong className="text-xl">{percent(value)}</strong>
      {value !== null && (
        <meter
          className="w-full accent-violet-400"
          min={0}
          max={100}
          value={value}
          aria-label={label}
        />
      )}
      <p className="muted">
        {hosts} {hosts === 1 ? 'reporting host' : 'reporting hosts'}
      </p>
    </div>
  );
}

export function Overview({ role }: { role: Role }) {
  const [params, setParams] = useSearchParams();
  const host = params.get('host_id');
  const load = useCallback(
    (signal: AbortSignal) =>
      api(
        '/overview' + (host ? '?host_id=' + encodeURIComponent(host) : ''),
        decode,
        { signal },
      ),
    [host],
  );
  const { data: summary, error, reload } = useResource(load, 15_000);

  return (
    <div className="dashboard-page overview">
      <header className="page-heading overview-heading">
        <div>
          <h1>Overview</h1>
          <p className="muted">
            Infrastructure availability and current resource utilization.
          </p>
        </div>
        {host && (
          <button className="button" onClick={() => setParams({})}>
            Show all hosts
          </button>
        )}
      </header>
      {error !== undefined && (
        <Notice error>
          {describeError(error)}{' '}
          <button className="text-link" onClick={reload}>
            Retry overview
          </button>
        </Notice>
      )}
      {!summary && error === undefined && <Notice>Loading overview…</Notice>}
      {summary?.total_hosts === 0 && (
        <Notice>
          No hosts registered.{' '}
          <Link className="text-link" to="/hosts">
            View hosts
          </Link>
        </Notice>
      )}
      {summary && summary.inventory_hosts < summary.total_hosts && (
        <Notice>
          Docker inventory reported by {summary.inventory_hosts} of{' '}
          {summary.total_hosts} hosts.
        </Notice>
      )}
      {summary &&
        (summary.stale_inventories > 0 || summary.partial_inventories > 0) && (
          <Notice>
            Container totals include last known inventory.{' '}
            {summary.stale_inventories} stale and {summary.partial_inventories}{' '}
            partial inventories.
          </Notice>
        )}
      <dl className="metrics" aria-label="Infrastructure totals">
        {cards.map(([label, key, Icon, tone]) => {
          const value = summary?.[key];
          return (
            <div className="panel metric" key={label}>
              <dt>
                <span className={`metric-icon ${tone ?? ''}`}>
                  <Icon size={18} aria-hidden="true" />
                </span>
                {label}
              </dt>
              <dd className={value == null ? '!text-sm' : undefined}>
                {count(typeof value === 'number' ? value : null)}
              </dd>
            </div>
          );
        })}
      </dl>

      <section className="dashboard-page" aria-label="Resource utilization">
        <header className="page-heading">
          <h2 className="text-xl font-semibold">
            <Activity
              className="inline heading-icon"
              size={18}
              aria-hidden="true"
            />{' '}
            Resource utilization
          </h2>
          <p className="muted">
            {summary?.collected_at
              ? 'Latest fresh sample ' +
                new Date(summary.collected_at).toLocaleString()
              : 'Fresh resource samples unavailable'}
          </p>
        </header>
        <div className="overview-grid">
          <Gauge
            label="Core-weighted host CPU"
            value={summary?.cpu_percent ?? null}
            hosts={summary?.cpu_hosts ?? 0}
          />
          <Gauge
            label="Capacity-weighted host memory"
            value={summary?.memory_percent ?? null}
            hosts={summary?.memory_hosts ?? 0}
          />
        </div>
        {summary && summary.host_resources.length > 0 && (
          <div className="panel host-table">
            <table>
              <thead>
                <tr>
                  <th>Host</th>
                  <th>Status</th>
                  <th>CPU</th>
                  <th>Memory</th>
                  {!host && <th>Filter</th>}
                </tr>
              </thead>
              <tbody>
                {summary.host_resources.map((item) => (
                  <tr key={item.id}>
                    <td>
                      <Link className="text-link" to={'/hosts/' + item.id}>
                        {item.name}
                      </Link>
                    </td>
                    <td>{item.status}</td>
                    <td>{percent(item.cpu_percent)}</td>
                    <td>{percent(item.memory_percent)}</td>
                    {!host && (
                      <td>
                        <button
                          className="text-link"
                          aria-label={'Filter overview to ' + item.name}
                          onClick={() => setParams({ host_id: item.id })}
                        >
                          Filter
                        </button>
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
            {summary.total_hosts > 10 && (
              <p className="muted px-4 py-3">
                Showing the first 10 hosts.{' '}
                <Link className="text-link" to="/hosts">
                  View all hosts
                </Link>
              </p>
            )}
          </div>
        )}
      </section>

      <div className="overview-grid">
        <Distribution
          title="Host availability"
          href="/hosts"
          rows={[
            ['Online', summary?.online_hosts, 'online'],
            ['Offline', summary?.offline_hosts, 'offline'],
            ['Pending or inactive', summary?.other_hosts, 'pending'],
          ]}
        />
        <Distribution
          title="Container status"
          href={
            host
              ? '/containers?host_id=' + encodeURIComponent(host)
              : '/containers'
          }
          rows={[
            ['Running', summary?.running_containers, 'running'],
            ['Stopped', summary?.stopped_containers, 'stopped'],
            ['Other states', summary?.other_containers, 'pending'],
            [
              'Unhealthy (all states)',
              summary?.unhealthy_containers,
              'unhealthy',
            ],
          ]}
        />
      </div>

      {role === 'admin' && (
        <section className="panel status-panel">
          <header className="panel-heading">
            <h2 className="font-semibold">
              <Clock3
                className="inline heading-icon"
                size={17}
                aria-hidden="true"
              />{' '}
              Recent audit activity
            </h2>
            <Link className="text-link" to="/activity">
              Audit logs
            </Link>
          </header>
          {summary?.activity?.length ? (
            <ul className="status-list">
              {summary.activity.map((event) => (
                <li className="status-row" key={event.id}>
                  {event.host_id ? (
                    <Link className="text-link" to={'/hosts/' + event.host_id}>
                      {event.event_type.replaceAll('_', ' ')}
                    </Link>
                  ) : (
                    <span>{event.event_type.replaceAll('_', ' ')}</span>
                  )}
                  <time dateTime={event.created_at}>
                    {new Date(event.created_at).toLocaleString()}
                  </time>
                </li>
              ))}
            </ul>
          ) : (
            <p className="muted px-4 py-3">
              {summary
                ? 'No audit activity yet.'
                : 'Audit activity unavailable.'}
            </p>
          )}
        </section>
      )}
    </div>
  );
}
