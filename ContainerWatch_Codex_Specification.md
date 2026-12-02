# ContainerWatch

## Product Requirements, Architecture & Implementation Specification

**Document type:** Product and engineering specification for Codex\
**Project:** ContainerWatch\
**Category:** Open-source, self-hosted Docker infrastructure monitoring
and management platform\
**License:** MIT (unless changed by the repository owner)\
**Status:** Initial implementation specification

------------------------------------------------------------------------

# 1. Instructions for Codex

Build **ContainerWatch** as a complete, working, production-minded
open-source application. Do not create only mock screens or placeholder
APIs. Implement the frontend, backend, monitoring agent, database
migrations, deployment configuration, tests, documentation, and CI
workflows.

Work incrementally and keep the repository runnable after each
milestone.

## Mandatory working rules

1.  Inspect the existing repository before making changes. Preserve
    existing conventions and do not overwrite unrelated work.
2.  If the repository is empty, initialize the structure described in
    this document.
3.  Create and maintain `docs/IMPLEMENTATION_PLAN.md` with checkboxes.
    Update it as tasks are completed.
4.  Before implementing each milestone:
    -   summarize the intended changes;
    -   identify assumptions or security implications;
    -   implement the milestone;
    -   run formatting, linting, tests, and builds that apply;
    -   fix failures before proceeding.
5.  Do not claim a feature is complete unless it works end-to-end and
    has tests or a documented manual verification procedure.
6.  Avoid fake metrics, hard-coded dashboard values, mock success
    responses, and non-functional buttons. If no host is registered,
    show a useful empty state.
7.  Use database migrations. Do not rely on automatic schema creation in
    production.
8.  Keep secrets out of source control, logs, API responses, and
    frontend bundles. Provide `.env.example` with safe placeholders.
9.  Use secure defaults. In particular, never expose the Docker daemon
    TCP socket without TLS, and never allow arbitrary host command
    execution through the web API.
10. Do not silently introduce Kubernetes, Redis, Kafka, or other
    infrastructure dependencies into the initial version. Keep the first
    release deployable with Docker Compose and PostgreSQL.
11. Prefer clear, maintainable code over unnecessary abstraction.
    Document important design decisions.
12. If a requirement is ambiguous, choose the safest practical default,
    document it, and continue rather than stopping the entire
    implementation.

------------------------------------------------------------------------

# 2. Product Overview

## 2.1 Product vision

ContainerWatch is a lightweight, self-hosted platform for monitoring and
managing Docker infrastructure across multiple Linux servers from one
centralized web dashboard.

A user installs a small ContainerWatch Agent on each Docker host. Each
agent communicates securely with the central ContainerWatch backend,
collects Docker container information and host metrics, and sends the
data to the platform. Users can view server health, container status,
resource utilization, logs, alerts, and Docker Compose application
groups from one interface.

## 2.2 Problem statement

DevOps engineers often manage multiple Docker hosts. They repeatedly SSH
into servers and run commands such as `docker ps`, `docker stats`,
`docker logs`, `df -h`, and `free -m` to understand infrastructure
health.

ContainerWatch centralizes this information and reduces the need to
inspect every server manually.

## 2.3 Target users

-   DevOps and platform engineers.
-   Developers operating Docker-based applications.
-   Small teams managing staging and production servers.
-   Self-hosters and small organizations that need a lightweight Docker
    monitoring solution.

## 2.4 Product principles

-   Self-hosted and open-source.
-   Lightweight central deployment.
-   Agent-based remote host monitoring.
-   Secure-by-default communication.
-   Useful information rather than dashboard decoration.
-   Real metrics and transparent collection timestamps.
-   Simple installation and maintenance.
-   No mandatory external SaaS dependency.

## 2.5 Initial release scope

The initial release must support:

1.  User authentication.
2.  Registration and management of multiple Docker hosts.
3.  A lightweight Linux monitoring agent.
4.  Secure agent-to-server communication.
5.  Host CPU, memory, disk, uptime, and Docker daemon status.
6.  Docker container inventory and lifecycle status.
7.  Container CPU, memory, network and block I/O metrics where
    available.
8.  Historical metric charts.
9.  Container detail pages and log viewing.
10. Basic container actions with authorization and audit logging.
11. Configurable alerts and in-app notifications.
12. Docker Compose application grouping.
13. Docker Compose deployment for the central platform.
14. Documentation, tests, and CI.

The system should be designed so that features can be expanded later
without rewriting the core architecture.

------------------------------------------------------------------------

# 3. Technology Decisions

