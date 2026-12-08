# Agent enrollment security

Administrators can register a host, rename it, and revoke or rotate its
agent access. Operators and viewers can read host metadata. Host and
credential mutations require an authenticated administrator session and
a matching origin. Only administrators can read the audit trail.

Agent requests use bearer authorization over verified HTTPS. A host-bound
token has 256 random bits and expires after 15 minutes. Enrollment consumes
the token and stores the credential hash in one PostgreSQL transaction.
The database retains SHA-256 digests of both secrets. The agent receives
its 90-day credential only in the enrollment response and stores it in
a private file. Host reads and audit responses contain metadata only.
No agent-supplied host identifier is accepted on heartbeat.

Access changes and heartbeat authentication serialize on the registered
host. Rotation immediately invalidates its previous credential and unused
enrollment token, then issues a replacement token for the same host.
Revocation invalidates both without creating a replacement. Successful
changes write audit events in the same transaction. Only one agent
credential can be active for a registered host. Hostnames can be shared
by different machines, so separate administrator registrations are
separate identities.

The inbound agent API accepts native TLS or a single
`X-Forwarded-Proto: https` header from a loopback peer in production mode.
Keep the Go listener loopback-only and have the HTTPS reverse proxy replace
the header using the observed transport. Treat local users and processes
that can connect to the private backend as part of this trust boundary.
Configure the proxy and logging pipeline to omit Authorization headers and
request bodies. Enrollment rate limits apply per backend instance and
direct peer, so agents sharing a proxy also share its allowance.

An attacker who obtains the token before it is consumed can enroll the
host. An attacker who copies the credential can impersonate that host
until its access is revoked or expires. Protect the state directory and
rotate immediately if either secret is disclosed. Host metadata remains
agent-reported. The Docker socket can confer root-equivalent control.
Agent enrollment requires no socket access.

## Container operation security

Only administrator and operator sessions can start, stop, restart, pause,
or unpause a container. The API requires explicit installation opt-in,
a matching request Origin, and matching host/container inventory. Job
claims and results use the enrolled host's current agent credential.
Administrators can review correlated request and outcome audit events.

Read-only users can view Docker logs. Logs may contain secrets from the
monitored application and should be treated as sensitive. ContainerWatch
redacts recognized agent and enrollment tokens before streaming them.
Keep application logs free of secrets at source. Restrict the host's Unix
socket to the trusted agent. See [container operations](CONTAINER_OPERATIONS.md)
for the full role matrix and failure behavior.

## Production boundaries

The production Compose file requires an HTTPS origin and loads PostgreSQL
and bootstrap passwords from mounted files. Place those files in a private
directory outside source control. The bootstrap secret is only mounted on the
setup service. PostgreSQL uses SCRAM for network password authentication on the
internal network. The API is non-root and listens on gateway loopback. The
gateway runs as non-root and overwrites the forwarding protocol header.
Public HTTPS responses include HSTS, a restrictive browser CSP, and
anti-sniffing and referrer headers.

The application uses Argon2id for passwords and stores digests of session
and agent tokens. The backend enforces role checks independently of the UI.
Request bodies, telemetry concurrency, log streaming, and lifecycle work
are bounded. The browser uses same-origin cookies and exact Origin checks
protect mutations. Login and enrollment throttles key on the direct peer,
so users and agents behind the same gateway share a rate allowance. TLS trust and agent identity files remain the
responsibility of the host administrator.

Treat the entire enrolled host as trusted by the central platform for its
reports. A compromised nginx container or Docker administrator can bypass
parts of the deployment boundary. Keep central and agent host access
restricted, and treat application logs and backups as sensitive. The
repository credential pattern check and dependency scans provide limited
coverage and should be supplemented by the operator's image and registry
scanning processes.
