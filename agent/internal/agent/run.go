package agent

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"time"
)

type Config struct {
	Origin   string
	CAFile   string
	StateDir string
	Interval time.Duration
}

func LoadConfig() (Config, error) {
	cfg := Config{
		Origin: os.Getenv("CW_AGENT_BACKEND_URL"), CAFile: os.Getenv("CW_AGENT_CA_FILE"),
		StateDir: os.Getenv("CW_AGENT_STATE_DIR"), Interval: 30 * time.Second,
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
