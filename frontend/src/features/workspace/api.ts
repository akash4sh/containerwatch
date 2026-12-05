import { api } from '../../lib/api';

export type ApplicationInput = {
  name: string;
  description: string;
  environment: string;
};
export type Member = {
  id: string;
  container_id: string | null;
  host_id: string;
  host_name: string;
  host_online: boolean;
  name: string;
  service: string | null;
  state: string;
  health: string;
};
export type Application = ApplicationInput & {
  id: string;
  source: 'compose' | 'manual';
  status: string;
  total: number;
  running: number;
  stopped: number;
  unhealthy: number;
  unavailable: number;
  cpu_percent: number | null;
  memory_bytes: number | null;
  network_rx_bytes_per_second: number | null;
  network_tx_bytes_per_second: number | null;
  members?: Member[];
};

export type RuleInput = {
  name: string;
  description: string;
  condition: string;
  enabled: boolean;
  scope_id: string | null;
  comparison: 'gt' | 'lt';
  threshold: number;
  hysteresis: number;
  duration_seconds: number;
  cooldown_seconds: number;
  severity: 'info' | 'warning' | 'critical';
};
export type Rule = RuleInput & { id: string };
export type Alert = {
  id: string;
  title: string;
  description: string;
  host_id: string;
  resource_id: string;
  resource_type: 'host' | 'container';
  resource_name: string;
  severity: string;
  state: 'firing' | 'acknowledged' | 'resolved';
  triggered_at: string;
  resolved_at: string | null;
  acknowledged_at: string | null;
  acknowledged_by: string | null;
};
export type AlertDetail = Alert & {
  history: {
    state: string;
    reason: string;
    actor_user_id: string | null;
    created_at: string;
  }[];
};

function object<T>(value: unknown): T {
  if (
    !value ||
    typeof value !== 'object' ||
    !('id' in value) ||
    typeof value.id !== 'string'
  )
    throw new Error('Invalid resource');
  return value as T;
}

function page<T>(value: unknown) {
  if (
    !value ||
    typeof value !== 'object' ||
    !('items' in value) ||
    !Array.isArray(value.items) ||
    !('next_offset' in value) ||
    (value.next_offset !== null && typeof value.next_offset !== 'number')
  )
    throw new Error('Invalid page');
  return { items: value.items.map(object<T>), next_offset: value.next_offset };
}

const withID = (path: string, id: string) =>
  path + '/' + encodeURIComponent(id);
const changes = (path: string, id: string | undefined, body: unknown) =>
  api(id ? withID(path, id) : path, object<{ id: string }>, {
    method: id ? 'PATCH' : 'POST',
    body,
  });

const applications = '/applications';
const rules = '/alert-rules';
const alerts = '/alerts';

export const workspaceApi = {
  applications: (query: URLSearchParams, signal: AbortSignal) =>
    api(applications + '?' + query, page<Application>, { signal }),
  application: (id: string, signal: AbortSignal) =>
    api(withID(applications, id), object<Application>, { signal }),
  saveApplication: (body: ApplicationInput, id?: string) =>
    changes(applications, id, body),
  deleteApplication: (id: string) =>
    api(withID(applications, id), () => {}, { method: 'DELETE' }),
  addMember: (id: string, container: string, host: string) =>
    api(withID(applications, id) + '/members', () => {}, {
      method: 'POST',
      body: { container_id: container, host_id: host },
    }),
  removeMember: (id: string, member: string) =>
    api(
      withID(applications, id) + '/members/' + encodeURIComponent(member),
      () => {},
      { method: 'DELETE' },
    ),
  rules: (offset: number, signal: AbortSignal) =>
    api(rules + '?offset=' + offset, page<Rule>, { signal }),
  saveRule: (body: RuleInput, id?: string) => changes(rules, id, body),
  deleteRule: (id: string) =>
    api(withID(rules, id), () => {}, { method: 'DELETE' }),
  alerts: (query: URLSearchParams, signal: AbortSignal) =>
    api(alerts + '?' + query, page<Alert>, { signal }),
  alert: (id: string, signal: AbortSignal) =>
    api(withID(alerts, id), object<AlertDetail>, { signal }),
  changeAlert: (id: string, action: 'acknowledge' | 'resolve') =>
    api(withID(alerts, id) + '/' + action, () => {}, { method: 'POST' }),
};