Use the following stack unless a strong technical reason requires a
documented change.

  -----------------------------------------------------------------------
  Layer                               Technology
  ----------------------------------- -----------------------------------
  Frontend                            React + TypeScript

  Frontend build                      Vite

  Styling                             Tailwind CSS

  UI components                       Accessible, reusable components;
                                      choose a consistent component
                                      library only if useful

  Charts                              Recharts or another actively
                                      maintained React chart library

  Backend                             Go (Golang)

  HTTP router                         Chi or Gin; choose one and use it
                                      consistently

  Database                            PostgreSQL

  Database access                     `pgx` with explicit repositories or
                                      `sqlc`; avoid an unnecessarily
                                      complex ORM

  Migrations                          golang-migrate or an equivalent
                                      versioned migration tool

  Agent                               Go

  Docker integration                  Docker Engine API using the
                                      official Go Docker client

  Real-time UI                        Server-Sent Events (SSE) initially;
                                      WebSockets only where bidirectional
                                      communication is necessary

  Authentication                      Secure server-side sessions or
                                      short-lived access tokens with
                                      refresh/session rotation

  Password hashing                    Argon2id or bcrypt with an
                                      appropriate cost

  Deployment                          Docker Compose

  Reverse proxy                       Optional Traefik or Caddy example;
                                      application must also work behind a
                                      generic reverse proxy

  Testing                             Go test, frontend unit tests, API
                                      integration tests, and end-to-end
                                      smoke tests

  CI                                  GitHub Actions
  -----------------------------------------------------------------------

Pin dependency versions and use supported, maintained releases at
implementation time. Do not use unmaintained libraries.

------------------------------------------------------------------------

# 4. High-Level Architecture

Use an **agent-based architecture**. The central platform must not
connect directly to remote Docker daemon TCP ports.

``` text
                         CONTAINERWATCH
+----------------------------------------------------------------+
|                         Web Browser                            |
|                   React + TypeScript UI                        |
+-------------------------------+--------------------------------+
                                | HTTPS / SSE
                                v
+----------------------------------------------------------------+
|                        Go Backend API                          |
|                                                                |
| Authentication | Hosts | Containers | Metrics | Logs | Alerts |
| Authorization  | Agent API | Audit Events | Compose Groups     |
+-------------------------------+--------------------------------+
                                |
                  +-------------+-------------+
                  |                           |
                  v                           v
+---------------------------+       +---------------------------+
|       PostgreSQL          |       |  Live Event Broadcaster   |
| Hosts, users, metrics,    |       |  SSE connections          |
| alerts, sessions, audit   |       +---------------------------+
+---------------------------+
                                ^
                                | HTTPS (outbound from agents)
                  +-------------+-------------+
                  |             |             |
                  v             v             v
             +---------+   +---------+   +---------+
             | Agent 1 |   | Agent 2 |   | Agent 3 |
             +----+----+   +----+----+   +----+----+
                  |             |             |
             Local Docker  Local Docker  Local Docker
             Engine API    Engine API    Engine API
                  |             |             |
             Containers    Containers    Containers
```

## 4.1 Central platform responsibilities

-   Serve the frontend and REST API.
-   Authenticate users and authorize operations.
-   Register and manage agents/hosts.
-   Issue, rotate, and revoke per-agent credentials.
-   Receive and validate agent telemetry.
-   Store host/container inventory and metric samples.
-   Evaluate alert rules.
-   Provide container log and action APIs through the agent.
-   Publish live updates to authenticated browser clients.
-   Record security-sensitive actions in an audit log.

## 4.2 Agent responsibilities

-   Run on each monitored Linux Docker host.
-   Connect to the local Docker Engine API using the local Unix socket
    by default.
-   Collect Docker host and container information.
-   Collect host CPU, memory, filesystem, uptime and load metrics.
-   Send periodic telemetry to the central backend over outbound HTTPS.
-   Maintain a heartbeat.
-   Receive only explicitly supported, authenticated commands if remote
    actions are enabled.
-   Report agent version, host metadata, collection errors and
    timestamps.
-   Reconnect with exponential backoff and jitter when the backend is
    unavailable.

The agent must not expose an inbound management port by default.

## 4.3 Communication model

-   Agent to backend: HTTPS.
-   Browser to backend: HTTPS.
-   Browser live updates: SSE over HTTPS.
-   Agent heartbeat: default every 30 seconds, configurable.
-   Full inventory: default every 60 seconds, configurable.
-   Resource metrics: default every 15 seconds, configurable.
-   Backend must treat agent-provided host IDs and timestamps as
    untrusted input and validate them.
-   Use request IDs and idempotency where appropriate.
-   Include agent version and payload schema version in telemetry.

## 4.4 Offline behavior

If an agent stops reporting: - Mark the host as `offline` after a
configurable heartbeat timeout (default 120 seconds). - Preserve its
last known metrics and inventory. - Display the last-seen time. - Do not
replace missing data with zero. - Generate a host-offline alert if an
enabled rule matches. - When the agent reconnects, mark it online and
resume ingestion.

------------------------------------------------------------------------

# 5. Functional Requirements

## 5.1 Authentication and users

Implement: - Login and logout. - Secure password storage. - Initial
administrator creation through a documented one-time setup process or
environment-provided bootstrap credentials. - User profile and password
change. - Session expiration and revocation. - Rate limiting for
authentication endpoints. - CSRF protection if cookie-based
authentication is used. - Secure, HttpOnly, SameSite cookies if sessions
are cookie-based. - No default publicly known production password.

Roles for the initial version: - `admin`: full access, users, hosts,
settings, actions and alert configuration. - `operator`: view
infrastructure, logs, acknowledge alerts, and perform permitted
container actions. - `viewer`: read-only access.

Enforce authorization in the backend, not only by hiding frontend
controls.

