package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"

	"github.com/akash4sh/containerwatch/agent/internal/agent"
)

var version = "dev"
var revision = "unknown"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	command := "run"
	if len(os.Args) == 2 {
		command = os.Args[1]
	} else if len(os.Args) > 2 {
		command = ""
	}
	if command == "version" {
		fmt.Printf("containerwatch-agent %s (%s, %s %s/%s)\n", version, revision, runtime.Version(), runtime.GOOS, runtime.GOARCH)
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, entry := range info.Settings {
				if entry.Key == "vcs.revision" || entry.Key == "vcs.time" || entry.Key == "vcs.modified" {
					fmt.Printf("%s=%s\n", entry.Key, entry.Value)
				}
			}
		}
		return
	}
	if command != "run" && command != "enroll" && command != "status" {
		log.Error("usage: containerwatch-agent [run|enroll|status|version]")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := agent.Run(ctx, command, version, log)
	stop()
	if err != nil {
		log.Error("agent command failed", "error", err)
		os.Exit(1)
	}
}
