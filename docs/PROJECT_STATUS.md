# ContainerWatch production verification

Verified locally on 2026-12-08 using Docker Engine on Linux AMD64, PostgreSQL
17.12, and isolated production Compose projects. Compose v2.40.3 passed config validation, clean startup, and bootstrap.
The production ingress used a temporary certificate trusted by the test clients. The monitored
workload and its CPU load were disposable.

## Milestone status

| Milestone | Delivered |
| --- | --- |
| 0 | Repository foundation and development checks |
| 1 | Go API, PostgreSQL, migrations, authentication, and role checks |
| 2 | Authenticated React dashboard |
| 3 | Single-use agent enrollment, host registration, and heartbeats |
| 4 | Linux host and Docker inventory and telemetry |
| 5 | Retained history, rollups, historical charts, and live overview |
| 6 | Bounded Docker log streaming and audited lifecycle actions |
| 7 | Application grouping, alert rules, incident history, and in-app notifications |
| 8 | Production Compose, secret mounts, deployment and recovery guides, operational diagnostics, CI changes, and versioned artifacts. Hosted CI and live systemd validation remain pending |

One HTTPS gateway serves the React frontend and a private Go API. PostgreSQL
stores users and session hashes, hosts and agent credential hashes, current
inventory and telemetry, tiered metric history, application memberships,
alert transitions, and audit records. Linux agents connect outbound using
verified HTTPS and use a local Docker Unix socket. Production runtime
frontends and API containers run non-root. The deployment uses file-backed
secrets, SCRAM network authentication for PostgreSQL, secure browser
cookies, exact Origin validation for browser mutations, enforced
roles, bounded requests, and fixed Docker lifecycle operations.
The Docker socket remains a privileged trust boundary.

## Verification evidence

- Production Compose created a fresh database. The migration service
  completed, administrator setup succeeded, and HTTPS login produced Secure
  and HttpOnly cookies. The Go listener and database were private.
- A real agent enrolled and reported host metrics, Docker inventory, and
  historical samples. Verified recent logs, all five lifecycle actions,
  application discovery, correlated audit events, and an alert triggered by
  disposable CPU load. SSE refreshed the active alert count, and the
  incident resolved when the load ended.
- Restarted the API and PostgreSQL independently. Readiness returned 503
  during the database outage. Incident and metric history survived. An
  active incident kept the same ID across an evaluator restart. The
  agent recovered from a temporary API outage. An
  agent restart and a run without Docker socket access demonstrated offline,
  unavailable, and recovery behavior. PostgreSQL integration tests also
  covered pool exhaustion, expired and revoked credentials, delayed
  telemetry, retention, role checks, and uncertain operation outcomes.
- Backed up the live database and restored transactionally into a fresh
  production project. Verified restored readiness, administrator login,
  metric history, incident state, and audit records. The restore refused a
  populated target and a target with a running API.
- Headless Chrome verified production login, real log output, rendered
  historical charts, and resolved alerts. The README screenshot was
  captured from the disposable production deployment.
- `make check`, `make backend-check`, `make backend-integration`,
  `make agent-check`, the race-enabled Docker Engine integration test,
  and `make frontend-check` passed. Frontend checks ran 24 tests.
- Dependency scans for the Go modules and npm passed after updating the
  agent's affected transitive OpenTelemetry dependencies. The credential
  pattern scan and local GitHub Actions validation passed. Hosted workflows
  were not executed in this verification.
- The local release build produced versioned backend and frontend image
  archives and static Linux AMD64 and ARM64 agent binaries. Checksums
  verified. The AMD64 binary ran, and the ARM64 ELF architecture was
  checked. No public image or release was published. The systemd unit
  passed static verification against the built executable. Starting it as
  a native host systemd service was outside this environment.

## Performance and limits

On the disposable local deployment, 25 sequential authenticated HTTPS
requests per endpoint produced p95 latencies of **3.4 ms** for overview,
**3.4 ms** for container inventory, and **4.9 ms** for container history.
These are small-workload measurements without sustained concurrency.
A single quiet-period Docker snapshot showed about 3 MiB for the gateway,
81 MiB for the API, 49 MiB for PostgreSQL, and 8 MiB for the agent. These
measurements describe the test environment and do not size a deployment.
The deployment bounds concurrent telemetry decoding to four jobs.
The default PostgreSQL connection pool has ten connections.
Inventory reports include at most 256 containers per host sample, and
stream and history budgets are documented in the operational guides.

External email and webhook delivery, optional Prometheus exposition,
multi-instance lifecycle dispatch, sustained fleet-scale load testing, and
runtime testing on ARM64 are deferred. Production operators still need to
provision public or private-trust TLS, configure recurring off-host backups,
test disaster recovery periodically, and check hosted CI before publishing
a version. Image OS-package scanning is an operator or registry task.
