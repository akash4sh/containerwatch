# Historical monitoring

The agent continues to send the same telemetry snapshots. Migration
`0004_history.up.sql` adds `metric_history` and its aggregation helper.
The current host and container tables keep their existing roles. A
snapshot transaction records compact metric values and state separately
from inventory. Each sample is keyed by resource, resolution, and UTC
timestamp. History stays readable by container UUID after it leaves
current inventory, until its rows expire. A delayed sample can update
history without changing the latest snapshot. Delayed container entries
with no current registered ID are skipped. Data collected before the
migration has no historical series.

## Retention and aggregation

| Variable | Default | Meaning |
| --- | --- | --- |
| `METRIC_RAW_RETENTION_DAYS` | 7 | Raw readings at the agent's sample cadence |
| `METRIC_5M_RETENTION_DAYS` | 30 | Five-minute UTC buckets |
| `METRIC_1H_RETENTION_DAYS` | 180 | Hourly UTC buckets |

Values are whole days in ascending order, from 1 through 365. Configure
them in the backend environment or Compose env file. The server prunes
expired buckets at startup and every minute in indexed batches of up to
5,000. Each cycle processes up to ten batches per tier and skips rows
locked by another transaction. A large backlog may take several cycles.

Rollups are maintained as part of ingestion. Each metric stores a sum
and an observation count, so merging buckets preserves sample weighting.
An absent value contributes neither a sum nor a count. Zero contributes
an observation. Container state and health store the latest observed
value within each bucket. Chart activity uses byte rates derived by the
agent. Stored cumulative byte readings are available through metric
selection and represent average counter readings across a bucket.

## API ranges and chart behavior

Choose **15 minutes**, **1 hour**, **6 hours**, **24 hours**, **7 days**,
or **30 days** on a host or container detail page. Use **Refresh
history** to advance the selected window. Chart timestamps are displayed
in local time. Missing observations leave gaps, and the tooltip shows
the exact returned bucket average. Filesystem charts let you select one
mount from the last known host sample. Old mounts can also be queried
directly by name through the API.

The API accepts RFC3339 UTC or offset timestamps and returns UTC buckets.
The window is half-open and spans at most 180 days. Resolution is chosen
automatically unless `interval` is supplied. Supported intervals are
15s, 30s, 1m, 5m, 15m, 30m, 1h, 2h, 6h, and 24h. Coarser windows use
rollups. The leading source bucket is omitted if it starts before the
window. The trailing bucket is included when its latest sample is within
the window. Queries return at most 600 display points with 12 selected metrics.
Ranges older than configured retention may include gaps or no results.
Indexed reads only scan the selected resource, tier, and time window.

## Dashboard overview

Host availability uses the existing heartbeat statuses. Pending,
expired, and revoked hosts appear under pending or inactive. The CPU
summary weights each fresh online host's CPU percent by its reported
cores. Memory divides the sum of used bytes by the sum of total bytes
for fresh online hosts with valid memory readings. Each resource shows
its own reporting host count. Stale, revoked, expired, offline, and
missing resource samples are excluded.

Container totals count last known inventory once per host and Docker ID.
Running counts running containers. Stopped counts exited or dead
containers. Other states include paused, created, restarting, and
unknown. Unhealthy is an independent health count. The overview shows
missing, partial, and stale inventory coverage. Container totals are
unavailable until at least one host reports inventory. Alerts remain
unavailable until alert collection exists. Recent audit activity is
visible to administrators. The dashboard uses SSE invalidations with a
periodic refresh fallback.

[HTTP API](API.md) · [Agent collection semantics](../agent/README.md)
