package workspace

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type ApplicationInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Environment string `json:"environment"`
}

type Application struct {
	ApplicationInput
	ID          string     `json:"id"`
	Source      string     `json:"source"`
	Status      string     `json:"status"`
	CreatedAt   *time.Time `json:"created_at"`
	UpdatedAt   *time.Time `json:"updated_at"`
	Total       int        `json:"total"`
	Running     int        `json:"running"`
	Stopped     int        `json:"stopped"`
	Unhealthy   int        `json:"unhealthy"`
	Unavailable int        `json:"unavailable"`
	CPU         *float64   `json:"cpu_percent"`
	Memory      *float64   `json:"memory_bytes"`
	RX          *float64   `json:"network_rx_bytes_per_second"`
	TX          *float64   `json:"network_tx_bytes_per_second"`
	Members     []Member   `json:"members,omitempty"`
}

type Member struct {
	ID          string  `json:"id"`
	ContainerID *string `json:"container_id"`
	HostID      string  `json:"host_id"`
	HostName    string  `json:"host_name"`
	HostOnline  bool    `json:"host_online"`
	Name        string  `json:"name"`
	Service     *string `json:"service"`
	State       string  `json:"state"`
	Health      string  `json:"health"`
}

const applicationSelect = `WITH apps AS (
	SELECT id,name,description,environment,'manual' AS source,created_at,updated_at
	FROM applications WHERE ($2='' OR id=nullif($2,'')::uuid)
	UNION ALL
	SELECT DISTINCT c.compose_id,c.project,'','','compose',null::timestamptz,null::timestamptz
	FROM monitored_containers c
	WHERE c.compose_id IS NOT NULL AND ($2='' OR c.compose_id=nullif($2,'')::uuid)
	AND NOT EXISTS (SELECT FROM application_members m WHERE m.host_id=c.host_id AND m.identity_key=c.identity_key)
), members AS (
	SELECT m.application_id,m.id,m.host_id,coalesce(c.document->>'name',m.name) AS name,c.id AS container_id,c.service,c.document
	FROM application_members m JOIN apps ON apps.id=m.application_id
	LEFT JOIN LATERAL (
		SELECT * FROM monitored_containers c WHERE c.host_id=m.host_id AND c.identity_key=m.identity_key
		ORDER BY (c.document->>'state'='running') DESC,(c.document->>'created_at')::timestamptz DESC,c.id LIMIT 1
	) c ON true
	UNION ALL
	SELECT c.compose_id,c.id,c.host_id,c.document->>'name',c.id,c.service,c.document
	FROM monitored_containers c JOIN apps ON apps.id=c.compose_id AND apps.source='compose'
	WHERE NOT EXISTS (SELECT FROM application_members m WHERE m.host_id=c.host_id AND m.identity_key=c.identity_key)
), observed AS (
	SELECT m.*, h.display_name AS host_name, coalesce(` + online + `,false) AS host_online,
		coalesce(` + online + ` AND ` + fresh + ` AND t.docker='available' AND m.container_id IS NOT NULL
			AND m.document->>'state'<>'unknown'
			AND (m.document->>'state'<>'running' OR m.document->>'health'<>'unknown'),false) AS available
	FROM members m JOIN hosts h ON h.id=m.host_id ` + inventoryJoins + `
), counts AS (
	SELECT application_id,count(*) AS total,
	count(*) FILTER (WHERE available AND document->>'state'='running') AS running,
	count(*) FILTER (WHERE available AND document->>'state' IN ('created','exited','dead')) AS stopped,
	count(*) FILTER (WHERE available AND (document->>'health'='unhealthy' OR document->>'state'='dead')) AS unhealthy,
	count(*) FILTER (WHERE NOT available) AS unavailable,
	count(*) FILTER (WHERE available AND document->>'health'='starting') AS warming,
	sum((document->'stats'->>'cpu_percent')::float8) FILTER (WHERE available AND document->>'state'='running') AS cpu,
	sum((document->'stats'->>'memory_bytes')::float8) FILTER (WHERE available AND document->>'state'='running') AS memory,
	sum((document->'stats'->>'network_rx_bytes_per_second')::float8) FILTER (WHERE available AND document->>'state'='running') AS rx,
	sum((document->'stats'->>'network_tx_bytes_per_second')::float8) FILTER (WHERE available AND document->>'state'='running') AS tx
	FROM observed GROUP BY application_id
), summaries AS (
	SELECT apps.*,coalesce(c.total,0) AS total,coalesce(c.running,0) AS running,coalesce(c.stopped,0) AS stopped,
	coalesce(c.unhealthy,0) AS unhealthy,coalesce(c.unavailable,0) AS unavailable,c.cpu,c.memory,c.rx,c.tx,
	CASE WHEN c.total IS NULL THEN 'unknown' WHEN c.unavailable>0 THEN 'unavailable'
	WHEN c.unhealthy>0 THEN 'unhealthy' WHEN c.stopped=c.total THEN 'down'
	WHEN c.running<c.total OR c.warming>0 THEN 'degraded' ELSE 'healthy' END AS status
	FROM apps LEFT JOIN counts c ON c.application_id=apps.id
)
SELECT id,name,description,environment,source,created_at,updated_at,total,running,stopped,unhealthy,unavailable,cpu,memory,rx,tx,status,
	CASE WHEN $2<>'' THEN (SELECT coalesce(jsonb_agg(jsonb_build_object('id',m.id,'container_id',m.container_id,'host_id',m.host_id,
		'host_name',m.host_name,'host_online',m.host_online,'name',m.name,'service',m.service,
		'state',CASE WHEN m.available THEN m.document->>'state' ELSE 'unavailable' END,
		'health',CASE WHEN m.available THEN m.document->>'health' ELSE 'unknown' END) ORDER BY m.host_name,m.name,m.id),'[]')
		FROM (SELECT * FROM observed WHERE application_id=summaries.id ORDER BY host_name,name,id LIMIT 256) m)
	ELSE '[]'::jsonb END
FROM summaries WHERE ($3='' OR strpos(lower(name),lower($3))>0) AND ($4='' OR status=$4)
ORDER BY lower(name),id LIMIT $5 OFFSET $6`

