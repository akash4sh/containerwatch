package api

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/auth"
	"github.com/akash4sh/containerwatch/backend/internal/hosts"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (a *API) hostRoutes(r chi.Router) {
	read := a.requireRoles(auth.Admin, auth.Operator, auth.Viewer)
	admin := a.requireRoles(auth.Admin)
	r.Route("/api/v1/hosts", func(r chi.Router) {
		r.Use(a.authenticate)
		r.With(read).Get("/", a.endpoint(a.listHosts))
		r.With(admin, a.sameOrigin, a.rateEnrollment).Post("/enrollment", a.endpoint(a.createHost))
		r.With(read).Get("/{hostID}", a.endpoint(a.hostDetail))
		r.With(read).Get("/{hostID}/telemetry", a.endpoint(a.hostTelemetry))
		r.With(admin, a.sameOrigin).Patch("/{hostID}", a.endpoint(a.renameHost))
		r.With(admin, a.sameOrigin).Post("/{hostID}/revoke-agent", a.endpoint(a.revokeAgent))
		r.With(admin, a.sameOrigin, a.rateEnrollment).Post("/{hostID}/rotate-credential", a.endpoint(a.rotateAgent))
	})
	r.With(a.authenticate, read).Get(eventPath, a.endpoint(a.streamEvents))
	r.With(a.authenticate, read).Get("/api/v1/containers", a.endpoint(a.listContainers))
	r.With(a.authenticate, read).Get("/api/v1/containers/{containerID}", a.endpoint(a.containerDetail))
	r.With(a.authenticate, admin).Get("/api/v1/audit-events", a.endpoint(a.listAudit))
	r.Route("/api/v1/agent", func(r chi.Router) {
		r.Use(a.requireAgentHTTPS)
		r.With(a.rateEnrollment).Post("/enroll", a.endpoint(a.enrollAgent))
		r.Post("/heartbeat", a.endpoint(a.heartbeat))
		r.Post("/telemetry", a.endpoint(a.ingestTelemetry))
		r.Post("/operations/poll", a.endpoint(a.pollOperation))
		r.Post("/operations/{jobID}/updates", a.endpoint(a.updateOperation))
	})
}

