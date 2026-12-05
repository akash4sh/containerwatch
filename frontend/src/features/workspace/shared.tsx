import { useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { Notice } from '../../components/ui';
import { describeError, isUnauthorized } from '../../lib/api';
import { useAuth } from '../auth/useAuth';

export function useMutation() {
  const { refresh } = useAuth();
  const busy = useRef(false);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  async function run(action: () => Promise<unknown>, complete: () => void) {
    if (busy.current) return;
    busy.current = true;
    setPending(true);
    setError('');
    try {
      await action();
      complete();
    } catch (failure) {
      if (isUnauthorized(failure)) void refresh();
      setError(describeError(failure));
    } finally {
      busy.current = false;
      setPending(false);
    }
  }
  return { pending, error, run };
}

export function LoadNotice({
  error,
  reload,
}: {
  error: unknown;
  reload: () => void;
}) {
  return error ? (
    <Notice error>
      {describeError(error)}{' '}
      <button className="button" onClick={reload}>
        Retry
      </button>
    </Notice>
  ) : (
    <Notice>Loading…</Notice>
  );
}

export function Pager({
  offset,
  next,
  change,
}: {
  offset: number;
  next: number | null;
  change: (offset: number) => void;
}) {
  if (!offset && next === null) return null;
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

export function Confirm({
  label,
  children,
  pending,
  onConfirm,
}: {
  label: string;
  children: ReactNode;
  pending: boolean;
  onConfirm: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  return (
    <>
      <button
        className="button"
        disabled={pending}
        onClick={() => dialog.current?.showModal()}
      >
        {label}
      </button>
      <dialog className="operation-dialog" ref={dialog} aria-label={label}>
        <p>{children}</p>
        <div className="host-actions">
          <button
            className="button"
            autoFocus
            onClick={() => dialog.current?.close()}
          >
            Cancel
          </button>
          <button
            className="button button-primary"
            onClick={() => {
              dialog.current?.close();
              onConfirm();
            }}
          >
            Confirm
          </button>
        </div>
      </dialog>
    </>
  );
}

export function Badge({ value }: { value: string }) {
  const tone = ['healthy', 'running', 'resolved', 'info'].includes(value)
    ? 'online'
    : ['down', 'unhealthy', 'critical', 'firing'].includes(value)
      ? 'offline'
      : ['degraded', 'warning', 'unavailable', 'acknowledged'].includes(value)
        ? 'starting'
        : 'unknown';
  return (
    <span className={`badge ${tone} capitalize`}>
      {value.replaceAll('_', ' ')}
    </span>
  );
}

export const calendarTime = (time: string | null) =>
  time ? new Date(time).toLocaleString() : '—';
