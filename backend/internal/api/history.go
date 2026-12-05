package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/auth"
	"github.com/akash4sh/containerwatch/backend/internal/history"
	"github.com/akash4sh/containerwatch/backend/internal/hosts"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (a *API) historyRoutes(r chi.Router) {
	read := a.requireRoles(auth.Admin, auth.Operator, auth.Viewer)
	r.With(a.authenticate, read).Get("/api/v1/hosts/{hostID}/metrics", a.endpoint(a.historical("host", "hostID")))
	r.With(a.authenticate, read).Get("/api/v1/containers/{containerID}/metrics", a.endpoint(a.historical("container", "containerID")))
	r.With(a.authenticate, read).Get("/api/v1/overview", a.endpoint(a.overview))
}

func (a *API) historical(kind, idKey string) endpoint {
	return func(w http.ResponseWriter, r *http.Request) error {
		id := chi.URLParam(r, idKey)
		var uuid pgtype.UUID
		if len(id) != 36 || uuid.Scan(id) != nil {
			return problem(400, "invalid_resource", "Provide a valid resource ID.")
		}
		now := time.Now().UTC()
		q := history.Query{Kind: kind, ID: id, From: now.Add(-time.Hour), To: now}
		params := r.URL.Query()
		if len(r.URL.RawQuery) > 8192 || (params.Has("from") != params.Has("to")) {
			return problem(400, "invalid_range", "Supply both from and to as RFC3339 timestamps.")
		}
		if params.Has("from") {
			var fromErr, toErr error
			q.From, fromErr = time.Parse(time.RFC3339, params.Get("from"))
			q.To, toErr = time.Parse(time.RFC3339, params.Get("to"))
			if fromErr != nil || toErr != nil {
				return problem(400, "invalid_range", "Supply both from and to as RFC3339 timestamps.")
			}
			q.From, q.To = q.From.UTC(), q.To.UTC()
		}
		q.Metrics = params["metric"]
		if len(q.Metrics) == 0 {
			q.Metrics = []string{"cpu_percent", "memory_percent"}
		}
		if interval := params.Get("interval"); interval != "" && interval != "auto" {
			var err error
			q.Interval, err = time.ParseDuration(interval)
			if err != nil || q.Interval <= 0 {
				return problem(400, "invalid_interval", "Provide a supported interval or auto.")
			}
		}
		retention := a.config.HistoryRetention
		if retention.Raw == 0 {
			retention = history.DefaultRetention()
		}
		resolution, err := q.Configure(now, retention)
		if err != nil {
			return problem(400, "invalid_history_query", err.Error())
		}
		result, err := a.hosts.History(r.Context(), q, resolution)
		if err != nil {
			return hostError(err)
		}
		success(w, r, result)
		return nil
	}
}

func (a *API) overview(w http.ResponseWriter, r *http.Request) error {
	host := strings.TrimSpace(r.URL.Query().Get("host_id"))
	var uuid pgtype.UUID
	if host != "" && (len(host) != 36 || uuid.Scan(host) != nil) {
		return problem(400, "invalid_host_id", "Provide a valid host ID.")
	}
	overview, err := a.hosts.Overview(r.Context(), host)
	if err != nil {
		return err
	}
	if host != "" && overview.TotalHosts == 0 {
		return hostError(hosts.ErrNotFound)
	}
	result := struct {
		hosts.Overview
		ActiveAlerts *int               `json:"active_alerts"`
		Activity     []hosts.AuditEvent `json:"activity"`
	}{Overview: overview}
	if a.workspace != nil {
		count, err := a.workspace.ActiveCount(r.Context(), host)
		if err != nil {
			return err
		}
		result.ActiveAlerts = &count
	}
	if user, ok := auth.CurrentUser(r.Context()); ok && user.Role == auth.Admin {
		result.Activity, err = a.hosts.Audit(r.Context(), 5, 0)
		if err != nil {
			return err
		}
		if result.Activity == nil {
			result.Activity = []hosts.AuditEvent{}
		}
	}
	success(w, r, result)
	return nil
}
