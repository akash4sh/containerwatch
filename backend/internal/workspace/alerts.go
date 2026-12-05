package workspace

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

type RuleInput struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Enabled     bool    `json:"enabled"`
	Condition   string  `json:"condition"`
	ScopeID     *string `json:"scope_id"`
	Comparison  string  `json:"comparison"`
	Threshold   float64 `json:"threshold"`
	Hysteresis  float64 `json:"hysteresis"`
	Duration    int     `json:"duration_seconds"`
	Cooldown    int     `json:"cooldown_seconds"`
	Severity    string  `json:"severity"`
}

type Rule struct {
	RuleInput
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

const ruleColumns = `id,name,description,enabled,condition,scope_id,comparison,threshold,hysteresis,duration_seconds,cooldown_seconds,severity,created_at,updated_at`

func scanRule(row pgx.CollectableRow) (Rule, error) {
	var r Rule
	err := row.Scan(&r.ID, &r.Name, &r.Description, &r.Enabled, &r.Condition, &r.ScopeID,
		&r.Comparison, &r.Threshold, &r.Hysteresis, &r.Duration, &r.Cooldown, &r.Severity, &r.CreatedAt, &r.UpdatedAt)
	return r, err
}

func (r RuleInput) ResourceType() string {
	switch r.Condition {
	case "host_offline", "host_cpu", "host_memory", "host_filesystem":
		return "host"
	case "container_failed", "container_unhealthy", "container_restarting", "container_restart_increase", "container_cpu", "container_memory":
		return "container"
	default:
		return ""
	}
}

func (r RuleInput) Validate() error {
	switch r.Severity {
	case "info", "warning", "critical":
	default:
		return errors.New("Choose info, warning, or critical severity.")
	}
	if r.ResourceType() == "" || r.Duration < 0 || r.Duration > 86400 || r.Cooldown < 0 || r.Cooldown > 86400 {
		return errors.New("Choose a supported condition and durations from 0 to 86400 seconds.")
	}
	switch r.Condition {
	case "host_offline", "container_failed", "container_unhealthy", "container_restarting":
		if r.Comparison != "gt" || r.Threshold != 0 || r.Hysteresis != 0 {
			return errors.New("State conditions require gt and zero threshold and hysteresis.")
		}
	default:
		maximum := 100.0
		if r.Condition == "container_cpu" || r.Condition == "container_restart_increase" {
			maximum = 100000
		}
		if (r.Comparison != "gt" && r.Comparison != "lt") || math.IsNaN(r.Threshold) || math.IsNaN(r.Hysteresis) ||
			r.Threshold < 0 || r.Threshold > maximum || r.Hysteresis < 0 ||
			(r.Comparison == "gt" && r.Hysteresis > r.Threshold) || (r.Comparison == "lt" && r.Hysteresis > maximum-r.Threshold) {
			return fmt.Errorf("Use a threshold and recovery boundary between 0 and %g.", maximum)
		}
	}
	return nil
}

func (s *Store) Rules(ctx context.Context, limit, offset int) ([]Rule, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+ruleColumns+` FROM alert_rules WHERE deleted_at IS NULL ORDER BY lower(name),id LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanRule)
}

// The lock serializes evaluations and configuration changes across API processes.
const evaluatorLock = 29463171

func (s *Store) SaveRule(ctx context.Context, id, actor, request string, input RuleInput, remove bool) (string, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::bigint)`, evaluatorLock); err != nil {
			return err
		}
		var current Rule
		if id != "" {
			rows, err := tx.Query(ctx, `SELECT `+ruleColumns+` FROM alert_rules WHERE id=$1 AND deleted_at IS NULL`, id)
			if err != nil {
				return err
			}
			current, err = pgx.CollectOneRow(rows, scanRule)
			if err != nil {
				return err
			}
		}
		if !remove && input.ScopeID != nil &&
			(current.ScopeID == nil || *input.ScopeID != *current.ScopeID || input.ResourceType() != current.ResourceType()) {
			query := `SELECT id FROM hosts WHERE id=$1`
			if input.ResourceType() == "container" {
				query = `SELECT id FROM containers WHERE id=$1`
			}
			var found string
			if err := tx.QueryRow(ctx, query, *input.ScopeID).Scan(&found); err != nil {
				return err
			}
		}
		event := "alert_rule_updated"
		var err error
		switch {
		case remove:
			event = "alert_rule_deleted"
			err = tx.QueryRow(ctx, `UPDATE alert_rules SET enabled=false,deleted_at=now(),updated_at=now() WHERE id=$1 AND deleted_at IS NULL RETURNING id`, id).Scan(&id)
		case id == "":
			event = "alert_rule_created"
			var count int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM alert_rules WHERE deleted_at IS NULL`).Scan(&count); err != nil {
				return err
			}
			if count >= 64 {
				return ErrCapacity
			}
			err = tx.QueryRow(ctx, `INSERT INTO alert_rules(name,description,enabled,condition,scope_id,comparison,threshold,hysteresis,duration_seconds,cooldown_seconds,severity)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
				input.Name, input.Description, input.Enabled, input.Condition, input.ScopeID, input.Comparison, input.Threshold, input.Hysteresis, input.Duration, input.Cooldown, input.Severity).Scan(&id)
		default:
			err = tx.QueryRow(ctx, `UPDATE alert_rules SET name=$2,description=$3,enabled=$4,condition=$5,scope_id=$6,
				comparison=$7,threshold=$8,hysteresis=$9,duration_seconds=$10,cooldown_seconds=$11,severity=$12,updated_at=now()
				WHERE id=$1 AND deleted_at IS NULL RETURNING id`,
				id, input.Name, input.Description, input.Enabled, input.Condition, input.ScopeID, input.Comparison, input.Threshold, input.Hysteresis, input.Duration, input.Cooldown, input.Severity).Scan(&id)
		}
		if err != nil {
			return err
		}
		if remove || (event == "alert_rule_updated" && evaluationChanged(current.RuleInput, input)) {
			if _, err = tx.Exec(ctx, `DELETE FROM alert_observations WHERE rule_id=$1`, id); err != nil {
				return err
			}
			reason := "rule_updated"
			if remove {
				reason = "rule_deleted"
			} else if !input.Enabled {
				reason = "rule_disabled"
			}
			if _, err = tx.Exec(ctx, `WITH ended AS (
				UPDATE alerts SET state='resolved',updated_at=now(),resolved_at=now() WHERE rule_id=$1 AND resolved_at IS NULL RETURNING id
			) INSERT INTO alert_transitions(alert_id,state,reason,actor_user_id) SELECT id,'resolved',$2,$3 FROM ended`, id, reason, actor); err != nil {
				return err
			}
		}
		return audit(ctx, tx, actor, id, event, request)
	})
	return id, err
}

