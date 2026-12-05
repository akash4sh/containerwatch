# Container logs and lifecycle operations

## Use the log explorer

Open a container from **Containers**. The log explorer requests an excerpt
from its host. Choose a time range or recent-line limit, then use the
output and text filters to narrow the visible excerpt. **Live stream** adds
new output. **Pause** closes the current stream and preserves the visible
entries, and **Resume** follows from the last timestamp when one is
available. **Copy logs** copies selected text within the viewer or the
visible excerpt. **Download excerpt** saves the visible excerpt as plain
text. Treat either copy as sensitive.

Docker must still have the container and a logging driver that supports
reading logs. Exited containers can return retained records. Removed
containers and drivers without readable logs return errors. Docker
merges stdout and stderr for TTY containers. ContainerWatch labels this
merged stream stdout. Logs come from the daemon on demand and remain in
bounded memory during delivery. PostgreSQL stores no log entries.

## Enable and use lifecycle actions

Set `CONTAINER_ACTIONS_ENABLED=true` on the central API and restart it.
In Compose, set it in the same environment file used for startup.
Administrators and operators can then use **Manage** in the inventory or
**Container actions** on the details page. The host needs to be online and
the UI needs current inventory. The agent checks the actual container state
again just before invoking Docker. Confirm the action in the dialog.

| Role | Read logs | Run actions when enabled | Read audit trail |
| --- | --- | --- | --- |
| Administrator | Yes | Yes | Yes |
| Operator | Yes | Yes | No |
| Viewer | Yes | No | No |

Start is available for created and exited containers. Stop, restart, and
pause require a running container. Unpause requires a paused container.
Stop and restart give the process up to eight seconds to exit gracefully,
with a shorter grace period when the deadline is near. Docker can
forcefully stop the process when this period expires.

## Delivery, bounds, and audit records

The backend validates the browser session, host/container association,
and active credential. It queues work for that host and credential in
the central API process. The agent uses authenticated, outbound HTTPS
long-polls with separate action and log lanes. The only target identifiers
the agent accepts from this protocol are complete 64-character Docker IDs.
The agent uses fixed Docker SDK methods over the local Unix socket.

| Limit | Behavior |
| --- | --- |
| Historical excerpt | 20 seconds, including dispatch and Docker retrieval |
| Live stream | Up to 60 seconds per connection, with bounded reconnect attempts for interrupted streams |
| Encoded log output | 512 KiB per request, excluding keepalives and terminal events |
| Agent reads | 512 KiB of Docker bytes by default and up to 4 KiB per line |
| Browser memory | Latest 2,000 entries and about 512 KiB of visible log text plus per-entry accounting |
| Concurrent requests | One action and two log streams per host, three jobs per user, 64 jobs per API instance |
| Agent long-polls | Six seconds per request, up to one action poll and two log polls per credential and 256 polls per API instance |
| Action deadline | 20 seconds centrally by default. The agent also enforces its own configurable timeout |

A slow browser can hit the pending batch limit. Narrow the range, reduce the
tail, or restart the stream. An oversized line ends the excerpt with a
limit result. On browser disconnect, the backend drops the log job and
the next agent progress update closes its Docker read. Reconnection uses
Docker timestamps and suppresses replay at the last timestamp when
possible. Live logs are best-effort. A noisy container, timestamp
differences between hosts, Docker log rotation, or a long disconnect can
create gaps.

Migration `0005_container_operations.up.sql` adds optional container,
request ID, and reason fields to the existing audit event table. Earlier
audit records remain readable. Requests associated with a valid
container/host pair get an append-only
`requested` audit event and a correlated terminal event. The latter
includes `succeeded`, `failed`, or `uncertain`, plus a reason when
available. Both records contain the actor, host, container, action, request
ID, and timestamp. The gateway leaves a dispatched action running to a
bounded deadline if the browser disconnects. A job is dispatched once
and is never retried automatically. Revocation prevents further claims and
updates. Docker may still finish an action that it already received. A
backend restart can leave a
`requested` record without a terminal event. Treat that outcome as unknown
and inspect Docker state before deciding whether to issue a new request.

## Configuration

| Variable | Process | Default and allowed values |
| --- | --- | --- |
| `CONTAINER_ACTIONS_ENABLED` | Backend | `false` |
| `CONTAINER_ACTION_TIMEOUT` | Backend | `20s`, from `10s` through `40s` |
| `CONTAINER_LOG_MAX_TAIL` | Backend | `1000`, from 1 through 2000 |
| `CW_AGENT_ACTION_TIMEOUT` | Agent | `35s`, from `5s` through `40s`; also bounded by the central deadline |
| `CW_AGENT_LOG_READ_BYTES` | Agent | `524288`, from 4096 through 2097152 |

## Troubleshooting and security

- For offline or timed-out requests, check that the updated agent is
  running, its heartbeat is current, and its HTTPS connection and
  credential are valid. Check Docker socket access under the agent user.
- For incomplete live output, confirm the logging driver supports reads,
  check Docker retention and rotation, and verify the proxy allows
  unbuffered SSE and authenticated agent polling.
- For an uncertain action, inspect current Docker state and review the
  audit trail before submitting again. Actions that stop ContainerWatch
  itself or its agent can interrupt their own acknowledgement.
- Treat access to a rootful Docker socket as root-equivalent. A read-only
  socket mount still permits mutating Docker API requests. Keep access
  restricted to the trusted agent and leave Docker TCP disabled.
- All current roles with infrastructure access can see application logs.
  The server redacts recognizable ContainerWatch enrollment and agent
  tokens. Application credentials, session secrets, personal data, and
  other secret formats can still appear in output. Configure monitored
  applications to omit secrets at source.
- Run a single API instance for operations. In-memory dispatch and log
  streaming require pollers and viewers to reach the same process.
