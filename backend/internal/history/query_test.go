package history

import (
	"testing"
	"time"
)

func TestSupportedRanges(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 3, 0, 0, time.UTC)
	for _, span := range []time.Duration{15 * time.Minute, time.Hour, 6 * time.Hour, 24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour} {
		q := Query{From: now.Add(-span), To: now, Kind: "host", Metrics: []string{"cpu_percent", "filesystem_percent:/mnt/a"}}
		if _, err := q.Configure(now, DefaultRetention()); err != nil || q.To.Sub(q.From.Truncate(q.Interval)) > MaxPoints*q.Interval {
			t.Fatalf("unbounded or invalid interval for %s: %v", span, err)
		}
	}
	q := Query{From: now.Add(-181 * 24 * time.Hour), To: now, Kind: "host", Metrics: []string{"cpu_percent"}}
	if _, err := q.Configure(now, DefaultRetention()); err == nil {
		t.Fatal("excessive window accepted")
	}
	q.From, q.Interval = now.Add(-24*time.Hour), 15*time.Second
	if _, err := q.Configure(now, DefaultRetention()); err == nil {
		t.Fatal("excessive resolution accepted")
	}
}