// Editing a title, description, or severity leaves an active incident intact.
func evaluationChanged(previous, next RuleInput) bool {
	previous.Name, previous.Description, previous.Severity = "", "", ""
	next.Name, next.Description, next.Severity = "", "", ""
	var previousScope, nextScope string
	if previous.ScopeID != nil {
		previousScope = *previous.ScopeID
	}
	if next.ScopeID != nil {
		nextScope = *next.ScopeID
	}
	previous.ScopeID, next.ScopeID = nil, nil
	return previous != next || previousScope != nextScope
}

type Alert struct {
	ID             string     `json:"id"`
	RuleID         string     `json:"rule_id"`
	HostID         string     `json:"host_id"`
	ResourceID     string     `json:"resource_id"`
	ResourceType   string     `json:"resource_type"`
	ResourceName   string     `json:"resource_name"`
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	Severity       string     `json:"severity"`
	State          string     `json:"state"`
	TriggeredAt    time.Time  `json:"triggered_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	ResolvedAt     *time.Time `json:"resolved_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
	AcknowledgedBy *string    `json:"acknowledged_by"`
}

type Transition struct {
	State  string    `json:"state"`
	Reason string    `json:"reason"`
	Actor  *string   `json:"actor_user_id"`
	Time   time.Time `json:"created_at"`
}

func (s *Store) Alerts(ctx context.Context, id, state, severity string, limit, offset int) ([]Alert, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,rule_id,host_id,resource_id,resource_type,resource_name,title,description,severity,state,
		triggered_at,updated_at,resolved_at,acknowledged_at,acknowledged_by
		FROM alerts WHERE ($1='' OR id=nullif($1,'')::uuid)
		AND ($2='' OR (resolved_at IS NULL)=($2='active')) AND ($3='' OR severity=$3)
		ORDER BY triggered_at DESC,id DESC LIMIT $4 OFFSET $5`, id, state, severity, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Alert, error) {
		var a Alert
		err := row.Scan(&a.ID, &a.RuleID, &a.HostID, &a.ResourceID, &a.ResourceType, &a.ResourceName, &a.Title, &a.Description,
			&a.Severity, &a.State, &a.TriggeredAt, &a.UpdatedAt, &a.ResolvedAt, &a.AcknowledgedAt, &a.AcknowledgedBy)
		return a, err
	})
}

func (s *Store) Transitions(ctx context.Context, id string) ([]Transition, error) {
	rows, err := s.pool.Query(ctx, `SELECT state,reason,actor_user_id,created_at FROM alert_transitions WHERE alert_id=$1 ORDER BY id LIMIT 10`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Transition, error) {
		var t Transition
		err := row.Scan(&t.State, &t.Reason, &t.Actor, &t.Time)
		return t, err
	})
}

var ErrState = errors.New("alert state has changed")

func (s *Store) ChangeAlert(ctx context.Context, id, actor, request string, resolve bool) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::bigint)`, evaluatorLock); err != nil {
			return err
		}
		var rule, resource, state string
		if err := tx.QueryRow(ctx, `SELECT rule_id,resource_id,state FROM alerts WHERE id=$1 FOR UPDATE`, id).Scan(&rule, &resource, &state); err != nil {
			return err
		}
		if state == "resolved" || (!resolve && state == "acknowledged") {
			return ErrState
		}
		state, event := "acknowledged", "alert_acknowledged"
		query := `UPDATE alerts SET state='acknowledged',updated_at=now(),acknowledged_at=now(),acknowledged_by=$2 WHERE id=$1`
		args := []any{id, actor}
		if resolve {
			state, event = "resolved", "alert_resolved"
			query = `UPDATE alerts SET state='resolved',updated_at=now(),resolved_at=now() WHERE id=$1`
			args = []any{id}
			if _, err := tx.Exec(ctx, `INSERT INTO alert_observations(rule_id,resource_id,suppressed) VALUES ($1,$2,true)
				ON CONFLICT (rule_id,resource_id) DO UPDATE SET suppressed=true,condition_since=null`, rule, resource); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, query, args...); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO alert_transitions(alert_id,state,reason,actor_user_id) VALUES($1,$2,'manual',$3)`, id, state, actor); err != nil {
			return err
		}
		return audit(ctx, tx, actor, id, event, request)
	})
}
