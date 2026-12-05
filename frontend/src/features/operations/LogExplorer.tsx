import { useEffect, useMemo, useRef, useState } from 'react';
import { Notice } from '../../components/ui';
import { describeError, isUnauthorized } from '../../lib/api';
import { useAuth } from '../auth/useAuth';
import { readLogs } from './api';
import type { LogEntry } from './api';

const statusMessages: Record<string, string> = {
  missing: 'Docker no longer has this container.',
  docker_error:
    'Docker could not return logs. Check the container logging driver and agent connection.',
  agent_unavailable: 'The host or agent disconnected.',
  timeout: 'The log request timed out.',
  limit:
    'The log response reached its size limit. Narrow the time range or request fewer lines.',
  session_ended: 'Your session ended. Sign in to view logs.',
  interrupted: 'The connection ended before log retrieval finished.',
};
const ranges = [
  { label: 'Any time', minutes: 0 },
  { label: 'Last 15 minutes', minutes: 15 },
  { label: 'Last hour', minutes: 60 },
  { label: 'Last 24 hours', minutes: 1440 },
  { label: 'Last 7 days', minutes: 10080 },
];
const entryKey = (entry: LogEntry) =>
  JSON.stringify([entry.timestamp, entry.stream, entry.text]);
const format = (entry: LogEntry) =>
  [entry.timestamp ?? '—', entry.stream, entry.text].join('  ');

function retryDelay(signal: AbortSignal) {
  return new Promise<void>((resolve) => {
    const finish = () => {
      window.clearTimeout(timer);
      signal.removeEventListener('abort', finish);
      resolve();
    };
    const timer = window.setTimeout(finish, 1500);
    signal.addEventListener('abort', finish, { once: true });
  });
}

