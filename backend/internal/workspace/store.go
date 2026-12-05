// Package workspace manages applications and alert rules over monitored inventory.
package workspace

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct {
	pool      *pgxpool.Pool
	heartbeat float64
}

func New(pool *pgxpool.Pool, heartbeat time.Duration) *Store {
	return &Store{pool: pool, heartbeat: heartbeat.Seconds()}
}

const online = `(h.last_seen_at > now() - $1 * interval '1 second' AND a.expires_at > now())`
const fresh = `(t.credential_id = a.id AND least(t.received_at,t.collected_at) > now() - greatest(45, t.interval_seconds * 3) * interval '1 second')`
const inventoryJoins = ` LEFT JOIN agent_credentials a ON a.host_id=h.id AND a.revoked_at IS NULL
	LEFT JOIN host_telemetry t ON t.host_id=h.id `

func audit(ctx context.Context, tx pgx.Tx, actor, resource, event, request string) error {
	_, err := tx.Exec(ctx, `INSERT INTO audit_events (actor_user_id,resource_id,event_type,outcome,request_id)
		VALUES ($1,$2,$3,'succeeded',$4)`, actor, resource, event, request)
	return err
}
