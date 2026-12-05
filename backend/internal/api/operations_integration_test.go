package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/hosts"
	"github.com/jackc/pgx/v5/pgxpool"
)

type operationRecorder struct{ *httptest.ResponseRecorder }

func (operationRecorder) SetWriteDeadline(time.Time) error { return nil }

func verifyOperationIntegration(t *testing.T, ctx context.Context, handler http.Handler, origin string,
	pool *pgxpool.Pool, host hosts.Identity, other hosts.Identity, item hosts.ContainerView,
	admin, operator, viewer *http.Cookie,
) {
	const pollPath = "/api/v1/agent/operations/poll"
	container := "/api/v1/containers/" + item.ID
	logPath := container + "/logs?host_id=" + url.QueryEscape(host.HostID)
	actions := container + "/actions"
	request := func(ctx context.Context, method, path, token string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
		payload, _ := json.Marshal(body)
		r := httptest.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(payload))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(operationRecorder{w}, r)
		return w
	}
	expect := func(w *httptest.ResponseRecorder, status int, contains string) {
		t.Helper()
		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			t.Fatalf("want HTTP %d with %q, got %d with %s", status, contains, w.Code, w.Body.String())
		}
	}
	action := func(hostID, action string) map[string]string {
		return map[string]string{"host_id": hostID, "action": action}
	}
	poll := func(lane string) operation {
		t.Helper()
		w := request(ctx, "POST", pollPath, host.Credential, map[string]string{"lane": lane}, nil)
		expect(w, 200, "docker_id")
		var envelope struct{ Data operation }
		must(t, json.Unmarshal(w.Body.Bytes(), &envelope))
		if envelope.Data.DockerID != item.DockerID {
			t.Fatal("dispatch used the wrong Docker target")
		}
		return envelope.Data
	}
	update := func(job operation, payload operationUpdate, agent hosts.Identity) *httptest.ResponseRecorder {
		return request(ctx, "POST", "/api/v1/agent/operations/"+job.ID+"/updates", agent.Credential, payload, nil)
	}

	expect(request(ctx, "GET", logPath, "", nil, nil), 401, "")
	expect(request(ctx, "GET", logPath+"&tail=0", "", nil, viewer), 400, "invalid_log_filter")
	expect(request(ctx, "GET", container+"/logs?host_id="+other.HostID, "", nil, admin), 404, "container_not_found")
	expect(request(ctx, "POST", actions, "", action(host.HostID, "restart"), viewer), 403, "forbidden")
	expect(request(ctx, "POST", actions, "", action(host.HostID, "remove"), admin), 400, "invalid_action")
	expect(request(ctx, "POST", actions, "", action(other.HostID, "stop"), operator), 404, "container_not_found")
	expect(request(ctx, "POST", pollPath, "invalid", map[string]string{"lane": "logs"}, nil), 401, "")

	logResult := make(chan *httptest.ResponseRecorder, 1)
	go func() { logResult <- request(ctx, "GET", logPath, "", nil, viewer) }()
	logJob := poll("logs")
	expect(update(logJob, operationUpdate{}, other), 410, "operation_closed")
	expect(update(logJob, operationUpdate{Result: "ok", Entries: []logEntry{{Stream: "stderr", Text: host.Credential}}}, host), 204, "")
	w := <-logResult
	expect(w, 200, "event: end\ndata: \"ok\"")
	if !strings.Contains(w.Body.String(), "[REDACTED]") || strings.Contains(w.Body.String(), host.Credential) {
		t.Fatal("log excerpt leaked the agent credential")
	}

	live, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { logResult <- request(live, "GET", logPath+"&follow=true", "", nil, admin) }()
	logJob = poll("logs")
	if !logJob.Follow {
		t.Fatal("follow flag was not dispatched")
	}
	cancel()
	expect(<-logResult, 200, "")
	expect(update(logJob, operationUpdate{}, host), 410, "operation_closed")

	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- request(ctx, "POST", actions, "", action(host.HostID, "restart"), operator) }()
	job := poll("actions")
	expect(update(job, operationUpdate{Result: "ok"}, other), 410, "operation_closed")
	expect(update(job, operationUpdate{Result: "ok"}, host), 204, "")
	expect(<-result, 200, "succeeded")

	go func() { result <- request(ctx, "POST", actions, "", action(host.HostID, "pause"), admin) }()
	job = poll("actions")
	expect(update(job, operationUpdate{Result: "state_conflict"}, host), 204, "")
	expect(<-result, 409, "state_conflict")

	// The action is assigned but the agent connection disappears without an acknowledgement.
	go func() { result <- request(ctx, "POST", actions, "", action(host.HostID, "stop"), admin) }()
	job = poll("actions")
	expect(<-result, 504, "outcome_uncertain")
	expect(update(job, operationUpdate{Result: "ok"}, host), 410, "operation_closed")

	_, err := pool.Exec(ctx, "UPDATE hosts SET last_seen_at = now() - interval '16 seconds' WHERE id = $1", host.HostID)
	must(t, err)
	expect(request(ctx, "POST", actions, "", action(host.HostID, "start"), admin), 503, "agent_unavailable")
	expect(request(ctx, "GET", logPath, "", nil, viewer), 503, "agent_unavailable")
	// Restore the timestamp without violating the later coalesced-heartbeat checks.
	_, err = pool.Exec(ctx, "UPDATE hosts SET last_seen_at = now() WHERE id = $1", host.HostID)
	must(t, err)
	w = request(ctx, "GET", "/api/v1/audit-events", "", nil, admin)
	for _, detail := range []string{"container_restart", "requested", "succeeded", "forbidden", "state_conflict",
		"uncertain", "agent_unavailable", "request_id", "container_id", "actor_user_id"} {
		expect(w, 200, detail)
	}
	expect(request(ctx, "GET", "/api/v1/audit-events", "", nil, operator), 403, "")
}
