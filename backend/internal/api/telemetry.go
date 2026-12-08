package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/hosts"
	"github.com/akash4sh/containerwatch/backend/internal/telemetry"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (a *API) ingestTelemetry(w http.ResponseWriter, r *http.Request) (result error) {
	defer func() {
		if result == nil {
			a.ingestOK.Add(1)
		} else {
			a.ingestFailed.Add(1)
		}
	}()
	select {
	case a.telemetrySlots <- struct{}{}:
		defer func() { <-a.telemetrySlots }()
	default:
		w.Header().Set("Retry-After", "5")
		return problem(http.StatusTooManyRequests, "ingestion_busy", "Telemetry capacity reached.")
	}
	var sample telemetry.Snapshot
	credential := bearer(r)
	if err := a.hosts.CheckTelemetryCredential(r.Context(), credential); err != nil {
		return hostError(err)
	}
	if err := decodeJSONLimit(w, r, &sample, 8<<20); err != nil {
		return err
	}
	if err := sample.Validate(time.Now()); err != nil {
		return problem(http.StatusBadRequest, "invalid_telemetry", err.Error())
	}
	err := a.hosts.SaveTelemetry(r.Context(), credential, sample)
	if err != nil {
		return hostError(err)
	}
	a.events.notify()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) hostTelemetry(w http.ResponseWriter, r *http.Request) error {
	id, err := hostID(r)
	if err != nil {
		return err
	}
	sample, err := a.hosts.CurrentTelemetry(r.Context(), id)
	if err != nil {
		return hostError(err)
	}
	success(w, r, struct {
		Sample *hosts.CurrentTelemetry `json:"sample"`
	}{sample})
	return nil
}

func (a *API) listContainers(w http.ResponseWriter, r *http.Request) error {
	limit, offset, err := page(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	f := hosts.ContainerFilter{
		Host: q.Get("host_id"), State: q.Get("state"), Health: q.Get("health"),
		Project: q.Get("project"), Search: strings.TrimSpace(q.Get("search")),
		Sort: q.Get("sort"), Limit: limit + 1, Offset: offset,
	}
	var id pgtype.UUID
	if (f.Host != "" && (len(f.Host) != 36 || id.Scan(f.Host) != nil)) ||
		len(f.Search) > 256 || len(f.Project) > 128 || len(f.State) > 32 || len(f.Health) > 32 || len(f.Sort) > 32 {
		return problem(400, "invalid_container_filter", "Provide valid container filters.")
	}
	items, err := a.hosts.Containers(r.Context(), f)
	if err != nil {
		return err
	}
	writePage(w, r, items, limit, offset)
	return nil
}

func (a *API) containerDetail(w http.ResponseWriter, r *http.Request) error {
	raw := chi.URLParam(r, "containerID")
	var id pgtype.UUID
	if len(raw) != 36 || id.Scan(raw) != nil {
		return problem(400, "invalid_container_id", "Provide a valid container ID.")
	}
	item, err := a.hosts.Container(r.Context(), raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem(404, "container_not_found", "Container not found.")
	}
	if err != nil {
		return err
	}
	success(w, r, struct {
		hosts.ContainerView
		ActionsEnabled bool `json:"actions_enabled"`
	}{item, a.config.ContainerActionsEnabled})
	return nil
}
