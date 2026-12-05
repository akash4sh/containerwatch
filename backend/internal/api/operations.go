package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/auth"
	"github.com/akash4sh/containerwatch/backend/internal/hosts"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var dockerIDPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (a *API) operationRoutes(r chi.Router) {
	r.With(a.authenticate, a.requireRoles(auth.Admin, auth.Operator, auth.Viewer)).
		Get("/api/v1/containers/{containerID}/logs", a.endpoint(a.containerLogs))
	r.With(a.authenticate, a.sameOrigin).
		Post("/api/v1/containers/{containerID}/actions", a.endpoint(a.containerAction))
}

func operationTimeout(path string) time.Duration {
	if strings.HasPrefix(path, "/api/v1/containers/") {
		switch {
		case strings.HasSuffix(path, "/logs"):
			return 65 * time.Second
		case strings.HasSuffix(path, "/actions"):
			return 50 * time.Second
		}
	}
	return 10 * time.Second
}

func validUUID(id string) bool {
	var uuid pgtype.UUID
	return len(id) == 36 && uuid.Scan(id) == nil
}

func (a *API) operationContainer(r *http.Request, host string) (hosts.ContainerView, error) {
	id := chi.URLParam(r, "containerID")
	if !validUUID(id) || !validUUID(host) {
		return hosts.ContainerView{}, problem(400, "invalid_target", "Provide valid host and container IDs.")
	}
	item, err := a.hosts.Container(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !strings.EqualFold(host, item.HostID)) {
		return item, problem(404, "container_not_found", "Container not found on the specified host.")
	}
	if err == nil && !dockerIDPattern.MatchString(item.DockerID) {
		return item, problem(409, "invalid_inventory", "Container inventory is unavailable.")
	}
	return item, err
}

func (a *API) operationAgent(r *http.Request, host string) (hosts.AgentBinding, error) {
	binding, err := a.hosts.OperationAgent(r.Context(), host)
	if errors.Is(err, hosts.ErrNotFound) {
		return binding, problem(503, "agent_unavailable", "The host or agent is offline.")
	}
	return binding, err
}

