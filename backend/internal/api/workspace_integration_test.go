package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akash4sh/containerwatch/backend/internal/hosts"
	"github.com/akash4sh/containerwatch/backend/internal/workspace"
	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyWorkspace(t *testing.T, ctx context.Context, pool *pgxpool.Pool, work *workspace.Store,
	request func(string, string, string, any, *http.Cookie) *httptest.ResponseRecorder,
	item hosts.ContainerView, admin, operator, viewer *http.Cookie, otherHost string,
) {
	const apps = "/api/v1/applications"
	const rules = "/api/v1/alert-rules"
	const alerts = "/api/v1/alerts"
	get := func(method, path string, payload any, session *http.Cookie, status int) []byte {
		t.Helper()
		r := request(method, path, "", payload, session)
		if r.Code != status {
			t.Fatalf("%s %s returned %d instead of %d: %s", method, path, r.Code, status, r.Body.String())
		}
		var body struct{ Data json.RawMessage }
		if r.Body.Len() > 0 {
			must(t, json.Unmarshal(r.Body.Bytes(), &body))
		}
		return body.Data
	}
	id := func(data []byte) string {
		t.Helper()
		var value struct{ ID string }
		must(t, json.Unmarshal(data, &value))
		if value.ID == "" {
			t.Fatal("missing ID")
		}
		return value.ID
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		must(t, err)
	}
	exec(`UPDATE host_telemetry SET docker='available',received_at=now(),host_metrics=jsonb_set(host_metrics,'{cpu_percent}','90') WHERE host_id=$1`, item.HostID)
	exec(`UPDATE hosts SET last_seen_at=now() WHERE id=$1`, item.HostID)
	exec(`UPDATE containers SET document=document || '{"labels":{"com.docker.compose.project":"example","com.docker.compose.service":"web","com.docker.compose.container-number":"1"},"stats":{"cpu_percent":42,"memory_bytes":100,"network_rx_bytes_per_second":3}}' WHERE id=$1`, item.ID)
	get("GET", apps, nil, nil, 401)
	automatic := get("GET", apps, nil, viewer, 200)
	if !bytes.Contains(automatic, []byte(`"source":"compose"`)) {
		t.Fatalf("missing Compose group: %s", automatic)
	}
	input := workspace.ApplicationInput{Name: "Demo service", Environment: "test"}
	get("POST", apps, input, viewer, 403)
	get("POST", apps, input, operator, 403)
	app := apps + "/" + id(get("POST", apps, input, admin, 201))
	get("POST", apps, input, admin, 409)
	input.Name = "Updated demo"
	get("PATCH", app, input, admin, 200)
	membership := map[string]string{"host_id": otherHost, "container_id": item.ID}
	get("POST", app+"/members", membership, admin, 404)
	membership["host_id"] = item.HostID
	get("POST", app+"/members", membership, admin, 204)
	get("POST", app+"/members", membership, admin, 409)
	var view workspace.Application
	must(t, json.Unmarshal(get("GET", app, nil, operator, 200), &view))
	if view.Status != "healthy" || view.Running != 1 || view.CPU == nil || *view.CPU != 42 || view.TX != nil || len(view.Members) != 1 {
		t.Fatalf("incorrect application summary: %+v", view)
	}
	// Compose replica identity remains stable even when Docker replaces the container ID.
	replacement := strings.Repeat("b", 64)
	exec(`UPDATE containers SET docker_id=$2,document=jsonb_set(document,'{state}','"exited"') WHERE id=$1`, item.ID, replacement)
	must(t, json.Unmarshal(get("GET", app, nil, viewer, 200), &view))
	if view.Status != "down" || view.CPU != nil || view.Stopped != 1 {
		t.Fatalf("incorrect stopped summary: %+v", view)
	}
	exec(`UPDATE containers SET docker_id=$2,document=jsonb_set(document,'{state}','"running"') WHERE id=$1`, item.ID, item.DockerID)
	get("DELETE", app+"/members/"+view.Members[0].ID, nil, admin, 204)
	get("POST", app+"/members", membership, admin, 204)
	get("DELETE", app, nil, admin, 204)
	get("GET", "/api/v1/containers/"+item.ID, nil, viewer, 200)

	rule := workspace.RuleInput{Name: "CPU load", Enabled: true, Condition: "host_cpu", ScopeID: &item.HostID, Comparison: "gt", Threshold: 80, Hysteresis: 10, Duration: 20, Severity: "warning"}
	get("GET", rules, nil, viewer, 403)
	get("POST", rules, rule, operator, 403)
	invalid := rule
	invalid.Threshold = 101
	get("POST", rules, invalid, admin, 400)
	ruleID := id(get("POST", rules, rule, admin, 201))
	get("POST", rules, rule, admin, 409)
	evaluate := func(expected int) {
		t.Helper()
		changed, err := work.Evaluate(ctx)
		must(t, err)
		if changed != expected {
			t.Fatalf("evaluation changed %d instead of %d", changed, expected)
		}
	}
	evaluate(0)
	exec(`UPDATE alert_observations SET condition_since=now()-interval '24 seconds' WHERE rule_id=$1`, ruleID)
	evaluate(1)
	evaluate(0)
	var firing struct{ Items []workspace.Alert }
	must(t, json.Unmarshal(get("GET", alerts+"?state=active", nil, viewer, 200), &firing))
	if len(firing.Items) != 1 || firing.Items[0].State != "firing" {
		t.Fatalf("incorrect firing state: %+v", firing)
	}
	alertID := firing.Items[0].ID
	alert := alerts + "/" + alertID
	get("POST", alert+"/acknowledge", nil, viewer, 403)
	get("POST", alert+"/acknowledge", nil, operator, 204)
	get("POST", alert+"/acknowledge", nil, operator, 409)
	get("POST", alert+"/resolve", nil, operator, 403)
	exec(`UPDATE host_telemetry SET host_metrics=jsonb_set(host_metrics,'{cpu_percent}','75') WHERE host_id=$1`, item.HostID)
	evaluate(0)
	exec(`UPDATE host_telemetry SET host_metrics=jsonb_set(host_metrics,'{cpu_percent}','60'),received_at=now()-interval '1 hour' WHERE host_id=$1`, item.HostID)
	evaluate(0)
	exec(`UPDATE host_telemetry SET received_at=now() WHERE host_id=$1`, item.HostID)
	evaluate(1)
	if body := get("GET", alert, nil, viewer, 200); !bytes.Contains(body, []byte("condition_cleared")) || !bytes.Contains(body, []byte("acknowledged")) {
		t.Fatalf("expected persisted alert transitions: %s", body)
	}
	rule.Duration = 0
	get("PATCH", rules+"/"+ruleID, rule, admin, 200)
	exec(`UPDATE host_telemetry SET host_metrics=jsonb_set(host_metrics,'{cpu_percent}','90') WHERE host_id=$1`, item.HostID)
	evaluate(1)
	must(t, json.Unmarshal(get("GET", alerts+"?state=active", nil, viewer, 200), &firing))
	get("POST", alerts+"/"+firing.Items[0].ID+"/resolve", nil, admin, 204)
	evaluate(0)
	exec(`UPDATE host_telemetry SET host_metrics=jsonb_set(host_metrics,'{cpu_percent}','null') WHERE host_id=$1`, item.HostID)
	evaluate(0)
	rule.Enabled = false
	get("PATCH", rules+"/"+ruleID, rule, admin, 200)
	evaluate(0)
	get("DELETE", rules+"/"+ruleID, nil, admin, 204)
	offline := workspace.RuleInput{Name: "Host availability", Enabled: true, Condition: "host_offline",
		ScopeID: &item.HostID, Comparison: "gt", Severity: "critical"}
	offlineID := id(get("POST", rules, offline, admin, 201))
	exec(`UPDATE hosts SET last_seen_at=now()-interval '20 seconds' WHERE id=$1`, item.HostID)
	evaluate(1)
	exec(`UPDATE hosts SET last_seen_at=now() WHERE id=$1`, item.HostID)
	evaluate(1)
	get("DELETE", rules+"/"+offlineID, nil, admin, 204)

	restart := workspace.RuleInput{Name: "Restart increase", Enabled: true, Condition: "container_restart_increase",
		ScopeID: &item.ID, Comparison: "gt", Threshold: 1, Severity: "warning", Cooldown: 300}
	restartID := id(get("POST", rules, restart, admin, 201))
	exec(`UPDATE containers SET document=jsonb_set(document,'{restart_count}','3') WHERE id=$1`, item.ID)
	evaluate(0)
	exec(`INSERT INTO metric_history(host_id,subject_id,kind,resolution,bucket,latest_at,metrics)
		VALUES($1,$2,'container',0,now()-interval '30 seconds',now()-interval '30 seconds','{"restart_count":[1,1]}')`, item.HostID, item.ID)
	evaluate(1)
	exec(`UPDATE containers SET document=jsonb_set(document,'{restart_count}','1') WHERE id=$1`, item.ID)
	evaluate(1)
	exec(`UPDATE containers SET document=jsonb_set(document,'{restart_count}','3') WHERE id=$1`, item.ID)
	evaluate(0)
	get("DELETE", rules+"/"+restartID, nil, admin, 204)

	if body := get("GET", "/api/v1/audit-events?limit=100", nil, admin, 200); !bytes.Contains(body, []byte("alert_acknowledged")) || !bytes.Contains(body, []byte("application_container_added")) {
		t.Fatal("missing workspace audit records")
	}
}
