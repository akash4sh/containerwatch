package agent

import (
	"context"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVerifiedEnrollmentAndState(t *testing.T) {
	now := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-value" || r.URL.Path != "/api/v1/agent/enroll" {
			t.Error("unexpected enrollment request")
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(201)
		fmt.Fprintf(w, `{"data":{"host_id":"%s","agent_id":"%s","credential":"%s","expires_at":%q}}`,
			strings.Repeat("a", 36), strings.Repeat("b", 36), "cwa_"+strings.Repeat("A", 43), now)
	}))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	client, err := NewClient(server.URL, ca)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := client.Enroll(context.Background(), "test-value", "test")
	if err != nil {
		t.Fatal(err)
	}
	state, err := OpenState(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := state.Lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := state.Lock(); err == nil {
		t.Fatal("accepted simultaneous use of the state directory")
	}
	if err := state.Save(client.origin, identity); err != nil {
		t.Fatal(err)
	}
	if _, err := state.Load(client.origin); err != nil {
		t.Fatal(err)
	}
	if _, err := state.Load("https://other.example"); err == nil {
		t.Fatal("reused identity against a different backend origin")
	}
	if _, err := NewClient("http://localhost:8080", ""); err == nil {
		t.Fatal("accepted cleartext agent URL")
	}
	untrusted, err := NewClient(server.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := untrusted.Enroll(context.Background(), "test-value", "test"); err == nil {
		t.Fatal("accepted an untrusted certificate")
	}
}