func (a *API) requireAgentHTTPS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, _, _ := net.SplitHostPort(r.RemoteAddr)
		protocols := r.Header.Values("X-Forwarded-Proto")
		proxied := a.config.Secure && net.ParseIP(peer).IsLoopback() && len(protocols) == 1 && protocols[0] == "https"
		if r.TLS == nil && !proxied {
			a.writeError(w, r, problem(http.StatusForbidden, "https_required", "Agent requests require HTTPS."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) rateEnrollment(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.enrollmentLimit.allow(r.RemoteAddr, time.Now()) {
			w.Header().Set("Retry-After", "60")
			a.writeError(w, r, problem(http.StatusTooManyRequests, "rate_limited", "Too many enrollment requests."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func hostError(err error) error {
	switch {
	case errors.Is(err, hosts.ErrNotFound):
		return problem(http.StatusNotFound, "host_not_found", "Host not found.")
	case errors.Is(err, hosts.ErrRejected):
		return problem(http.StatusUnauthorized, "invalid_agent_secret", "Agent credential or enrollment token is invalid.")
	default:
		return err
	}
}

func hostID(r *http.Request) (string, error) {
	id := chi.URLParam(r, "hostID")
	var uuid pgtype.UUID
	if len(id) != 36 || uuid.Scan(id) != nil {
		return "", problem(http.StatusBadRequest, "invalid_host_id", "Provide a valid host ID.")
	}
	return id, nil
}

func page(r *http.Request) (int, int, error) {
	limit, offset := 50, 0
	var err error
	if value := r.URL.Query().Get("limit"); value != "" {
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 || limit > 100 {
			return 0, 0, problem(http.StatusBadRequest, "invalid_pagination", "Limit must be between 1 and 100.")
		}
	}
	if value := r.URL.Query().Get("offset"); value != "" {
		offset, err = strconv.Atoi(value)
		if err != nil || offset < 0 || offset > 1000000 {
			return 0, 0, problem(http.StatusBadRequest, "invalid_pagination", "Offset must be between 0 and 1000000.")
		}
	}
	return limit, offset, nil
}

type pageData[T any] struct {
	Items      []T  `json:"items"`
	NextOffset *int `json:"next_offset"`
}

func writePage[T any](w http.ResponseWriter, r *http.Request, items []T, limit, offset int) {
	result := pageData[T]{Items: items}
	if len(items) > limit {
		next := offset + limit
		if next <= 1000000 {
			result.NextOffset = &next
		}
		result.Items = items[:limit]
	}
	if result.Items == nil {
		result.Items = []T{}
	}
	success(w, r, result)
}

func (a *API) listHosts(w http.ResponseWriter, r *http.Request) error {
	limit, offset, err := page(r)
	if err != nil {
		return err
	}
	items, err := a.hosts.List(r.Context(), limit+1, offset)
	if err != nil {
		return err
	}
	writePage(w, r, items, limit, offset)
	return nil
}

func (a *API) listAudit(w http.ResponseWriter, r *http.Request) error {
	limit, offset, err := page(r)
	if err != nil {
		return err
	}
	items, err := a.hosts.Audit(r.Context(), limit+1, offset)
	if err != nil {
		return err
	}
	writePage(w, r, items, limit, offset)
	return nil
}

func (a *API) hostDetail(w http.ResponseWriter, r *http.Request) error {
	id, err := hostID(r)
	if err != nil {
		return err
	}
	item, err := a.hosts.Get(r.Context(), id)
	if err != nil {
		return hostError(err)
	}
	success(w, r, item)
	return nil
}

func displayName(w http.ResponseWriter, r *http.Request) (string, error) {
	var input struct {
		Name string `json:"display_name"`
	}
	if err := decodeJSON(w, r, &input); err != nil {
		return "", err
	}
	name := strings.TrimSpace(input.Name)
	if !hosts.ValidText(name, 100) {
		return "", problem(http.StatusBadRequest, "invalid_display_name", "Provide a display name of up to 100 bytes.")
	}
	return name, nil
}

func (a *API) createHost(w http.ResponseWriter, r *http.Request) error {
	name, err := displayName(w, r)
	if err != nil {
		return err
	}
	user, _ := auth.CurrentUser(r.Context())
	token, err := a.hosts.Create(r.Context(), name, user.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, response{Data: token, RequestID: requestID(r)})
	return nil
}

func (a *API) renameHost(w http.ResponseWriter, r *http.Request) error {
	id, err := hostID(r)
	if err != nil {
		return err
	}
	name, err := displayName(w, r)
	if err != nil {
		return err
	}
	user, _ := auth.CurrentUser(r.Context())
	if err := a.hosts.Rename(r.Context(), id, name, user.ID); err != nil {
		return hostError(err)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *API) changeAccess(w http.ResponseWriter, r *http.Request, rotate bool) error {
	id, err := hostID(r)
	if err != nil {
		return err
	}
	user, _ := auth.CurrentUser(r.Context())
	token, err := a.hosts.ChangeAccess(r.Context(), id, user.ID, rotate)
	if err != nil {
		return hostError(err)
	}
	if rotate {
		writeJSON(w, http.StatusCreated, response{Data: token, RequestID: requestID(r)})
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
	return nil
}

func (a *API) rotateAgent(w http.ResponseWriter, r *http.Request) error {
	return a.changeAccess(w, r, true)
}

func (a *API) revokeAgent(w http.ResponseWriter, r *http.Request) error {
	return a.changeAccess(w, r, false)
}

func bearer(r *http.Request) string {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	scheme, value, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return value
}

type heartbeatInput struct {
	SchemaVersion int    `json:"schema_version"`
	Health        string `json:"health"`
	hosts.Metadata
}

func (a *API) enrollAgent(w http.ResponseWriter, r *http.Request) error {
	var input heartbeatInput
	if err := decodeJSON(w, r, &input); err != nil {
		return err
	}
	if err := input.validate(); err != nil {
		return err
	}
	identity, err := a.hosts.Enroll(r.Context(), bearer(r), input.Metadata)
	if err != nil {
		return hostError(err)
	}
	writeJSON(w, http.StatusCreated, response{Data: identity, RequestID: requestID(r)})
	return nil
}

func (input heartbeatInput) validate() error {
	if input.SchemaVersion != 1 || input.Health != "ok" || !input.Metadata.Valid() {
		return problem(http.StatusBadRequest, "invalid_agent_payload", "Provide schema version 1 and valid agent metadata.")
	}
	return nil
}

func (a *API) heartbeat(w http.ResponseWriter, r *http.Request) error {
	var input heartbeatInput
	if err := decodeJSON(w, r, &input); err != nil {
		return err
	}
	if err := input.validate(); err != nil {
		return err
	}
	if err := a.hosts.Heartbeat(r.Context(), bearer(r), input.Metadata); err != nil {
		return hostError(err)
	}
	a.events.notify()
	w.WriteHeader(http.StatusNoContent)
	return nil
}
