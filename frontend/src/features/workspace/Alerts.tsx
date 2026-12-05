import { useCallback, useState } from 'react';
import { Link, useParams, useSearchParams } from 'react-router-dom';
import { Notice } from '../../components/ui';
import type { Role } from '../auth/api';
import { useResource } from '../hosts/useResource';
import { workspaceApi } from './api';
import type { Alert, Rule, RuleInput } from './api';
import {
  Badge,
  Confirm,
  LoadNotice,
  Pager,
  calendarTime,
  useMutation,
} from './shared';

function resourcePath(item: Alert) {
  return (
    (item.resource_type === 'host' ? '/hosts/' : '/containers/') +
    item.resource_id
  );
}

export function Alerts({ admin }: { admin: boolean }) {
  const [params, setParams] = useSearchParams();
  const state = params.get('state') ?? 'active';
  const severity = params.get('severity') ?? '';
  const offset = Number(params.get('offset') ?? 0);
  const load = useCallback(
    (signal: AbortSignal) =>
      workspaceApi.alerts(
        new URLSearchParams({ state, severity, offset: String(offset) }),
        signal,
      ),
    [state, severity, offset],
  );
  const { data, error, reload } = useResource(load, 15_000);
  return (
    <div className="dashboard-page">
      <header className="page-heading">
        <h1>Alerts</h1>
      </header>
      {admin && (
        <Link className="button" to="/alerts/rules">
          Manage alert rules
        </Link>
      )}
      <div className="panel operation-panel">
        <div className="log-filters">
          <label className="field">
            State
            <select
              value={state}
              onChange={(event) =>
                setParams({ state: event.target.value, severity })
              }
            >
              <option value="active">Active</option>
              <option value="resolved">Resolved</option>
            </select>
          </label>
          <label className="field">
            Severity
            <select
              value={severity}
              onChange={(event) =>
                setParams({ state, severity: event.target.value })
              }
            >
              <option value="">All severities</option>
              <option>info</option>
              <option>warning</option>
              <option>critical</option>
            </select>
          </label>
        </div>
      </div>
      {!data ? (
        <LoadNotice error={error} reload={reload} />
      ) : data.items.length === 0 ? (
        <Notice>No {state} alerts match these filters.</Notice>
      ) : (
        <div className="panel host-table">
          <table>
            <thead>
              <tr>
                <th>Alert</th>
                <th>Resource</th>
                <th>Severity</th>
                <th>State</th>
                <th>Triggered</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((item) => (
                <tr key={item.id}>
                  <td>
                    <Link className="text-link" to={'/alerts/' + item.id}>
                      {item.title}
                    </Link>
                    {item.description && (
                      <p className="muted">{item.description}</p>
                    )}
                  </td>
                  <td>
                    <Link className="text-link" to={resourcePath(item)}>
                      {item.resource_name}
                    </Link>
                  </td>
                  <td>
                    <Badge value={item.severity} />
                  </td>
                  <td>
                    <Badge value={item.state} />
                  </td>
                  <td>{calendarTime(item.triggered_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {data && (
        <Pager
          offset={offset}
          next={data.next_offset}
          change={(next) =>
            setParams({ state, severity, offset: String(next) })
          }
        />
      )}
    </div>
  );
}

export function AlertDetails({ role }: { role: Role }) {
  const { id = '' } = useParams();
  const load = useCallback(
    (signal: AbortSignal) => workspaceApi.alert(id, signal),
    [id],
  );
  const { data: alert, error, reload } = useResource(load, 15_000);
  const mutation = useMutation();
  if (!alert) return <LoadNotice error={error} reload={reload} />;
  return (
    <div className="dashboard-page">
      <Link className="text-link" to="/alerts">
        All alerts
      </Link>
      <header className="page-heading">
        <h1>{alert.title}</h1>
        {alert.description && <p className="muted">{alert.description}</p>}
        <div className="host-actions">
          <Badge value={alert.severity} />
          <Badge value={alert.state} />
        </div>
      </header>
      <div className="panel operation-panel">
        <p>
          Resource{' '}
          <Link className="text-link" to={resourcePath(alert)}>
            {alert.resource_name}
          </Link>
        </p>
        <p>Triggered {calendarTime(alert.triggered_at)}</p>
        {alert.acknowledged_at && (
          <p>
            Acknowledged {calendarTime(alert.acknowledged_at)}{' '}
            {alert.acknowledged_by && (
              <span className="muted">· {alert.acknowledged_by}</span>
            )}
          </p>
        )}
        {alert.resolved_at && <p>Resolved {calendarTime(alert.resolved_at)}</p>}
        <div className="host-actions">
          {role !== 'viewer' && alert.state === 'firing' && (
            <button
              className="button button-primary"
              disabled={mutation.pending}
              onClick={() =>
                void mutation.run(
                  () => workspaceApi.changeAlert(id, 'acknowledge'),
                  reload,
                )
              }
            >
              Acknowledge
            </button>
          )}
          {role === 'admin' && alert.state !== 'resolved' && (
            <Confirm
              label="Resolve alert"
              pending={mutation.pending}
              onConfirm={() =>
                void mutation.run(
                  () => workspaceApi.changeAlert(id, 'resolve'),
                  reload,
                )
              }
            >
              Resolve this incident? A new incident can fire after the condition
              first recovers.
            </Confirm>
          )}
        </div>
        {mutation.error && <Notice error>{mutation.error}</Notice>}
      </div>
      <section className="panel operation-panel">
        <h2 className="font-semibold">State history</h2>
        <ol className="status-list">
          {alert.history.map((transition, index) => (
            <li className="status-row" key={index}>
              <Badge value={transition.state} />
              <span>{transition.reason.replaceAll('_', ' ')}</span>
              <time dateTime={transition.created_at}>
                {calendarTime(transition.created_at)}
              </time>
            </li>
          ))}
        </ol>
      </section>
    </div>
  );
}

const conditions = [
  ['host_offline', 'Host offline', false],
  ['host_cpu', 'Host CPU utilization', true],
  ['host_memory', 'Host memory utilization', true],
  ['host_filesystem', 'Highest host filesystem utilization', true],
  ['container_failed', 'Container exited with a failure', false],
  ['container_unhealthy', 'Container unhealthy', false],
  ['container_restarting', 'Container restarting', false],
  [
    'container_restart_increase',
    'Container restart count increase (5 minutes)',
    true,
  ],
  ['container_cpu', 'Container CPU utilization', true],
  ['container_memory', 'Container memory utilization', true],
] as const;

function ruleValues(rule: Rule): RuleInput {
  return {
    name: rule.name,
    description: rule.description,
    enabled: rule.enabled,
    condition: rule.condition,
    scope_id: rule.scope_id,
    comparison: rule.comparison,
    threshold: rule.threshold,
    hysteresis: rule.hysteresis,
    duration_seconds: rule.duration_seconds,
    cooldown_seconds: rule.cooldown_seconds,
    severity: rule.severity,
  };
}

function RuleEditor({ rule, done }: { rule?: Rule; done: () => void }) {
  const [condition, setCondition] = useState(rule?.condition ?? 'host_offline');
  const metric = conditions.find((item) => item[0] === condition)?.[2] ?? false;
  const max =
    condition === 'container_cpu' || condition === 'container_restart_increase'
      ? 100000
      : 100;
  const mutation = useMutation();
  return (
    <form
      className="panel operation-panel"
      aria-label={rule ? 'Edit alert rule' : 'Create alert rule'}
      onSubmit={(event) => {
        event.preventDefault();
        const fields = new FormData(event.currentTarget);
        void mutation.run(
          () =>
            workspaceApi.saveRule(
              {
                name: String(fields.get('name')),
                description: String(fields.get('description')),
                enabled: fields.has('enabled'),
                condition,
                scope_id: String(fields.get('scope') ?? '').trim() || null,
                severity: String(
                  fields.get('severity'),
                ) as RuleInput['severity'],
                comparison:
                  metric && fields.get('comparison') === 'lt' ? 'lt' : 'gt',
                threshold: metric ? Number(fields.get('threshold')) : 0,
                hysteresis: metric ? Number(fields.get('hysteresis')) : 0,
                duration_seconds: Number(fields.get('duration')),
                cooldown_seconds: Number(fields.get('cooldown')),
              },
              rule?.id,
            ),
          done,
        );
      }}
    >
      <h2 className="font-semibold">
        {rule ? 'Edit alert rule' : 'New alert rule'}
      </h2>
      <div className="log-filters">
        <label className="field">
          Name
          <input
            name="name"
            maxLength={100}
            required
            defaultValue={rule?.name}
          />
        </label>
        <label className="field">
          Condition
          <select
            value={condition}
            onChange={(event) => setCondition(event.target.value)}
          >
            {conditions.map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          Severity
          <select name="severity" defaultValue={rule?.severity ?? 'warning'}>
            <option>info</option>
            <option>warning</option>
            <option>critical</option>
          </select>
        </label>
        <label className="field">
          Evaluation duration (seconds)
          <input
            name="duration"
            type="number"
            min={0}
            max={86400}
            required
            defaultValue={rule?.duration_seconds ?? 30}
          />
        </label>
        <label className="field">
          Cooldown (seconds)
          <input
            name="cooldown"
            type="number"
            min={0}
            max={86400}
            required
            defaultValue={rule?.cooldown_seconds ?? 300}
          />
        </label>
        <label className="field">
          Resource ID (optional)
          <input
            name="scope"
            maxLength={36}
            placeholder="All matching resources"
            defaultValue={rule?.scope_id ?? ''}
          />
        </label>
      </div>
      {metric && (
        <div className="log-filters">
          <label className="field">
            Comparison
            <select name="comparison" defaultValue={rule?.comparison ?? 'gt'}>
              <option value="gt">Above</option>
              <option value="lt">Below</option>
            </select>
          </label>
          <label className="field">
            Threshold{' '}
            {condition === 'container_restart_increase' ? '(restarts)' : '(%)'}
            <input
              type="number"
              step="any"
              name="threshold"
              min={0}
              max={max}
              defaultValue={
                rule?.threshold ??
                (condition === 'container_restart_increase' ? 1 : 80)
              }
              required
            />
          </label>
          <label className="field">
            Recovery margin{' '}
            {condition === 'container_restart_increase'
              ? '(restarts)'
              : '(percentage points)'}
            <input
              type="number"
              step="any"
              name="hysteresis"
              min={0}
              max={max}
              defaultValue={
                rule?.hysteresis ??
                (condition === 'container_restart_increase' ? 0 : 5)
              }
              required
            />
          </label>
        </div>
      )}
      <label className="field">
        Description
        <textarea
          name="description"
          maxLength={1000}
          defaultValue={rule?.description}
        />
      </label>
      <label className="log-toggle">
        <input
          name="enabled"
          type="checkbox"
          defaultChecked={rule?.enabled ?? true}
        />{' '}
        Enabled
      </label>
      {mutation.error && <Notice error>{mutation.error}</Notice>}
      <div>
        <button className="button button-primary" disabled={mutation.pending}>
          {rule ? 'Save rule' : 'Create rule'}
        </button>
      </div>
    </form>
  );
}

export function Rules() {
  const [offset, setOffset] = useState(0);
  const [edit, setEdit] = useState<Rule | 'new'>();
  const load = useCallback(
    (signal: AbortSignal) => workspaceApi.rules(offset, signal),
    [offset],
  );
  const { data, error, reload } = useResource(load, 15_000);
  const mutation = useMutation();
  return (
    <div className="dashboard-page">
      <Link className="text-link" to="/alerts">
        All alerts
      </Link>
      <header className="page-heading">
        <h1>Alert rules</h1>
      </header>
      <div>
        <button
          className="button button-primary"
          onClick={() => setEdit(edit ? undefined : 'new')}
        >
          {edit ? 'Close editor' : 'New rule'}
        </button>
      </div>
      {edit && (
        <RuleEditor
          key={edit === 'new' ? 'new' : edit.id}
          rule={edit === 'new' ? undefined : edit}
          done={() => {
            setEdit(undefined);
            reload();
          }}
        />
      )}
      {mutation.error && <Notice error>{mutation.error}</Notice>}
      {!data ? (
        <LoadNotice error={error} reload={reload} />
      ) : data.items.length === 0 ? (
        <Notice>No alert rules configured.</Notice>
      ) : (
        <div className="panel host-table">
          <table>
            <thead>
              <tr>
                <th>Rule</th>
                <th>Condition</th>
                <th>Severity</th>
                <th>Configuration</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((rule) => (
                <tr key={rule.id}>
                  <td>
                    {rule.name}
                    <p className="muted">
                      {rule.enabled ? 'Enabled' : 'Disabled'}
                    </p>
                  </td>
                  <td>
                    {conditions.find((item) => item[0] === rule.condition)?.[1]}{' '}
                    · {rule.duration_seconds}s
                  </td>
                  <td>
                    <Badge value={rule.severity} />
                  </td>
                  <td>
                    <div className="host-actions">
                      <button className="button" onClick={() => setEdit(rule)}>
                        Edit
                      </button>
                      <button
                        className="button"
                        disabled={mutation.pending}
                        onClick={() =>
                          void mutation.run(
                            () =>
                              workspaceApi.saveRule(
                                { ...ruleValues(rule), enabled: !rule.enabled },
                                rule.id,
                              ),
                            reload,
                          )
                        }
                      >
                        {rule.enabled ? 'Disable' : 'Enable'}
                      </button>
                      <Confirm
                        label="Delete rule"
                        pending={mutation.pending}
                        onConfirm={() =>
                          void mutation.run(
                            () => workspaceApi.deleteRule(rule.id),
                            reload,
                          )
                        }
                      >
                        Delete this rule? Existing incidents will be resolved
                        and their history will remain available.
                      </Confirm>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {data && (
        <Pager offset={offset} next={data.next_offset} change={setOffset} />
      )}
    </div>
  );
}