## 5.2 Overview dashboard

Create a polished dashboard showing live or recently collected values: -
Total registered hosts. - Online hosts. - Offline hosts. - Total
containers. - Running containers. - Stopped containers. - Unhealthy
containers. - Aggregate CPU utilization. - Aggregate memory
utilization. - Active alerts. - Recent host and container events.

Dashboard requirements: - Show the timestamp of the latest data. - Show
loading, empty, stale and error states. - Clearly distinguish
unavailable data from zero usage. - Allow filtering by host and time
range where relevant. - Avoid double-counting containers or host
metrics. - Do not aggregate percentages across hosts without a clearly
defined calculation. For CPU and memory overview, show per-host values
or a documented weighted aggregate.

## 5.3 Infrastructure / host management

Host list fields: - Host display name. - Hostname. - Operating system
and architecture. - Docker Engine version. - Agent version. -
Online/offline status. - CPU core count. - Total memory. - Latest CPU
and memory usage. - Last heartbeat. - Registration date.

Host detail page: - Host metadata. - CPU usage history. - Memory usage
history. - Disk usage by mounted filesystem. - System load average. -
Uptime. - Docker daemon status. - Container count by state. - Recent
events. - Agent connection status and last collection error.

Host actions: - Edit display name and labels. - Disable/enable host
monitoring. - Rotate or revoke agent credentials. - Remove a host after
confirmation.

Host removal must not silently delete historical data. Provide a
documented retention/deletion policy and safe confirmation.

## 5.4 Agent enrollment

Provide a guided host enrollment flow: 1. Admin creates a host
registration in the web UI. 2. Backend generates a one-time enrollment
token with a short expiry. 3. UI displays a copyable installation
command or configuration instructions. 4. User installs/runs the agent
on the Docker host. 5. Agent exchanges the enrollment token for a unique
long-lived agent credential. 6. Enrollment token becomes invalid after
successful use or expiry. 7. Backend displays the host as connected
after the first valid heartbeat.

Security: - Store only a hash of long-lived agent credentials where
practical. - Show the secret only once. - Support credential rotation
and revocation. - Never put long-lived credentials in command-line
arguments if avoidable; prefer a protected config file or environment
file with restrictive permissions. - Do not include real tokens in logs
or documentation examples.

Provide an agent configuration example: - Backend URL. - Agent ID. -
Credential. - Collection intervals. - TLS verification enabled by
default. - Optional custom CA certificate path.

## 5.5 Docker container inventory

Collect and display: - Container ID (short and full in details). -
Name. - Image and tag/digest when available. - State: created, running,
paused, restarting, exited, dead or unknown. - Health status: healthy,
unhealthy, starting, none or unknown. - Created timestamp. -
Started/finished timestamps where available. - Exit code. - Restart
count. - Published port mappings. - Mounts and volume information. -
Labels. - Compose project/service labels when available. - Resource
limits when available.

Container list: - Search by name, image or ID. - Filter by host, state,
health and Compose project. - Sort by name, state, CPU, memory and
restart count. - Paginate results. - Show data freshness.

## 5.6 Container metrics

Collect where Docker and host capabilities permit: - CPU usage
percentage. - Memory usage bytes and limit. - Memory percentage. -
Network receive/transmit bytes and rates. - Block input/output bytes and
rates. - Restart count. - Container state and health.

Requirements: - Correctly calculate CPU percentage using Docker stats
deltas and CPU count. - Handle cgroup v1/v2 and platform differences
where feasible. - Treat missing metrics as unavailable, not zero. -
Document metric semantics and limitations. - Do not collect every metric
at an unnecessarily high frequency. - Add configurable sampling
intervals. - Use UTC timestamps internally and convert to the user's
local timezone in the UI.

## 5.7 Container details

A container details page must include: - Overview and status. - Host
association. - Image and configuration metadata. - CPU and memory
current values. - Historical CPU/memory/network/disk charts. - Restart
history or observed restart events. - Health status and health-check
output when available and safe. - Ports and mounts. - Labels. - Recent
logs. - Available actions based on the user's role.

Never reveal environment variable values by default. If environment
variable names are shown, redact values. Do not expose secrets in logs
or API responses.

## 5.8 Container logs explorer

Support: - Fetch recent logs. - Follow/live logs. - Search/filter
visible logs in the UI. - Select a line limit and time range where
Docker supports it. - Display timestamps. - Download a log excerpt. -
Filter by host and container. - Show clear errors when a container is
unavailable or logs cannot be retrieved.

Implementation guidance: - Stream logs from the agent to the backend
using a bounded streaming mechanism. - Stream to the browser with SSE or
an equivalent mechanism. - Enforce maximum log response size, maximum
stream duration, and per-user limits. - Do not persist all logs in
PostgreSQL in the initial version. - Do not allow unbounded log
downloads. - Redact known credentials where feasible, but clearly
document that log redaction cannot guarantee removal of all secrets.

## 5.9 Container management actions

Support the following actions in the initial version: - Start. - Stop. -
Restart. - Pause. - Unpause.

