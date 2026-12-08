# Run ContainerWatch with Docker Compose

The root [Compose file](../compose.yaml) runs the current dashboard, Go API,
and PostgreSQL. Use Docker Engine or Docker Desktop with Docker Compose and
run these commands from the repository root.
On an installation with the standalone `docker-compose` command, use it in
place of `docker compose` in the examples.

## Start the stack

Create a local environment file on the first run. Keep this file for
subsequent starts so the database password stays consistent.

```bash
(umask 077; set -o noclobber; printf 'POSTGRES_PASSWORD=%s\n' "$(openssl rand -hex 32)" > .env.compose)
docker compose --env-file .env.compose up -d --build
```

The migration service waits for PostgreSQL and exits after applying the
versioned migrations. Check readiness at `http://localhost:5173/readyz`.

## Create the first administrator

Run this once per database after the stack is ready. Set
`BOOTSTRAP_ADMIN_EMAIL` and `BOOTSTRAP_ADMIN_PASSWORD` in `.env.compose`
or export them in your shell. The password must be at least 15 characters.
To keep the password out of your shell history and avoid storing it in
`.env.compose`, use these prompts:

```bash
read -r -p 'Administrator email: ' BOOTSTRAP_ADMIN_EMAIL
read -r -s -p 'Administrator password: ' BOOTSTRAP_ADMIN_PASSWORD
printf '\n'
export BOOTSTRAP_ADMIN_EMAIL BOOTSTRAP_ADMIN_PASSWORD
docker compose --env-file .env.compose run --rm --no-deps -T bootstrap
unset BOOTSTRAP_ADMIN_EMAIL BOOTSTRAP_ADMIN_PASSWORD
```

If you set both variables in `.env.compose`, run only the Compose command.
Remove the bootstrap variables from the file after the command succeeds.
The saved account persists in PostgreSQL.

Open **http://localhost:5173** and sign in using the account you created.
Use `localhost` as the hostname so the browser origin matches the API
configuration. If port 5173 is in use, add `CONTAINERWATCH_PORT=5174` to
`.env.compose` and open `http://localhost:5174` after starting the stack.

## Stop and restart

```bash
docker compose --env-file .env.compose down
docker compose --env-file .env.compose up -d
```

The named PostgreSQL volume preserves the administrator and other database
state across these commands. Only the loopback web entry point is published.
The web proxy forwards API traffic across the shared container loopback
interface, so the Go API can enforce its existing local HTTP and origin
settings. This setup is for local use. For a public installation, follow the [production deployment guide](../docs/PRODUCTION.md).

## Local HTTPS and a Dockerized agent

On a Linux Docker host, the [local agent override](../compose.local-agent.yaml)
serves the dashboard and API over HTTPS on the same loopback port, 5173 by
default. The agent connects to that proxy inside the Compose project. Run
the following in Bash from the repository root. Reuse your existing
`.env.compose` or create one using the first-run command above.

Generate a localhost certificate once. The private key stays in the ignored
`.local-tls` directory. Reuse the existing pair on subsequent starts.

```bash
if [ ! -d .local-tls ]; then
  (umask 077
   mkdir .local-tls &&
   openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj /CN=localhost \
     -addext 'subjectAltName=DNS:localhost,DNS:web' \
     -keyout .local-tls/localhost.key -out .local-tls/localhost.crt &&
   chmod 644 .local-tls/localhost.crt)
fi

```

Set these values in `.env.compose` alongside the existing database
password. Replace the example IDs with the output of `id -u`, `id -g`,
and `stat -c '%g' /var/run/docker.sock`, respectively.

```dotenv
CW_TLS_UID=1000
CW_TLS_GID=1000
CW_DOCKER_GID=999
CW_DOCKER_SOCKET=/var/run/docker.sock
CW_AGENT_HOSTNAME=local-docker
CW_AGENT_HEARTBEAT_INTERVAL=30s
CW_AGENT_TELEMETRY_INTERVAL=15s
```

Compose also supports a file named `.env` by default. The commands below
use `.env.compose` explicitly so these settings stay separate from
native development. The agent's internal HTTPS URL, CA path, and state
directory are set by the override.

```bash
cw() { docker compose --env-file .env.compose -f compose.yaml -f compose.local-agent.yaml "$@"; }
cw up -d --build
cw build agent
```

For a fresh database, use `cw run --rm --no-deps -T bootstrap` with the
administrator variables from the setup section. Open
**https://localhost:5173** using your configured port. For the browser
test, trust the generated certificate in your test browser or accept the
certificate warning for this local URL. The agent verifies the same
certificate using its mounted trust file.

Sign in, choose **Hosts → Add host**, and copy the one-time token. Enroll
the agent once, then start it. You can set
`CW_AGENT_ENROLLMENT_TOKEN` temporarily in `.env.compose`, run
`cw run --rm --no-deps -T agent-enroll`, then remove the token from the
file and run `cw up -d agent`. Only the enrollment service gets the
token. To keep the token out of the file, use this prompt:

```bash
read -r -s -p 'Enrollment token: ' CW_AGENT_ENROLLMENT_TOKEN
printf '\n'
export CW_AGENT_ENROLLMENT_TOKEN
cw run --rm --no-deps -T agent-enroll
unset CW_AGENT_ENROLLMENT_TOKEN
cw up -d agent
cw logs -f agent
```

Check **Hosts** for the agent's online status and **Containers** for
Docker inventory. CPU and rate metrics need two samples. The named
`agent-state` volume retains the identity across container restarts.
Use `cw --profile agent down` to stop the stack while retaining the
database and identity.

Access to a rootful Docker socket is root-equivalent. The read-only
socket mount does not restrict Docker API operations. The agent runs
without published ports and uses its own container mount namespace.
Use the native agent when you need the host's full filesystem view.
[Agent guide](../agent/README.md)
