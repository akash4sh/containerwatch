package hosts

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type AgentBinding struct {
	HostID, AgentID string
}

func (s *Store) AgentBinding(ctx context.Context, credential string) (AgentBinding, error) {
	var binding AgentBinding
	hash := digest(credential, "cwa_")
	if hash == nil {
		return binding, ErrRejected
	}
	err := s.pool.QueryRow(ctx, `SELECT host_id, id FROM agent_credentials
		WHERE credential_hash = $1 AND revoked_at IS NULL AND expires_at > now()`, hash).
		Scan(&binding.HostID, &binding.AgentID)
	return binding, rejectMissing(err)
}

func (s *Store) OperationAgent(ctx context.Context, host string) (AgentBinding, error) {
	binding := AgentBinding{HostID: host}
	err := s.pool.QueryRow(ctx, `SELECT a.id FROM agent_credentials a JOIN hosts h ON h.id = a.host_id
		WHERE a.host_id = $1 AND a.revoked_at IS NULL AND a.expires_at > now()
		AND h.last_seen_at >= now() - $2 * interval '1 second'`, host, s.timeout.Seconds()).Scan(&binding.AgentID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return binding, err
}

// ActionAudit appends a request or a terminal outcome. Correlate them by request ID.
func (s *Store) ActionAudit(ctx context.Context, actor, host, container, action, request, outcome, reason string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO audit_events
		(actor_user_id, host_id, container_id, event_type, request_id, outcome, reason)
		VALUES ($1, $2, $3, $4, $5, $6, nullif($7, ''))`,
		actor, host, container, "container_"+action, request, outcome, reason)
	return err
}
