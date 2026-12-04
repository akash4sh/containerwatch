package hosts

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/history"
	"github.com/akash4sh/containerwatch/backend/internal/telemetry"
	"github.com/jackc/pgx/v5"
)

func (s *Store) CheckTelemetryCredential(ctx context.Context, credential string) error {
	hash := digest(credential, "cwa_")
	if hash == nil {
		return ErrRejected
	}
	var valid bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM agent_credentials WHERE credential_hash = $1
		AND revoked_at IS NULL AND expires_at > now())`, hash).Scan(&valid)
	if err == nil && !valid {
		return ErrRejected
	}
	return err
}

func (s *Store) SaveTelemetry(ctx context.Context, credential string, sample telemetry.Snapshot) error {
	hash := digest(credential, "cwa_")
	if hash == nil {
		return ErrRejected
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var hostID, credentialID string
		if err := tx.QueryRow(ctx, `SELECT host_id FROM agent_credentials WHERE credential_hash = $1
			AND revoked_at IS NULL AND expires_at > now()`, hash).Scan(&hostID); err != nil {
			return rejectMissing(err)
		}
		if err := lockHost(ctx, tx, hostID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM agent_credentials WHERE credential_hash = $1
			AND revoked_at IS NULL AND expires_at > clock_timestamp()`, hash).Scan(&credentialID); err != nil {
			return rejectMissing(err)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO host_telemetry
			(host_id, credential_id, collected_at, inventory_at, interval_seconds, host_metrics, docker, docker_version, complete)
			VALUES ($1, $2, $3, CASE WHEN $6::text = 'available' THEN $3::timestamptz END, $4, $5, $6, $7, $8)
			ON CONFLICT (host_id) DO UPDATE SET credential_id = excluded.credential_id,
			collected_at = excluded.collected_at, received_at = excluded.received_at,
			inventory_at = coalesce(excluded.inventory_at, host_telemetry.inventory_at),
			interval_seconds = excluded.interval_seconds, host_metrics = excluded.host_metrics,
			docker = excluded.docker, docker_version = excluded.docker_version,
			complete = CASE WHEN excluded.docker = 'available' THEN excluded.complete ELSE host_telemetry.complete END
			WHERE host_telemetry.credential_id <> excluded.credential_id OR host_telemetry.collected_at < excluded.collected_at`,
			hostID, credentialID, sample.CollectedAt, sample.IntervalSeconds, sample.Host, sample.Docker, sample.DockerVersion, sample.Complete)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 || sample.Docker != "available" {
			return history.Record(ctx, tx, hostID, sample)
		}
		// Keep present IDs stable while replacing the current inventory atomically.
		items := sample.Containers
		if items == nil {
			items = []telemetry.Container{}
		}
		document, err := json.Marshal(items)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO containers(host_id, docker_id, document)
			SELECT $1, item->>'docker_id', item FROM jsonb_array_elements($2::jsonb) AS item
			ON CONFLICT (host_id, docker_id) DO UPDATE SET document = excluded.document`, hostID, document)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM containers WHERE host_id = $1 AND NOT EXISTS
			(SELECT FROM jsonb_array_elements($2::jsonb) AS item WHERE item->>'docker_id' = containers.docker_id)`, hostID, document)
		if err != nil {
			return err
		}
		return history.Record(ctx, tx, hostID, sample)
	})
}

type CurrentTelemetry struct {
	Metrics       telemetry.Host `json:"metrics"`
	Docker        string         `json:"docker"`
	DockerVersion string         `json:"docker_version"`
	CollectedAt   time.Time      `json:"collected_at"`
	InventoryAt   *time.Time     `json:"inventory_at"`
	Complete      bool           `json:"complete"`
	Stale         bool           `json:"stale"`
}

const stale = `(a.id IS NULL OR a.revoked_at IS NOT NULL OR a.expires_at <= now()
	OR t.received_at < now() - greatest(45, t.interval_seconds * 3) * interval '1 second')`

func (s *Store) CurrentTelemetry(ctx context.Context, host string) (*CurrentTelemetry, error) {
	var result CurrentTelemetry
	err := s.pool.QueryRow(ctx, `SELECT t.host_metrics, t.docker, t.docker_version, t.collected_at,
		t.inventory_at, t.complete, `+stale+`
		FROM host_telemetry t LEFT JOIN agent_credentials a ON a.id = t.credential_id WHERE t.host_id = $1`, host).
		Scan(&result.Metrics, &result.Docker, &result.DockerVersion, &result.CollectedAt, &result.InventoryAt, &result.Complete, &result.Stale)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err = s.Get(ctx, host); err != nil {
			return nil, err
		}
		return nil, nil
	}
	return &result, err
}

type ContainerView struct {
	telemetry.Container
	ID          string    `json:"id"`
	HostID      string    `json:"host_id"`
	HostName    string    `json:"host_name"`
	CollectedAt time.Time `json:"collected_at"`
	Stale       bool      `json:"stale"`
}

type ContainerFilter struct {
	Host, State, Health, Project, Search, Sort string
	Limit, Offset                              int
}

const containerFields = `SELECT c.id, c.host_id, h.display_name, t.inventory_at, ` + stale + ` OR t.docker <> 'available', c.document
	FROM containers c JOIN hosts h ON h.id = c.host_id JOIN host_telemetry t ON t.host_id = c.host_id
	LEFT JOIN agent_credentials a ON a.id = t.credential_id `

func scanContainer(row pgx.CollectableRow) (ContainerView, error) {
	var item ContainerView
	err := row.Scan(&item.ID, &item.HostID, &item.HostName, &item.CollectedAt, &item.Stale, &item.Container)
	return item, err
}

func (s *Store) Containers(ctx context.Context, f ContainerFilter) ([]ContainerView, error) {
	order := map[string]string{
		"name": "lower(c.document->>'name')", "state": "c.document->>'state'",
		"cpu":      "(c.document->'stats'->>'cpu_percent')::numeric DESC NULLS LAST",
		"memory":   "(c.document->'stats'->>'memory_bytes')::numeric DESC NULLS LAST",
		"restarts": "(c.document->>'restart_count')::numeric DESC NULLS LAST",
	}[f.Sort]
	if order == "" {
		order = "lower(c.document->>'name')"
	}
	rows, err := s.pool.Query(ctx, containerFields+`WHERE ($1 = '' OR c.host_id = nullif($1,'')::uuid)
		AND ($2 = '' OR c.document->>'state' = $2) AND ($3 = '' OR c.document->>'health' = $3)
		AND ($4 = '' OR c.document->'labels'->>'com.docker.compose.project' = $4)
		AND ($5 = '' OR strpos(lower(c.document->>'name'), lower($5)) > 0
			OR strpos(lower(c.document->>'image'), lower($5)) > 0 OR strpos(c.docker_id, lower($5)) > 0)
		ORDER BY `+order+`, c.id LIMIT $6 OFFSET $7`, f.Host, f.State, f.Health, f.Project, f.Search, f.Limit, f.Offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanContainer)
}

func (s *Store) Container(ctx context.Context, id string) (ContainerView, error) {
	rows, err := s.pool.Query(ctx, containerFields+"WHERE c.id = $1", id)
	if err != nil {
		return ContainerView{}, err
	}
	item, err := pgx.CollectExactlyOneRow(rows, scanContainer)
	return item, err
}
