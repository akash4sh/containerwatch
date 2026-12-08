# Production deployment

## Prerequisites

Use a Linux host with Docker Engine, Docker Compose v2, a stable DNS name,
and an HTTPS certificate trusted by browsers and enrolled agents. Provision
the certificate and its private key before startup. Expose the selected HTTPS
port to operators and agents. PostgreSQL and the Go HTTP listener have no
published host ports. The agent uses the local Docker Unix socket and opens
only outbound HTTPS connections.

## Install

From the repository root, prepare a private configuration directory on the
central host. Keep this directory out of backups that are shared publicly.

```bash
install -d -m 0700 .production
install -d -m 0755 .production/tls
(umask 077; set -o noclobber; openssl rand -hex 32 > .production/db-password)
chmod 0444 .production/db-password
```

Place your certificate chain at `.production/tls/fullchain.pem` and the
private key at `.production/tls/privkey.pem`. Give Nginx's container user
read access to the key. With Docker's default user mapping, use mode
`0440` and the numeric group of that image's `nginx` user. The outer
directory must remain `0700`. File-backed Compose secrets are bind mounts
and use the host file mode. Use equivalent permissions for your Docker
user namespace and certificate-renewal process.

Create `.env.production` with mode `0600`. Use absolute paths and the
actual HTTPS origin. Include a nonstandard port in both the origin and
the port setting.

```dotenv
APP_BASE_URL=https://watch.example.com
CW_TLS_DIR=/srv/containerwatch/.production/tls
CW_DB_PASSWORD_FILE=/srv/containerwatch/.production/db-password
CW_BIND_ADDRESS=0.0.0.0
CONTAINERWATCH_PORT=443
```

```bash
docker compose --env-file .env.production -f compose.production.yaml config --quiet
docker compose --env-file .env.production -f compose.production.yaml up -d --build
curl --fail https://watch.example.com/readyz
```

The one-shot migration service waits for PostgreSQL. The API starts only
after migration success and independently verifies migration checksums.
Readiness checks the schema through PostgreSQL. Liveness checks whether the
API can respond. The gateway health probe uses local HTTPS with certificate
verification disabled for that loopback probe only. Browsers and agents
validate the public certificate normally.

### First administrator

Create the password file privately with your password manager or use the
prompt below. The password must be at least 15 characters. Remove the
one-time file after successful setup.

```bash
read -r -p 'Administrator email: ' BOOTSTRAP_ADMIN_EMAIL
read -r -s -p 'Administrator password: ' cw_admin_password
printf '\n'
(umask 077; set -o noclobber; printf '%s\n' "$cw_admin_password" > .production/admin-password)
unset cw_admin_password
chmod 0444 .production/admin-password
export BOOTSTRAP_ADMIN_EMAIL
export CW_ADMIN_PASSWORD_FILE="$PWD/.production/admin-password"
docker compose --env-file .env.production -f compose.production.yaml --profile setup run --rm --no-deps bootstrap
unset BOOTSTRAP_ADMIN_EMAIL CW_ADMIN_PASSWORD_FILE
rm -- .production/admin-password
```

