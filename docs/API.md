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

## Container logs and actions

| Method and path | Purpose | Access |
| --- | --- | --- |
| `GET /api/v1/containers/{containerID}/logs` | Stream recent or live logs | Administrator, operator, viewer |
| `POST /api/v1/containers/{containerID}/actions` | Execute a supported action when enabled | Administrator, operator |
| `POST /api/v1/agent/operations/poll` | Claim one host-bound job from a specified lane | Agent credential over HTTPS |
| `POST /api/v1/agent/operations/{jobID}/updates` | Publish log batches or an operation result | Assigned agent credential over HTTPS |

Log requests require the matching `host_id` query parameter. Use
`tail` to request recent lines. The default is 200 or the configured
maximum, whichever is lower. Use RFC3339 `since` and `until` timestamps
within the past 30 days. Omit `until` with `follow=true`. Docker applies
the filters to retained logs. The SSE `entries` event carries a JSON
array of entries with `timestamp`, `stream`, and `text`. A terminal
`end` event contains a JSON result string. An HTTP error before streaming
uses the normal error envelope. Streams can close without a terminal event
when a proxy, server, or browser disconnects.

Actions accept a JSON object containing `host_id` and `action`. Supported
values are `start`, `stop`, `restart`, `pause`, and `unpause`. An exact
Origin match is required. The container detail response reports the central
setting in `actions_enabled`. Use the existing request ID to correlate an
action response and its audit records.

| Result | Meaning |
| --- | --- |
| 200 | The assigned agent confirmed success |
| 400 | Invalid action, body, or identifier |
| 403 | Role, Origin, or installation settings forbid the operation |
| 404 | Container disappeared or the specified host/container pair is invalid |
| 409 | Docker rejected the action for the container's current state |
| 429 | Concurrent operation capacity was reached |
| 502 | Docker returned an operation error |
| 503 | Agent was offline or the action could not start before its deadline |
| 504 | The action was assigned and the outcome is uncertain. Check inventory before retrying |

See [container operations](CONTAINER_OPERATIONS.md) for limits, security
implications, and troubleshooting.

## Applications and alerts

Applications are available under `/api/v1/applications`. Read access is
shared across roles. Administrators maintain manual applications and
their `members` subresource. Application detail includes counts, resource
aggregates, observed state, and member inventory.

The `/api/v1/alert-rules` collection is administrator-only. Use PATCH
with the full rule payload to change the enabled state or configuration.
All roles can read `/api/v1/alerts` and individual alert histories. Use
`state=active` or `state=resolved` and an optional `severity` list filter.
Administrators and operators can POST to an alert's `acknowledge` route.
Only administrators can POST to its `resolve` route.

See [Applications and alerts](APPLICATIONS_ALERTS.md) for lifecycle and
calculation rules.
