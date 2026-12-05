package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/akash4sh/containerwatch/backend/internal/auth"
	"github.com/akash4sh/containerwatch/backend/internal/hosts"
	"github.com/akash4sh/containerwatch/backend/internal/workspace"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (a *API) workspaceRoutes(r chi.Router) {
	read := a.requireRoles(auth.Admin, auth.Operator, auth.Viewer)
	admin := a.requireRoles(auth.Admin)
	operate := a.requireRoles(auth.Admin, auth.Operator)
	r.Route("/api/v1/applications", func(r chi.Router) {
		r.Use(a.authenticate)
		r.With(read).Get("/", a.endpoint(a.listApplications))
		r.With(read).Get("/{id}", a.endpoint(a.application))
		r.With(admin, a.sameOrigin).Post("/", a.endpoint(a.saveApplication))
		r.With(admin, a.sameOrigin).Patch("/{id}", a.endpoint(a.saveApplication))
		r.With(admin, a.sameOrigin).Delete("/{id}", a.endpoint(a.changeApplication(false)))
		r.With(admin, a.sameOrigin).Post("/{id}/members", a.endpoint(a.changeApplication(true)))
		r.With(admin, a.sameOrigin).Delete("/{id}/members/{member}", a.endpoint(a.changeApplication(false)))
	})
	r.Route("/api/v1/alert-rules", func(r chi.Router) {
		r.Use(a.authenticate)
		r.With(admin).Get("/", a.endpoint(a.listRules))
		r.With(admin, a.sameOrigin).Post("/", a.endpoint(a.saveRule(false)))
		r.With(admin, a.sameOrigin).Patch("/{id}", a.endpoint(a.saveRule(false)))
		r.With(admin, a.sameOrigin).Delete("/{id}", a.endpoint(a.saveRule(true)))
	})
	r.Route("/api/v1/alerts", func(r chi.Router) {
		r.Use(a.authenticate)
		r.With(read).Get("/", a.endpoint(a.listAlerts))
		r.With(read).Get("/{id}", a.endpoint(a.alert))
		r.With(operate, a.sameOrigin).Post("/{id}/acknowledge", a.endpoint(a.changeAlert(false)))
		r.With(admin, a.sameOrigin).Post("/{id}/resolve", a.endpoint(a.changeAlert(true)))
	})
}

func workspaceError(err error) error {
	var postgres *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return problem(404, "resource_not_found", "The requested resource or association was not found.")
	case errors.Is(err, workspace.ErrState):
		return problem(409, "alert_state_changed", "Refresh the alert to see its current state.")
	case errors.Is(err, workspace.ErrCapacity):
		return problem(409, "capacity_reached", "This installation reached the configured capacity for this operation.")
	case errors.As(err, &postgres) && postgres.Code == "23505":
		return problem(409, "relationship_conflict", "This name or container association is already in use.")
	default:
		return err
	}
}

func workspaceID(r *http.Request, key string, optional bool) (string, error) {
	id := chi.URLParam(r, key)
	if !(optional && id == "") && !validUUID(id) {
		return "", problem(400, "invalid_id", "Provide a valid resource ID.")
	}
	return id, nil
}

func workspaceText(name, description string) bool {
	return hosts.ValidText(name, 100) && (description == "" || hosts.ValidText(description, 1000))
}

func (a *API) listApplications(w http.ResponseWriter, r *http.Request) error {
	limit, offset, err := page(r)
	if err != nil {
		return err
	}
	search, status := strings.TrimSpace(r.URL.Query().Get("search")), r.URL.Query().Get("status")
	switch status {
	case "", "healthy", "unhealthy", "degraded", "down", "unavailable", "unknown":
	default:
		return problem(400, "invalid_status", "Choose a supported application status.")
	}
	if search != "" && !hosts.ValidText(search, 100) {
		return problem(400, "invalid_search", "Provide a search term up to 100 bytes.")
	}
	items, err := a.workspace.Applications(r.Context(), "", search, status, limit+1, offset)
	if err != nil {
		return err
	}
	writePage(w, r, items, limit, offset)
	return nil
}

func (a *API) application(w http.ResponseWriter, r *http.Request) error {
	id, err := workspaceID(r, "id", false)
	if err != nil {
		return err
	}
	items, err := a.workspace.Applications(r.Context(), id, "", "", 1, 0)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return workspaceError(pgx.ErrNoRows)
	}
	success(w, r, items[0])
	return nil
}