Requirements: - Admin and operator roles only. - Viewer role is
read-only. - Require confirmation for disruptive actions. - Display
action progress and final result. - Record actor, host, container,
action, timestamp and outcome in the audit log. - Validate container
ownership and host association. - Use strict command allowlisting. Do
not provide a generic shell or arbitrary Docker API proxy. - Use
configurable timeouts. - Handle host offline and container-not-found
cases gracefully. - Never execute an action based only on an untrusted
container ID without checking the registered host.

Do not implement arbitrary container creation, image pulling, volume
deletion, network changes, exec/shell access or host command execution
in the initial release.

## 5.10 Docker Compose application grouping

Group containers using Docker Compose labels, especially: -
`com.docker.compose.project` - `com.docker.compose.service` -
`com.docker.compose.container-number`

Application view: - Compose project name. - Host. - Services and
containers. - Running/total container count. - Overall health summary. -
Latest observed status. - Links to individual containers.

Define overall application health: - `unavailable` if host is offline or
data is stale. - `unhealthy` if any service/container is unhealthy or in
an error state. - `degraded` if some expected containers are not
running. - `healthy` if all observed project containers are running and
no health failure is reported. - `unknown` if insufficient information
exists.

Document that this is an observed status, not a full application-level
synthetic test.

## 5.11 Alerts and notifications

Initial built-in alert conditions: - Host offline. - Container stopped
unexpectedly (where detectable). - Container unhealthy. - CPU above
threshold. - Memory above threshold. - Disk usage above threshold. -
Restart count above threshold within a configured interval.

Alert rule fields: - Name. - Description. - Enabled. - Scope (all hosts,
selected hosts, or selected containers where appropriate). -
Metric/condition. - Threshold. - Evaluation window. - Severity: info,
warning, critical. - Cooldown/deduplication interval.

Alert lifecycle: - Firing. - Acknowledged. - Resolved.

Requirements: - Prevent duplicate alert storms. - Store alert
transitions. - Provide in-app alerts in the initial release. - Add
webhook and email notification interfaces; implement at least webhook
delivery if time allows. - Retry failed notification delivery with
bounded exponential backoff. - Never include agent credentials or
environment secrets in notifications. - Record acknowledgement actor and
time.

## 5.12 Historical metrics

Store time-series samples in PostgreSQL for the initial release.

Suggested retention defaults: - Raw samples: 7 days. - Aggregated
5-minute samples: 30 days. - Aggregated 1-hour samples: 180 days.

Make retention configurable. Implement a scheduled cleanup/aggregation
job. Ensure queries are indexed and bounded by time range.

Do not store every Docker stats payload forever. Design schema and
indexes for efficient writes and reads. If future scale requires a
dedicated time-series database, keep metric storage behind a repository
interface.

## 5.13 Settings and audit log

Settings: - Platform name. - Default timezone. - Agent heartbeat
interval/timeout. - Metric collection intervals. - Metric retention. -
Alert defaults.

Audit log events: - Login success/failure where appropriate. - User
creation/role change. - Host enrollment/removal. - Agent credential
rotation/revocation. - Container actions. - Alert acknowledgement. -
Settings changes.

Audit logs should be append-only through the application interface and
accessible to administrators.

------------------------------------------------------------------------

# 6. UI / UX Requirements

## 6.1 Design direction

Build a polished, professional infrastructure dashboard: - Dark theme as
the initial default, with a light theme if practical. - Neutral,
restrained color palette. - Clear typography and spacing. - Consistent
cards, tables, badges, dialogs and tooltips. - Responsive layout for
desktop and tablet. - Accessible keyboard navigation and contrast. -
Avoid excessive gradients, decorative animations and visual clutter.

## 6.2 Main navigation

``` text
ContainerWatch
├── Overview
├── Infrastructure
│   ├── All Hosts
│   └── Host Details
├── Containers
│   ├── All Containers
│   ├── Running
│   ├── Stopped
│   └── Unhealthy
├── Applications
├── Monitoring
│   ├── Resource Usage
│   └── Host Metrics
├── Logs Explorer
├── Alerts
│   ├── Active Alerts
│   └── Alert Rules
├── Audit Log
└── Settings
    ├── Users
    ├── Agent Management
    └── General
```

Hide or disable navigation items only when the feature is genuinely
unavailable; do not display non-functional pages as completed features.

## 6.3 Required UI states

Every data-driven page must handle: - Initial loading. - Empty state
with a useful next step. - Partial/stale data. - API error. - Permission
denied. - No results after filtering. - Offline host. - Missing metric
or unsupported metric.

Use consistent status colors and labels. Do not communicate status by
color alone.

------------------------------------------------------------------------

# 7. Data Model (Initial Proposal)

Use UUID primary keys where appropriate, UTC timestamps, foreign keys,
constraints, and indexes.

Suggested tables:

## users

-   id
-   email (unique)
-   password_hash
-   display_name
-   role
-   is_active
-   created_at
-   updated_at
-   last_login_at

## sessions

-   id
-   user_id
-   token_hash or session identifier
-   expires_at
-   created_at
-   revoked_at
-   user_agent (optional)
-   ip_address (optional; apply privacy-conscious retention)

## hosts

