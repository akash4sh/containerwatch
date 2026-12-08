# Implementation plan

Complete milestones in order. Record commands, outcomes, and remaining
verification before marking each milestone complete. See the
[product specification](../ContainerWatch_Codex_Specification.md) for
full requirements and the release definition of done.

## Milestone 0 — Repository foundation

- [x] Inspect repository.
- [x] Initialize monorepo and documentation.
- [x] Add Makefile and environment example.
- [x] Add formatting/linting conventions.
- [x] Add GitHub Actions skeleton.
- [x] Add implementation checklist.

**Acceptance:** A new contributor can understand the repository and run
documented development commands.

**Verification.** `make help`, `make check`, and `git diff --check` passed.
A fresh repository snapshot also passed `make check` and staged whitespace
checks. The GitHub Actions workflow parsed locally. Its first hosted run
is pending. Component builds start with Milestone 1.

## Milestone 1 — Backend foundation

- [x] Go service and configuration.
- [x] PostgreSQL connection.
- [x] Versioned migrations.
- [x] Health and readiness endpoints.
- [x] Structured logging and request IDs.
- [x] Initial user/bootstrap authentication.
- [x] RBAC middleware.
- [x] OpenAPI baseline.

**Acceptance:** Backend starts locally, connects to PostgreSQL, migrates
schema and supports login/logout/current-user endpoints with tests.

**Verification.** `make check`, `make backend-check` (gofmt check,
`go vet`, tests, and build), and `make backend-integration` passed. The
integration suite ran with the race detector against PostgreSQL 17.12
and exercised clean and concurrent migrations, readiness on schema
drift and unavailable connections, bootstrap, session expiry and
revocation, authentication, and RBAC. A compiled-server smoke test
passed migration, bootstrap, HTTP auth and health checks, and graceful
shutdown. The OpenAPI references and CI configuration parsed locally.
`govulncheck` found no vulnerabilities. The hosted CI run is pending.

**Scope.** The initial migration covers users, sessions, and installation
state. Monitoring schemas follow with their features. Login limits apply
per API instance and per direct peer, including a shared reverse proxy.

## Milestone 2 — Frontend foundation

- [x] React + TypeScript + Vite.
- [x] Tailwind setup.
- [x] Application layout and navigation.
- [x] Login page.
- [x] Protected routes.
- [x] API client and error handling.
- [x] Dashboard shell with real empty states.

**Acceptance:** User can log in and navigate a polished application
shell. No fake operational metrics.

**Verification.** A clean `npm ci`, `make frontend-check` (Prettier,
strict TypeScript, ESLint, 10 tests, production build), `make check`,
`make backend-check`, and `make backend-integration` passed. Chrome
verified the Vite development server and production build with the Go
API and PostgreSQL 17.12. The smoke test covered CLI administrator
setup, login, current-user restoration, logout, session expiration,
protected routes for all roles, mobile navigation, and API recovery.
An HTTPS run verified the Secure HttpOnly cookie and rejection of a
mismatched origin. The frontend CI job passed local structure checks.

**Scope.** The setup page guides the existing CLI bootstrap. Dashboard
metrics and monitoring sections show unavailable states until their
APIs exist. The production routing example is documented in the frontend
guide. Hosted CI and the full Compose deployment remain pending.

## Milestone 3 — Agent enrollment and host registration

- [x] One-time enrollment token flow.
- [x] Agent credential exchange.
- [x] Host registration and metadata.
- [x] Agent heartbeat.
- [x] Online/offline status calculation.
- [x] Host list and host details.

**Acceptance:** A real agent can enroll and cause its host to appear
online in the UI. Revoked credentials are rejected.

**Verification.** Repository checks, Go formatting and vet, agent race
tests and build, backend unit and race-enabled integration tests, and 11
frontend tests and the production build passed. Both migrations applied
to clean PostgreSQL 17.12. Integration tests covered role permissions,
token expiry and concurrent reuse, invalid and expired credentials,
rotation, revocation, heartbeat freshness, and audit events. Chrome and
the compiled Linux agent verified enrollment, online/offline status,
rotation, and revocation through an HTTPS proxy with a private test CA.
The existing local Compose build passed its login and restart checks.

**Scope.** Credential rotation requires one-time re-enrollment on the
host. Agents require HTTPS ingress. The loopback HTTP Compose setup
serves browser development. Hosted CI and a systemd deployment remain
to be exercised.

## Milestone 4 — Docker and host collectors

- [x] Docker inventory collector.
- [x] Host metrics collector.
- [x] Container stats collector.
- [x] Telemetry ingestion and validation.
- [x] Container list/detail pages.
- [x] Host and container live status updates.

**Acceptance:** A real Docker host displays its containers and real
resource metrics. Unsupported metrics are shown as unavailable.