func (a *API) pollOperation(w http.ResponseWriter, r *http.Request) error {
	credential := bearer(r)
	binding, err := a.hosts.AgentBinding(r.Context(), credential)
	if err != nil {
		return hostError(err)
	}
	var input struct {
		Lane string `json:"lane"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		return err
	}
	if input.Lane != "logs" && input.Lane != "actions" {
		return problem(400, "invalid_lane", "Provide a valid operation lane.")
	}
	if !a.operations.beginPoll(binding, input.Lane) {
		return problem(429, "agent_poll_busy", "Too many pending agent polls.")
	}
	defer a.operations.endPoll(binding, input.Lane)
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	command := a.operations.acquire(ctx, binding, input.Lane)
	if command == nil {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	if _, err := a.hosts.AgentBinding(r.Context(), credential); err != nil {
		return hostError(err)
	}
	success(w, r, command)
	return nil
}

func (a *API) updateOperation(w http.ResponseWriter, r *http.Request) error {
	binding, err := a.hosts.AgentBinding(r.Context(), bearer(r))
	if err != nil {
		return hostError(err)
	}
	var update operationUpdate
	if err := decodeJSONLimit(w, r, &update, 400<<10); err != nil {
		return err
	}
	switch update.Result {
	case "", "ok", "missing", "state_conflict", "docker_error", "timeout", "not_started", "limit":
	default:
		return problem(400, "invalid_result", "Invalid operation result.")
	}
	if len(update.Entries) > 16 {
		return problem(400, "invalid_entries", "Too many log entries.")
	}
	for i := range update.Entries {
		entry := &update.Entries[i]
		if len(entry.Text) > 4096 || (entry.Stream != "stdout" && entry.Stream != "stderr") {
			return problem(400, "invalid_entries", "Invalid log entry.")
		}
		entry.Text = redactLog(entry.Text)
		if entry.Time != nil {
			utc := entry.Time.UTC()
			entry.Time = &utc
		}
	}
	if !a.operations.publish(binding, chi.URLParam(r, "jobID"), update) {
		return problem(410, "operation_closed", "This operation is no longer accepting updates.")
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

var knownSecret = regexp.MustCompile(`(?:cwa_|cwe_)[A-Za-z0-9_-]{43}`)

func redactLog(text string) string {
	return knownSecret.ReplaceAllString(text, "[REDACTED]")
}

func parseLogQuery(r *http.Request, now time.Time, maxTail int) (operation, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	bad := problem(400, "invalid_log_filter", "Use a valid follow flag and time range within the last 30 days.")
	command := operation{Action: "logs", Tail: min(200, maxTail), Deadline: now.Add(20 * time.Second)}
	if err != nil {
		return command, bad
	}
	for key, values := range q {
		switch key {
		case "host_id", "tail", "follow", "since", "until":
			if len(values) == 1 {
				continue
			}
		}
		return command, bad
	}
	if raw := q.Get("tail"); raw != "" {
		tail, err := strconv.Atoi(raw)
		if err != nil || tail < 1 || tail > maxTail {
			return command, problem(400, "invalid_log_filter", fmt.Sprintf("Choose a tail size between 1 and %d.", maxTail))
		}
		command.Tail = tail
	}
	switch q.Get("follow") {
	case "", "false":
	case "true":
		command.Follow = true
		command.Deadline = now.Add(time.Minute)
	default:
		return command, bad
	}
	var since, until time.Time
	for name, parsed := range map[string]*time.Time{"since": &since, "until": &until} {
		if raw := q.Get(name); raw != "" {
			value, err := time.Parse(time.RFC3339Nano, raw)
			if err != nil || value.Before(now.AddDate(0, 0, -30)) || value.After(now) {
				return command, bad
			}
			*parsed = value.UTC()
		}
	}
	if !until.IsZero() && (command.Follow || (!since.IsZero() && !since.Before(until))) {
		return command, bad
	}
	if !since.IsZero() {
		command.Since = since.Format(time.RFC3339Nano)
	}
	if !until.IsZero() {
		command.Until = until.Format(time.RFC3339Nano)
	}
	return command, nil
}

func (a *API) containerLogs(w http.ResponseWriter, r *http.Request) error {
	maxTail := a.config.LogMaxTail
	if maxTail == 0 {
		maxTail = 1000
	}
	command, err := parseLogQuery(r, time.Now(), maxTail)
	if err != nil {
		return err
	}
	item, err := a.operationContainer(r, r.URL.Query().Get("host_id"))
	if err != nil {
		return err
	}
	target, err := a.operationAgent(r, item.HostID)
	if err != nil {
		return err
	}
	user, _ := auth.CurrentUser(r.Context())
	command.DockerID = item.DockerID
	job := a.operations.enqueue(target, user.ID, command)
	if job == nil {
		return operationBusy()
	}
	defer a.operations.remove(job)
	controller := http.NewResponseController(w)
	if err := controller.SetWriteDeadline(time.Now().Add(8 * time.Second)); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil || controller.Flush() != nil {
		return nil
	}
	ping := time.NewTicker(4 * time.Second)
	defer ping.Stop()
	timer := time.NewTimer(time.Until(job.Deadline))
	defer timer.Stop()

	for {
		var update operationUpdate
		select {
		case <-r.Context().Done():
			return nil
		case <-job.done:
			update.Result = "limit"
		case <-timer.C:
			update.Result = "timeout"
			if job.Follow {
				update.Result = "window_ended"
			}
		case update = <-job.updates:
		case <-ping.C:
			if _, err := a.auth.SessionUser(r.Context(), a.token(r)); err != nil {
				update.Result = "session_ended"
			} else if binding, err := a.hosts.OperationAgent(r.Context(), item.HostID); err != nil || binding != target || !a.operations.agentResponding(job) {
				update.Result = "agent_unavailable"
			}
		}
		if controller.SetWriteDeadline(time.Now().Add(8*time.Second)) != nil {
			return nil
		}
		if len(update.Entries) == 0 && update.Result == "" {
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil || controller.Flush() != nil {
				return nil
			}
			continue
		}
		if len(update.Entries) != 0 && !sendLogEvent(w, controller, "entries", update.Entries) {
			return nil
		}
		if update.Result != "" {
			sendLogEvent(w, controller, "end", update.Result)
			return nil
		}
	}
}

func sendLogEvent(w http.ResponseWriter, controller *http.ResponseController, name string, data any) bool {
	payload, err := json.Marshal(data)
	if err != nil {
		return false
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, payload)
	return err == nil && controller.Flush() == nil
}

func operationBusy() *apiError {
	return problem(429, "operation_busy", "Operation capacity reached. Try again shortly.")
}

func allowedAction(action string) bool {
	switch action {
	case "start", "stop", "restart", "pause", "unpause":
		return true
	default:
		return false
	}
}

func (a *API) containerAction(w http.ResponseWriter, r *http.Request) error {
	var input struct {
		HostID string `json:"host_id"`
		Action string `json:"action"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		return err
	}
	item, err := a.operationContainer(r, input.HostID)
	if err != nil {
		return err
	}
	user, _ := auth.CurrentUser(r.Context())
	action := input.Action
	if !allowedAction(action) {
		action = "invalid_action"
	}
	var outcome, reason string
	record := func(ctx context.Context, outcome, reason string) error {
		return a.hosts.ActionAudit(ctx, user.ID, item.HostID, item.ID, action, requestID(r), outcome, reason)
	}
	if err := record(r.Context(), "requested", ""); err != nil {
		return err
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Second)
		defer cancel()
		if err := record(ctx, outcome, reason); err != nil {
			a.log.Error("cannot append action outcome", "request_id", requestID(r), "error_type", errorType(err))
		}
	}()
	outcome = "failed"
	if user.Role != auth.Admin && user.Role != auth.Operator {
		reason = "forbidden"
		return problem(403, reason, "Your role does not allow container actions.")
	}
	if action == "invalid_action" {
		reason = action
		return problem(400, reason, "Select a supported container action.")
	}
	if !a.config.ContainerActionsEnabled {
		reason = "actions_disabled"
		return problem(403, reason, "Container actions are disabled on this installation.")
	}
	target, err := a.operationAgent(r, item.HostID)
	if err != nil {
		reason = "agent_unavailable"
		return err
	}
	timeout := a.config.ContainerActionTimeout
	if timeout == 0 {
		timeout = 20 * time.Second
	}
	job := a.operations.enqueue(target, user.ID, operation{Action: action, DockerID: item.DockerID, Deadline: time.Now().Add(timeout)})
	if job == nil {
		reason = "operation_busy"
		return operationBusy()
	}
	defer a.operations.remove(job)
	// After dispatch, wait for a result even if the browser disconnects so audit
	// outcomes reflect the agent acknowledgement. Work is always time bounded.
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(job.Deadline.Add(5 * time.Second))
	timer := time.NewTimer(time.Until(job.Deadline))
	defer timer.Stop()
	disconnected := r.Context().Done()
	for reason == "" {
		select {
		case update := <-job.updates:
			reason = update.Result
		case <-disconnected:
			if a.operations.cancelUnassigned(job) {
				reason = "client_disconnected"
				return nil
			}
			disconnected = nil
		case <-timer.C:
			if !a.operations.remove(job) {
				reason = "agent_unavailable"
			} else {
				reason = "timeout"
			}
		}
	}
	switch reason {
	case "ok":
		outcome, reason = "succeeded", ""
		a.events.notify()
		success(w, r, map[string]string{"outcome": outcome, "action": action})
		return nil
	case "missing":
		return problem(404, reason, "Docker no longer has this container.")
	case "state_conflict":
		return problem(409, reason, "The container state does not allow this action.")
	case "agent_unavailable", "not_started":
		return problem(503, reason, "The agent could not start the action before its deadline.")
	case "timeout":
		outcome = "uncertain"
		return problem(504, "outcome_uncertain", "The agent did not confirm the result. Refresh the container state before trying again.")
	default:
		reason = "docker_error"
		return problem(502, reason, "Docker could not complete the action.")
	}
}
