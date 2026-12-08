# Backend development

Use Go 1.26.11 or a newer supported version and a dedicated PostgreSQL
database. The integration tests target PostgreSQL 17.12.

## Start PostgreSQL

Use an existing local PostgreSQL instance with a dedicated database and
database role, or start a disposable instance with Docker. Run the following
in Bash from the repository root.

```bash
export POSTGRES_PASSWORD
POSTGRES_PASSWORD=$(openssl rand -hex 32)
CW_DB_CONTAINER=$(docker run --detach --rm --publish 127.0.0.1::5432 \
  --env POSTGRES_PASSWORD --env POSTGRES_DB=containerwatch \
  postgres:17.12@sha256:97fb53376be3e4fb1a8a61421daa69dcc3bf2fa39bda3259f5245f9a455af1a9)
CW_DB_ADDRESS=$(docker port "$CW_DB_CONTAINER" 5432/tcp)
export PGPASSWORD="$POSTGRES_PASSWORD"
export DATABASE_URL="postgresql://postgres@${CW_DB_ADDRESS}/containerwatch?sslmode=disable"
unset POSTGRES_PASSWORD
docker exec "$CW_DB_CONTAINER" pg_isready -U postgres -d containerwatch
```

Wait for PostgreSQL to finish initialization before running the migration.
The Docker example uses ephemeral data and disabled database TLS on loopback.
For a networked production database, use a dedicated role and a DSN with
`sslmode=verify-full` and the appropriate CA.

## Migrate, bootstrap, and serve

```bash
cd backend
export APP_ENV=development APP_BASE_URL=http://localhost:8080 HTTP_ADDR=127.0.0.1:8080
go run ./cmd/server migrate

read -r -p 'Administrator email: ' BOOTSTRAP_ADMIN_EMAIL
read -r -s -p 'Administrator password: ' BOOTSTRAP_ADMIN_PASSWORD
printf '\n'
export BOOTSTRAP_ADMIN_EMAIL BOOTSTRAP_ADMIN_PASSWORD
go run ./cmd/server bootstrap-admin
unset BOOTSTRAP_ADMIN_EMAIL BOOTSTRAP_ADMIN_PASSWORD

go run ./cmd/server serve
```

Use a unique password of at least 15 characters. Bootstrap commits the
administrator and the installation marker in one transaction. Subsequent
attempts fail, including after removal of the original user. Supply bootstrap
secrets only to the one-time command. Run `migrate` as a deployment step with
a role that owns the schema. Migrations are embedded, transactional, and
forward-only. The server checks the migration ledger at startup and on
readiness probes.

In a second shell, verify the server with
`curl -fsS http://localhost:8080/healthz` and
`curl -fsS http://localhost:8080/readyz`. The
[OpenAPI contract](openapi/openapi.yaml) describes login, logout, and the
current-user route. Send the exact configured origin in the `Origin` header
on login and logout, and preserve the issued cookie for authenticated
requests. Login and current-user responses include the user and role.
Logout returns HTTP 204 and revokes the cookie's server-side session.

Stop the server with Ctrl-C. If you started the disposable container above,
stop it with `docker stop "$CW_DB_CONTAINER"`.

## Configuration

| Variable | Default or requirement |
| --- | --- |
| `DATABASE_URL` | Required PostgreSQL connection string. |
| `HTTP_ADDR` | `127.0.0.1:8080`. Set `:8080` for a container behind a private reverse proxy network. |
| `APP_ENV` | `production`. Use `development` for loopback-only HTTP. |
| `APP_BASE_URL` | Required public HTTPS origin in production. Defaults to `http://localhost:8080` in development. |
| `SESSION_TTL` | `12h`. Allowed range is `1m` through `168h`. |
| `LOG_LEVEL` | `info`. Accepts Go slog level names. |
| `BOOTSTRAP_ADMIN_EMAIL` | Initial administrator email. Pass only to `bootstrap-admin`. |
| `BOOTSTRAP_ADMIN_PASSWORD` | Initial administrator password. Pass only to `bootstrap-admin`. |
| `AGENT_HEARTBEAT_TIMEOUT` | `120s`. Allowed range is `15s` through `1h`. |
| `TEST_DATABASE_URL` | Dedicated database connection for integration tests. |

Export variables or inject them with your process manager. The
[environment example](../.env.example) provides development settings.

Terminate TLS at the production reverse proxy and keep the backend listener
private. Production uses a Secure host-only session cookie with HttpOnly and
SameSite=Lax. The server stores only a hash of the opaque token and checks the
session's expiry, revocation, and account status on each authenticated
request.

The login limiter is per backend instance. It permits 10 attempts per direct
peer and 120 total attempts per minute, with at most two concurrent password
checks. Clients behind one proxy share its peer allowance because the backend
ignores forwarded address headers.

## Tests and builds

Run from the repository root.

```bash
make check
make backend-check
# Set TEST_DATABASE_URL to a disposable PostgreSQL database before running:
make backend-integration
```

The integration test creates and removes a randomly named schema, so the
test role needs permission to create schemas. The suite exercises
connectivity, clean and concurrent migration, concurrent one-time bootstrap,
valid and invalid login, role checks, session rotation, expiry, logout and
revocation, and readiness when the database is unavailable.

For agent enrollment behind TLS termination, run the Go API on a private
loopback listener in production mode. The HTTPS proxy on that host must
replace `X-Forwarded-Proto` with the observed scheme and preserve the
browser origin header. See the [trust boundary](../docs/SECURITY.md).
