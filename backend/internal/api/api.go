// Package api serves the versioned HTTP API and health probes.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/auth"
	"github.com/akash4sh/containerwatch/backend/internal/config"
	"github.com/akash4sh/containerwatch/backend/internal/hosts"
	"github.com/akash4sh/containerwatch/backend/internal/workspace"
	"github.com/go-chi/chi/v5"
)

type API struct {
	auth            *auth.Store
	config          config.Config
	log             *slog.Logger
	ready           func(context.Context) error
	limit           *loginLimiter
	hosts           *hosts.Store
	enrollmentLimit *loginLimiter
	events          *eventFeed
	operations      *operationQueue
	workspace       *workspace.Store
	telemetrySlots  chan struct{}
	ingestOK        atomic.Uint64
	ingestFailed    atomic.Uint64
}

type Handler struct {
	http.Handler
	NotifyInfrastructure func()
	IngestCounts         func() (uint64, uint64)
}

func New(store *auth.Store, hostStore *hosts.Store, cfg config.Config, log *slog.Logger, ready func(context.Context) error, managed *workspace.Store) Handler {
	a := &API{auth: store, config: cfg, log: log, ready: ready, limit: newLoginLimiter(), hosts: hostStore, enrollmentLimit: newLoginLimiter(), events: newEventFeed(), operations: newOperationQueue(), workspace: managed, telemetrySlots: make(chan struct{}, 4)}
	r := chi.NewRouter()
	r.Use(a.observe)
	r.NotFound(a.endpoint(func(http.ResponseWriter, *http.Request) error {
		return problem(http.StatusNotFound, "not_found", "Route not found.")
	}))
	r.MethodNotAllowed(a.endpoint(func(w http.ResponseWriter, req *http.Request) error {
		allowed := make([]string, 0, 2)
		for _, method := range []string{
			http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
			http.MethodPatch, http.MethodDelete, http.MethodOptions,
		} {
			if r.Match(chi.NewRouteContext(), method, req.URL.Path) {
				allowed = append(allowed, method)
			}
		}
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		return problem(http.StatusMethodNotAllowed, "method_not_allowed", "Method not allowed.")
	}))
	r.Get("/healthz", a.endpoint(a.health))
	r.Get("/readyz", a.endpoint(a.readiness))
	r.Route("/api/v1/auth", func(r chi.Router) {
		r.With(a.sameOrigin).Post("/login", a.endpoint(a.login))
		r.With(a.sameOrigin, a.authenticate).Post("/logout", a.endpoint(a.logout))
		r.With(a.authenticate, a.requireRoles(auth.Admin, auth.Operator, auth.Viewer)).
			Get("/me", a.endpoint(a.me))
	})
	a.hostRoutes(r)
	a.historyRoutes(r)
	a.operationRoutes(r)
	if managed != nil {
		a.workspaceRoutes(r)
	}
	return Handler{r, a.events.notify, func() (uint64, uint64) { return a.ingestOK.Load(), a.ingestFailed.Load() }}
}

type apiError struct {
	status  int
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *apiError) Error() string { return e.Code }

func problem(status int, code, message string) *apiError {
	return &apiError{status: status, Code: code, Message: message}
}

type response struct {
	Data      any       `json:"data,omitempty"`
	Error     *apiError `json:"error,omitempty"`
	RequestID string    `json:"request_id"`
}

type endpoint func(http.ResponseWriter, *http.Request) error

func (a *API) endpoint(fn endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			a.writeError(w, r, err)
		}
	}
}

func (a *API) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var public *apiError
	if !errors.As(err, &public) {
		// Error text from dependencies may contain connection or request data.
		a.log.ErrorContext(r.Context(), "request failed", "request_id", requestID(r), "error_type", errorType(err))
		public = problem(http.StatusInternalServerError, "internal_error", "An internal error occurred.")
	}
	writeJSON(w, public.status, response{Error: public, RequestID: requestID(r)})
}

func writeJSON(w http.ResponseWriter, status int, body response) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func success(w http.ResponseWriter, r *http.Request, data any) {
	writeJSON(w, http.StatusOK, response{Data: data, RequestID: requestID(r)})
}

func (a *API) health(w http.ResponseWriter, r *http.Request) error {
	success(w, r, map[string]string{"status": "ok"})
	return nil
}

func (a *API) readiness(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.ready(ctx); err != nil {
		return problem(http.StatusServiceUnavailable, "not_ready", "Service is not ready.")
	}
	return a.health(w, r)
}
