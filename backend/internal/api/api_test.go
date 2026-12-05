package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/auth"
	"github.com/akash4sh/containerwatch/backend/internal/config"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestRoleMiddleware(t *testing.T) {
	a := API{log: testLogger()}
	for _, tc := range []struct {
		role auth.Role
		want int
	}{
		{"", 401}, {auth.Admin, 204}, {auth.Operator, 204}, {auth.Viewer, 403}, {"unknown", 403},
	} {
		r := httptest.NewRequest(http.MethodPost, "/example", nil)
		if tc.role != "" {
			r = r.WithContext(auth.WithUser(r.Context(), auth.User{Role: tc.role}))
		}
		w := httptest.NewRecorder()
		a.requireRoles(auth.Admin, auth.Operator)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})).ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("role %q: got %d, want %d", tc.role, w.Code, tc.want)
		}
	}
}

func TestLoginLimiter(t *testing.T) {
	limiter := newLoginLimiter()
	now := time.Now()
	for i := range 10 {
		if !limiter.allow("127.0.0.1:12345", now) {
			t.Fatalf("attempt %d rejected early", i)
		}
	}
	if limiter.allow("127.0.0.1:12346", now) {
		t.Fatal("changing source port bypassed limit")
	}
	if !limiter.allow("127.0.0.1:12346", now.Add(time.Minute)) {
		t.Fatal("next window did not allow a request")
	}
	if !limiter.tryPasswordCheck() || !limiter.tryPasswordCheck() {
		t.Fatal("password check denied before reaching concurrency limit")
	}
	if limiter.tryPasswordCheck() {
		t.Fatal("hash concurrency limit did not apply")
	}
	limiter.finishPasswordCheck()
	limiter.finishPasswordCheck()
}

func TestRequestValidation(t *testing.T) {
	cfg := config.Config{Origin: "https://watch.example"}
	h := New(nil, nil, cfg, testLogger(), func(context.Context) error { return nil }, nil)
	for _, tc := range []struct {
		method, path, media, origin, body string
		want                              int
	}{
		{"GET", "/missing", "", "", "", 404},
		{"POST", "/healthz", "", "", "", 405},
		{"POST", "/api/v1/auth/login", "application/json", "https://other.example", "{}", 403},
		{"POST", "/api/v1/auth/logout", "application/json", "", "", 403},
		{"POST", "/api/v1/auth/login", "text/plain", cfg.Origin, "{}", 415},
		{"POST", "/api/v1/auth/login", "application/json", cfg.Origin, "{", 400},
		{"POST", "/api/v1/auth/login", "application/json", cfg.Origin, "{} {}", 400},
		{"POST", "/api/v1/auth/login", "application/json", cfg.Origin, `{"extra":true}`, 400},
		{"POST", "/api/v1/auth/login", "application/json", cfg.Origin, `{"email":"invalid"}`, 400},
		{"POST", "/api/v1/auth/login", "application/json", cfg.Origin, strings.Repeat(" ", 8193), 413},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.media)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-Request-ID", "untrusted-request-id")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
		if tc.want == http.StatusMethodNotAllowed && w.Header().Get("Allow") != "GET" {
			t.Error("method error did not document the allowed method")
		}
		id := w.Header().Get("X-Request-ID")
		if id == "" || id == "untrusted-request-id" || !strings.Contains(w.Body.String(), id) {
			t.Errorf("%s %s: invalid request ID", tc.method, tc.path)
		}
	}
}
