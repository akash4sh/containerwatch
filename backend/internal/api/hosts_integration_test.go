package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/auth"
	"github.com/akash4sh/containerwatch/backend/internal/config"
	"github.com/akash4sh/containerwatch/backend/internal/database"
	"github.com/akash4sh/containerwatch/backend/internal/history"
	"github.com/akash4sh/containerwatch/backend/internal/hosts"
	"github.com/akash4sh/containerwatch/backend/internal/telemetry"
	"github.com/akash4sh/containerwatch/backend/internal/workspace"
	"github.com/akash4sh/containerwatch/backend/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestIntegrationHosts(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a dedicated PostgreSQL test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	root, err := database.Open(ctx, dsn)
	must(t, err)
	defer root.Close()
	schema := "cw_hosts_" + strings.ToLower(rand.Text())
	identifier := pgx.Identifier{schema}.Sanitize()
	_, err = root.Exec(ctx, "CREATE SCHEMA "+identifier)
	must(t, err)
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := root.Exec(cleanup, "DROP SCHEMA "+identifier+" CASCADE")
		if err != nil {
			t.Error(err)
		}
	}()
	poolConfig, err := pgxpool.ParseConfig(dsn)
	must(t, err)
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	must(t, err)
	defer pool.Close()
	must(t, migrations.Apply(ctx, pool))
	must(t, migrations.Verify(ctx, pool))
	password := rand.Text()
	must(t, auth.Bootstrap(ctx, pool, "admin@example.test", password))
	for _, role := range []string{"operator", "viewer"} {
		_, err := pool.Exec(ctx, `INSERT INTO users (email, display_name, role, password_hash)
			SELECT $1, $2, $2, password_hash FROM users WHERE role = 'admin'`, role+"@example.test", role)
		must(t, err)
	}
	cfg := config.Config{Origin: "https://watch.example", Secure: true, SessionTTL: time.Hour, ContainerActionTimeout: 1500 * time.Millisecond, ContainerActionsEnabled: true}
	managed := workspace.New(pool, 15*time.Second)
	handler := New(auth.New(pool, cfg.SessionTTL), hosts.New(pool, 15*time.Second), cfg, testLogger(), func(context.Context) error { return nil }, managed)
	var requests atomic.Int32
	request := func(method, path, token string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
		var input bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&input).Encode(body); err != nil {
				panic(err)
			}
		}
		r := httptest.NewRequest(method, cfg.Origin+path, &input)
		r.RemoteAddr = "192.0.2." + strconv.Itoa(int(requests.Add(1))) + ":1234"
		r.Header.Set("Origin", cfg.Origin)
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	expect := func(w *httptest.ResponseRecorder, status int) []byte {
		t.Helper()
		if w.Code != status {
			t.Fatalf("expected status %d, got %d", status, w.Code)
		}
		return w.Body.Bytes()
	}
	login := func(role string) *http.Cookie {
		w := request("POST", "/api/v1/auth/login", "", map[string]string{"email": role + "@example.test", "password": password}, nil)
		expect(w, 200)
		return w.Result().Cookies()[0]
	}
	base := "/api/v1/hosts"
	enrollPath, heartbeat := "/api/v1/agent/enroll", "/api/v1/agent/heartbeat"
	metadata := heartbeatInput{SchemaVersion: 1, Health: "ok", Metadata: hosts.Metadata{Hostname: "host.test", OS: "linux", Architecture: "amd64", AgentVersion: "test"}}
	admin, operator, viewer := login("admin"), login("operator"), login("viewer")
	createRequest := map[string]string{"display_name": "Test host"}
	for _, cookie := range []*http.Cookie{operator, viewer} {
		expect(request("GET", base, "", nil, cookie), 200)
		expect(request("POST", base+"/enrollment", "", createRequest, cookie), 403)
		expect(request("GET", "/api/v1/audit-events", "", nil, cookie), 403)
	}
	expect(request("GET", base, "", nil, nil), 401)
	create := func() hosts.Enrollment {
		var response struct{ Data hosts.Enrollment }
		must(t, json.Unmarshal(expect(request("POST", base+"/enrollment", "", createRequest, admin), 201), &response))
		return response.Data
	}
	status := func(id, expected string, cookie *http.Cookie) {
		var response struct{ Data hosts.Host }
		must(t, json.Unmarshal(expect(request("GET", base+"/"+id, "", nil, cookie), 200), &response))
		if response.Data.Status != expected {
			t.Fatalf("host status %q, expected %q", response.Data.Status, expected)
		}
	}
	token := create()
	if len(token.Token) != 47 || !token.ExpiresAt.After(time.Now()) {
		t.Fatal("invalid enrollment token or expiry")
	}
	status(token.HostID, "pending", viewer)
	path := base + "/" + token.HostID
	for _, cookie := range []*http.Cookie{operator, viewer} {
		expect(request("PATCH", path, "", createRequest, cookie), 403)
		expect(request("POST", path+"/rotate-credential", "", nil, cookie), 403)
		expect(request("POST", path+"/revoke-agent", "", nil, cookie), 403)
	}
	expect(request("PATCH", path, "", map[string]string{"display_name": "Renamed host"}, admin), 204)
	expect(request("POST", heartbeat, token.Token, metadata, admin), 401)
	expect(request("POST", enrollPath, "invalid", metadata, nil), 401)

	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { results <- request("POST", enrollPath, token.Token, metadata, nil) }()
	}
	first, second := <-results, <-results
	if first.Code != 201 {
		first, second = second, first
	}
	var enrollment struct{ Data hosts.Identity }
	must(t, json.Unmarshal(expect(first, 201), &enrollment))
	expect(second, 401)
	identity := enrollment.Data
	if identity.HostID != token.HostID {
		t.Fatal("agent bound to wrong host")
	}
	status(token.HostID, "pending", operator)
	expect(request("POST", heartbeat, identity.Credential, metadata, nil), 204)
	status(token.HostID, "online", viewer)
	const telemetryPath = "/api/v1/agent/telemetry"
	containerPath := "/api/v1/containers"
	sample := telemetry.Snapshot{SchemaVersion: 1, IntervalSeconds: 15, CollectedAt: time.Now().UTC(),
		AgentVersion: "test", Host: telemetry.Host{Cores: 2}, Docker: "available", Complete: true,
		Containers: []telemetry.Container{{DockerID: strings.Repeat("a", 64), Name: "sample", Image: "alpine",
			State: "running", Health: "none", CreatedAt: time.Now().UTC()}},
	}
	expect(request("POST", telemetryPath, token.Token, sample, nil), 401)
	sample.IntervalSeconds = 0
	expect(request("POST", telemetryPath, identity.Credential, sample, nil), 400)
	sample.IntervalSeconds = 15
	expect(request("POST", telemetryPath, identity.Credential, sample, nil), 204)
	list := func() []hosts.ContainerView {
		var output struct{ Data pageData[hosts.ContainerView] }
		must(t, json.Unmarshal(expect(request("GET", containerPath+"?host_id="+token.HostID+"&search=samp&state=running", "", nil, viewer), 200), &output))
		return output.Data.Items
	}
	items := list()
	if len(items) != 1 || items[0].Stats != nil || items[0].Stale {
		t.Fatal("incorrect latest inventory")
	}
	expect(request("GET", containerPath+"/"+items[0].ID, "", nil, operator), 200)
	expect(request("GET", path+"/telemetry", "", nil, operator), 200)
	repeated := sample
	repeated.Containers = nil
	expect(request("POST", telemetryPath, identity.Credential, repeated, nil), 204)
	if len(list()) != 1 {
		t.Fatal("duplicate sample replaced inventory")
	}
	sample.CollectedAt = sample.CollectedAt.Add(time.Second)
	sample.Docker, sample.Containers, sample.Complete = "unavailable", nil, false
	expect(request("POST", telemetryPath, identity.Credential, sample, nil), 204)
	items = list()
	if len(items) != 1 || !items[0].Stale {
		t.Fatal("Docker outage did not preserve and mark inventory stale")
	}

	firstSample := sample
	firstSample.CollectedAt = time.Now().UTC().Truncate(15 * time.Second).Add(-14 * time.Second)
	zero, fifty := float64(0), float64(50)
	capacity, free := uint64(1000), uint64(250)
	firstSample.Host.CPU, firstSample.Host.Memory, firstSample.Host.Available = &zero, &capacity, &free
	expect(request("POST", telemetryPath, identity.Credential, firstSample, nil), 204)
	secondSample := firstSample
	secondSample.CollectedAt = firstSample.CollectedAt.Add(3 * time.Second)
	secondSample.Host.CPU = &fifty
	expect(request("POST", telemetryPath, identity.Credential, secondSample, nil), 204)
	expect(request("POST", telemetryPath, identity.Credential, secondSample, nil), 204)
	rangeQuery := url.Values{
		"from":     {firstSample.CollectedAt.Truncate(15 * time.Second).Format(time.RFC3339)},
		"to":       {firstSample.CollectedAt.Truncate(15 * time.Second).Add(15 * time.Second).Format(time.RFC3339)},
		"metric":   {"cpu_percent", "load_15", "memory_percent"},
		"interval": {"15s"},
	}
	metricsPath := path + "/metrics?" + rangeQuery.Encode()
	expect(request("GET", metricsPath, "", nil, nil), 401)
	var chart struct{ Data history.Series }
	must(t, json.Unmarshal(expect(request("GET", metricsPath, "", nil, viewer), 200), &chart))
	if len(chart.Data.Points) != 1 {
		t.Fatalf("expected one historical bucket, got %d", len(chart.Data.Points))
	}
	vals := chart.Data.Points[0].Values
	if vals["cpu_percent"] == nil || *vals["cpu_percent"] != 25 || vals["load_15"] != nil ||
		vals["memory_percent"] == nil || *vals["memory_percent"] != 75 {
		t.Fatal("duplicate, valid zero, or missing samples were aggregated incorrectly")
	}
	expect(request("GET", path+"/metrics?interval=5s", "", nil, viewer), 400)
	expect(request("GET", path+"/metrics?from=bad", "", nil, viewer), 400)
	expect(request("GET", path+"/metrics?metric=unknown", "", nil, viewer), 400)
	var rollupCount int
	must(t, pool.QueryRow(ctx, `SELECT sum((metrics->'cpu_percent'->>1)::int) FROM metric_history
		WHERE subject_id = $1 AND resolution = 300`, token.HostID).Scan(&rollupCount))
	if rollupCount != 2 {
		t.Fatal("rollup counted a duplicate or dropped a late sample")
	}

	sample.CollectedAt = sample.CollectedAt.Add(time.Second)
	sample.Host.CPU, sample.Host.Memory, sample.Host.Available = &fifty, &capacity, &free
	expect(request("POST", telemetryPath, identity.Credential, sample, nil), 204)
	secondHost := create()
	var secondIdentity struct{ Data hosts.Identity }
	must(t, json.Unmarshal(expect(request("POST", enrollPath, secondHost.Token, metadata, nil), 201), &secondIdentity))
	expect(request("POST", heartbeat, secondIdentity.Data.Credential, metadata, nil), 204)
	secondCapacity, secondFree := uint64(3000), uint64(2250)
	secondSample.Host = telemetry.Host{Cores: 6, CPU: &zero, Memory: &secondCapacity, Available: &secondFree}
	expect(request("POST", telemetryPath, secondIdentity.Data.Credential, secondSample, nil), 204)
	var overview struct{ Data hosts.Overview }
	expect(request("GET", "/api/v1/overview", "", nil, nil), 401)
	must(t, json.Unmarshal(expect(request("GET", "/api/v1/overview", "", nil, viewer), 200), &overview))
	if o := overview.Data; o.TotalHosts != 2 || o.OnlineHosts != 2 || o.TotalContainers == nil || *o.TotalContainers != 1 ||
		o.StaleInventories != 1 || o.CPU == nil || *o.CPU != 12.5 || o.Memory == nil || *o.Memory != 37.5 {
		t.Fatalf("incorrect weighted overview or inventory coverage: %+v", o)
	}
	_, err = pool.Exec(ctx, "UPDATE hosts SET last_seen_at = now() - interval '16 seconds' WHERE id = $1", secondHost.HostID)
	must(t, err)
	must(t, json.Unmarshal(expect(request("GET", "/api/v1/overview", "", nil, operator), 200), &overview))
	if o := overview.Data; o.OfflineHosts != 1 || o.CPU == nil || *o.CPU != 50 || o.Memory == nil || *o.Memory != 75 {
		t.Fatal("overview included offline resource samples")
	}
	if body := expect(request("GET", "/api/v1/overview", "", nil, viewer), 200); !bytes.Contains(body, []byte(`"activity":null`)) {
		t.Fatal("viewer received admin audit activity")
	}
	expect(request("GET", containerPath+"/"+items[0].ID+"/metrics", "", nil, operator), 200)

	_, err = pool.Exec(ctx, `INSERT INTO metric_history(host_id, subject_id, kind, resolution, bucket, latest_at, metrics)
		SELECT $1, $1, 'host', resolution, now()-interval '8 days', now()-interval '8 days', '{"cpu_percent":[50,1]}'::jsonb
		FROM (VALUES (0), (300), (3600)) tiers(resolution)`, token.HostID)
	must(t, err)
	must(t, history.DefaultRetention().Prune(ctx, pool, time.Now()))
	var retained int
	must(t, pool.QueryRow(ctx, "SELECT count(*) FROM metric_history WHERE subject_id=$1 AND bucket < now()-interval '7 days'", token.HostID).Scan(&retained))
	if retained != 2 {
		t.Fatal("retention did not expire only the raw sample")
	}

	t.Run("container_operations", func(t *testing.T) {
		verifyOperationIntegration(t, ctx, handler, cfg.Origin, pool, identity, secondIdentity.Data, items[0], admin, operator, viewer)
	})
	t.Run("container_actions_require_opt_in", func(t *testing.T) {
		enabledHandler := handler
		disabled := cfg
		disabled.ContainerActionsEnabled = false
		handler = New(auth.New(pool, cfg.SessionTTL), hosts.New(pool, 15*time.Second), disabled, testLogger(),
			func(context.Context) error { return nil }, nil)
		defer func() { handler = enabledHandler }()
		path := containerPath + "/" + items[0].ID
		body := expect(request("POST", path+"/actions", "", map[string]string{
			"host_id": token.HostID, "action": "restart",
		}, admin), 403)
		if !bytes.Contains(body, []byte("actions_disabled")) {
			t.Fatal("actions did not respect installation opt-in")
		}
		if body := expect(request("GET", path, "", nil, viewer), 200); !bytes.Contains(body, []byte(`"actions_enabled":false`)) {
			t.Fatal("container detail did not report disabled actions")
		}
	})

	t.Run("applications_and_alerts", func(t *testing.T) {
		verifyWorkspace(t, ctx, pool, managed, request, items[0], admin, operator, viewer, secondHost.HostID)
	})

	var lastSeen, unchanged time.Time
	must(t, pool.QueryRow(ctx, "SELECT last_seen_at FROM hosts WHERE id = $1", token.HostID).Scan(&lastSeen))
	expect(request("POST", heartbeat, identity.Credential, metadata, nil), 204)
	must(t, pool.QueryRow(ctx, "SELECT last_seen_at FROM hosts WHERE id = $1", token.HostID).Scan(&unchanged))
	if !lastSeen.Equal(unchanged) {
		t.Fatal("identical heartbeat burst was written twice")
	}
	_, err = pool.Exec(ctx, "UPDATE hosts SET last_seen_at = now() - interval '16 seconds' WHERE id = $1", token.HostID)
	must(t, err)
	status(token.HostID, "offline", viewer)
	expect(request("POST", heartbeat, identity.Credential, metadata, nil), 204)
	status(token.HostID, "online", viewer)
	var rotated struct{ Data hosts.Enrollment }
	must(t, json.Unmarshal(expect(request("POST", path+"/rotate-credential", "", nil, admin), 201), &rotated))
	expect(request("POST", heartbeat, identity.Credential, metadata, nil), 401)
	must(t, json.Unmarshal(expect(request("POST", enrollPath, rotated.Data.Token, metadata, nil), 201), &enrollment))
	if enrollment.Data.AgentID == identity.AgentID || enrollment.Data.Credential == identity.Credential || enrollment.Data.HostID != identity.HostID {
		t.Fatal("rotation did not preserve host and replace identity")
	}
	status(token.HostID, "pending", viewer)
	_, err = pool.Exec(ctx, "UPDATE agent_credentials SET created_at = now() - interval '2 hours', expires_at = now() - interval '1 hour' WHERE id = $1", enrollment.Data.AgentID)
	must(t, err)
	expect(request("POST", heartbeat, enrollment.Data.Credential, metadata, nil), 401)
	status(token.HostID, "expired", viewer)

	expired := create()
	_, err = pool.Exec(ctx, "UPDATE enrollment_tokens SET created_at = now() - interval '2 hours', expires_at = now() - interval '1 hour' WHERE host_id = $1", expired.HostID)
	must(t, err)
	expect(request("POST", enrollPath, expired.Token, metadata, nil), 401)
	status(expired.HostID, "expired", viewer)
	revoked := create()
	expect(request("POST", base+"/"+revoked.HostID+"/revoke-agent", "", nil, admin), 204)
	expect(request("POST", enrollPath, revoked.Token, metadata, nil), 401)
	status(revoked.HostID, "revoked", viewer)
	expect(request("POST", path+"/revoke-agent", "", nil, admin), 204)
	status(token.HostID, "revoked", viewer)
	output := expect(request("GET", "/api/v1/audit-events", "", nil, admin), 200)
	for _, event := range []string{"enrollment_token_created", "agent_enrolled", "agent_credential_rotated", "agent_access_revoked", "host_renamed"} {
		if !bytes.Contains(output, []byte(event)) {
			t.Errorf("missing audit event %s", event)
		}
	}
	for _, raw := range []string{token.Token, identity.Credential, rotated.Data.Token} {
		if bytes.Contains(output, []byte(raw)) || bytes.Contains(expect(request("GET", base, "", nil, viewer), 200), []byte(raw)) {
			t.Fatal("secret leaked in read API")
		}
	}
	plain := httptest.NewRequest("POST", "http://watch.example"+enrollPath, nil)
	plain.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, plain)
	expect(w, 403)
}