-   id
-   name
-   hostname
-   os
-   architecture
-   kernel_version
-   docker_version
-   agent_version
-   cpu_cores
-   total_memory_bytes
-   status
-   last_heartbeat_at
-   last_inventory_at
-   registered_at
-   updated_at
-   deleted_at (nullable)

## agent_credentials

-   id
-   host_id
-   credential_hash
-   created_at
-   expires_at (nullable)
-   last_used_at
-   revoked_at

## enrollment_tokens

-   id
-   token_hash
-   created_by
-   expires_at
-   consumed_at
-   created_at

## containers

-   id
-   host_id
-   docker_container_id
-   name
-   image
-   image_digest (nullable)
-   state
-   health_status
-   created_at_docker
-   started_at
-   finished_at
-   exit_code
-   restart_count
-   compose_project (nullable)
-   compose_service (nullable)
-   labels_json
-   ports_json
-   mounts_json
-   last_seen_at
-   unique(host_id, docker_container_id)

## host_metric_samples

-   id
-   host_id
-   sampled_at
-   cpu_percent
-   memory_used_bytes
-   memory_total_bytes
-   load_1
-   load_5
-   load_15
-   filesystem_summary_json (or normalized filesystem samples)

## container_metric_samples

-   id
-   container_id
-   sampled_at
-   cpu_percent
-   memory_used_bytes
-   memory_limit_bytes
-   network_rx_bytes
-   network_tx_bytes
-   block_read_bytes
-   block_write_bytes

## alerts

-   id
-   host_id (nullable)
-   container_id (nullable)
-   rule_id (nullable)
-   severity
-   status
-   title
-   description
-   fingerprint
-   first_seen_at
-   last_seen_at
-   acknowledged_by (nullable)
-   acknowledged_at (nullable)
-   resolved_at (nullable)

## alert_rules

-   id
-   name
-   description
-   enabled
-   scope_json
-   condition_type
-   threshold_json
-   evaluation_window_seconds
-   severity
-   cooldown_seconds
-   created_by
-   created_at
-   updated_at

## audit_events

-   id
-   actor_user_id (nullable)
-   host_id (nullable)
-   container_id (nullable)
-   event_type
-   outcome
-   details_json (redacted)
-   created_at

## notification_endpoints

-   id
-   name
-   type
-   config_encrypted
-   enabled
-   created_at
-   updated_at

## notification_deliveries

-   id
-   alert_id
-   endpoint_id
-   status
-   attempts
-   last_error_redacted
-   next_attempt_at
-   created_at
-   delivered_at

This schema is a starting point. Refine it as implementation details
become clear. Add indexes for host/time and container/time metric
queries, alert fingerprints, status filters, and foreign keys. Use
migrations for every schema change.

------------------------------------------------------------------------

# 8. API Design

Use versioned REST endpoints under `/api/v1`.

Example user-facing endpoints:

``` text
POST   /api/v1/auth/login
POST   /api/v1/auth/logout
GET    /api/v1/auth/me

GET    /api/v1/overview
GET    /api/v1/hosts
POST   /api/v1/hosts/enrollment
GET    /api/v1/hosts/{hostID}
PATCH  /api/v1/hosts/{hostID}
DELETE /api/v1/hosts/{hostID}
POST   /api/v1/hosts/{hostID}/rotate-credential

GET    /api/v1/hosts/{hostID}/containers
GET    /api/v1/containers
GET    /api/v1/containers/{containerID}
GET    /api/v1/containers/{containerID}/metrics
GET    /api/v1/containers/{containerID}/logs
POST   /api/v1/containers/{containerID}/actions

GET    /api/v1/applications
GET    /api/v1/applications/{applicationID}

GET    /api/v1/metrics/hosts
GET    /api/v1/metrics/containers

GET    /api/v1/alerts
POST   /api/v1/alerts/{alertID}/acknowledge
GET    /api/v1/alert-rules
POST   /api/v1/alert-rules
PATCH  /api/v1/alert-rules/{ruleID}
DELETE /api/v1/alert-rules/{ruleID}

GET    /api/v1/audit-events
GET    /api/v1/events/stream
```

Agent-only endpoints (authenticate with agent credentials, not user
sessions):

``` text
POST   /api/v1/agent/enroll
POST   /api/v1/agent/heartbeat
POST   /api/v1/agent/telemetry
POST   /api/v1/agent/inventory
POST   /api/v1/agent/command-result
GET    /api/v1/agent/commands
```

API requirements: - Validate all request bodies. - Use consistent JSON
response and error formats. - Return appropriate HTTP status codes. -
Apply pagination to list endpoints. - Apply limits to log and metric
queries. - Add request IDs. - Enforce authentication and authorization
middleware. - Rate-limit sensitive endpoints. - Document API using
OpenAPI. - Never accept a host ID from an agent unless it matches the
authenticated agent identity. - Avoid leaking internal errors, SQL
details, credentials or secrets.

------------------------------------------------------------------------

# 9. Agent Engineering Requirements

## 9.1 Runtime

-   Linux first; document supported distributions and minimum
    requirements.
-   Run as a dedicated unprivileged user where feasible.
-   Docker socket access may require elevated group permissions. Explain
    the security implications clearly.
