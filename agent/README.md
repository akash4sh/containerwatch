# ContainerWatch Agent

The Linux agent enrolls outbound over HTTPS and sends host identity,
platform metadata, version, and a heartbeat. It also samples Linux host
resources and the local Docker Engine. It exposes no listener.

## Install and enroll

Use Go 1.26.11 or later to build a binary for the monitored host. Run from
the repository root on Linux, or set `GOOS=linux` and the destination
`GOARCH` when cross-compiling.

```sh
cd agent
go build -trimpath -o containerwatch-agent ./cmd/containerwatch-agent
./containerwatch-agent version
sudo install -m 0755 containerwatch-agent /usr/local/bin/containerwatch-agent
```

From the dashboard, an administrator opens **Hosts → Add host**. After
entering a display name, copy the one-time token before leaving the page.
The token expires after 15 minutes. On the Linux host, run the following
as the account that will run the agent.

```bash
export CW_AGENT_BACKEND_URL=https://watch.example.com
export CW_AGENT_STATE_DIR="$HOME/.local/state/containerwatch-agent"
# For a private TLS authority, also export CW_AGENT_CA_FILE=/path/to/ca.pem
read -r -s -p 'Enrollment token: ' CW_AGENT_ENROLLMENT_TOKEN
printf '\n'
export CW_AGENT_ENROLLMENT_TOKEN
containerwatch-agent enroll
unset CW_AGENT_ENROLLMENT_TOKEN
containerwatch-agent run
```

The state directory uses mode `0700` and `identity.json` uses mode
`0600`. The agent writes identity atomically and binds it to the
configured origin. The raw credential is sent once over HTTPS in the
agent enrollment response. On later starts, run `containerwatch-agent run`
using the same state directory. Use `containerwatch-agent status` to see
the host ID, credential expiry, and most recent successful heartbeat
recorded locally. Restart the process to pick up environment changes.

## Serve the central API over HTTPS

