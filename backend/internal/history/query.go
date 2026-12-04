package history

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const MaxPoints = 600

var intervals = []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 6 * time.Hour, 24 * time.Hour}

type Query struct {
	From, To time.Time
	Interval time.Duration
	Kind, ID string
	Metrics  []string
}

type Point struct {
	Time   time.Time           `json:"time"`
	Values map[string]*float64 `json:"values"`
}

type Series struct {
	From            time.Time `json:"from"`
	To              time.Time `json:"to"`
	IntervalSeconds int       `json:"interval_seconds"`
	Resolution      int       `json:"source_resolution_seconds"`
	Metrics         []string  `json:"metrics"`
	Points          []Point   `json:"points"`
}

func ValidMetrics(kind string, metrics []string) bool {
	if len(metrics) < 1 || len(metrics) > 12 {
		return false
	}
	seen := map[string]bool{}
	for _, metric := range metrics {
		if seen[metric] {
			return false
		}
		seen[metric] = true
		switch metric {
		case "cpu_percent", "memory_bytes", "memory_percent":
			continue
		}
		if kind == "host" {
			mount, ok := strings.CutPrefix(metric, "filesystem_percent:")
			if slices.Contains([]string{"uptime_seconds", "load_1", "load_5", "load_15"}, metric) ||
				(ok && strings.HasPrefix(mount, "/") && len(mount) <= 512 && utf8.ValidString(mount) && !strings.ContainsRune(mount, 0)) {
				continue
			}
		} else if slices.Contains([]string{
			"network_rx_bytes", "network_tx_bytes", "block_read_bytes", "block_write_bytes",
			"network_rx_bytes_per_second", "network_tx_bytes_per_second", "block_read_bytes_per_second", "block_write_bytes_per_second",
		}, metric) {
			continue
		}
		return false
	}
	return true
}

func (q *Query) Configure(now time.Time, retention Retention) (int, error) {
	if q.From.IsZero() || !q.From.Before(q.To) || q.To.After(now.Add(time.Minute)) ||
		q.To.Sub(q.From) > 180*24*time.Hour || !ValidMetrics(q.Kind, q.Metrics) {
		return 0, errors.New("invalid range or metric selection")
	}
	// Prefer the highest-resolution tier that covers the requested start.
	minimum := time.Duration(0)
	if q.From.Before(now.Add(-time.Duration(retention.Raw) * 24 * time.Hour)) {
		minimum = 5 * time.Minute
	}
	if q.From.Before(now.Add(-time.Duration(retention.FiveMinute) * 24 * time.Hour)) {
		minimum = time.Hour
	}
	if q.Interval == 0 {
		for _, interval := range intervals {
			if interval >= minimum && q.To.Sub(q.From.Truncate(interval)) <= MaxPoints*interval {
				q.Interval = interval
				break
			}
		}
	}
	if q.Interval < minimum || !slices.Contains(intervals, q.Interval) ||
		q.To.Sub(q.From.Truncate(q.Interval)) > MaxPoints*q.Interval {
		return 0, errors.New("interval is too fine or unsupported for the requested range")
	}
	// Use rollups for wide windows even when raw rows still cover the range.
	if q.Interval >= time.Hour && (minimum == time.Hour || q.Interval >= 2*time.Hour) {
		return 3600, nil
	}
	if q.Interval >= 5*time.Minute && minimum != time.Hour {
		return 300, nil
	}
	return 0, nil
}

type bucket struct {
	time   time.Time
	metric string
	value  float64
}

func Read(ctx context.Context, db *pgxpool.Pool, q Query, resolution int) (Series, error) {
	result := Series{From: q.From, To: q.To, IntervalSeconds: int(q.Interval.Seconds()), Resolution: resolution, Metrics: q.Metrics, Points: []Point{}}
	from, to := q.From, q.To
	if resolution != 0 {
		width := time.Duration(resolution) * time.Second
		if aligned := from.Truncate(width); !aligned.Equal(from) {
			from = aligned.Add(width)
		}
	}
	if !from.Before(to) {
		return result, nil
	}
	rows, err := db.Query(ctx, `SELECT date_bin($6 * interval '1 second', h.bucket, 'epoch'::timestamptz) AS at,
		m.key, (sum((m.value->>0)::numeric) / sum((m.value->>1)::numeric))::double precision
		FROM metric_history h CROSS JOIN LATERAL jsonb_each(h.metrics) m
		WHERE h.kind = $1 AND h.subject_id = $2 AND h.resolution = $3 AND h.bucket >= $4 AND h.bucket < $5 AND h.latest_at < $5
		  AND m.key = ANY($7::text[])
		GROUP BY at, m.key ORDER BY at`, q.Kind, q.ID, resolution, from, to, q.Interval.Seconds(), q.Metrics)
	if err != nil {
		return result, err
	}
	values, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (bucket, error) {
		var v bucket
		err := row.Scan(&v.time, &v.metric, &v.value)
		return v, err
	})
	if err != nil || len(values) == 0 {
		return result, err
	}
	start := q.From.Truncate(q.Interval)
	for at := start; at.Before(q.To); at = at.Add(q.Interval) {
		point := Point{Time: at.UTC(), Values: make(map[string]*float64, len(q.Metrics))}
		for _, metric := range q.Metrics {
			point.Values[metric] = nil
		}
		result.Points = append(result.Points, point)
	}
	for _, value := range values {
		i := int(value.time.Sub(start) / q.Interval)
		if i >= 0 && i < len(result.Points) {
			result.Points[i].Values[value.metric] = &value.value
		}
	}
	return result, nil
}
