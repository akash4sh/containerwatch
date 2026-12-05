package collect

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func TestDockerEngineOperations(t *testing.T) {
	socket := os.Getenv("CW_TEST_DOCKER_SOCKET")
	if socket == "" {
		t.Skip("set CW_TEST_DOCKER_SOCKET to a test Docker Engine with alpine:3.22 cached")
	}
	c, err := New(socket)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	fixture, err := c.docker.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &container.Config{
			Image: "alpine:3.22", Cmd: []string{"sh", "-c",
				`trap 'exit 0' TERM; echo log-stdout; echo log-stderr >&2; while :; do echo log-follow; sleep 1; done`},
		},
		HostConfig: &container.HostConfig{
			NetworkMode: "none", Resources: container.Resources{Memory: 32 << 20, NanoCPUs: 250_000_000},
			LogConfig: container.LogConfig{Type: "json-file"},
		},
	})
	if err != nil {
		t.Fatal("create disposable Docker fixture:", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// Cleanup can target only the ID returned when the test created the fixture.
		if _, err := c.docker.ContainerRemove(ctx, fixture.ID, client.ContainerRemoveOptions{Force: true}); err != nil {
			t.Error("remove disposable Docker fixture:", err)
		}
	}()
	action := func(name, want string) {
		t.Helper()
		actionCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if got := c.Action(actionCtx, fixture.ID, name); got != "ok" {
			t.Fatalf("%s: %s", name, got)
		}
		info, err := c.docker.ContainerInspect(ctx, fixture.ID, client.ContainerInspectOptions{})
		if err != nil || info.Container.State == nil || string(info.Container.State.Status) != want {
			t.Fatalf("%s did not reach %s: %v", name, want, err)
		}
	}
	action("start", "running")
	followCtx, stopFollow := context.WithTimeout(ctx, 6*time.Second)
	defer stopFollow()
	var stdout, stderr, live int
	result := c.Logs(followCtx, fixture.ID, LogOptions{Tail: 25, Follow: true, ReadLimit: 16 << 10}, func(entry LogEntry) error {
		if entry.Time == nil {
			t.Error("missing Docker log timestamp")
		}
		switch {
		case entry.Text == "log-stderr" && entry.Stream == "stderr":
			stderr++
		case entry.Text == "log-stdout" && entry.Stream == "stdout":
			stdout++
		case entry.Text == "log-follow":
			live++
		}
		if live >= 2 {
			stopFollow()
			return followCtx.Err()
		}
		return nil
	})
	if result != "timeout" || stdout != 1 || stderr != 1 || live < 2 {
		t.Fatalf("unexpected follow result %s, stdout %d, stderr %d, live %d", result, stdout, stderr, live)
	}
	action("pause", "paused")
	action("unpause", "running")
	action("restart", "running")
	action("stop", "exited")
	var count int
	result = c.Logs(ctx, fixture.ID, LogOptions{Tail: 1, ReadLimit: 16 << 10}, func(LogEntry) error {
		count++
		return nil
	})
	if result != "ok" || count != 1 {
		t.Fatalf("tail on stopped container returned %s with %d entries", result, count)
	}
}
