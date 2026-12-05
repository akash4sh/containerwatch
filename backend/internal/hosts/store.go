// Package hosts stores host registration, agent identities and heartbeat state.
package hosts

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound = errors.New("host not found")
	ErrRejected = errors.New("agent authentication rejected")
)

type Store struct {
	pool    *pgxpool.Pool
	timeout time.Duration
}

func New(pool *pgxpool.Pool, timeout time.Duration) *Store {
	return &Store{pool: pool, timeout: timeout}
}

type Host struct {
	ID           string     `json:"id"`
	DisplayName  string     `json:"display_name"`
	Hostname     *string    `json:"hostname"`
	OS           *string    `json:"os"`
	Architecture *string    `json:"architecture"`
	AgentVersion *string    `json:"agent_version"`
	AgentHealth  *string    `json:"agent_health"`
	RegisteredAt time.Time  `json:"registered_at"`
	LastSeenAt   *time.Time `json:"last_seen_at"`
	Status       string     `json:"status"`
}

type Metadata struct {
	Hostname     string `json:"hostname"`
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	AgentVersion string `json:"agent_version"`
}

type Enrollment struct {
	HostID    string    `json:"host_id"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type Identity struct {
	HostID     string    `json:"host_id"`
	AgentID    string    `json:"agent_id"`
	Credential string    `json:"credential"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type AuditEvent struct {
	ResourceID  *string   `json:"resource_id,omitempty"`
	ContainerID *string   `json:"container_id,omitempty"`
	RequestID   *string   `json:"request_id,omitempty"`
	Reason      *string   `json:"reason,omitempty"`
	ID          string    `json:"id"`
	ActorID     *string   `json:"actor_user_id"`
	HostID      *string   `json:"host_id"`
	Type        string    `json:"event_type"`
	Outcome     string    `json:"outcome"`
	CreatedAt   time.Time `json:"created_at"`
}

func ValidText(value string, max int) bool {
	return value != "" && utf8.ValidString(value) && len(value) <= max &&
		strings.IndexFunc(value, unicode.IsControl) == -1
}

func (m Metadata) Valid() bool {
	return ValidText(m.Hostname, 253) && ValidText(m.OS, 64) &&
		ValidText(m.Architecture, 64) && ValidText(m.AgentVersion, 100)
}

func secret(prefix string) (string, []byte) {
	var value [32]byte
	rand.Read(value[:])
	hash := sha256.Sum256(value[:])
	return prefix + base64.RawURLEncoding.EncodeToString(value[:]), hash[:]
}

func digest(token, prefix string) []byte {
	encoded, ok := strings.CutPrefix(token, prefix)
	if !ok || len(encoded) != 43 {
		return nil
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return nil
	}
	hash := sha256.Sum256(decoded)
	return hash[:]
}

func lockHost(ctx context.Context, tx pgx.Tx, id string) error {
	err := tx.QueryRow(ctx, "SELECT id FROM hosts WHERE id = $1 FOR UPDATE", id).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func audit(ctx context.Context, tx pgx.Tx, hostID, event string, actor *string) error {
	_, err := tx.Exec(ctx, `INSERT INTO audit_events (host_id, event_type, actor_user_id, outcome)
		VALUES ($1, $2, $3, 'success')`, hostID, event, actor)
	return err
}

func issueToken(ctx context.Context, tx pgx.Tx, hostID, actor string) (Enrollment, error) {
	token, hash := secret("cwe_")
	result := Enrollment{HostID: hostID, Token: token}
	err := tx.QueryRow(ctx, `INSERT INTO enrollment_tokens (host_id, token_hash, created_by, expires_at)
		VALUES ($1, $2, $3, now() + interval '15 minutes') RETURNING expires_at`, hostID, hash, actor).
		Scan(&result.ExpiresAt)
	result.ExpiresAt = result.ExpiresAt.UTC()
	return result, err
}

func (s *Store) Create(ctx context.Context, name, actor string) (Enrollment, error) {
	var result Enrollment
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, "INSERT INTO hosts (display_name) VALUES ($1) RETURNING id", name).Scan(&id); err != nil {
			return err
		}
		var err error
		result, err = issueToken(ctx, tx, id, actor)
		if err != nil {
			return err
		}
		return audit(ctx, tx, id, "enrollment_token_created", &actor)
	})
	return result, err
}

