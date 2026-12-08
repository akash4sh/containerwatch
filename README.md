# ContainerWatch

ContainerWatch is a self-hosted Docker infrastructure monitoring platform.
Its dashboard uses React, TypeScript, Vite, and Tailwind CSS. The API and Linux
agent are written in Go, with PostgreSQL for persistent inventory, metrics,
rules, and audit records.

**Current status:** Administrators can enroll a Linux agent over HTTPS, manage
host access, and review enrollment audit events. The dashboard displays host
metadata, heartbeat status, Docker inventory, and current host and container
resources. Historical charts and a live infrastructure overview are available.
Container details include recent and live logs. Administrators and operators
can run five audited lifecycle actions after a central administrator enables
`CONTAINER_ACTIONS_ENABLED`. Applications combine automatically discovered
Docker Compose groups and manual container memberships. Configurable alerts
include live in-app updates, acknowledgement, and incident history.

## Production quick start

Prepare Docker Engine with Docker Compose v2, an HTTPS certificate and
hostname, and a private directory for deployment credentials. Follow the
[production installation guide](docs/PRODUCTION.md) to start the stack and
bootstrap the first administrator, then [install and enroll a Linux agent](agent/README.md).
See the [backup and restoration guide](docs/BACKUP.md) before upgrading.

The central HTTPS gateway serves the frontend and forwards API traffic to
a private loopback listener. PostgreSQL runs on an internal Docker network.
Linux agents monitor their local Docker Unix sockets and connect outbound
to the HTTPS gateway. Docker socket access is privileged. See the
[security model](docs/SECURITY.md) and [architecture](docs/ARCHITECTURE.md).

![Container details showing Docker log output from a disposable production smoke test](docs/images/production-container.png)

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

For versioned binaries and images, see the [release procedure](docs/RELEASING.md).

## Contributing and license

See the [contribution guide](CONTRIBUTING.md). ContainerWatch is licensed
under the [MIT License](LICENSE).

See the [production verification report](docs/PROJECT_STATUS.md) for tested workflows, limits, and outstanding checks.