**Verification.** Repository, agent, backend, and frontend checks passed,
including Go formatting and vet, agent race tests, 11 frontend tests, and
production builds. Clean PostgreSQL 17.12 migrations and race-enabled
integration tests verified credential scoping, validation, duplicate
handling, and stale inventory retention. A compiled Linux agent collected
real Docker and host metrics over HTTPS. Chrome verified live SSE
notifications, inventory filtering, and host and container rendering.
Stopping the disposable workload preserved its ID and cleared its
current resource usage.

**Scope.** PostgreSQL retains the latest snapshot. Hosts and Containers
show current data. Overview totals and historical monitoring remain
pending. Collection is capped at 256 containers per host and reports
partial inventory beyond that limit.

## Milestone 5 — Historical monitoring

- [x] Metric persistence.
- [x] Time-series query endpoints.
- [x] Configurable retention and incremental rollups.
- [x] Host and container charts.
- [x] Time range filters.
- [x] Live infrastructure overview with real counts and weighted resource totals.

**Acceptance:** Charts show persisted samples across page reloads and
respect retention/query limits.

**Verification.** Repository checks, Go formatting and vet, agent race
tests, backend unit and race-enabled integration tests, and 13 frontend
tests and the production build passed. Clean PostgreSQL 17.12 migration
and integration tests covered duplicates, delayed samples, missing
readings, retention, permissions, and stale and weighted overview data.
The HTTPS Compose test used a real agent and CPU-limited Docker workload.
All six historical ranges returned real samples for both resource types,
the overview matched Docker inventory, and Chrome rendered the charts and
received SSE updates. A 15-minute query over a fixture with 96,060 seeded
rows used the history primary-key index and returned 60 buckets in
0.192 ms of PostgreSQL execution time.

## Milestone 6 — Logs and safe container actions

- [x] On-demand log retrieval.
- [x] Bounded live log streaming.
- [x] Start/stop/restart/pause/unpause.
- [x] Confirmation dialogs.
- [x] Role checks.
- [x] Audit events.

**Acceptance:** Authorized users can view logs and perform supported
actions on a test container; unauthorized users cannot.

Verification on 2026-12-04 passed repository checks, Go formatting, vet,
agent tests with the race detector, backend unit and PostgreSQL integration
tests, and 18 frontend tests and the production build. Migration 0005
applied to a clean PostgreSQL schema. A real Linux agent enrolled over
verified HTTPS, streamed live and historical Docker logs, and ran all five
actions on a disposable container. Verification covered bounded retrieval,
cancellation, invalid actions, role and target checks, timeouts, an uncertain
result, and correlated success and failure audit events. Chrome confirmed
the dialog and inventory refresh, follow and pause/resume, viewer
permissions, historical chart rendering, and infrastructure SSE.

## Milestone 7 — Applications and alerts

- [x] Docker Compose grouping.
- [x] Application health summary.
- [x] Alert rules.
- [x] Alert evaluation and deduplication.
- [x] In-app alerts and acknowledgement.
- [ ] Webhook notifications if practical. External delivery is deferred.

**Acceptance:** Compose applications group correctly and alert
conditions produce traceable alert lifecycle events.

Verification on 2026-12-05 passed repository checks, Go formatting, vet,
backend and agent tests, race-enabled PostgreSQL integration tests, the
Docker Engine integration test, and 24 frontend tests and the production
build. Migration 0006 applied to a clean PostgreSQL database. An enrolled
Linux agent reported real Compose inventory over HTTPS. Stopping and
starting a container degraded and recovered its application. A real
container CPU load fired and resolved an alert, with acknowledgement,
transition history, and SSE overview updates verified. Browser smoke
checks covered live application membership, alert history, rule
management, and viewer permissions.

## Milestone 8 — Production readiness

- [x] Security review.
- [x] Resource and query limits.
- [x] Database backup/restore.
- [x] Docker Compose production deployment.
- [ ] Agent systemd installation. Unit verified statically. Native service startup awaits a systemd test host.
- [x] Upgrade documentation.
- [x] End-to-end smoke tests.
- [ ] GitHub Actions CI. Local checks and workflow lint passed. Hosted run is pending.
- [x] Release workflow and versioning.
- [x] Screenshots and complete README.

**Acceptance:** A clean installation can be deployed by following
documentation, enrolled agents report real data, and all critical
workflows pass tests.


Local verification on 2026-12-08 covered HTTPS startup with a fresh
database, administrator bootstrap, real agent telemetry, all five
container actions, alerts and SSE, isolated service recovery, and a
successful database restore. Go, PostgreSQL, Docker Engine, frontend,
security, and release artifact verification are recorded in the
[project status report](PROJECT_STATUS.md).
