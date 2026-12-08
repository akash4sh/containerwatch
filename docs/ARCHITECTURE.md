# Architecture

This document describes the target architecture. Milestone 1 implements the
API foundation, PostgreSQL migrations, and browser authentication. Milestone
3 adds host registration and the outbound Linux agent heartbeat.

```text
Browser ---- HTTPS (REST / SSE) ----> Central API ----> PostgreSQL
                                          ^
                                          |
                                   outbound HTTPS
                                          |
                                   Linux agent ----> Local Docker Unix socket
```

## Components

- **Frontend** uses React, TypeScript, Vite, and Tailwind CSS. The central
  deployment serves the UI and API under one origin. The UI treats stale or
  missing data as unavailable and includes the latest observation time.
- **Backend** uses Go and Chi. Versioned routes under `/api/v1` separate browser
  and agent authentication. PostgreSQL access uses pgx and parameterized queries
  through explicit repositories. A separate migration command applies versioned
  schema changes. The API uses structured logs, request IDs, and SSE for live
  browser updates.
- **Agent** runs on each monitored Linux host. It uses the official Docker
  client and local Unix socket for inventory and stats. It sends bounded,
  versioned telemetry over outbound HTTPS and backs off when disconnected.
  Heartbeat age determines host connectivity. The last observed inventory and
  metrics stay available with freshness information.
- **Deployment** uses Docker Compose with a persistent PostgreSQL volume and
  internal database connectivity. The HTTPS web entry point is the public
  boundary. The backend has no network path to Docker daemons by design.

## Trust boundaries

- **Browser to API.** Backend authorization applies to every protected route.
  User authentication uses revocable server-side sessions and Argon2id password
  hashing. Session cookies use Secure, HttpOnly, and SameSite attributes in
  production. Cookie-authenticated mutations require CSRF protection. RBAC and
  request limits apply at the API regardless of what the UI displays.
  Login and logout require an exact Origin match. The initial administrator
  is created with an explicit database-backed setup command, and a durable
  installation marker closes bootstrap after the first successful setup.
- **Agent to API.** A short-lived, single-use enrollment token is exchanged for
  a unique credential stored as a hash on the server. The server derives host
  identity from that credential and validates the payload schema, timestamps,
  identity, and size. TLS verification is on by default with optional custom
  CA support. A compromised agent may still forge observations for its host.
- **Agent to Docker.** Docker socket access can confer root-equivalent control.
  Read-only mounting protects the socket file from writes through the mount
  while the socket still accepts Docker API operations. Remote lifecycle
  actions require explicit enablement, server-side role and host/container
  checks, a fixed action allowlist, bounded execution, and audit records.
- **Backend to storage.** PostgreSQL stores session and agent credential hashes,
  bounded metric history, and audit events. The application avoids logging
  secrets or including them in telemetry. Container logs are requested on demand
  and can contain sensitive application data even when known secrets are redacted.

See the [agent enrollment trust boundary](SECURITY.md) for credential
rotation, revocation, and reverse proxy requirements.


The collector reads Linux host counters and the local Docker Unix socket.
Each authenticated snapshot replaces current state for that host in one
transaction. A Docker outage preserves its previous inventory as stale.
The backend publishes SSE invalidations after writes, and the browser
refreshes its current views. Periodic refresh covers missed events and
time-based offline transitions.

Historical monitoring uses indexed PostgreSQL tiers for raw samples and
rollups alongside current inventory. See [Historical monitoring](HISTORY.md)
for retention, query bounds, and dashboard aggregation.

## Container operations

The central API resolves each requested container against the registered
host and queues work for the active agent credential. Agents claim
allowlisted actions or bounded log requests over their existing outbound
HTTPS connection. The API streams log batches to the browser using
dedicated SSE requests. Lifecycle audit events are appended to PostgreSQL
before dispatch and after the terminal result. Infrastructure SSE continues
to signal inventory changes independently.

See [container operations](CONTAINER_OPERATIONS.md) for dispatch limits
and the behavior on disconnect or restart.

## Applications and alerts

PostgreSQL projects Compose applications from the latest host inventory.
Manual memberships retain stable Docker or Compose replica identities.
The backend evaluates alert rules in bounded transactions, stores alert
transitions, and signals changes through the existing infrastructure SSE
feed. See [Applications and alerts](APPLICATIONS_ALERTS.md) for health
rules, recovery semantics, and limits.

## Production topology

The HTTPS gateway is the only published service. The Go API shares its
network namespace and listens on loopback. PostgreSQL has a persistent
volume and an isolated network shared with the gateway and the database
setup jobs. Startup runs migration and checksum verification before the
API accepts traffic. Agents retain their identities on monitored hosts and
send telemetry outbound over authenticated HTTPS. See [production deployment](PRODUCTION.md).
