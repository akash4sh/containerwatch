# HTTP API

The [OpenAPI contract](../backend/openapi/openapi.yaml) describes requests,
JSON responses, authentication, and errors.

| Method and path | Purpose | Access |
| --- | --- | --- |
| `GET /api/v1/hosts` | List hosts with status | Administrator, operator, viewer |
| `GET /api/v1/hosts/{hostID}` | Get one host | Administrator, operator, viewer |
| `POST /api/v1/hosts/enrollment` | Register a host and issue a token | Administrator |
| `PATCH /api/v1/hosts/{hostID}` | Update the display name | Administrator |
| `POST /api/v1/hosts/{hostID}/rotate-credential` | Revoke current access and issue a replacement token | Administrator |
| `POST /api/v1/hosts/{hostID}/revoke-agent` | Revoke the credential and any pending enrollment token | Administrator |
| `GET /api/v1/audit-events` | List host and agent audit events | Administrator |
| `POST /api/v1/agent/enroll` | Exchange a one-time token for a credential | Enrollment bearer token over HTTPS |
| `POST /api/v1/agent/heartbeat` | Refresh metadata and last seen | Agent bearer credential over HTTPS |

List endpoints accept `limit` and `offset` and return `next_offset`
when a subsequent page exists. All agent requests include schema version 1,
health, hostname, OS, architecture, and agent version. Status is derived
from credential or enrollment validity and server-side heartbeat age.
Browser mutations require the configured origin. The response envelope
uses `data` or `error` and includes a request ID. HTTP 204 has an empty body.


## Current telemetry

| Method and path | Purpose | Access |
| --- | --- | --- |
| `POST /api/v1/agent/telemetry` | Replace the latest authenticated host snapshot | Agent bearer credential over HTTPS |
| `GET /api/v1/hosts/{hostID}/telemetry` | Get the latest resource sample and Docker collection status | Administrator, operator, viewer |
| `GET /api/v1/containers` | Filter and page through latest Docker inventory and metrics | Administrator, operator, viewer |
| `GET /api/v1/containers/{containerID}` | Get current container metadata and metrics | Administrator, operator, viewer |
| `GET /api/v1/events/stream` | Receive SSE notifications to refresh infrastructure reads | Administrator, operator, viewer |

Telemetry routes use the agent credential to derive the host. The backend
checks schema version, sample age, size, and values before saving current
state. A newer snapshot replaces the latest sample atomically. SSE
notifications carry no inventory or credentials. Clients also refresh
periodically for heartbeat expiry and missed events.

## Historical monitoring and overview

| Method and path | Purpose |
| --- | --- |
| `GET /api/v1/hosts/{hostID}/metrics` | Historical host resource data |
| `GET /api/v1/containers/{containerID}/metrics` | Historical container resource data |
| `GET /api/v1/overview` | Current infrastructure totals, coverage, and weighted resources |

These endpoints use the existing administrator, operator, and viewer
session permissions. The overview exposes audit events only to
administrators. Use `host_id` to restrict overview counts and resource
summaries to one host.

History defaults to the last hour with automatic resolution. Supply
`from` and `to` together to select a custom RFC3339 window. Repeat the
`metric` parameter for each requested metric. A filesystem series uses
`filesystem_percent:<mount>`. Series return bucket timestamps, selected
values, and the actual display and source resolution. Missing values are
null. See the [history guide](HISTORY.md) for supported intervals and
retention behavior.
