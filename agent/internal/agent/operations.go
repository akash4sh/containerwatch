package agent

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/akash4sh/containerwatch/agent/internal/collect"
)

type operation struct {
	ID       string    `json:"id"`
	DockerID string    `json:"docker_id"`
	Action   string    `json:"action"`
	Deadline time.Time `json:"deadline"`
	Follow   bool      `json:"follow"`
	Tail     int       `json:"tail"`
	Since    string    `json:"since"`
	Until    string    `json:"until"`
}

type operationUpdate struct {
	Entries []collect.LogEntry `json:"entries,omitempty"`
	Result  string             `json:"result,omitempty"`
}

var operationID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func runOperations(ctx context.Context, client *Client, collector *collect.Collector, identity Identity, lane string, cfg Config, refresh chan<- struct{}) {
	for ctx.Err() == nil {
		var response struct{ Data operation }
		err := client.send(ctx, "operations/poll", identity.Credential,
			map[string]string{"lane": lane}, http.StatusOK, &response)
		var status HTTPError
		if errors.As(err, &status) && status == http.StatusNoContent {
			continue
		}
		if err != nil || !operationID.MatchString(response.Data.ID) {
			timer := time.NewTimer(2 * time.Second)
			select {
			case <-ctx.Done():
			case <-timer.C:
			}
			timer.Stop()
			continue
		}
		work := response.Data
		update := func(ctx context.Context, payload operationUpdate) error {
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			return client.send(ctx, "operations/"+work.ID+"/updates", identity.Credential,
				payload, http.StatusNoContent, nil)
		}
		if (lane == "logs") != (work.Action == "logs") || !time.Now().Before(work.Deadline) {
			continue
		}
		// Check the work is still accepted before hitting the Docker socket.
		if update(ctx, operationUpdate{}) != nil {
			continue
		}
		if lane == "logs" {
			streamLogs(ctx, collector, work, cfg.LogReadLimit, update)
		} else {
			deadline := minTime(work.Deadline.Add(-2*time.Second), time.Now().Add(cfg.ActionTimeout))
			actionCtx, cancel := context.WithDeadline(ctx, deadline)
			result := collector.Action(actionCtx, work.DockerID, work.Action)
			cancel()
			if result == "ok" {
				select {
				case refresh <- struct{}{}:
				default:
				}
			}
			_ = update(ctx, operationUpdate{Result: result})
		}
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func streamLogs(ctx context.Context, collector *collect.Collector, work operation, limit int64, update func(context.Context, operationUpdate) error) {
	bounded, cancel := context.WithDeadline(ctx, work.Deadline)
	entries := make(chan collect.LogEntry, 16)
	result := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		result <- collector.Logs(bounded, work.DockerID, collect.LogOptions{
			Since: work.Since, Until: work.Until, Tail: work.Tail, Follow: work.Follow, ReadLimit: limit,
		}, func(entry collect.LogEntry) error {
			select {
			case entries <- entry:
				return nil
			case <-bounded.Done():
				return bounded.Err()
			}
		})
		close(entries)
	}()
	defer func() {
		cancel()
		<-done
	}()
	heartbeat := time.NewTicker(2 * time.Second)
	defer heartbeat.Stop()
	batch := make([]collect.LogEntry, 0, 16)
	flush := time.NewTicker(200 * time.Millisecond)
	defer flush.Stop()
	for {
		select {
		case <-bounded.Done():
			return
		case entry, ok := <-entries:
			if !ok {
				_ = update(bounded, operationUpdate{Entries: batch, Result: <-result})
				return
			}
			batch = append(batch, entry)
			if len(batch) < cap(batch) {
				continue
			}
		case <-flush.C:
			if len(batch) == 0 {
				continue
			}
		case <-heartbeat.C:
		}
		if update(bounded, operationUpdate{Entries: batch}) != nil {
			return
		}
		batch = batch[:0]
	}
}
