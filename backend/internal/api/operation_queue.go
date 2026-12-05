package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"sync"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/hosts"
)

const maxLogBytes = 512 << 10

type operation struct {
	ID       string    `json:"id"`
	DockerID string    `json:"docker_id"`
	Action   string    `json:"action"`
	Deadline time.Time `json:"deadline"`
	Follow   bool      `json:"follow,omitempty"`
	Tail     int       `json:"tail,omitempty"`
	Since    string    `json:"since,omitempty"`
	Until    string    `json:"until,omitempty"`
}

type logEntry struct {
	Time   *time.Time `json:"timestamp"`
	Stream string     `json:"stream"`
	Text   string     `json:"text"`
}

type operationUpdate struct {
	Entries []logEntry `json:"entries,omitempty"`
	Result  string     `json:"result,omitempty"`
}

type operationJob struct {
	lastUpdate time.Time
	operation
	binding  hosts.AgentBinding
	user     string
	assigned bool
	finished bool
	bytes    int
	updates  chan operationUpdate
	done     chan struct{}
}

type operationQueue struct {
	mu        sync.Mutex
	jobs      map[string]*operationJob
	changed   chan struct{}
	polls     map[hosts.AgentBinding]map[string]int
	pollCount int
}

func newOperationQueue() *operationQueue {
	return &operationQueue{jobs: make(map[string]*operationJob), changed: make(chan struct{}), polls: make(map[hosts.AgentBinding]map[string]int)}
}

func (q *operationQueue) enqueue(target hosts.AgentBinding, user string, command operation) *operationJob {
	q.mu.Lock()
	defer q.mu.Unlock()
	var userCount, hostCount int
	for _, job := range q.jobs {
		if job.user == user {
			userCount++
		}
		if job.binding.HostID == target.HostID && (job.Action == "logs") == (command.Action == "logs") {
			hostCount++
		}
	}
	hostLimit := 1
	if command.Action == "logs" {
		hostLimit = 2
	}
	if len(q.jobs) >= 64 || userCount >= 3 || hostCount >= hostLimit {
		return nil
	}
	command.ID = rand.Text()
	job := &operationJob{operation: command, binding: target, user: user, lastUpdate: time.Now(),
		updates: make(chan operationUpdate, 4), done: make(chan struct{})}
	q.jobs[job.ID] = job
	close(q.changed)
	q.changed = make(chan struct{})
	return job
}

func (q *operationQueue) remove(job *operationJob) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.jobs[job.ID] == job {
		delete(q.jobs, job.ID)
		close(job.done)
	}
	return job.assigned
}

func (q *operationQueue) beginPoll(target hosts.AgentBinding, lane string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	limit := 1
	if lane == "logs" {
		limit = 2
	}
	lanes := q.polls[target]
	if q.pollCount == 256 || lanes[lane] >= limit {
		return false
	}
	if lanes == nil {
		lanes = make(map[string]int, 2)
		q.polls[target] = lanes
	}
	q.pollCount++
	lanes[lane]++
	return true
}

func (q *operationQueue) endPoll(target hosts.AgentBinding, lane string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.pollCount--
	lanes := q.polls[target]
	lanes[lane]--
	if lanes["logs"] == 0 && lanes["actions"] == 0 {
		delete(q.polls, target)
	}
}

func (q *operationQueue) cancelUnassigned(job *operationJob) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if job.assigned {
		return false
	}
	delete(q.jobs, job.ID)
	close(job.done)
	return true
}

func (q *operationQueue) acquire(ctx context.Context, target hosts.AgentBinding, lane string) *operation {
	for ctx.Err() == nil {
		q.mu.Lock()
		for _, job := range q.jobs {
			if job.binding == target && (job.Action == "logs") == (lane == "logs") && !job.assigned && time.Now().Before(job.Deadline) {
				job.assigned = true
				command := job.operation
				q.mu.Unlock()
				return &command
			}
		}
		changed := q.changed
		q.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-changed:
		}
	}
	return nil
}

func (q *operationQueue) agentResponding(job *operationJob) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return time.Since(job.lastUpdate) < 9*time.Second
}

// publish checks the credential binding and bounds queued output. A slow
// consumer terminates its own stream without blocking the agent or other jobs.
func (q *operationQueue) publish(target hosts.AgentBinding, id string, update operationUpdate) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	job := q.jobs[id]
	if job == nil || job.binding != target || !job.assigned || job.finished || time.Now().After(job.Deadline) {
		return false
	}
	if len(update.Entries) != 0 && job.Action != "logs" {
		return false
	}
	if len(update.Entries) > 0 {
		encoded, err := json.Marshal(update.Entries)
		if err != nil {
			return false
		}
		job.bytes += len(encoded) + 32
	}
	if job.bytes > maxLogBytes {
		update = operationUpdate{Result: "limit"}
	}
	job.lastUpdate = time.Now()
	if len(update.Entries) == 0 && update.Result == "" {
		return true
	}
	select {
	case job.updates <- update:
		job.finished = update.Result != ""
		return update.Result != "limit"
	default:
		delete(q.jobs, id)
		close(job.done)
		return false
	}
}
