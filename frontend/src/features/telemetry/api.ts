import { api } from '../../lib/api';

type Stats = {
  cpu_percent: number | null;
  memory_bytes: number | null;
  memory_limit_bytes: number | null;
  network_rx_bytes: number | null;
  network_tx_bytes: number | null;
  block_read_bytes: number | null;
  block_write_bytes: number | null;
  network_rx_bytes_per_second: number | null;
  network_tx_bytes_per_second: number | null;
  block_read_bytes_per_second: number | null;
  block_write_bytes_per_second: number | null;
};

export type Container = {
  id: string;
  host_id: string;
  host_name: string;
  docker_id: string;
  name: string;
  image: string;
  image_id?: string;
  image_digest?: string;
  state: string;
  health: string;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
  exit_code: number | null;
  restart_count: number | null;
  ports:
    { private: number; public: number; protocol: string; ip: string }[] | null;
  mounts:
    | {
        type: string;
        destination: string;
        volume_name?: string;
        writable: boolean;
      }[]
    | null;
  labels: Record<string, string> | null;
  configured_memory_bytes: number | null;
  configured_cpu_cores: number | null;
  stats: Stats | null;
  collected_at: string;
  stale: boolean;
  actions_enabled?: boolean;
};

export type HostSample = {
  metrics: {
    cpu_percent: number | null;
    cpu_cores: number;
    memory_total_bytes: number | null;
    memory_available_bytes: number | null;
    uptime_seconds: number | null;
    load: number[] | null;
    kernel: string;
    filesystems:
      | {
          mount: string;
          used_bytes: number;
          total_bytes: number;
          available_bytes: number;
        }[]
      | null;
  };
  docker: string;
  docker_version: string;
  collected_at: string;
  inventory_at: string | null;
  complete: boolean;
  stale: boolean;
};

function record(value: unknown): Record<string, unknown> {
  if (typeof value !== 'object' || value === null)
    throw new Error('Invalid response');
  return value as Record<string, unknown>;
}

function container(value: unknown): Container {
  const row = record(value);
  for (const key of [
    'id',
    'host_id',
    'host_name',
    'docker_id',
    'name',
    'image',
    'state',
    'health',
    'collected_at',
  ]) {
    if (typeof row[key] !== 'string') throw new Error('Invalid container');
  }
  if (typeof row.stale !== 'boolean')
    throw new Error('Invalid container freshness');
  return row as Container;
}

export const telemetryApi = {
  host: (id: string, signal: AbortSignal) =>
    api(
      '/hosts/' + encodeURIComponent(id) + '/telemetry',
      (value) => {
        const sample = record(value).sample;
        if (sample === null) return { sample: null };
        const item = record(sample);
        record(item.metrics);
        if (
          typeof item.collected_at !== 'string' ||
          typeof item.stale !== 'boolean'
        )
          throw new Error('Invalid telemetry sample');
        return { sample: item as HostSample };
      },
      { signal },
    ),
  list: (query: URLSearchParams, signal: AbortSignal) =>
    api(
      '/containers?' + query.toString(),
      (value) => {
        const page = record(value);
        if (
          !Array.isArray(page.items) ||
          (page.next_offset !== null && typeof page.next_offset !== 'number')
        )
          throw new Error('Invalid page');
        return {
          items: page.items.map(container),
          next_offset: page.next_offset,
        };
      },
      { signal },
    ),
  container: (id: string, signal: AbortSignal) =>
    api('/containers/' + encodeURIComponent(id), container, { signal }),
};
