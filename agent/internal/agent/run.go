package agent

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/akash4sh/containerwatch/agent/internal/collect"
)

type Config struct {
	Origin          string
	CAFile          string
	StateDir        string
	Interval        time.Duration
	CollectInterval time.Duration
	DockerSocket    string
	ActionTimeout   time.Duration
	LogReadLimit    int64
}

func LoadConfig() (Config, error) {
	cfg := Config{
		Origin: os.Getenv("CW_AGENT_BACKEND_URL"), CAFile: os.Getenv("CW_AGENT_CA_FILE"),
		StateDir: os.Getenv("CW_AGENT_STATE_DIR"), Interval: 30 * time.Second,
		CollectInterval: 15 * time.Second, DockerSocket: "/var/run/docker.sock",
		ActionTimeout: 35 * time.Second, LogReadLimit: 512 << 10,
	}
	if cfg.StateDir == "" {
		return Config{}, errors.New("CW_AGENT_STATE_DIR is required")
	}
	if value := os.Getenv("CW_AGENT_HEARTBEAT_INTERVAL"); value != "" {
		interval, err := time.ParseDuration(value)
		if err != nil || interval < 5*time.Second || interval > 15*time.Minute {
			return Config{}, errors.New("CW_AGENT_HEARTBEAT_INTERVAL must be between 5s and 15m")
		}
		cfg.Interval = interval
	}
	if socket := os.Getenv("CW_AGENT_DOCKER_SOCKET"); socket != "" {
		cfg.DockerSocket = socket
	}
	if value := os.Getenv("CW_AGENT_TELEMETRY_INTERVAL"); value != "" {
		interval, err := time.ParseDuration(value)
		if err != nil || interval < 5*time.Second || interval > 10*time.Minute {
			return Config{}, errors.New("CW_AGENT_TELEMETRY_INTERVAL must be between 5s and 10m")
		}
		cfg.CollectInterval = interval
	}
	if value := os.Getenv("CW_AGENT_ACTION_TIMEOUT"); value != "" {
		timeout, err := time.ParseDuration(value)
		if err != nil || timeout < 5*time.Second || timeout > 40*time.Second {
			return Config{}, errors.New("CW_AGENT_ACTION_TIMEOUT must be between 5s and 40s")
		}
		cfg.ActionTimeout = timeout
	}
	if value := os.Getenv("CW_AGENT_LOG_READ_BYTES"); value != "" {
		limit, err := strconv.ParseInt(value, 10, 64)
		if err != nil || limit < 4096 || limit > 2<<20 {
			return Config{}, errors.New("CW_AGENT_LOG_READ_BYTES must be between 4096 and 2097152")
		}
		cfg.LogReadLimit = limit
	}
	return cfg, nil
}

func Run(ctx context.Context, command, version string, log *slog.Logger) error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	client, err := NewClient(cfg.Origin, cfg.CAFile)
	if err != nil {
		return err
	}
	state, err := OpenState(cfg.StateDir)
	if err != nil {
		return err
	}
	if command == "status" {
		identity, err := state.Load(client.origin)
		if err != nil {
			return err
		}
		status := state.Status(identity)
		log.Info("local agent status", "host_id", status.HostID, "agent_id", status.AgentID,
			"credential_expires_at", status.ExpiresAt, "last_successful_heartbeat", status.LastHeartbeat)
		return nil
	}
	unlock, err := state.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if command == "enroll" {
		token := os.Getenv("CW_AGENT_ENROLLMENT_TOKEN")
		if path := os.Getenv("CW_AGENT_ENROLLMENT_TOKEN_FILE"); path != "" {
			if token != "" {
				return errors.New("configure only one enrollment token source")
			}
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() || info.Size() > 49 || info.Mode().Perm()&0077 != 0 {
				return errors.New("enrollment token file must be private and readable")
			}
			content, err := os.ReadFile(path)
			if err != nil {
				return errors.New("cannot read enrollment token file")
			}
			token = strings.TrimSuffix(strings.TrimSuffix(string(content), "\n"), "\r")
		}
		if len(token) != 47 {
			return errors.New("CW_AGENT_ENROLLMENT_TOKEN is required")
		}
		identity, err := client.Enroll(ctx, token, version)
		if err != nil {
			return err
		}
		if err := state.Save(client.origin, identity); err != nil {
			return err
		}
		log.Info("agent enrolled", "host_id", identity.HostID, "agent_id", identity.AgentID)
		return nil
	}
	identity, err := state.Load(client.origin)
	if err != nil {
		return err
	}
	log.Info("agent started", "host_id", identity.HostID, "agent_id", identity.AgentID, "version", version)
	defer log.Info("agent stopped")

	collector, err := collect.New(cfg.DockerSocket)
	if err != nil {
		return err
	}
	defer collector.Close()
	sampleCtx, cancel := context.WithCancel(ctx)
	refresh := make(chan struct{}, 1)
	var workers sync.WaitGroup
	workers.Go(func() {
		sendSamples(sampleCtx, client, collector, identity, version, cfg.CollectInterval, refresh, log)
	})
	for _, lane := range []string{"actions", "logs", "logs"} {
		workers.Go(func() {
			runOperations(sampleCtx, client, collector, identity, lane, cfg, refresh)
		})
	}
	defer func() {
		cancel()
		workers.Wait()
	}()

	backoff := time.Second
	for ctx.Err() == nil {
		if !time.Now().Before(identity.ExpiresAt) {
			return errors.New("agent credential expired; request rotation")
		}
		delay := cfg.Interval
		err := client.Heartbeat(ctx, identity, version)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			var status HTTPError
			if errors.As(err, &status) && status < 500 && status != http.StatusTooManyRequests {
				return err
			}
			delay = backoff/2 + time.Duration(rand.Int64N(int64(backoff/2)))
			backoff = min(backoff*2, time.Minute)
			log.Warn("heartbeat failed", "error", err, "retry_in", delay.String())
		} else {
			if backoff > time.Second {
				log.Info("heartbeat connection restored")
			}
			backoff = time.Second
			if err := state.RecordHeartbeat(identity); err != nil {
				log.Warn("cannot update local heartbeat status")
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return nil
}

func sendSamples(ctx context.Context, client *Client, collector *collect.Collector, identity Identity, version string, interval time.Duration, refresh <-chan struct{}, log *slog.Logger) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var dockerStatus string
	for ctx.Err() == nil {
		bounded, cancel := context.WithTimeout(ctx, min(10*time.Second, interval))
		snapshot := collector.Sample(bounded, version)
		if snapshot.Docker != dockerStatus {
			dockerStatus = snapshot.Docker
			log.Info("docker collection status", "status", dockerStatus)
		}
		snapshot.IntervalSeconds = int(interval.Seconds())
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err := client.Telemetry(ctx, identity, snapshot); err != nil && ctx.Err() == nil {
			log.Warn("telemetry delivery failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-refresh:
		}
	}
}