The root Compose example serves loopback HTTP for dashboard development.
For a containerized agent on the same Linux machine, use the
[local HTTPS Compose override](../deployments/README.md#local-https-and-a-dockerized-agent).
For an agent-reachable installation, build the frontend and serve its
`dist/` directory behind an HTTPS reverse proxy. On the same host, run the
Go API with `APP_ENV=production`, `APP_BASE_URL=https://watch.example.com`
and `HTTP_ADDR=127.0.0.1:8080`, using a migrated PostgreSQL database.

For example, with a DNS name that resolves to this installation, Caddy can
terminate HTTPS and serve the built dashboard:

```caddyfile
watch.example.com {
  @api path /api/* /healthz /readyz
  handle @api {
    reverse_proxy 127.0.0.1:8080
  }
  handle {
    root * /srv/containerwatch-frontend
    try_files {path} /index.html
    file_server
  }
}
```

Copy the contents of `frontend/dist/` to that web root. The reverse proxy
sets `X-Forwarded-Proto` from the incoming connection. The backend accepts that
header only from its direct loopback peer in production mode. See the
[agent trust boundary](../docs/SECURITY.md).

## Environment variables

| Variable | Purpose |
| --- | --- |
| `CW_AGENT_BACKEND_URL` | Required HTTPS origin for the central service. |
| `CW_AGENT_STATE_DIR` | Required private local directory for credential and status files. |
| `CW_AGENT_ENROLLMENT_TOKEN` | Required by `enroll` only. |
| `CW_AGENT_CA_FILE` | Optional PEM certificate authority for private TLS deployments. Adds to system roots. |
| `CW_AGENT_HEARTBEAT_INTERVAL` | Duration from 5s to 15m. Default 30s. Use a value below the backend timeout. |
| `CW_AGENT_DOCKER_SOCKET` | Absolute path to the local Docker Unix socket. Default `/var/run/docker.sock`. |
| `CW_AGENT_TELEMETRY_INTERVAL` | Resource and inventory sample interval from 5s to 10m. Default 15s. |

Use the [environment example](.env.example) as a reference. Keep the
enrollment token out of service environment files, shell history, and logs.

## Run under systemd

1. Create a dedicated system user and group called `containerwatch-agent`.
2. Install the [service unit](../deployments/containerwatch-agent.service)
   in `/etc/systemd/system/`. Create `/etc/containerwatch-agent.env`
   owned by root with mode `0600`. Set the HTTPS origin and the optional CA
   file and heartbeat interval there.
3. Create `/var/lib/containerwatch-agent` with mode `0700` and ownership
   `containerwatch-agent:containerwatch-agent`. Enroll as that user,
   passing the same origin and state directory into the one-time command.
   The configured CA file must be readable by the service user.
4. Run `sudo systemctl daemon-reload` and
   `sudo systemctl enable --now containerwatch-agent`. Use
   `sudo systemctl restart containerwatch-agent` after updating the binary
   or configuration.

For a containerized agent, run the Linux binary as a non-root user and
mount a private persistent state directory writable by that user.
Enrollment and the long-running process must use the same volume. The agent requires outbound HTTPS. Native Linux installation reports the host
mount namespace. An agent container may see its own filesystem and namespace
view.

## Heartbeats and recovery

The first authenticated heartbeat marks the host online. The backend
sets last seen from its own clock and marks an enrolled host offline
after `AGENT_HEARTBEAT_TIMEOUT`, 120 seconds by default. Host pages refresh
every 10 seconds while visible. The agent retries I/O errors, HTTP 429,
and server errors with jittered exponential backoff capped at one minute.

An expired or rejected credential stops the agent. An administrator
can rotate it from Host details to revoke the old credential and issue
a replacement enrollment token for the existing host. Stop the agent
before running `enroll` against the same state directory, then restart.
Credentials expire after 90 days. Revocation preserves the host and last
seen history. Lost enrollment responses and local write failures require
rotation and a new token.

- **TLS connection failed:** check the backend URL, certificate hostname,
  host clock, and the CA file. The HTTP-only local Compose example needs
  an HTTPS ingress with the Go API configured for production before use with
  an agent.
- **Enrollment returned HTTP 401:** ask an administrator to rotate access
  for the existing host if the token expired, was revoked, or was already used.
- **Host stays offline:** check the agent service, outbound HTTPS access,
  and that its interval is comfortably shorter than the backend timeout.


## Docker access and resource semantics

Grant the service user access to the local Docker Unix socket only on hosts
where you trust the agent with that privilege. For a systemd service, use a
drop-in with `SupplementaryGroups=docker` when the socket belongs to that
group. Restart the service after changing permissions. Access to a rootful
Docker socket is root-equivalent, even when the socket is mounted read-only.
The agent uses inventory, inspect, version, stats, on-demand logs, and
the five allowlisted lifecycle requests. Keep the Docker daemon on its
local Unix socket.

Host CPU is the busy share of Linux CPU tick deltas, excluding idle and
I/O wait. Memory available uses Linux `MemAvailable`. Filesystems show the
root and visible block-backed mounts with space available to unprivileged
users. Container CPU reports percentage of one core, so a multicore
container can exceed 100%. Container memory subtracts eligible inactive file
cache. Network and block I/O rates use differences between consecutive
successful samples. Initial baselines, counter resets, stopped containers,
and unsupported counters display as unavailable.

An agent reports at most 256 containers and 64 filesystems per sample.
Container inventory above that limit is marked partial. A Docker connection
failure preserves the previous inventory and marks it stale. The agent sends
only allowlisted Compose project and service labels, mount destinations,
ports, lifecycle metadata, and resource data. Environment variables, log
output, health-check output, command arguments, and mount source paths are
excluded. Snapshots are transient and never queued on disk.

To smoke-test collection, enroll a Linux host with local Docker access
and start a disposable container on it. Open the host details and check
that CPU, memory, and filesystem data appear. Find the test container in
**Containers**, then inspect its resource figures after two samples. Stop
the disposable container and confirm that the same entry changes to
Exited and its current usage becomes unavailable.

## Logs and lifecycle jobs

The agent claims bounded jobs from the central API using its existing
credential over outbound HTTPS. Docker log retrieval closes when the
viewer disconnects or its time or byte limit is reached. Lifecycle
actions are opt-in on the API, and the agent checks current Docker
state before each action. After a confirmed action, it schedules an
immediate inventory refresh.

Set `CW_AGENT_ACTION_TIMEOUT` to cap a Docker action on this host and
`CW_AGENT_LOG_READ_BYTES` to cap per-request Docker bytes. See the
[container operations guide](../docs/CONTAINER_OPERATIONS.md) for defaults,
supported state transitions, and troubleshooting.

To run the opt-in Docker integration test, use a Linux test host with
`alpine:3.22` cached and access to its Docker Unix socket. The test creates
one network-isolated fixture and removes it after verification.

```sh
cd agent
CW_TEST_DOCKER_SOCKET=/var/run/docker.sock go test -race -count=1 -run '^TestDockerEngineOperations$' ./internal/collect
```

## Production binary installation and maintenance

Use a versioned Linux AMD64 or ARM64 release binary and verify it against
the release's `SHA256SUMS` before installation. Install it as root with
mode `0755` at `/usr/local/bin/containerwatch-agent`. The `version`
command prints version, source revision, and architecture. The central
[production deployment guide](../docs/PRODUCTION.md) covers the HTTPS endpoint.

For enrollment, `CW_AGENT_ENROLLMENT_TOKEN_FILE` can point to a one-time
file owned by the service user with mode `0600`. Set it only for the
enrollment command and remove the file after use. Use the same origin,
CA, and state directory as the running service. The token file and
`CW_AGENT_ENROLLMENT_TOKEN` are alternative input sources.

When the Docker socket is group-managed, use a systemd drop-in with
`SupplementaryGroups=docker`, or the group that owns the configured Unix
socket. Root-equivalent Docker access is granted to the agent by this
step. Evaluate rootless Docker if it fits your host and monitoring needs.

To upgrade, stop the service, replace the verified executable, and start
the service. Keep the private state directory and configured origin.
Check `containerwatch-agent version`, the service logs, and **Hosts**
in the dashboard. For a rollback, reinstall the previous compatible binary
while keeping state. To retire an agent, revoke its credential in
**Hosts**, disable and stop its systemd service, and remove its unit,
configuration, executable, and private state if it will be permanently
retired. For a containerized agent, stop the container and clear its state
volume after revocation. Rotating credentials requires a new enrollment
token and the documented stop/enroll/restart sequence.
