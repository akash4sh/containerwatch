import { useRef, useState } from 'react';
import { Notice } from '../../components/ui';
import { ApiError, describeError, isUnauthorized } from '../../lib/api';
import { useAuth } from '../auth/useAuth';
import type { Container } from '../telemetry/api';
import { lifecycle, runAction } from './api';
import type { Action } from './api';

const effects: Record<Action, string> = {
  start: 'Start the container and its configured process.',
  stop: 'Stop the container. Services in this container will become unavailable.',
  restart:
    'Stop and start the container. Its services may briefly become unavailable.',
  pause: 'Suspend processes in the container until you unpause it.',
  unpause: 'Resume the container’s suspended processes.',
};

export function canManageContainers(role?: string) {
  return role === 'admin' || role === 'operator';
}

function allowed(action: Action, state: string) {
  if (action === 'start') return state === 'created' || state === 'exited';
  if (action === 'unpause') return state === 'paused';
  return state === 'running';
}

export function ContainerActions({
  container,
  online,
  reload,
}: {
  container: Pick<Container, 'id' | 'host_id' | 'name' | 'state' | 'stale'>;
  online: boolean;
  reload: () => void;
}) {
  const { state, refresh } = useAuth();
  const dialog = useRef<HTMLDialogElement>(null);
  const submitting = useRef(false);
  const [action, setAction] = useState<Action>();
  const [pending, setPending] = useState(false);
  const [notice, setNotice] = useState<{ error: boolean; message: string }>();
  if (state.status !== 'authenticated' || !canManageContainers(state.user.role))
    return null;

  async function confirm() {
    if (
      !action ||
      submitting.current ||
      !online ||
      container.stale ||
      !allowed(action, container.state)
    )
      return;
    submitting.current = true;
    setPending(true);
    setNotice(undefined);
    dialog.current?.close();
    try {
      await runAction(container.id, container.host_id, action);
      setNotice({
        error: false,
        message: 'The agent confirmed the container action.',
      });
    } catch (error) {
      if (isUnauthorized(error)) void refresh();
      const message =
        error instanceof ApiError && error.status === 0
          ? 'The connection was lost. Refresh the container state before trying again.'
          : describeError(error);
      setNotice({ error: true, message });
    } finally {
      reload();
      setPending(false);
      submitting.current = false;
    }
  }

  return (
    <section className="panel operation-panel" id="container-actions">
      <h2 className="font-semibold">Container actions</h2>
      {(!online || container.stale) && (
        <p className="muted">
          Actions require an online host and current inventory.
        </p>
      )}
      <div className="host-actions">
        {lifecycle.map((entry) => (
          <button
            key={entry}
            type="button"
            className="button capitalize"
            disabled={
              pending ||
              !online ||
              container.stale ||
              !allowed(entry, container.state)
            }
            onClick={() => {
              setAction(entry);
              dialog.current?.showModal();
            }}
          >
            {entry}
          </button>
        ))}
      </div>
      {pending && <Notice>Waiting for the agent to confirm {action}…</Notice>}
      {notice && <Notice error={notice.error}>{notice.message}</Notice>}
      <dialog
        ref={dialog}
        className="operation-dialog"
        aria-labelledby="action-confirmation"
      >
        <h3 id="action-confirmation" className="font-semibold capitalize">
          Confirm {action}
        </h3>
        <p>{container.name}</p>
        <p className="muted">{action && effects[action]}</p>
        <div className="host-actions">
          <button
            className="button"
            onClick={() => dialog.current?.close()}
            autoFocus
          >
            Cancel
          </button>
          <button
            className="button button-primary capitalize"
            disabled={
              !action ||
              !online ||
              container.stale ||
              !allowed(action, container.state)
            }
            onClick={() => {
              void confirm();
            }}
          >
            {action}
          </button>
        </div>
      </dialog>
    </section>
  );
}
