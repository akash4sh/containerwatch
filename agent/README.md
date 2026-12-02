# ContainerWatch Agent

The Linux agent enrolls outbound over HTTPS and sends host identity,
platform metadata, version, and a heartbeat. It exposes no listener.
This milestone requires no Docker permissions.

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
Enrollment and the long-running process must use the same volume. The
agent requires outbound HTTPS only.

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