-   Support systemd installation and Docker-based installation.
-   Provide graceful shutdown.
-   Provide structured logs.
-   Support configuration file and environment overrides.
-   Include `/version` or a version command.
-   Use a bounded worker model and context cancellation.

## 9.2 Docker access

-   Use the local Unix socket by default.
-   Do not expose Docker TCP ports.
-   Use the Docker Go SDK.
-   Collect container inventory and stats.
-   Collect logs only on demand, not continuously.
-   Handle Docker daemon restarts and socket errors.
-   Apply timeouts and bounded API calls.

## 9.3 Host metrics

Collect: - CPU utilization. - Memory total/used/available. - Filesystem
total/used/available per mount point. - Load averages. - Uptime. - OS,
architecture, kernel. - CPU core count.

Avoid collecting sensitive host data such as process command lines, user
accounts, arbitrary files or environment variables.

## 9.4 Telemetry payloads

Include: - `schema_version` - `agent_id` - `host_id` - `agent_version` -
`collected_at` - `sequence` or request identifier - host metrics -
container metrics/inventory as appropriate

Validate payload sizes and fields on the server. Support schema
evolution and reject unsupported major schema versions with a clear
error.

## 9.5 Reliability

-   Exponential retry with jitter.
-   Bounded local buffering only; do not allow unbounded disk growth.
-   Report dropped samples if local buffer limits are reached.
-   Handle clock skew and invalid timestamps.
-   Do not block the entire agent if one container metric fails.
-   Provide health status in heartbeat payload.

------------------------------------------------------------------------

# 10. Security Requirements

Security is a first-class requirement because the agent has access to
Docker, and Docker access can effectively grant root-equivalent control
over a host.

Mandatory controls: 1. Never expose unauthenticated Docker API access.
2. Never expose remote Docker TCP sockets as the normal architecture. 3.
Agent credentials must be unique per host, revocable and rotatable. 4.
Use HTTPS with certificate verification enabled. 5. Support custom CA
certificates for private deployments. 6. Consider mTLS as a hardened
deployment option. 7. Hash credentials at rest where possible; encrypt
notification secrets. 8. Enforce role-based authorization on every
sensitive backend endpoint. 9. Validate host/container relationships
before actions. 10. Allowlist container actions; never implement
arbitrary shell execution. 11. Redact credentials and sensitive values
from logs. 12. Use secure headers and a restrictive CORS policy. 13.
Protect authentication endpoints from brute force. 14. Validate and
limit request sizes. 15. Use parameterized SQL. 16. Keep dependencies
updated and run vulnerability checks in CI. 17. Provide non-root
container images where feasible. 18. Use read-only filesystem and
dropped Linux capabilities where practical. 19. Document Docker socket
permissions and the trust boundary. 20. Provide backup and restore
instructions for PostgreSQL.

Do not claim the platform is fully secure merely because it uses HTTPS
or tokens. Document the threat model and remaining limitations.

------------------------------------------------------------------------

# 11. Deployment Requirements

## 11.1 Central Docker Compose deployment

Provide a production-minded `docker-compose.yml` with: - frontend or
frontend served by a lightweight web server; - backend API; -
PostgreSQL; - persistent PostgreSQL volume; - health checks; - restart
policies; - internal network; - environment-based configuration.

Do not publish PostgreSQL to the public host interface by default. Only
expose the web entry point. Include an optional reverse proxy example
for TLS.

Provide: - `.env.example` - Dockerfiles with multi-stage builds -
health/readiness endpoints - database migration command or migration
container - persistent volume configuration - backup/restore
documentation - upgrade instructions

## 11.2 Agent deployment

Provide: - Docker-based agent installation example. - Native binary
installation instructions. - systemd service example. - Configuration
file example. - Upgrade and uninstall instructions.

The agent container must mount the Docker socket read-only where
technically possible, while documenting that read-only mounting does not
make Docker API operations harmless or fully read-only. If management
actions are enabled, the Docker API permissions still represent a
privileged trust boundary.

## 11.3 Configuration

Use environment variables for central service configuration. Document
every variable.

Examples: - `DATABASE_URL` - `APP_BASE_URL` - `APP_ENV` -
`SESSION_SECRET` or equivalent - `BOOTSTRAP_ADMIN_EMAIL` -
`BOOTSTRAP_ADMIN_PASSWORD` (only for initial setup; do not keep reusable
defaults) - `AGENT_HEARTBEAT_TIMEOUT` - `METRIC_RETENTION_DAYS` -
`LOG_LEVEL`

Do not commit real secrets.

------------------------------------------------------------------------

# 12. Observability of ContainerWatch Itself

The platform should be operable: - Structured JSON logs. - `/healthz`
liveness endpoint. - `/readyz` readiness endpoint checking required
dependencies. - Request IDs and latency logging. - Database connection
pool metrics/logging. - Agent ingestion success/failure counters. -
Background job status and error logs. - Graceful shutdown.

Do not make Prometheus mandatory for the first deployment, but keep the
backend design ready for an optional `/metrics` endpoint in a later
release.

------------------------------------------------------------------------

# 13. Testing Strategy

## Backend