export function LogExplorer({ id, host }: { id: string; host: string }) {
  const { refresh } = useAuth();
  const viewport = useRef<HTMLDivElement>(null);
  const cursor = useRef<{
    timestamp: string;
    keys: Map<string, number>;
  } | null>(null);
  const [entries, setEntries] = useState<LogEntry[]>([]);
  const [tail, setTail] = useState(0);
  const [range, setRange] = useState(0);
  const [follow, setFollow] = useState(false);
  const [paused, setPaused] = useState(false);
  const [autoScroll, setAutoScroll] = useState(true);
  const [revision, setRevision] = useState(0);
  const [filter, setFilter] = useState('');
  const [stream, setStream] = useState('');
  const [status, setStatus] = useState('Ready');
  const [error, setError] = useState('');
  const [copyStatus, setCopyStatus] = useState('');
  const visible = useMemo(() => {
    const search = filter.toLowerCase();
    return entries.filter(
      (entry) =>
        (!stream || entry.stream === stream) &&
        (!search || entry.text.toLowerCase().includes(search)),
    );
  }, [entries, filter, stream]);

  function reset() {
    cursor.current = null;
    setEntries([]);
    setError('');
    setCopyStatus('');
    setStatus('Connecting');
    setRevision((value) => value + 1);
  }

  useEffect(() => {
    if (paused) return;
    const controller = new AbortController();
    const signal = controller.signal;
    async function connect() {
      let retries = 0;
      while (!signal.aborted) {
        const query = new URLSearchParams({
          host_id: host,
          follow: String(follow),
        });
        if (tail) query.set('tail', String(tail));
        if (follow && cursor.current)
          query.set('since', cursor.current.timestamp);
        else if (range)
          query.set(
            'since',
            new Date(Date.now() - range * 60_000).toISOString(),
          );
        const replay =
          follow && cursor.current ? new Map(cursor.current.keys) : undefined;
        let result: string;
        try {
          setStatus('Connecting');
          result = await readLogs(
            id,
            query,
            signal,
            () => {
              if (!signal.aborted) setStatus(follow ? 'Live' : 'Loading');
            },
            (batch) => {
              if (signal.aborted) return;
              const fresh = batch.filter((entry) => {
                if (!entry.timestamp) return true;
                const key = entryKey(entry);
                const count = replay?.get(key) ?? 0;
                if (count > 0) {
                  replay?.set(key, count - 1);
                  return false;
                }
                if (cursor.current?.timestamp !== entry.timestamp)
                  cursor.current = {
                    timestamp: entry.timestamp,
                    keys: new Map(),
                  };
                const keys = cursor.current.keys;
                if (keys.size < 2000) keys.set(key, (keys.get(key) ?? 0) + 1);
                return true;
              });
              setEntries((previous) => {
                const combined = previous.concat(fresh).slice(-2000);
                let size = 0;
                let start = combined.length;
                while (
                  start > 0 &&
                  (size += (combined[start - 1]?.text.length ?? 0) + 64) <=
                    512 * 1024
                )
                  start--;
                return combined.slice(start);
              });
            },
          );
        } catch (failure) {
          if (signal.aborted) return;
          if (isUnauthorized(failure)) {
            void refresh();
            return;
          }
          if (follow && retries++ < 3) {
            setStatus('Reconnecting');
            await retryDelay(signal);
            continue;
          }
          setError(describeError(failure));
          setStatus('Unavailable');
          return;
        }
        if (signal.aborted) return;
        if (result === 'session_ended') void refresh();
        if (
          follow &&
          (result === 'window_ended' ||
            (result === 'interrupted' && retries++ < 3))
        ) {
          if (result === 'window_ended') retries = 0;
          setStatus('Reconnecting');
          await retryDelay(signal);
          continue;
        }
        if (result !== 'ok')
          setError(
            statusMessages[result] ?? 'The log stream ended unexpectedly.',
          );
        setStatus(result === 'ok' ? 'Complete' : 'Disconnected');
        return;
      }
    }
    void connect();
    return () => controller.abort();
  }, [follow, host, id, paused, range, refresh, revision, tail]);

  useEffect(() => {
    if (autoScroll && viewport.current)
      viewport.current.scrollTop = viewport.current.scrollHeight;
  }, [autoScroll, visible]);

  async function copy() {
    const selection = window.getSelection();
    const selected =
      selection?.anchorNode &&
      viewport.current?.contains(selection.anchorNode) &&
      selection.focusNode &&
      viewport.current.contains(selection.focusNode)
        ? selection.toString()
        : '';
    try {
      await navigator.clipboard.writeText(
        selected || visible.map(format).join('\n'),
      );
      setCopyStatus('Logs copied.');
    } catch {
      setCopyStatus('Clipboard unavailable. Use Download excerpt.');
    }
  }

  function download() {
    const blob = new Blob([visible.map(format).join('\n')], {
      type: 'text/plain;charset=utf-8',
    });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download = 'container-logs.txt';
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  return (
    <section className="panel operation-panel">
      <div className="host-actions">
        <h2 className="font-semibold">Container logs</h2>
        <span className="muted" role="status">
          {paused ? 'Paused' : status}
        </span>
      </div>
      <div className="log-filters">
        <label className="field">
          Time range
          <select
            value={range}
            onChange={(event) => {
              setRange(Number(event.target.value));
              reset();
            }}
          >
            {ranges.map((item) => (
              <option key={item.minutes} value={item.minutes}>
                {item.label}
              </option>
            ))}
          </select>
        </label>
        <label className="field">
          Recent lines
          <select
            value={tail}
            onChange={(event) => {
              setTail(Number(event.target.value));
              reset();
            }}
          >
            <option value={0}>Default</option>
            {[25, 50, 100, 200, 500, 1000].map((size) => (
              <option key={size}>{size}</option>
            ))}
          </select>
        </label>
        <label className="field">
          Stream
          <select
            value={stream}
            onChange={(event) => setStream(event.target.value)}
          >
            <option value="">All output</option>
            <option>stdout</option>
            <option>stderr</option>
          </select>
        </label>
        <label className="field">
          Filter visible logs
          <input
            value={filter}
            maxLength={256}
            type="search"
            onChange={(event) => setFilter(event.target.value)}
          />
        </label>
      </div>
      <div className="host-actions">
        <label className="log-toggle">
          <input
            type="checkbox"
            checked={follow}
            onChange={(event) => {
              setFollow(event.target.checked);
              setPaused(false);
              reset();
            }}
          />{' '}
          Live stream
        </label>
        <label className="log-toggle">
          <input
            type="checkbox"
            checked={autoScroll}
            onChange={(event) => setAutoScroll(event.target.checked)}
          />{' '}
          Auto-scroll
        </label>
        <button
          className="button"
          disabled={!follow}
          onClick={() => setPaused(!paused)}
        >
          {paused ? 'Resume' : 'Pause'}
        </button>
        <button
          className="button"
          onClick={() => {
            setPaused(false);
            reset();
          }}
        >
          Refresh logs
        </button>
        <button
          className="button"
          disabled={!visible.length}
          onClick={() => {
            void copy();
          }}
        >
          Copy logs
        </button>
        <button
          className="button"
          disabled={!visible.length}
          onClick={download}
        >
          Download excerpt
        </button>
      </div>
      {copyStatus && <p role="status">{copyStatus}</p>}
      {error && <Notice error>{error}</Notice>}
      <div
        className="log-viewport"
        ref={viewport}
        aria-label="Container log output"
        tabIndex={0}
      >
        {visible.map((entry, index) => (
          <div className="log-line" key={index}>
            <time dateTime={entry.timestamp ?? undefined}>
              {entry.timestamp ?? '—'}
            </time>
            <span className={entry.stream}>{entry.stream}</span>
            <span>{entry.text}</span>
          </div>
        ))}
        {!visible.length && !error && (
          <p className="muted">
            {entries.length
              ? 'No lines match the current filters.'
              : status === 'Connecting' || status === 'Loading'
                ? 'Loading logs…'
                : 'No log entries yet.'}
          </p>
        )}
      </div>
      <p className="muted">
        Logs can contain sensitive data. Share excerpts with care.
      </p>
    </section>
  );
}
