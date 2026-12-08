package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/auth"
	"github.com/akash4sh/containerwatch/backend/internal/config"
	"github.com/akash4sh/containerwatch/backend/internal/database"
	"github.com/akash4sh/containerwatch/backend/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestIntegrationBackend(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a dedicated PostgreSQL test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	root, err := database.Open(ctx, dsn)
	must(t, err)
	defer root.Close()
	must(t, root.Ping(ctx))

	// Every run starts with an empty schema. Cleanup can only target this schema.
	schemaName := "cw_test_" + strings.ToLower(rand.Text())
	schema := pgx.Identifier{schemaName}.Sanitize()
	_, err = root.Exec(ctx, "CREATE SCHEMA "+schema)
	must(t, err)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := root.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
		if err != nil {
			t.Errorf("test schema cleanup failed: %v", err)
		}
	}()
	poolConfig, err := pgxpool.ParseConfig(dsn)
	must(t, err)
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schemaName
	poolConfig.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	must(t, err)
	defer pool.Close()

	cfg := config.Config{Secure: true, Origin: "https://watch.example", SessionTTL: time.Hour}
	store := auth.New(pool, cfg.SessionTTL)
	handler := New(store, nil, cfg, testLogger(), func(ctx context.Context) error { return migrations.Verify(ctx, pool) }, nil)
	request := func(method, path string, body any, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		var jsonBody []byte
		if body != nil {
			var err error
			jsonBody, err = json.Marshal(body)
			must(t, err)
		}
		r := httptest.NewRequest(method, path, strings.NewReader(string(jsonBody)))
		r.Header.Set("Origin", cfg.Origin)
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d", method, path, w.Code, status)
		}
		return w
	}
	request("GET", "/healthz", nil, nil, 200)
	request("GET", "/readyz", nil, nil, 503)

	migrationResults := make(chan error, 2)
	for range 2 {
		go func() { migrationResults <- migrations.Apply(ctx, pool) }()
	}
	for range 2 {
		must(t, <-migrationResults)
	}
	must(t, migrations.Verify(ctx, pool))
	request("GET", "/readyz", nil, nil, 200)
	t.Run("pool_exhaustion", func(t *testing.T) {
		first, err := pool.Acquire(ctx)
		must(t, err)
		defer first.Release()
		second, err := pool.Acquire(ctx)
		must(t, err)
		defer second.Release()
		request("GET", "/healthz", nil, nil, 200)
		request("GET", "/readyz", nil, nil, 503)
	})
	request("GET", "/readyz", nil, nil, 200)

	password := rand.Text()
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- auth.Bootstrap(ctx, pool, " Admin@Example.test ", password) }()
	}
	first, second := <-results, <-results
	if !((first == nil && errors.Is(second, auth.ErrBootstrapClosed)) ||
		(second == nil && errors.Is(first, auth.ErrBootstrapClosed))) {
		t.Fatal("exactly one concurrent bootstrap should succeed")
	}
	if err := auth.Bootstrap(ctx, pool, "another@example.test", password); !errors.Is(err, auth.ErrBootstrapClosed) {
		t.Fatal("a second administrator bootstrap succeeded")
	}

	const login, me, logout = "/api/v1/auth/login", "/api/v1/auth/me", "/api/v1/auth/logout"
	credentials := func(email, secret string) map[string]string {
		return map[string]string{"email": email, "password": secret}
	}
	loginAs := func(email string, previous *http.Cookie) *http.Cookie {
		t.Helper()
		w := request("POST", login, credentials(email, password), previous, 200)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatal("expected one session cookie")
		}
		cookie := cookies[0]
		if cookie.Name != "__Host-containerwatch_session" || !cookie.Secure || !cookie.HttpOnly ||
			cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" ||
			cookie.MaxAge != 3600 || strings.Contains(w.Body.String(), cookie.Value) {
			t.Fatal("incorrect session cookie attributes or token exposure")
		}
		return cookie
	}
	checkRole := func(cookie *http.Cookie, role auth.Role) {
		t.Helper()
		w := request("GET", me, nil, cookie, 200)
		var body struct{ Data auth.User }
		must(t, json.Unmarshal(w.Body.Bytes(), &body))
		if body.Data.Role != role || body.Data.ID == "" {
			t.Fatal("incorrect authenticated user or role")
		}
	}

	request("GET", me, nil, nil, 401)
	request("GET", me, nil, &http.Cookie{Name: "__Host-containerwatch_session", Value: "invalid"}, 401)
	bad := request("POST", login, credentials("admin@example.test", rand.Text()), nil, 401)
	unknown := request("POST", login, credentials("unknown@example.test", password), nil, 401)
	for _, w := range []*httptest.ResponseRecorder{bad, unknown} {
		if len(w.Result().Cookies()) != 0 || !strings.Contains(w.Body.String(), "Invalid credentials or session.") {
			t.Fatal("invalid credentials disclosed the account state or created a session")
		}
	}
	cookie := loginAs("ADMIN@example.test", nil)
	checkRole(cookie, auth.Admin)
	var storedHashLength int
	must(t, pool.QueryRow(ctx, "SELECT octet_length(token_hash) FROM sessions").Scan(&storedHashLength))
	if storedHashLength != 32 {
		t.Fatal("expected a SHA-256 session token hash")
	}

	rotated := loginAs("admin@example.test", cookie)
	request("GET", me, nil, cookie, 401)
	checkRole(rotated, auth.Admin)
	w := request("POST", logout, nil, rotated, 204)
	if cookies := w.Result().Cookies(); len(cookies) != 1 || cookies[0].MaxAge >= 0 {
		t.Fatal("logout did not clear the session cookie")
	}
	request("GET", me, nil, rotated, 401)

	cookie = loginAs("admin@example.test", nil)
	_, err = pool.Exec(ctx, `UPDATE sessions SET created_at = now() - interval '2 hours', expires_at = now() - interval '1 hour'
		WHERE revoked_at IS NULL`)
	must(t, err)
	request("GET", me, nil, cookie, 401)
	must(t, store.DeleteExpired(ctx))
	var expiredCount int
	must(t, pool.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE expires_at <= now()").Scan(&expiredCount))
	if expiredCount != 0 {
		t.Fatal("expired session cleanup left rows behind")
	}

	for _, role := range []auth.Role{auth.Viewer, auth.Operator} {
		email := string(role) + "@example.test"
		_, err := pool.Exec(ctx, `INSERT INTO users (email, display_name, role, password_hash)
			SELECT $1, $2, $2, password_hash FROM users WHERE role = 'admin'`, email, role)
		must(t, err)
		checkRole(loginAs(email, nil), role)
	}

	cookie = loginAs("admin@example.test", nil)
	_, err = pool.Exec(ctx, "UPDATE users SET is_active = false WHERE role = 'admin'")
	must(t, err)
	request("GET", me, nil, cookie, 401)
	request("POST", login, credentials("admin@example.test", password), nil, 401)
	request("POST", login, credentials("admin@example.test", password), nil, 401)
	request("POST", login, credentials("admin@example.test", password), nil, 429)
	_, err = pool.Exec(ctx, "DELETE FROM users")
	must(t, err)
	if err := auth.Bootstrap(ctx, pool, "another@example.test", password); !errors.Is(err, auth.ErrBootstrapClosed) {
		t.Fatal("deleting users reopened bootstrap")
	}
	_, err = pool.Exec(ctx, "UPDATE schema_migrations SET checksum = 'tampered' WHERE version = 1")
	must(t, err)
	request("GET", "/readyz", nil, nil, 503)
	if err := migrations.Apply(ctx, pool); err == nil {
		t.Fatal("migration accepted a changed checksum")
	}
	pool.Close()
	request("GET", "/readyz", nil, nil, 503)
	request("GET", "/healthz", nil, nil, 200)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