-   Unit tests for business logic and metric calculations.
-   Authentication and role authorization tests.
-   Agent credential enrollment/rotation/revocation tests.
-   Telemetry validation tests.
-   Alert evaluation and deduplication tests.
-   API integration tests using a test PostgreSQL instance.
-   Container action authorization tests.
-   Pagination and query-limit tests.

## Agent

-   Unit tests for telemetry formatting.
-   Unit tests for host metric calculations.
-   Docker client error/retry tests.
-   Tests for backend outage and reconnection.
-   Tests for payload size and bounded buffering.
-   Use interfaces and fakes for Docker/system collectors where
    appropriate.

## Frontend

-   Component tests for key tables, cards, status badges and forms.
-   Authentication flow tests.
-   Empty/loading/error state tests.
-   Role-based UI tests.
-   Dashboard data rendering tests.

## End-to-end / manual smoke test

Document a test that: 1. Starts the central platform using Docker
Compose. 2. Completes initial admin setup. 3. Enrolls a Docker host. 4.
Starts the agent. 5. Verifies the host becomes online. 6. Verifies
containers appear. 7. Verifies CPU/memory values update. 8. Opens a
container details page. 9. Views recent logs. 10. Performs an authorized
restart of a disposable test container. 11. Verifies an audit event is
recorded. 12. Stops the agent and verifies the host becomes offline.

Never run destructive tests against a developer's real containers. Use a
dedicated test Compose project.

------------------------------------------------------------------------

# 14. Repository Structure

Use a monorepo:

``` text
containerwatch/
├── frontend/
│   ├── public/
│   ├── src/
│   │   ├── app/
│   │   ├── components/
│   │   ├── features/
│   │   ├── layouts/
│   │   ├── hooks/
│   │   ├── lib/
│   │   ├── services/
│   │   └── types/
│   ├── package.json
│   └── Dockerfile
│
├── backend/
│   ├── cmd/
│   │   └── server/
│   ├── internal/
│   │   ├── api/
│   │   ├── auth/
│   │   ├── config/
│   │   ├── hosts/
│   │   ├── agents/
│   │   ├── containers/
│   │   ├── metrics/
│   │   ├── applications/
│   │   ├── alerts/
│   │   ├── audit/
│   │   ├── database/
│   │   └── events/
│   ├── migrations/
│   ├── openapi/
│   ├── go.mod
│   └── Dockerfile
│
├── agent/
│   ├── cmd/
│   │   └── containerwatch-agent/
│   ├── internal/
│   │   ├── config/
│   │   ├── docker/
│   │   ├── collector/
│   │   ├── system/
│   │   ├── telemetry/
│   │   └── client/
│   ├── go.mod
│   └── Dockerfile
│
├── deployments/
│   ├── docker-compose.yml
│   ├── docker-compose.dev.yml
│   └── proxy/
│
├── docs/
│   ├── ARCHITECTURE.md
│   ├── SECURITY.md
│   ├── INSTALLATION.md
│   ├── AGENT.md
│   ├── API.md
│   ├── BACKUP_RESTORE.md
│   └── IMPLEMENTATION_PLAN.md
│
├── scripts/
├── .github/
│   └── workflows/
├── .env.example
├── Makefile
├── LICENSE
├── README.md
└── .gitignore
```

Adjust the exact structure if implementation benefits from a simpler
arrangement, but maintain clear separation between frontend, backend and
agent.

------------------------------------------------------------------------

# 15. Implementation Milestones

Implement in the following order. Keep each milestone independently
runnable.

## Milestone 0 --- Repository foundation

-   Inspect repository.
-   Initialize monorepo and documentation.
-   Add Makefile and environment example.
-   Add formatting/linting conventions.
-   Add GitHub Actions skeleton.
-   Add implementation checklist.

**Acceptance:** A new contributor can understand the repository and run
documented development commands.

## Milestone 1 --- Backend foundation

-   Go service and configuration.
-   PostgreSQL connection.
-   Versioned migrations.
-   Health and readiness endpoints.
-   Structured logging and request IDs.
-   Initial user/bootstrap authentication.
-   RBAC middleware.
-   OpenAPI baseline.

**Acceptance:** Backend starts locally, connects to PostgreSQL, migrates
schema and supports login/logout/current-user endpoints with tests.

## Milestone 2 --- Frontend foundation

-   React + TypeScript + Vite.
-   Tailwind setup.
-   Application layout and navigation.
-   Login page.
-   Protected routes.
-   API client and error handling.
-   Dashboard shell with real empty states.

**Acceptance:** User can log in and navigate a polished application
shell. No fake operational metrics.

## Milestone 3 --- Agent enrollment and host registration

-   One-time enrollment token flow.
-   Agent credential exchange.
-   Host registration and metadata.
-   Agent heartbeat.
-   Online/offline status calculation.
-   Host list and host details.

**Acceptance:** A real agent can enroll and cause its host to appear
online in the UI. Revoked credentials are rejected.

## Milestone 4 --- Docker and host collectors

-   Docker inventory collector.
-   Host metrics collector.
-   Container stats collector.
-   Telemetry ingestion and validation.
-   Container list/detail pages.
-   Host and container live status updates.