Open the public HTTPS URL and sign in. From **Hosts**, create an enrollment
token and install the [Linux agent](../agent/README.md#run-under-systemd).
Enrollment is single-use. Confirm that the host becomes online and Docker
inventory appears.

## Configuration reference

| Variable | Meaning |
| --- | --- |
| `APP_BASE_URL` | Required browser-facing HTTPS origin. Exact match for cookie-authenticated mutations |
| `CW_TLS_DIR` | Required directory holding the TLS certificate chain and private key |
| `CW_DB_PASSWORD_FILE` | Required file with the PostgreSQL password, generated during first install |
| `CW_ADMIN_PASSWORD_FILE`, `BOOTSTRAP_ADMIN_EMAIL` | Required for one-time bootstrap only |
| `CW_BIND_ADDRESS`, `CONTAINERWATCH_PORT` | Gateway bind address and HTTPS port. Defaults are `0.0.0.0` and `443` |
| `CW_BACKEND_IMAGE`, `CW_WEB_IMAGE` | Images to run and build. Use versioned tags or digests for releases |
| `LOG_LEVEL`, `SESSION_TTL` | Default `info` and `12h` respectively. Session lifetime supports 1 minute to 7 days |
| `DATABASE_MAX_CONNS` | API pool limit, default 10, allowed 2–50. Leave connections for migrations and administrative use |
| `AGENT_HEARTBEAT_TIMEOUT` | Default 120 seconds. Set above the agent heartbeat interval |
| `ALERT_EVALUATION_INTERVAL` | Default 15 seconds. Allowed 5 seconds to 5 minutes |
| `METRIC_RAW_RETENTION_DAYS`, `METRIC_5M_RETENTION_DAYS`, `METRIC_1H_RETENTION_DAYS` | Raw and rollup retention defaults of 7, 30, and 180 days |
| `CONTAINER_ACTIONS_ENABLED`, `CONTAINER_ACTION_TIMEOUT`, `CONTAINER_LOG_MAX_TAIL` | Actions are disabled by default. Operation deadline defaults to 20 seconds and log tail maximum to 1,000 |

For native deployments, also configure `DATABASE_URL` and optionally
`DATABASE_PASSWORD_FILE`. Choose exactly one password source. Use verified
PostgreSQL TLS for a database reached over an external network.
`APP_ENV=production` requires HTTPS. Set `HTTP_ADDR` to the private
listener address. The Compose deployment fixes both of these settings.
Native bootstrap can use `BOOTSTRAP_ADMIN_PASSWORD_FILE` or its environment
equivalent. Session tokens are random and stored as hashes in PostgreSQL.
Production browser cookies use the Secure, HttpOnly and SameSite attributes.

## Upgrade and recover

Read the release notes, save a [verified database backup](BACKUP.md), and
record the running versions before replacing images. Keep the Compose project
name and database password file stable across upgrades. Test upgrades against
a restored staging copy before touching production.

If deploying image archives, load them with `docker load`, set
`CW_BACKEND_IMAGE` and `CW_WEB_IMAGE` to the supplied versioned tags, and
use `up -d --no-build`. For a source build, use a checked-out version tag
and `up -d --build`. Check `/readyz`, logs, agent reconnect, and historical
data. If a schema upgrade is incompatible with the older binaries, recover
by restoring the pre-upgrade archive into a fresh volume and use the
matching image versions.

After TLS renewal, reload the gateway with
`docker compose --env-file .env.production -f compose.production.yaml exec web nginx -s reload`.
Check the renewed chain from a browser and agent host. For certificate
bind-mount changes, recreate the gateway and API together.

## Operations and limits

Gateway publishes only HTTPS. The API shares the gateway's loopback and trusts
its replacement of the forwarded-protocol header. PostgreSQL is attached
to an internal network. Runs use a single API instance because lifecycle
dispatch and SSE invalidation are process-local. Container access to the
Docker socket is root-equivalent on a rootful daemon, even via a read-only
mount. Keep the trust boundary limited to the agent.

Use `docker compose logs api` with the production options to inspect
structured logs, request IDs, and periodic pool and ingestion counters.
The backend and agent support `version`. The agent also supports `status`
and logs Docker collection availability changes. Observe PostgreSQL storage,
connection use, backlog, and autovacuum. Metric history is pruned by tier.
Audit and alert records remain in PostgreSQL and require operational storage
planning. The gateway mounts a 64 MiB temporary filesystem. Concurrent telemetry parsing is limited to four requests. Inventory
is capped at 256 containers per agent snapshot, and instance-level SSE,
operation, and query limits apply. Optional Prometheus exposition and
multi-instance operation dispatch are deferred.

For readiness failures, inspect PostgreSQL and the migration service first.
An agent reporting no containers may have lost access to its Unix socket.
For intermittent polling or failed actions, check agent credential expiry,
TLS trust, hostname, clock, and heartbeat freshness. See the
[security model](SECURITY.md) and [container operations](CONTAINER_OPERATIONS.md).

## Smoke test on disposable workloads

1. Use a new Compose project and temporary database volume. Verify that
   `/healthz` and `/readyz` succeed over HTTPS.
2. Bootstrap and log in. Enroll a Linux agent on a test host. Start a
   disposable workload and verify online status, inventory, current
   values, historical charts, and recent logs.
3. With lifecycle operations enabled in the test project, pause, unpause,
   restart, stop, and start that workload. Inspect Docker state and the
   request and outcome audit records.
4. Group the workload by Compose labels or add it to a manual application.
   Configure a disposable CPU alert, generate bounded CPU load, and
   verify firing, acknowledgement, and automatic recovery. Watch the
   overview count and alert history. Check viewer permissions separately.
5. Restart the API and PostgreSQL independently. During the database
   outage, readiness should fail. Stop the agent until its host is
   offline, restart using the same identity, and verify new samples.
6. Back up and restore into another disposable project. Verify login and
   existing inventory history, alerts, and audit records. Remove the test
   projects and their separate volumes once finished.

The standard Compose database account owns the application database and is
also used by migrations. Treat database credentials as privileged. Operators
requiring distinct runtime, migration, and administrative roles should
provision PostgreSQL separately and validate the grant model for upgrades.