func (a *API) saveApplication(w http.ResponseWriter, r *http.Request) error {
	id, err := workspaceID(r, "id", true)
	if err != nil {
		return err
	}
	var input workspace.ApplicationInput
	if err := decodeJSON(w, r, &input); err != nil {
		return err
	}
	input.Name = strings.TrimSpace(input.Name)
	if !workspaceText(input.Name, input.Description) || (input.Environment != "" && !hosts.ValidText(input.Environment, 100)) {
		return problem(400, "invalid_application", "Provide a name up to 100 bytes and valid description and environment.")
	}
	user, _ := auth.CurrentUser(r.Context())
	saved, err := a.workspace.SaveApplication(r.Context(), id, user.ID, requestID(r), input)
	return a.savedWorkspace(w, r, saved, id == "", err)
}

func (a *API) savedWorkspace(w http.ResponseWriter, r *http.Request, id string, created bool, err error) error {
	if err != nil {
		return workspaceError(err)
	}
	a.events.notify()
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, response{Data: map[string]string{"id": id}, RequestID: requestID(r)})
	return nil
}

func (a *API) workspaceMutation(w http.ResponseWriter, err error) error {
	if err != nil {
		return workspaceError(err)
	}
	a.events.notify()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) changeApplication(add bool) endpoint {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := workspaceID(r, "id", false)
		if err != nil {
			return err
		}
		member, err := workspaceID(r, "member", true)
		if err != nil {
			return err
		}
		var input struct {
			ContainerID string `json:"container_id"`
			HostID      string `json:"host_id"`
		}
		if add {
			if err := decodeJSON(w, r, &input); err != nil {
				return err
			}
			if !validUUID(input.ContainerID) || !validUUID(input.HostID) {
				return problem(400, "invalid_target", "Provide valid host and container IDs.")
			}
		}
		user, _ := auth.CurrentUser(r.Context())
		return a.workspaceMutation(w, a.workspace.ChangeApplication(r.Context(), id, member, input.ContainerID, input.HostID, user.ID, requestID(r), add))
	}
}

func (a *API) listRules(w http.ResponseWriter, r *http.Request) error {
	limit, offset, err := page(r)
	if err != nil {
		return err
	}
	items, err := a.workspace.Rules(r.Context(), limit+1, offset)
	if err != nil {
		return err
	}
	writePage(w, r, items, limit, offset)
	return nil
}

func (a *API) saveRule(remove bool) endpoint {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := workspaceID(r, "id", !remove)
		if err != nil {
			return err
		}
		var input workspace.RuleInput
		if !remove {
			if err := decodeJSON(w, r, &input); err != nil {
				return err
			}
			input.Name = strings.TrimSpace(input.Name)
			if !workspaceText(input.Name, input.Description) || (input.ScopeID != nil && !validUUID(*input.ScopeID)) {
				return problem(400, "invalid_rule", "Provide a valid rule name, description, and resource scope.")
			}
			if err := input.Validate(); err != nil {
				return problem(400, "invalid_rule", err.Error())
			}
		}
		user, _ := auth.CurrentUser(r.Context())
		saved, err := a.workspace.SaveRule(r.Context(), id, user.ID, requestID(r), input, remove)
		if remove {
			return a.workspaceMutation(w, err)
		}
		return a.savedWorkspace(w, r, saved, id == "", err)
	}
}

func (a *API) listAlerts(w http.ResponseWriter, r *http.Request) error {
	limit, offset, err := page(r)
	if err != nil {
		return err
	}
	state, severity := r.URL.Query().Get("state"), r.URL.Query().Get("severity")
	if state != "" && state != "active" && state != "resolved" {
		return problem(400, "invalid_alert_state", "Choose active or resolved.")
	}
	if severity != "" && severity != "info" && severity != "warning" && severity != "critical" {
		return problem(400, "invalid_severity", "Choose a supported severity.")
	}
	items, err := a.workspace.Alerts(r.Context(), "", state, severity, limit+1, offset)
	if err != nil {
		return err
	}
	writePage(w, r, items, limit, offset)
	return nil
}

func (a *API) alert(w http.ResponseWriter, r *http.Request) error {
	id, err := workspaceID(r, "id", false)
	if err != nil {
		return err
	}
	items, err := a.workspace.Alerts(r.Context(), id, "", "", 1, 0)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return workspaceError(pgx.ErrNoRows)
	}
	history, err := a.workspace.Transitions(r.Context(), id)
	if err != nil {
		return err
	}
	success(w, r, struct {
		workspace.Alert
		History []workspace.Transition `json:"history"`
	}{items[0], history})
	return nil
}

func (a *API) changeAlert(resolve bool) endpoint {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := workspaceID(r, "id", false)
		if err != nil {
			return err
		}
		user, _ := auth.CurrentUser(r.Context())
		return a.workspaceMutation(w, a.workspace.ChangeAlert(r.Context(), id, user.ID, requestID(r), resolve))
	}
}
