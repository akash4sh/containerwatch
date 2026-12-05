package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/auth"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

type requestIDKey struct{}

func requestID(r *http.Request) string {
	id, _ := r.Context().Value(requestIDKey{}).(string)
	return id
}

func errorType(err any) string { return fmt.Sprintf("%T", err) }

func (a *API) observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		id := rand.Text()
		ctx, cancel := context.WithTimeout(r.Context(), operationTimeout(r.URL.Path))
		defer cancel()
		r = r.WithContext(context.WithValue(ctx, requestIDKey{}, id))
		w.Header().Set("X-Request-ID", id)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")

		writer := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		defer func() {
			if recovered := recover(); recovered != nil {
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				a.log.ErrorContext(ctx, "request panic", "request_id", id, "error_type", errorType(recovered))
				if writer.Status() != 0 {
					panic(http.ErrAbortHandler)
				}
				a.writeError(writer, r, problem(http.StatusInternalServerError, "internal_error", "An internal error occurred."))
			}
			a.log.InfoContext(ctx, "request completed",
				"request_id", id, "method", r.Method,
				"route", chi.RouteContext(r.Context()).RoutePattern(),
				"status", writer.Status(), "duration_ms", time.Since(start).Milliseconds())
		}()
		next.ServeHTTP(writer, r)
	})
}

func (a *API) sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origins := r.Header.Values("Origin")
		if len(origins) != 1 || origins[0] != a.config.Origin {
			a.writeError(w, r, problem(http.StatusForbidden, "origin_forbidden", "Request origin is not allowed."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func unauthorized() *apiError {
	return problem(http.StatusUnauthorized, "unauthenticated", "Invalid credentials or session.")
}

func (a *API) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := a.auth.SessionUser(r.Context(), a.token(r))
		if errors.Is(err, auth.ErrUnauthenticated) {
			a.writeError(w, r, unauthorized())
			return
		}
		if err != nil {
			a.writeError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithUser(r.Context(), user)))
	})
}

// requireRoles is applied after authenticate and denies unknown roles by default.
func (a *API) requireRoles(roles ...auth.Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := auth.CurrentUser(r.Context())
			if !ok {
				a.writeError(w, r, unauthorized())
				return
			}
			for _, role := range roles {
				if user.Role == role {
					next.ServeHTTP(w, r)
					return
				}
			}
			a.writeError(w, r, problem(http.StatusForbidden, "forbidden", "Your role does not allow this operation."))
		})
	}
}
