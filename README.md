# ContainerWatch

ContainerWatch is a self-hosted platform for monitoring and managing Docker
hosts from a central dashboard. Its planned stack is React, TypeScript, Vite
and Tailwind CSS for the web app, Go for the API and Linux agent, and PostgreSQL
for storage. The central deployment will use Docker Compose.

**Current status:** Administrators can enroll a Linux agent over HTTPS, manage
host access, and review enrollment audit events. The dashboard displays host
metadata, heartbeat status, Docker inventory, and current host and container
resources. Historical charts and a live infrastructure overview are available.
Container details include recent and live logs. Administrators and operators
can run five audited lifecycle actions after a central administrator enables
`CONTAINER_ACTIONS_ENABLED`. Applications combine automatically discovered
Docker Compose groups and manual container memberships. Configurable alerts
include live in-app updates, acknowledgement, and incident history.

## Repository layout

| Directory | Purpose |
| --- | --- |
| [backend](backend/) | Go API, PostgreSQL migrations, and OpenAPI contract |
| [frontend](frontend/) | React web application |
| [agent](agent/) | Go agent for monitored Linux hosts |
| [deployments](deployments/) | Central Compose and reverse proxy configuration |
| [docs](docs/) | Architecture and milestone checklist |
| [scripts](scripts/) | Repository maintenance commands |

## Run locally with Docker Compose

The [Compose setup guide](deployments/README.md) covers starting the dashboard,
API, and PostgreSQL, then creating the first administrator. It also documents
the opt-in local HTTPS setup with a containerized agent.

For agent installation, HTTPS ingress requirements, and enrollment, see the
[agent guide](agent/README.md) and [security notes](docs/SECURITY.md).

## Development

Install Git, GNU Make, and Python 3 with its standard library. From the
repository root, run:

```sh
make help
make check
```

`make check` runs the repository formatting and environment template checks.
With Go 1.26.11 or newer, run `make backend-check` for Go formatting, vet,
unit tests, and a build. The [backend setup guide](backend/README.md) covers
starting PostgreSQL, applying migrations, creating the first administrator,
and running the API and database integration tests. The API contract lives
in [OpenAPI](backend/openapi/openapi.yaml).

For the dashboard, install the locked dependencies with `npm ci` in
`frontend/` and start Vite with `npm run dev`. Set the backend's
`APP_BASE_URL=http://localhost:5173` so browser authentication uses the
existing origin checks. See the [frontend guide](frontend/README.md) for
setup, browser verification, and production routing. From the root, run
`make frontend-check` for formatting, type checks, lint, tests, and the
production build.

Use UTF-8 and LF line endings. Follow [.editorconfig](.editorconfig) and
format Go files with `gofmt`.

Read the [product specification](ContainerWatch_Codex_Specification.md),
[architecture](docs/ARCHITECTURE.md), and
[implementation plan](docs/IMPLEMENTATION_PLAN.md) before contributing.

See [Historical monitoring](docs/HISTORY.md) for chart ranges, retention,
and dashboard aggregation rules.

See [Container operations](docs/CONTAINER_OPERATIONS.md) for role permissions,
runtime limits, and action and log troubleshooting.

See [Applications and alerts](docs/APPLICATIONS_ALERTS.md) for grouping rules, alert configuration, and troubleshooting.
