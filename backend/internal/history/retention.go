package history

import (
	"context"
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Retention struct{ Raw, FiveMinute, Hourly int }

func (r Retention) Validate() error {
	if r.Raw < 1 || r.Raw > r.FiveMinute || r.FiveMinute > r.Hourly || r.Hourly > 365 {
		return errors.New("metric retention days must be in ascending order between 1 and 365")
	}
	return nil
}

func DefaultRetention() Retention { return Retention{7, 30, 180} }

func LoadRetention() (Retention, error) {
	r := DefaultRetention()
	for key, target := range map[string]*int{
		"METRIC_RAW_RETENTION_DAYS": &r.Raw,
		"METRIC_5M_RETENTION_DAYS":  &r.FiveMinute,
		"METRIC_1H_RETENTION_DAYS":  &r.Hourly,
	} {
		if value := os.Getenv(key); value != "" {
			days, err := strconv.Atoi(value)
			if err != nil {
				return r, errors.New(key + " must be a number of days")
			}
			*target = days
		}
	}
	return r, r.Validate()
}

// Prune deletes a bounded number of expired rows each run. Concurrent jobs
// skip rows already held by another worker or ingestion transaction.
func (r Retention) Prune(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	for _, tier := range []struct{ resolution, days int }{{0, r.Raw}, {300, r.FiveMinute}, {3600, r.Hourly}} {
		cutoff := now.UTC().Add(-time.Duration(tier.days) * 24 * time.Hour)
		for range 10 {
			tag, err := pool.Exec(ctx, `WITH expired AS (
				SELECT ctid FROM metric_history WHERE resolution = $1 AND bucket < $2
				ORDER BY bucket LIMIT 5000 FOR UPDATE SKIP LOCKED
			) DELETE FROM metric_history h USING expired e WHERE h.ctid = e.ctid`, tier.resolution, cutoff)
			if err != nil {
				return err
			}
			if tag.RowsAffected() < 5000 {
				break
			}
		}
	}
	return nil
}
