# Applications and alerts

## Group containers

The Applications page discovers Compose projects from authenticated Docker
inventory. The project identity includes the registered host ID and Compose
project label. Projects with identical names on different hosts stay distinct.
Each row shows services and links to current container details. Compose groups
are read-only and disappear when no unassigned containers remain in inventory.

Administrators can also create manual applications across registered hosts.
Adding a container claims it for the manual application and excludes it from
automatic grouping. Manual groups track a Compose replica by host, project,
service, and container-number label when all three labels are available.
Other containers are tracked by host plus the full Docker ID. A stopped
container stays associated. If an identity disappears, the association stays
visible as unavailable. For a standalone replacement or a changed Compose
identity, remove the old association and select the replacement. Deleting an
application removes its database memberships. Docker containers remain on
their hosts.

### Observed application health

| Status | Rule in priority order |
| --- | --- |
| Unknown | The group has no members |
| Unavailable | Any member is missing, offline, or has stale or unrecognized inventory |
| Unhealthy | Any available member is unhealthy or dead |
| Down | All members are created, exited, or otherwise counted as stopped |
| Degraded | At least one member is not running or is still starting its health checks |
| Healthy | Every member is running and no health failure is reported |

CPU is summed in percent of one core, memory in bytes, and network activity
in bytes per second. Summaries use available observations from running
members. A metric stays unavailable when it has no readings. Totals can
represent partial coverage when some members lack measurements.
An application summary reflects Docker observations. It does not run
synthetic application-level health checks.

## Configure alert rules

Administrators manage rules under **Alerts → Manage alert rules**. A rule can
target all resources of its type or one registered host or current container
ID. Rules have a name, description, condition, severity, enabled state,
evaluation duration, recovery margin, and cooldown. Severity labels
**info**, **warning**, and **critical** communicate operator-defined urgency.

| Condition | Measurement |
| --- | --- |
| Host offline | Heartbeat expiry for a previously enrolled host with a current credential. An online heartbeat clears the condition |
| Host CPU and memory | Current CPU and memory percentages |
| Host filesystem | Highest utilization among reported filesystems |
| Container failure | An exited or dead container with a nonzero exit code |
| Container unhealthy | A running container whose Docker health check reports unhealthy |
| Container restarting | Docker reports the restarting state |
| Container restart count increase | Current counter minus the oldest available raw sample from the past five minutes, tracked for the same container ID |
| Container CPU and memory | Current CPU percent of a core and memory percent of its reported limit |

A clean container exit is insufficient evidence of a failure. The restart
counter rule requires a historical baseline with a nondecreasing counter.
Host recovery resolves the offline alert and adds a recovery transition.

### Evaluation and state transitions

The backend evaluates rules every `ALERT_EVALUATION_INTERVAL` (default
`15s`, range `5s` to `5m`). A PostgreSQL advisory lock allows one evaluator
transaction at a time. Changes, observations, and lifecycle records commit
together. An evaluation is bounded to at most eight seconds and can open
at most 100 new incidents per tick. An installation can configure up to
64 rules. Missing or stale readings reset pending duration and leave
existing incidents unresolved. A fresh sample must reach the recovery
boundary to resolve an incident automatically.

Thresholds use strict above or below comparison. An above-threshold
alert recovers at or below threshold minus the recovery margin. A
below-threshold alert recovers at or above threshold plus the margin.
A cooldown can delay new incidents for the same rule and resource after
resolution. PostgreSQL enforces one active incident per rule and resource.

| Transition | Effect |
| --- | --- |
| Firing | A breach meets the evaluation duration |
| Acknowledged | An administrator or operator records acknowledgement. The incident still counts as active |
| Automatically resolved | A current measurement clears the recovery boundary |
| Manually resolved | An administrator closes the incident. The same condition must first recover before a new incident can fire |
| Rule evaluation settings change | Existing incidents resolve with a recorded reason, and observations start again |

Administrators can inspect the audit log. Viewers can browse applications
and alerts. The API enforces these permissions and validates the configured
origin for mutations. In-app notifications use the existing infrastructure
SSE invalidation event. Dashboards reload state after notifications and on
the periodic refresh fallback. Email and webhook delivery are deferred.
This milestone does not send credentials or infrastructure data to external
notification destinations.

## Troubleshooting

- Verify the agent is online and reports fresh inventory when an application
  is unavailable. Upgrade the agent to receive the Compose replica label.
- For a rule that does not fire, check its enabled state, scope, duration,
  cooldown, and the metric on the relevant host or container page.
- A removed or stale resource may leave an alert active until data returns.
  Administrators can manually resolve the alert or delete its rule.
- If the browser misses an infrastructure event, its next periodic refresh
  reloads the latest state. Check reverse-proxy SSE configuration if updates
  routinely wait for that refresh.

Migration `0006_applications_alerts.up.sql` adds applications and membership,
alert rules, observations, instances, and transition history. It also allows
audit events without a host and adds a resource ID for workspace events.
See the [API contract](../backend/openapi/openapi.yaml) for payloads.