**Acceptance:** A real Docker host displays its containers and real
resource metrics. Unsupported metrics are shown as unavailable.

## Milestone 5 --- Historical monitoring

-   Metric persistence.
-   Time-series query endpoints.
-   Retention and aggregation job.
-   Host and container charts.
-   Time range filters.

**Acceptance:** Charts show persisted samples across page reloads and
respect retention/query limits.

## Milestone 6 --- Logs and safe container actions

-   On-demand log retrieval.
-   Bounded live log streaming.
-   Start/stop/restart/pause/unpause.
-   Confirmation dialogs.
-   Role checks.
-   Audit events.

**Acceptance:** Authorized users can view logs and perform supported
actions on a test container; unauthorized users cannot.

## Milestone 7 --- Applications and alerts

-   Docker Compose grouping.
-   Application health summary.
-   Alert rules.
-   Alert evaluation and deduplication.
-   In-app alerts and acknowledgement.
-   Webhook notifications if practical.

**Acceptance:** Compose applications group correctly and alert
conditions produce traceable alert lifecycle events.

## Milestone 8 --- Production readiness

-   Security review.
-   Resource and query limits.
-   Database backup/restore.
-   Docker Compose production deployment.
-   Agent systemd installation.
-   Upgrade documentation.
-   End-to-end smoke tests.
-   GitHub Actions CI.
-   Release workflow and versioning.
-   Screenshots and complete README.

**Acceptance:** A clean installation can be deployed by following
documentation, enrolled agents report real data, and all critical
workflows pass tests.

------------------------------------------------------------------------

# 16. Definition of Done

The project is not considered complete until:

-   [ ] Central platform runs using Docker Compose.
-   [ ] PostgreSQL data persists across restarts.
-   [ ] Initial administrator setup is documented and secure.
-   [ ] Users can authenticate and roles are enforced by the backend.
-   [ ] Multiple Docker hosts can be enrolled.
-   [ ] Each host uses a unique revocable agent credential.
-   [ ] Agents communicate outbound over verified HTTPS.
-   [ ] Hosts correctly transition online/offline.
-   [ ] Real Docker inventory is displayed.
-   [ ] Real host and container metrics are displayed.
-   [ ] Historical metrics persist and charts work.
-   [ ] Stale/missing metrics are not represented as zero.
-   [ ] Container logs are bounded and accessible to authorized users.
-   [ ] Supported container actions work and are audited.
-   [ ] Compose applications are grouped.
-   [ ] Alerts can fire, be acknowledged and resolve.
-   [ ] No arbitrary shell execution is exposed.
-   [ ] Secrets are not exposed in frontend/API/logs.
-   [ ] Database migrations and backup/restore are documented.
-   [ ] Backend, agent and frontend tests pass.
-   [ ] CI runs formatting, tests and builds.
-   [ ] README contains installation, architecture, screenshots, usage
    and troubleshooting.
-   [ ] Security limitations and Docker socket trust boundary are
    documented.

------------------------------------------------------------------------

# 17. README and Open-Source Release Expectations

The final README should include: - Project logo or simple branding. -
Short description and feature list. - Architecture diagram. -
Screenshots of the real running application. - Technology stack. -
Quick-start deployment instructions. - Agent installation/enrollment
instructions. - Configuration reference. - Security model and
limitations. - Backup/restore instructions. - Development setup. -
Testing commands. - Roadmap. - Contributing guide. - License.

Do not create fabricated screenshots. Capture screenshots only after the
UI is implemented and running.

Add: - MIT license. - Contribution guidelines. - Code of conduct if
appropriate. - Issue templates. - Pull request template. -
Release/versioning conventions.

------------------------------------------------------------------------

# 18. Future Enhancements (Not Required for Initial Release)

Keep these out of the initial critical path: - Prometheus remote write
or integration. - Grafana dashboards/export. - Multi-organization SaaS
mode. - Kubernetes monitoring. - Image vulnerability scanning. -
Container image update recommendations. - Cost estimation. - Advanced
anomaly detection. - Scheduled maintenance windows. - Custom
dashboards. - SSO/OIDC. - Additional notification integrations. -
Dedicated time-series database for larger deployments.

Do not implement these before the core monitoring workflow is reliable.

------------------------------------------------------------------------

# 19. First Task for Codex

Start by inspecting the current repository and then:

1.  Create `docs/IMPLEMENTATION_PLAN.md` from the milestones and
    acceptance criteria in this document.
2.  Create `docs/ARCHITECTURE.md` with the chosen architecture and trust
    boundaries.
3.  Create the initial monorepo directory structure.
4.  Add `.gitignore`, `.env.example`, and a root `Makefile`.
5.  Add a concise root README describing the project and current
    implementation status.
6.  Set up the initial GitHub Actions workflow for formatting, tests and
    builds.
7.  Do not attempt to implement every feature in one enormous change.
    Complete Milestone 0, report what changed and how it was verified,
    then proceed milestone by milestone.

At the end of each milestone, report: - What was implemented. -
Important files created/changed. - Commands executed. - Test/build
results. - Known limitations. - Next milestone.

**The priority is a secure, working end-to-end product with real
data---not a large collection of unfinished features.**
