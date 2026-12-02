import { useEffect, useState } from 'react';
import { isUnauthorized } from '../../lib/api';
import { useAuth } from '../auth/useAuth';

export function useResource<T>(
  load: (signal: AbortSignal) => Promise<T>,
  interval?: number,
) {
  const { refresh } = useAuth();
  const [result, setResult] = useState<{
    load: typeof load;
    data?: T;
    error?: unknown;
  }>();
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    let pending = false;
    async function fetchData() {
      if (pending) return;
      pending = true;
      try {
        const data = await load(controller.signal);
        if (!controller.signal.aborted) setResult({ load, data });
      } catch (error) {
        if (!controller.signal.aborted) {
          setResult({ load, error });
          if (isUnauthorized(error)) void refresh();
        }
      } finally {
        pending = false;
      }
    }
    void fetchData();
    const timer = interval
      ? window.setInterval(() => {
          if (!document.hidden) void fetchData();
        }, interval)
      : undefined;
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, [load, interval, revision, refresh]);

  const current = result?.load === load ? result : undefined;
  return {
    data: current?.data,
    error: current?.error,
    reload: () => setRevision((value) => value + 1),
  };
}
