package collect

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

func logFrame(stream byte, payload string) []byte {
	var header [8]byte
	header[0] = stream
	binary.BigEndian.PutUint32(header[4:], uint32(len(payload)))
	return append(header[:], payload...)
}

func testDocker(t *testing.T, handler http.HandlerFunc) *Collector {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	docker, err := client.New(client.WithHost(server.URL), client.WithAPIVersion("1.41"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = docker.Close() })
	return &Collector{docker: docker}
}

func inspectFixture(w http.ResponseWriter, id, state string) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"Id":%q,"Config":{"Tty":false},"State":{"Status":%q}}`, id, state)
}

func TestDockerLogReadAndCancel(t *testing.T) {
	id := strings.Repeat("a", 64)
	for _, mode := range []string{"stopped", "empty", "missing", "failure", "follow"} {
		t.Run(mode, func(t *testing.T) {
			started, ended := make(chan struct{}), make(chan struct{})
			c := testDocker(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/json") {
					if mode == "missing" {
						http.Error(w, `{"message":"missing"}`, 404)
						return
					}
					inspectFixture(w, id, "exited")
					return
				}
				if !strings.HasSuffix(r.URL.Path, "/logs") || r.URL.Query().Get("tail") != "10" ||
					r.URL.Query().Get("stdout") != "1" || r.URL.Query().Get("stderr") != "1" ||
					r.URL.Query().Get("timestamps") != "1" {
					t.Error("incorrect Docker log route or options")
				}
				switch mode {
				case "failure":
					http.Error(w, `{"message":"logging driver"}`, 500)
				case "stopped":
					_, _ = w.Write(logFrame(1, "2026-12-04T10:09:08.123Z first\n"))
					_, _ = w.Write(logFrame(2, "2026-12-04T10:09:09Z second\n"))
				case "follow":
					if r.URL.Query().Get("follow") != "1" {
						t.Error("follow option missing")
					}
					w.(http.Flusher).Flush()
					close(started)
					<-r.Context().Done()
					close(ended)
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			var entries []LogEntry
			result := make(chan string, 1)
			go func() {
				result <- c.Logs(ctx, id, LogOptions{Tail: 10, ReadLimit: 16 << 10, Follow: mode == "follow"}, func(entry LogEntry) error {
					entries = append(entries, entry)
					return nil
				})
			}()
			expected := "ok"
			switch mode {
			case "follow":
				select {
				case <-started:
				case <-ctx.Done():
					t.Fatal("Docker follow did not start")
				}
				cancel()
				select {
				case <-ended:
				case <-time.After(time.Second):
					t.Fatal("Docker follow connection did not cancel")
				}
				expected = "timeout"
			case "missing":
				expected = "missing"
			case "failure":
				expected = "docker_error"
			}
			if got := <-result; got != expected {
				t.Fatalf("got %s, want %s", got, expected)
			}
			if mode == "stopped" {
				if len(entries) != 2 || entries[0].Stream != "stdout" || entries[0].Time == nil ||
					entries[0].Text != "first" || entries[1].Stream != "stderr" || entries[1].Text != "second" {
					t.Fatalf("incorrect log entries: %+v", entries)
				}
			} else if len(entries) > 0 {
				t.Fatal("expected no log entries")
			}
		})
	}
}

func TestDockerLogLineBoundsAndTTY(t *testing.T) {
	if err := readDockerLogs(bytes.NewReader(logFrame(1, strings.Repeat("x", LogLineLimit+64))), false, func(LogEntry) error {
		t.Fatal("oversized line should not be emitted")
		return nil
	}); err != errLogLimit {
		t.Fatalf("expected log size limit, got %v", err)
	}
	if err := readDockerLogs(strings.NewReader("merged\n"), true, func(entry LogEntry) error {
		if entry.Stream != "stdout" || entry.Text != "merged" || entry.Time != nil {
			t.Fatalf("unexpected TTY entry: %+v", entry)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDockerLifecycle(t *testing.T) {
	id := strings.Repeat("e", 64)
	for _, tc := range []struct{ action, state, result string }{
		{"start", "exited", "ok"}, {"stop", "running", "ok"},
		{"restart", "running", "ok"}, {"pause", "running", "ok"}, {"unpause", "paused", "ok"},
		{"start", "running", "state_conflict"}, {"remove", "exited", "state_conflict"},
		{"stop", "missing", "missing"}, {"stop", "error", "docker_error"}, {"restart", "slow", "timeout"},
	} {
		t.Run(tc.action+"_"+tc.state, func(t *testing.T) {
			calls := make(chan string, 1)
			c := testDocker(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/json") {
					if tc.state == "missing" {
						http.Error(w, `{"message":"missing"}`, 404)
						return
					}
					state := tc.state
					if state == "slow" || state == "error" {
						state = "running"
					}
					inspectFixture(w, id, state)
					return
				}
				calls <- r.Method + " " + r.URL.Path
				switch tc.state {
				case "slow":
					<-r.Context().Done()
				case "error":
					http.Error(w, `{"message":"Docker rejected request"}`, 500)
				default:
					w.WriteHeader(204)
				}
			})
			timeout := time.Second
			if tc.state == "slow" {
				timeout = 200 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			if got := c.Action(ctx, id, tc.action); got != tc.result {
				t.Fatalf("got %s, want %s", got, tc.result)
			}
			select {
			case route := <-calls:
				if tc.result == "state_conflict" || !strings.HasSuffix(route, "/containers/"+id+"/"+tc.action) ||
					!strings.HasPrefix(route, "POST ") {
					t.Fatalf("unexpected Docker mutation %s", route)
				}
			default:
				if tc.result == "ok" || tc.result == "timeout" {
					t.Fatal("Docker mutation was not called")
				}
			}
		})
	}
}
