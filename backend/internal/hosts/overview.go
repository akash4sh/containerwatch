package hosts

import (
	"context"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/history"
)

type Overview struct {
	TotalHosts         int            `json:"total_hosts"`
	OnlineHosts        int            `json:"online_hosts"`
	OfflineHosts       int            `json:"offline_hosts"`
	OtherHosts         int            `json:"other_hosts"`
	InventoryHosts     int            `json:"inventory_hosts"`
	StaleInventories   int            `json:"stale_inventories"`
	PartialInventories int            `json:"partial_inventories"`
	TotalContainers    *int           `json:"total_containers"`
	Running            *int           `json:"running_containers"`
	Stopped            *int           `json:"stopped_containers"`
	Unhealthy          *int           `json:"unhealthy_containers"`
	OtherContainers    *int           `json:"other_containers"`
	CPU                *float64       `json:"cpu_percent"`
	Memory             *float64       `json:"memory_percent"`
	CPUHosts           int            `json:"cpu_hosts"`
	MemoryHosts        int            `json:"memory_hosts"`
	CollectedAt        *time.Time     `json:"collected_at"`
	HostResources      []HostResource `json:"host_resources"`
}

type HostResource struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Status string   `json:"status"`
	CPU    *float64 `json:"cpu_percent"`
	Memory *float64 `json:"memory_percent"`
}

func (s *Store) History(ctx context.Context, q history.Query, resolution int) (history.Series, error) {
	var exists bool
	sql := "SELECT EXISTS(SELECT FROM hosts WHERE id = $1)"
	if q.Kind == "container" {
		sql = `SELECT EXISTS(SELECT FROM containers WHERE id = $1) OR
			EXISTS(SELECT FROM metric_history WHERE kind = 'container' AND subject_id = $1)`
	}
	if err := s.pool.QueryRow(ctx, sql, q.ID).Scan(&exists); err != nil {
		return history.Series{}, err
	}
	if !exists {
		return history.Series{}, ErrNotFound
	}
	return history.Read(ctx, s.pool, q, resolution)
}

func (s *Store) Overview(ctx context.Context, host string) (Overview, error) {
	var result Overview
	err := s.pool.QueryRow(ctx, `WITH statuses AS (
		SELECT h.id, h.display_name, `+hostStatus+` AS status `+hostJoins+`
		WHERE ($2 = '' OR h.id = nullif($2,'')::uuid)
	), samples AS (
		SELECT h.*, t.inventory_at, t.collected_at, t.complete, t.docker,
			(`+stale+` OR h.status <> 'online') AS stale,
			(t.host_metrics->>'cpu_percent')::numeric AS cpu,
			(t.host_metrics->>'cpu_cores')::numeric AS cores,
			(t.host_metrics->>'memory_total_bytes')::numeric AS total_memory,
			(t.host_metrics->>'memory_available_bytes')::numeric AS available
		FROM statuses h LEFT JOIN host_telemetry t ON t.host_id = h.id
		LEFT JOIN agent_credentials a ON a.id = t.credential_id
	), fresh AS (
		SELECT id, display_name, status,
			CASE WHEN NOT stale AND cores > 0 THEN cpu END AS cpu,
			CASE WHEN NOT stale AND total_memory > 0 AND available IS NOT NULL THEN total_memory-available END AS used,
			cores, total_memory
		FROM samples
	), inventory AS (
		SELECT count(*) AS total, count(*) FILTER (WHERE c.document->>'state' = 'running') AS running,
			count(*) FILTER (WHERE c.document->>'state' IN ('exited', 'dead')) AS stopped,
			count(*) FILTER (WHERE c.document->>'health' = 'unhealthy') AS unhealthy
		FROM containers c JOIN statuses h ON h.id = c.host_id
	), coverage AS (
		SELECT count(*) FILTER (WHERE inventory_at IS NOT NULL) AS inventory_hosts,
			count(*) FILTER (WHERE inventory_at IS NOT NULL AND (stale OR docker <> 'available')) AS stale_inventories,
			count(*) FILTER (WHERE inventory_at IS NOT NULL AND NOT complete) AS partial_inventories
		FROM samples
	)
	SELECT (SELECT count(*) FROM statuses),
		(SELECT count(*) FROM statuses WHERE status = 'online'),
		(SELECT count(*) FROM statuses WHERE status = 'offline'),
		(SELECT count(*) FROM statuses WHERE status NOT IN ('online','offline')),
		i.inventory_hosts, i.stale_inventories, i.partial_inventories,
		CASE WHEN i.inventory_hosts > 0 THEN c.total END,
		CASE WHEN i.inventory_hosts > 0 THEN c.running END,
		CASE WHEN i.inventory_hosts > 0 THEN c.stopped END,
		CASE WHEN i.inventory_hosts > 0 THEN c.unhealthy END,
		CASE WHEN i.inventory_hosts > 0 THEN c.total-c.running-c.stopped END,
		(SELECT (sum(cpu*cores) / nullif(sum(cores) FILTER (WHERE cpu IS NOT NULL),0))::float8 FROM fresh),
		(SELECT (100*sum(used) / nullif(sum(total_memory) FILTER (WHERE used IS NOT NULL),0))::float8 FROM fresh),
		(SELECT count(cpu) FROM fresh), (SELECT count(used) FROM fresh),
		(SELECT max(collected_at) FROM samples WHERE NOT stale),
		(SELECT coalesce(jsonb_agg(resource ORDER BY resource->>'name', resource->>'id'), '[]'::jsonb) FROM (
			SELECT jsonb_build_object('id', id, 'name', display_name, 'status', status, 'cpu_percent', cpu,
				'memory_percent', 100*used/nullif(total_memory,0)) AS resource
			FROM fresh ORDER BY display_name, id LIMIT 10
		) selected)
	FROM inventory c CROSS JOIN coverage i`, s.timeout.Seconds(), host).
		Scan(&result.TotalHosts, &result.OnlineHosts, &result.OfflineHosts, &result.OtherHosts,
			&result.InventoryHosts, &result.StaleInventories, &result.PartialInventories, &result.TotalContainers,
			&result.Running, &result.Stopped, &result.Unhealthy, &result.OtherContainers, &result.CPU, &result.Memory,
			&result.CPUHosts, &result.MemoryHosts, &result.CollectedAt, &result.HostResources)
	return result, err
}
