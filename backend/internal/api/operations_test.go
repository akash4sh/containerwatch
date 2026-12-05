package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/hosts"
)

func TestLogQueryValidation(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for _, query := range []string{
		"tail=0", "tail=201", "tail=all", "follow=maybe", "since=bad",
		"since=2026-11-01T00:00:00Z", "until=2026-12-05T00:00:00Z",
		"since=2026-12-04T11:00:00Z&until=2026-12-04T10:00:00Z",
		"follow=true&until=2026-12-04T11:00:00Z",
	} {
		if _, err := parseLogQuery(httptest.NewRequest("GET", "/?"+query, nil), now, 200); err == nil {
			t.Errorf("accepted invalid query %s", query)
		}
	}
	cmd, err := parseLogQuery(httptest.NewRequest("GET", "/?tail=5&follow=true&since=2026-12-04T09:00:00Z", nil), now, 200)
	if err != nil || cmd.Tail != 5 || !cmd.Follow || cmd.Since != "2026-12-04T09:00:00Z" || cmd.Deadline.Sub(now) != time.Minute {
		t.Fatalf("valid query parsed incorrectly: %+v, %v", cmd, err)
	}
}

func TestOperationBindingAndClosure(t *testing.T) {
	queue := newOperationQueue()
	target := hosts.AgentBinding{HostID: "one", AgentID: "active"}
	rotated := hosts.AgentBinding{HostID: "one", AgentID: "new"}
	deadline := time.Now().Add(time.Second)
	job := queue.enqueue(target, "admin", operation{Action: "start", Deadline: deadline})
	if queue.enqueue(target, "operator", operation{Action: "stop", Deadline: deadline}) != nil {
		t.Fatal("multiple concurrent actions for one host")
	}
	if queue.publish(target, job.ID, operationUpdate{Result: "ok"}) {
		t.Fatal("received a result before dispatch")
	}
	query := func(binding hosts.AgentBinding, lane string) *operation {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		return queue.acquire(ctx, binding, lane)
	}
	if query(rotated, "actions") != nil || query(target, "logs") != nil {
		t.Fatal("dispatched to the wrong identity or lane")
	}
	if first := query(target, "actions"); first == nil || first.ID != job.ID || query(target, "actions") != nil {
		t.Fatal("expected exactly one dispatch")
	}
	if queue.publish(rotated, job.ID, operationUpdate{Result: "ok"}) ||
		!queue.publish(target, job.ID, operationUpdate{Result: "ok"}) ||
		queue.publish(target, job.ID, operationUpdate{Result: "ok"}) {
		t.Fatal("allowed impersonation or duplicate results, or rejected a valid acknowledgement")
	}
	if !queue.remove(job) {
		t.Fatal("dispatch status lost when closing the job")
	}
	if queue.publish(target, job.ID, operationUpdate{}) {
		t.Fatal("agent work did not close when browser request ended")
	}
}

func TestLogQueueBoundsAndRedaction(t *testing.T) {
	queue := newOperationQueue()
	target := hosts.AgentBinding{HostID: "host", AgentID: "current"}
	cmd := operation{Action: "logs", Deadline: time.Now().Add(time.Second)}
	job := queue.enqueue(target, "viewer", cmd)
	if queue.enqueue(target, "two", cmd) == nil || queue.enqueue(target, "three", cmd) != nil {
		t.Fatal("log stream capacity not enforced")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for work := queue.acquire(ctx, target, "logs"); work != nil && work.ID != job.ID; work = queue.acquire(ctx, target, "logs") {
	}
	text := strings.Repeat("\x00", 4096)
	update := operationUpdate{Entries: make([]logEntry, 16)}
	for i := range update.Entries {
		update.Entries[i] = logEntry{Stream: "stdout", Text: text}
	}
	for attempts := 0; attempts < 4; attempts++ {
		accepted := queue.publish(target, job.ID, update)
		frame := <-job.updates
		if !accepted {
			if frame.Result != "limit" || len(frame.Entries) != 0 {
				t.Fatal("stream continued after output limit")
			}
			break
		}
		if attempts == 3 {
			t.Fatal("encoded log byte limit not enforced")
		}
	}
	token := "cwa_" + strings.Repeat("z", 43)
	if got := redactLog("token=" + token); got != "token=[REDACTED]" {
		t.Fatalf("unredacted known credential: %q", got)
	}
}
