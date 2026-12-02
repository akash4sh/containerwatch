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
settings. This setup is for local use. The production deployment with HTTPS
is part of Milestone 8. To enroll an agent now, follow the HTTPS ingress
example in the [agent guide](../agent/README.md).
