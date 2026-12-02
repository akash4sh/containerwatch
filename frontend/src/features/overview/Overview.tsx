import {
  Activity,
  Bell,
  Box,
  Boxes,
  CircleCheck,
  CircleMinus,
  CirclePause,
  CirclePlay,
  Clock3,
  HeartPulse,
  Radio,
  Server,
} from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { Link } from 'react-router-dom';
import { EmptyState } from '../../components/ui';
import type { Role } from '../auth/api';

type StatusTone = 'online' | 'offline' | 'running' | 'stopped' | 'unhealthy';
type Metric = { label: string; icon: LucideIcon; tone?: StatusTone };
type Status = { label: string; tone: StatusTone; value?: number };

const metrics: readonly Metric[] = [
  { label: 'Total Hosts', icon: Server },
  { label: 'Online Hosts', icon: Radio, tone: 'online' },
  { label: 'Total Containers', icon: Boxes },
  { label: 'Running Containers', icon: CirclePlay, tone: 'running' },
  { label: 'Stopped Containers', icon: CirclePause, tone: 'stopped' },
  { label: 'Active Alerts', icon: Bell, tone: 'unhealthy' },
];

const hostStatuses: readonly Status[] = [
  { label: 'Online', tone: 'online' },
  { label: 'Offline', tone: 'offline' },
];
const containerStatuses: readonly Status[] = [
  { label: 'Running', tone: 'running' },
  { label: 'Stopped', tone: 'stopped' },
  { label: 'Unhealthy', tone: 'unhealthy' },
];

function MetricCard({
  label,
  icon: Icon,
  tone,
  value,
}: Metric & { value?: number }) {
  return (
    <div className="panel metric">
      <dt>
        <span className={`metric-icon ${tone ?? ''}`}>
          <Icon size={18} strokeWidth={1.8} aria-hidden="true" />
        </span>
        {label}
      </dt>
      <dd>
        {value === undefined ? (
          <>
            <span aria-hidden="true">—</span>
            <span className="sr-only">Unavailable</span>
          </>
        ) : (
          value.toLocaleString()
        )}
      </dd>
    </div>
  );
}

function StatusSummary({
  title,
  icon: Icon,
  statuses,
  path,
}: {
  title: string;
  icon: LucideIcon;
  statuses: readonly Status[];
  path: string;
}) {
  return (
    <section className="panel status-panel">
      <header className="panel-heading">
        <div className="panel-label">
          <Icon size={17} className="heading-icon" aria-hidden="true" />
          <h2>{title}</h2>
        </div>
        <Link className="text-link" to={path}>
          View {path.slice(1)}
        </Link>
      </header>
      <dl className="status-list">
        {statuses.map(({ label, tone, value }) => (
          <div className="status-row" key={tone}>
            <dt>
              <span className={`status-dot ${tone}`} aria-hidden="true" />
              {label}
            </dt>
            <dd>
              {value === undefined ? (
                <>
                  <span aria-hidden="true">—</span>
                  <span className="sr-only">Unavailable</span>
                </>
              ) : (
                value.toLocaleString()
              )}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  );
}

export function Overview({ role }: { role: Role }) {
  return (
    <div className="dashboard-page overview">
      <div className="page-heading overview-heading">
        <div>
          <h1>Overview</h1>
          <p className="muted">
            Infrastructure health and recent activity at a glance.
          </p>
        </div>
        <span className="badge">
          <CircleMinus size={14} aria-hidden="true" /> Overview totals
          unavailable
        </span>
      </div>

      <dl className="metrics" aria-label="Infrastructure metrics">
        {metrics.map((metric) => (
          <MetricCard key={metric.label} {...metric} />
        ))}
      </dl>

      <div className="overview-grid overview-primary">
        <section className="panel primary-panel">
          <header className="panel-heading">
            <div className="panel-label">
              <Activity size={18} className="heading-icon" aria-hidden="true" />
              <h2>Infrastructure overview</h2>
            </div>
          </header>
          <div className="infrastructure-state">
            <EmptyState
              icon={Server}
              title="View current infrastructure"
              description="Open a host to see current resources and Docker inventory as the agent reports them."
              action={
                <Link className="button" to="/hosts">
                  View hosts
                </Link>
              }
            />
          </div>
        </section>
        <section className="panel primary-panel">
          <header className="panel-heading">
            <div className="panel-label">
              <Clock3 size={17} className="heading-icon" aria-hidden="true" />
              <h2>Recent activity</h2>
            </div>
            {role === 'admin' && (
              <Link className="text-link" to="/activity">
                Audit logs
              </Link>
            )}
          </header>
          <EmptyState
            icon={HeartPulse}
            title="Activity unavailable"
            description="Infrastructure events will appear here when event collection is available."
          />
        </section>
      </div>

      <div className="overview-grid">
        <StatusSummary
          title="Host status"
          icon={CircleCheck}
          statuses={hostStatuses}
          path="/hosts"
        />
        <StatusSummary
          title="Container status"
          icon={Box}
          statuses={containerStatuses}
          path="/containers"
        />
      </div>
    </div>
  );
}
