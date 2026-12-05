// Package history stores and queries bounded PostgreSQL metric history.
package history

import (
	"context"
	"encoding/json"

	"github.com/akash4sh/containerwatch/backend/internal/telemetry"
	"github.com/jackc/pgx/v5"
)

type measurements map[string][2]float64

func (m measurements) add(name string, value float64) { m[name] = [2]float64{value, 1} }

func put[T ~uint64 | ~float64](m measurements, name string, value *T) {
	if value != nil {
		m.add(name, float64(*value))
	}
}

func hostMeasurements(h telemetry.Host) measurements {
	m := measurements{}
	put(m, "cpu_percent", h.CPU)
	put(m, "uptime_seconds", h.Uptime)
	if h.Memory != nil && h.Available != nil && *h.Memory > 0 {
		used := *h.Memory - *h.Available
		m.add("memory_bytes", float64(used))
		m.add("memory_percent", 100*float64(used)/float64(*h.Memory))
	}
	if len(h.Load) == 3 {
		m.add("load_1", h.Load[0])
		m.add("load_5", h.Load[1])
		m.add("load_15", h.Load[2])
	}
	for _, fs := range h.Filesystems {
		if fs.Total > 0 {
			m.add("filesystem_percent:"+fs.Mount, 100*float64(fs.Used)/float64(fs.Total))
		}
	}
	return m
}

func containerMeasurements(s *telemetry.Stats) measurements {
	m := measurements{}
	if s == nil {
		return m
	}
	put(m, "cpu_percent", s.CPU)
	put(m, "memory_bytes", s.Memory)
	if s.Memory != nil && s.MemoryLimit != nil && *s.MemoryLimit > 0 {
		m.add("memory_percent", 100*float64(*s.Memory)/float64(*s.MemoryLimit))
	}
	put(m, "network_rx_bytes", s.NetworkRX)
	put(m, "network_tx_bytes", s.NetworkTX)
	put(m, "block_read_bytes", s.BlockRead)
	put(m, "block_write_bytes", s.BlockWrite)
	put(m, "network_rx_bytes_per_second", s.NetworkRXRate)
	put(m, "network_tx_bytes_per_second", s.NetworkTXRate)
	put(m, "block_read_bytes_per_second", s.BlockReadRate)
	put(m, "block_write_bytes_per_second", s.BlockWriteRate)
	return m
}

func Record(ctx context.Context, tx pgx.Tx, hostID string, sample telemetry.Snapshot) error {
	type containerSample struct {
		DockerID string       `json:"docker_id"`
		Metrics  measurements `json:"metrics"`
		State    string       `json:"state"`
		Health   string       `json:"health"`
	}
	containers := make([]containerSample, 0, len(sample.Containers))
	for _, c := range sample.Containers {
		metrics := containerMeasurements(c.Stats)
		if c.Restarts != nil {
			metrics.add("restart_count", float64(*c.Restarts))
		}
		containers = append(containers, containerSample{c.DockerID, metrics, c.State, c.Health})
	}
	payload, err := json.Marshal(containers)
	if err != nil {
		return err
	}
	// Only newly inserted raw rows contribute to rollups, including late arrivals.
	_, err = tx.Exec(ctx, `WITH inserted AS (
		INSERT INTO metric_history(host_id, subject_id, kind, resolution, bucket, latest_at, metrics, state, health)
		SELECT $1::uuid, $1::uuid, 'host', 0, $2::timestamptz, $2::timestamptz, $3::jsonb, NULL::text, NULL::text
		UNION ALL
		SELECT c.host_id, c.id, 'container', 0, $2, $2, item.metrics, item.state, item.health
		FROM jsonb_to_recordset($4::jsonb) item(docker_id text, metrics jsonb, state text, health text)
		JOIN containers c ON c.host_id = $1 AND c.docker_id = item.docker_id
		ON CONFLICT DO NOTHING
		RETURNING *
	)
	INSERT INTO metric_history AS h (host_id, subject_id, kind, resolution, bucket, latest_at, metrics, state, health)
	SELECT host_id, subject_id, kind, seconds, date_bin(seconds * interval '1 second', bucket, 'epoch'::timestamptz),
		latest_at, metrics, state, health
	FROM inserted CROSS JOIN (VALUES (300), (3600)) AS tiers(seconds)
	ON CONFLICT (kind, subject_id, resolution, bucket) DO UPDATE SET
		metrics = merge_metric_totals(h.metrics, excluded.metrics),
		latest_at = greatest(h.latest_at, excluded.latest_at),
		state = CASE WHEN excluded.latest_at >= h.latest_at THEN excluded.state ELSE h.state END,
		health = CASE WHEN excluded.latest_at >= h.latest_at THEN excluded.health ELSE h.health END`,
		hostID, sample.CollectedAt, hostMeasurements(sample.Host), payload)
	return err
}