func (s *Store) Applications(ctx context.Context, id, search, status string, limit, offset int) ([]Application, error) {
	rows, err := s.pool.Query(ctx, applicationSelect, s.heartbeat, id, search, status, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Application, error) {
		var a Application
		err := row.Scan(&a.ID, &a.Name, &a.Description, &a.Environment, &a.Source, &a.CreatedAt, &a.UpdatedAt, &a.Total,
			&a.Running, &a.Stopped, &a.Unhealthy, &a.Unavailable, &a.CPU, &a.Memory, &a.RX, &a.TX, &a.Status, &a.Members)
		return a, err
	})
}

func (s *Store) SaveApplication(ctx context.Context, id, actor, request string, input ApplicationInput) (string, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		event := "application_updated"
		var err error
		if id == "" {
			event = "application_created"
			err = tx.QueryRow(ctx, `INSERT INTO applications(name,description,environment) VALUES($1,$2,$3) RETURNING id`,
				input.Name, input.Description, input.Environment).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE applications SET name=$2,description=$3,environment=$4,updated_at=now()
				WHERE id=$1 RETURNING id`, id, input.Name, input.Description, input.Environment).Scan(&id)
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, id, event, request)
	})
	return id, err
}

func (s *Store) ChangeApplication(ctx context.Context, id, member, container, host, actor, request string, add bool) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var locked string
		if err := tx.QueryRow(ctx, `SELECT id FROM applications WHERE id=$1 FOR UPDATE`, id).Scan(&locked); err != nil {
			return err
		}
		var event string
		switch {
		case add:
			event = "application_container_added"
			var count int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM application_members WHERE application_id=$1`, id).Scan(&count); err != nil {
				return err
			}
			if count >= 256 {
				return ErrCapacity
			}
			if err := tx.QueryRow(ctx, `INSERT INTO application_members(application_id,host_id,identity_key,name)
				SELECT $1,host_id,identity_key,document->>'name' FROM monitored_containers WHERE id=$2 AND host_id=$3 RETURNING id`,
				id, container, host).Scan(&locked); err != nil {
				return err
			}
		case member != "":
			event = "application_container_removed"
			if err := tx.QueryRow(ctx, `DELETE FROM application_members WHERE application_id=$1 AND id=$2 RETURNING id`, id, member).Scan(&locked); err != nil {
				return err
			}
		default:
			event = "application_deleted"
			if _, err := tx.Exec(ctx, `DELETE FROM applications WHERE id=$1`, id); err != nil {
				return err
			}
		}
		if event != "application_deleted" {
			if _, err := tx.Exec(ctx, `UPDATE applications SET updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
		}
		return audit(ctx, tx, actor, id, event, request)
	})
}

var ErrCapacity = errors.New("capacity reached")
