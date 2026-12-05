import { api } from '../../lib/api';

export type HostStatus =
  'pending' | 'online' | 'offline' | 'revoked' | 'expired';
export type Host = {
  id: string;
  display_name: string;
  hostname: string | null;
  os: string | null;
  architecture: string | null;
  agent_version: string | null;
  agent_health: string | null;
  registered_at: string;
  last_seen_at: string | null;
  status: HostStatus;
};
export type Enrollment = { host_id: string; token: string; expires_at: string };
export type AuditEvent = {
  id: string;
  host_id: string | null;
  resource_id?: string;
  actor_user_id: string | null;
  event_type: string;
  container_id?: string;
  request_id?: string;
  reason?: string;
  outcome: string;
  created_at: string;
};
type Page<T> = { items: T[]; next_offset: number | null };

function record(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== 'object') throw new Error('Expected record');
  return value as Record<string, unknown>;
}

function host(value: unknown): Host {
  const item = record(value);
  for (const key of ['id', 'display_name', 'registered_at', 'status']) {
    if (typeof item[key] !== 'string') throw new Error('Invalid host');
  }
  for (const key of [
    'hostname',
    'os',
    'architecture',
    'agent_version',
    'agent_health',
    'last_seen_at',
  ]) {
    if (item[key] !== null && typeof item[key] !== 'string')
      throw new Error('Invalid host metadata');
  }
  if (
    !['pending', 'online', 'offline', 'revoked', 'expired'].includes(
      String(item.status),
    )
  )
    throw new Error('Invalid host status');
  return item as Host;
}

function enrollment(value: unknown): Enrollment {
  const item = record(value);
  if (
    typeof item.host_id !== 'string' ||
    typeof item.token !== 'string' ||
    typeof item.expires_at !== 'string'
  ) {
    throw new Error('Invalid enrollment response');
  }
  return {
    host_id: item.host_id,
    token: item.token,
    expires_at: item.expires_at,
  };
}

function auditEvent(value: unknown): AuditEvent {
  const item = record(value);
  for (const key of ['id', 'event_type', 'outcome', 'created_at']) {
    if (typeof item[key] !== 'string') throw new Error('Invalid audit event');
  }
  if (item.host_id !== null && typeof item.host_id !== 'string')
    throw new Error('Invalid audit host');
  if (item.actor_user_id !== null && typeof item.actor_user_id !== 'string')
    throw new Error('Invalid audit actor');
  for (const key of ['container_id', 'request_id', 'reason', 'resource_id']) {
    if (item[key] !== undefined && typeof item[key] !== 'string')
      throw new Error('Invalid audit detail');
  }
  return item as AuditEvent;
}

function page<T>(value: unknown, decode: (item: unknown) => T): Page<T> {
  const body = record(value);
  if (
    !Array.isArray(body.items) ||
    (body.next_offset !== null && typeof body.next_offset !== 'number')
  ) {
    throw new Error('Invalid page');
  }
  return { items: body.items.map(decode), next_offset: body.next_offset };
}

function empty(value: unknown) {
  if (value !== undefined) throw new Error('Expected an empty response');
}

const hostPath = (id: string) => '/hosts/' + encodeURIComponent(id);
export const hostsApi = {
  list: (offset: number, signal: AbortSignal) =>
    api('/hosts?offset=' + offset, (value) => page(value, host), { signal }),
  get: (id: string, signal: AbortSignal) => api(hostPath(id), host, { signal }),
  create: (name: string) =>
    api('/hosts/enrollment', enrollment, {
      method: 'POST',
      body: { display_name: name },
    }),
  rename: (id: string, name: string) =>
    api(hostPath(id), empty, { method: 'PATCH', body: { display_name: name } }),
  rotate: (id: string) =>
    api(hostPath(id) + '/rotate-credential', enrollment, { method: 'POST' }),
  revoke: (id: string) =>
    api(hostPath(id) + '/revoke-agent', empty, { method: 'POST' }),
  audit: (offset: number, signal: AbortSignal) =>
    api('/audit-events?offset=' + offset, (value) => page(value, auditEvent), {
      signal,
    }),
};
