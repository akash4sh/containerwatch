package workspace

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Store) Evaluate(ctx context.Context) (int, error) {
	var changed int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var locked bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1::bigint)`, evaluatorLock).Scan(&locked); err != nil || !locked {
			return err
		}
		return tx.QueryRow(ctx, evaluateSQL, s.heartbeat).Scan(&changed)
	})
	return changed, err
}

// Unknown measurements never fire or recover an alert. They reset pending
// duration, while existing incidents and manual suppression remain in effect.
const evaluateSQL = `WITH health AS MATERIALIZED (
	SELECT h.id,h.display_name,h.agent_health,h.last_seen_at,t.collected_at,t.host_metrics,t.docker,
		a.expires_at > now() AND h.agent_health IS NOT NULL AS enrolled,
		coalesce(` + online + `,false) AS online,coalesce(` + fresh + `,false) AS fresh
	FROM hosts h ` + inventoryJoins + `
), resources AS (
	SELECT h.id AS resource_id,h.id AS host_id,'host' AS kind,h.display_name AS resource_name,
		v.condition,v.measurement FROM health h
	CROSS JOIN LATERAL (VALUES
		('host_offline', CASE WHEN h.enrolled THEN (NOT h.online)::int::float8 END),
		('host_cpu', CASE WHEN h.online AND h.fresh THEN (h.host_metrics->>'cpu_percent')::float8 END),
		('host_memory', CASE WHEN h.online AND h.fresh THEN
			100*(1-(h.host_metrics->>'memory_available_bytes')::float8/nullif((h.host_metrics->>'memory_total_bytes')::float8,0)) END),
		('host_filesystem', CASE WHEN h.online AND h.fresh THEN
			(SELECT max(100*(f->>'used_bytes')::float8/nullif((f->>'total_bytes')::float8,0))
			FROM jsonb_array_elements(CASE WHEN jsonb_typeof(h.host_metrics->'filesystems')='array' THEN h.host_metrics->'filesystems' ELSE '[]' END) f) END)
	) v(condition,measurement)
	UNION ALL
	SELECT c.id,c.host_id,'container',c.document->>'name',v.condition,
		CASE WHEN h.online AND h.fresh AND h.docker='available' THEN v.measurement END
	FROM containers c JOIN health h ON h.id=c.host_id
	CROSS JOIN LATERAL (VALUES
		('container_failed',CASE WHEN c.document->>'state' IN ('exited','dead') THEN ((c.document->>'exit_code')::int<>0)::int::float8
			WHEN c.document->>'state'='running' THEN 0 END),
		('container_unhealthy',CASE WHEN c.document->>'health' IN ('healthy','unhealthy') AND c.document->>'state'='running'
			THEN (c.document->>'health'='unhealthy')::int::float8 END),
		('container_restarting',CASE WHEN c.document->>'state' IN ('restarting','running') THEN (c.document->>'state'='restarting')::int::float8 END),
		('container_restart_increase',CASE WHEN h.online AND h.fresh AND h.docker='available'
			AND EXISTS (SELECT FROM alert_rules r WHERE r.enabled AND r.condition='container_restart_increase' AND (r.scope_id IS NULL OR r.scope_id=c.id))
			THEN (SELECT CASE WHEN latest>=baseline THEN latest-baseline END FROM (
				SELECT (c.document->>'restart_count')::float8 AS latest,
				(m.metrics->'restart_count'->>0)::float8 AS baseline
				FROM metric_history m WHERE m.kind='container' AND m.subject_id=c.id AND m.resolution=0
				AND m.bucket>=now()-interval '5 minutes' AND m.bucket<h.collected_at AND m.metrics ? 'restart_count'
				ORDER BY m.bucket LIMIT 1
			) counts) END),
		('container_cpu', CASE WHEN c.document->>'state'='running' THEN (c.document->'stats'->>'cpu_percent')::float8 END),
		('container_memory', CASE WHEN c.document->>'state'='running' THEN
			100*(c.document->'stats'->>'memory_bytes')::float8/nullif((c.document->'stats'->>'memory_limit_bytes')::float8,0) END)
	) v(condition,measurement)
), matched AS MATERIALIZED (
	SELECT r.id AS rule_id,r.name,r.description,r.severity,r.duration_seconds,r.cooldown_seconds,v.*,
		a.id AS alert_id,o.condition_since,o.suppressed,
		CASE WHEN r.comparison='gt' THEN v.measurement>r.threshold ELSE v.measurement<r.threshold END AS breach,
		CASE WHEN r.comparison='gt' THEN v.measurement<=r.threshold-r.hysteresis ELSE v.measurement>=r.threshold+r.hysteresis END AS recovered
	FROM alert_rules r JOIN resources v ON v.condition=r.condition AND (r.scope_id IS NULL OR r.scope_id=v.resource_id)
	LEFT JOIN alerts a ON a.rule_id=r.id AND a.resource_id=v.resource_id AND a.resolved_at IS NULL
	LEFT JOIN alert_observations o ON o.rule_id=r.id AND o.resource_id=v.resource_id
	WHERE r.enabled
), reset_pending AS (
	DELETE FROM alert_observations o WHERE
		(NOT o.suppressed AND NOT EXISTS(SELECT FROM matched m WHERE m.rule_id=o.rule_id AND m.resource_id=o.resource_id AND m.breach IS TRUE AND m.alert_id IS NULL))
		OR (o.suppressed AND (
			NOT EXISTS(SELECT FROM matched m WHERE m.rule_id=o.rule_id AND m.resource_id=o.resource_id)
			OR EXISTS(SELECT FROM matched m WHERE m.rule_id=o.rule_id AND m.resource_id=o.resource_id AND m.recovered IS TRUE)
		))
), pending AS (
	INSERT INTO alert_observations(rule_id,resource_id,condition_since)
	SELECT rule_id,resource_id,now() FROM matched WHERE breach IS TRUE AND alert_id IS NULL
		AND condition_since IS NULL AND NOT coalesce(suppressed,false) AND duration_seconds>0
	ORDER BY rule_id,resource_id LIMIT 5000 ON CONFLICT DO NOTHING
), fired AS (
	INSERT INTO alerts(rule_id,host_id,resource_id,resource_type,resource_name,title,description,severity,state)
	SELECT rule_id,host_id,resource_id,kind,resource_name,name,description,severity,'firing'
	FROM matched WHERE breach IS TRUE AND alert_id IS NULL AND NOT coalesce(suppressed,false)
		AND (duration_seconds=0 OR condition_since <= now() - duration_seconds * interval '1 second')
	AND (cooldown_seconds=0 OR NOT EXISTS (SELECT FROM alerts old WHERE old.rule_id=matched.rule_id
			AND old.resource_id=matched.resource_id AND old.resolved_at > now()-matched.cooldown_seconds*interval '1 second'))
	ORDER BY rule_id,resource_id LIMIT 100 ON CONFLICT DO NOTHING RETURNING id
), ended AS (
	UPDATE alerts a SET state='resolved',resolved_at=now(),updated_at=now()
	FROM matched m WHERE m.alert_id=a.id AND m.recovered IS TRUE RETURNING a.id
), transitions AS (
	INSERT INTO alert_transitions(alert_id,state,reason)
	SELECT id,'firing','condition_met' FROM fired UNION ALL SELECT id,'resolved','condition_cleared' FROM ended
	RETURNING id
)
SELECT count(*) FROM transitions`

func (s *Store) ActiveCount(ctx context.Context, host string) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM alerts WHERE resolved_at IS NULL AND ($1='' OR host_id=nullif($1,'')::uuid)`, host).Scan(&count)
	return count, err
}

// Run evaluates immediately, then at the configured interval. A failed tick
// rolls back as one transaction and is reported without exposing SQL data.
func (s *Store) Run(ctx context.Context, interval time.Duration, notify func(), report func(error)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		iteration, cancel := context.WithTimeout(ctx, min(interval, 8*time.Second))
		changed, err := s.Evaluate(iteration)
		cancel()
		if err != nil && ctx.Err() == nil {
			report(err)
		} else if changed > 0 {
			notify()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