func (s *Store) ChangeAccess(ctx context.Context, id, actor string, rotate bool) (Enrollment, error) {
	var result Enrollment
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lockHost(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE enrollment_tokens SET revoked_at = clock_timestamp()
			WHERE host_id = $1 AND revoked_at IS NULL AND consumed_at IS NULL`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE agent_credentials SET revoked_at = clock_timestamp() WHERE host_id = $1 AND revoked_at IS NULL", id); err != nil {
			return err
		}
		if rotate {
			var err error
			result, err = issueToken(ctx, tx, id, actor)
			if err != nil {
				return err
			}
			return audit(ctx, tx, id, "agent_credential_rotated", &actor)
		}
		return audit(ctx, tx, id, "agent_access_revoked", &actor)
	})
	return result, err
}

func (s *Store) Enroll(ctx context.Context, token string, metadata Metadata) (Identity, error) {
	hash := digest(token, "cwe_")
	if hash == nil {
		return Identity{}, ErrRejected
	}
	var identity Identity
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT host_id FROM enrollment_tokens WHERE token_hash = $1", hash).Scan(&identity.HostID); err != nil {
			return rejectMissing(err)
		}
		if err := lockHost(ctx, tx, identity.HostID); err != nil {
			return err
		}
		consumed, err := tx.Exec(ctx, `UPDATE enrollment_tokens SET consumed_at = clock_timestamp()
			WHERE token_hash = $1 AND consumed_at IS NULL AND revoked_at IS NULL AND expires_at > clock_timestamp()`, hash)
		if err != nil {
			return err
		}
		if consumed.RowsAffected() == 0 {
			return ErrRejected
		}
		credential, credentialHash := secret("cwa_")
		identity.Credential = credential
		if err := tx.QueryRow(ctx, `INSERT INTO agent_credentials (host_id, credential_hash, expires_at)
			VALUES ($1, $2, now() + interval '90 days') RETURNING id, expires_at`, identity.HostID, credentialHash).
			Scan(&identity.AgentID, &identity.ExpiresAt); err != nil {
			return err
		}
		// Retain historical last-seen information until the replacement reports.
		if _, err := tx.Exec(ctx, `UPDATE hosts SET hostname = $2, os = $3, architecture = $4,
			agent_version = $5, agent_health = NULL WHERE id = $1`,
			identity.HostID, metadata.Hostname, metadata.OS, metadata.Architecture, metadata.AgentVersion); err != nil {
			return err
		}
		return audit(ctx, tx, identity.HostID, "agent_enrolled", nil)
	})
	identity.ExpiresAt = identity.ExpiresAt.UTC()
	return identity, err
}

func rejectMissing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrRejected
	}
	return err
}

func (s *Store) Heartbeat(ctx context.Context, credential string, metadata Metadata) error {
	hash := digest(credential, "cwa_")
	if hash == nil {
		return ErrRejected
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, "SELECT host_id FROM agent_credentials WHERE credential_hash = $1 AND revoked_at IS NULL AND expires_at > now()", hash).Scan(&id); err != nil {
			return rejectMissing(err)
		}
		if err := lockHost(ctx, tx, id); err != nil {
			return err
		}
		var valid bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agent_credentials WHERE credential_hash = $1
			AND revoked_at IS NULL AND expires_at > clock_timestamp())`, hash).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return ErrRejected
		}
		// Coalesce bursts with identical metadata into one write per five seconds.
		_, err := tx.Exec(ctx, `UPDATE hosts SET last_seen_at = clock_timestamp(), hostname = $2,
			os = $3, architecture = $4, agent_version = $5, agent_health = 'ok'
			WHERE id = $1 AND (agent_health IS NULL OR last_seen_at < clock_timestamp() - interval '5 seconds'
			OR (hostname, os, architecture, agent_version) IS DISTINCT FROM ($2, $3, $4, $5))`,
			id, metadata.Hostname, metadata.OS, metadata.Architecture, metadata.AgentVersion)
		return err
	})
}

const hostFields = `h.id, h.display_name, h.hostname, h.os, h.architecture, h.agent_version,
	h.agent_health, h.registered_at, h.last_seen_at, ` + hostStatus

const hostStatus = `CASE WHEN c.id IS NOT NULL AND c.expires_at > now() THEN
		CASE WHEN h.agent_health IS NULL THEN 'pending'
		     WHEN h.last_seen_at > now() - ($1 * interval '1 second') THEN 'online'
		     ELSE 'offline' END
	     WHEN t.id IS NOT NULL AND t.expires_at > now() THEN 'pending'
	     WHEN c.id IS NOT NULL THEN 'expired'
	     WHEN t.id IS NOT NULL THEN 'expired'
	     ELSE 'revoked' END`

const hostJoins = ` FROM hosts h
	LEFT JOIN agent_credentials c ON c.host_id = h.id AND c.revoked_at IS NULL
	LEFT JOIN enrollment_tokens t ON t.host_id = h.id AND t.revoked_at IS NULL AND t.consumed_at IS NULL `

func scanHost(row pgx.CollectableRow) (Host, error) {
	var h Host
	err := row.Scan(&h.ID, &h.DisplayName, &h.Hostname, &h.OS, &h.Architecture, &h.AgentVersion,
		&h.AgentHealth, &h.RegisteredAt, &h.LastSeenAt, &h.Status)
	return h, err
}

func (s *Store) List(ctx context.Context, limit, offset int) ([]Host, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+hostFields+hostJoins+"ORDER BY h.registered_at DESC, h.id DESC LIMIT $2 OFFSET $3", s.timeout.Seconds(), limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanHost)
}

func (s *Store) Get(ctx context.Context, id string) (Host, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+hostFields+hostJoins+"WHERE h.id = $2", s.timeout.Seconds(), id)
	if err != nil {
		return Host{}, err
	}
	result, err := pgx.CollectExactlyOneRow(rows, scanHost)
	if errors.Is(err, pgx.ErrNoRows) {
		return Host{}, ErrNotFound
	}
	return result, err
}

func (s *Store) Rename(ctx context.Context, id, name, actor string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE hosts SET display_name = $2 WHERE id = $1", id, name)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit(ctx, tx, id, "host_renamed", &actor)
	})
}

func (s *Store) Audit(ctx context.Context, limit, offset int) ([]AuditEvent, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, actor_user_id, host_id, event_type, outcome, created_at, container_id, request_id, reason, resource_id
		FROM audit_events ORDER BY created_at DESC, id DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (AuditEvent, error) {
		var e AuditEvent
		err := row.Scan(&e.ID, &e.ActorID, &e.HostID, &e.Type, &e.Outcome, &e.CreatedAt, &e.ContainerID, &e.RequestID, &e.Reason, &e.ResourceID)
		return e, err
	})
}
