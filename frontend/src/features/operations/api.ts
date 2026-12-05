import { api, apiStream } from '../../lib/api';

export const lifecycle = [
  'start',
  'stop',
  'restart',
  'pause',
  'unpause',
] as const;
export type Action = (typeof lifecycle)[number];
export type LogEntry = {
  timestamp: string | null;
  stream: 'stdout' | 'stderr';
  text: string;
};

export function runAction(id: string, host: string, action: Action) {
  return api(
    '/containers/' + encodeURIComponent(id) + '/actions',
    (value) => {
      if (
        !value ||
        typeof value !== 'object' ||
        !('outcome' in value) ||
        value.outcome !== 'succeeded'
      )
        throw new Error('Invalid action response');
    },
    { method: 'POST', body: { host_id: host, action } },
  );
}

function parseEntries(value: unknown): LogEntry[] {
  if (!Array.isArray(value) || value.length > 16)
    throw new Error('Invalid log batch');
  return value.map((entry: LogEntry) => {
    if (
      !entry ||
      (entry.timestamp !== null &&
        (typeof entry.timestamp !== 'string' ||
          !Number.isFinite(Date.parse(entry.timestamp)))) ||
      (entry.stream !== 'stdout' && entry.stream !== 'stderr') ||
      typeof entry.text !== 'string' ||
      entry.text.length > 4096
    )
      throw new Error('Invalid log entry');
    return entry;
  });
}

export async function readLogs(
  id: string,
  query: URLSearchParams,
  signal: AbortSignal,
  onOpen: () => void,
  onEntries: (entries: LogEntry[]) => void,
) {
  const body = await apiStream(
    '/containers/' + encodeURIComponent(id) + '/logs?' + query,
    signal,
  );
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let pending = '';
  try {
    onOpen();
    for (;;) {
      const { value, done } = await reader.read();
      if (done) return 'interrupted';
      pending += decoder.decode(value, { stream: true });
      let end: number;
      while ((end = pending.indexOf('\n\n')) !== -1) {
        if (end > 420_000) throw new Error('Log frame is too large');
        const frame = pending.slice(0, end);
        pending = pending.slice(end + 2);
        const [event, data] = frame.split('\n');
        if (event === 'event: entries' && data?.startsWith('data: '))
          onEntries(parseEntries(JSON.parse(data.slice(6))));
        if (event === 'event: end' && data?.startsWith('data: ')) {
          const result: unknown = JSON.parse(data.slice(6));
          if (typeof result !== 'string')
            throw new Error('Invalid stream result');
          return result;
        }
      }
      if (pending.length > 420_000) throw new Error('Log frame is too large');
    }
  } finally {
    void reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}
