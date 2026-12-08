package config

import (
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/akash4sh/containerwatch/backend/internal/history"
)

type Config struct {
	DatabaseURL             string
	Address                 string
	Origin                  string
	Secure                  bool
	LogLevel                slog.Level
	SessionTTL              time.Duration
	HeartbeatTimeout        time.Duration
	HistoryRetention        history.Retention
	LogMaxTail              int
	ContainerActionTimeout  time.Duration
	ContainerActionsEnabled bool
	AlertEvaluationInterval time.Duration
}

func DatabaseURL() (string, error) {
	dsn := os.Getenv("DATABASE_URL")
	if strings.TrimSpace(dsn) == "" {
		return "", fmt.Errorf("DATABASE_URL is required")
	}
	return dsn, nil
}

func Load() (Config, error) {
	dsn, err := DatabaseURL()
	if err != nil {
		return Config{}, err
	}
	c := Config{
		DatabaseURL: dsn,
		Address:     env("HTTP_ADDR", "127.0.0.1:8080"),
		Secure:      true,
	}
	host, port, err := net.SplitHostPort(c.Address)
	portNumber, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || portNumber < 1 || portNumber > 65535 {
		return Config{}, fmt.Errorf("HTTP_ADDR must contain a host and numeric port")
	}
	switch env("APP_ENV", "production") {
	case "production":
		c.Origin, err = origin(os.Getenv("APP_BASE_URL"), "https")
	case "development":
		c.Origin, err = origin(env("APP_BASE_URL", "http://localhost:8080"), "http")
		if !loopback(host) {
			return Config{}, fmt.Errorf("development requires a loopback HTTP_ADDR")
		}
		c.Secure = false
	default:
		return Config{}, fmt.Errorf("APP_ENV must be production or development")
	}
	if err != nil {
		return Config{}, err
	}
	if err := c.LogLevel.UnmarshalText([]byte(env("LOG_LEVEL", "info"))); err != nil {
		return Config{}, fmt.Errorf("invalid LOG_LEVEL")
	}
	c.SessionTTL, err = time.ParseDuration(env("SESSION_TTL", "12h"))
	if err != nil || c.SessionTTL < time.Minute || c.SessionTTL > 7*24*time.Hour {
		return Config{}, fmt.Errorf("SESSION_TTL must be between 1m and 168h")
	}
	c.HeartbeatTimeout, err = time.ParseDuration(env("AGENT_HEARTBEAT_TIMEOUT", "120s"))
	if err != nil || c.HeartbeatTimeout < 15*time.Second || c.HeartbeatTimeout > time.Hour {
		return Config{}, fmt.Errorf("AGENT_HEARTBEAT_TIMEOUT must be between 15s and 1h")
	}
	c.LogMaxTail, err = strconv.Atoi(env("CONTAINER_LOG_MAX_TAIL", "1000"))
	if err != nil || c.LogMaxTail < 1 || c.LogMaxTail > 2000 {
		return Config{}, fmt.Errorf("CONTAINER_LOG_MAX_TAIL must be between 1 and 2000")
	}
	c.ContainerActionsEnabled, err = strconv.ParseBool(env("CONTAINER_ACTIONS_ENABLED", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("CONTAINER_ACTIONS_ENABLED must be a boolean")
	}
	c.ContainerActionTimeout, err = time.ParseDuration(env("CONTAINER_ACTION_TIMEOUT", "20s"))
	if err != nil || c.ContainerActionTimeout < 10*time.Second || c.ContainerActionTimeout > 40*time.Second {
		return Config{}, fmt.Errorf("CONTAINER_ACTION_TIMEOUT must be between 10s and 40s")
	}
	c.AlertEvaluationInterval, err = time.ParseDuration(env("ALERT_EVALUATION_INTERVAL", "15s"))
	if err != nil || c.AlertEvaluationInterval < 5*time.Second || c.AlertEvaluationInterval > 5*time.Minute {
		return Config{}, fmt.Errorf("ALERT_EVALUATION_INTERVAL must be between 5s and 5m")
	}
	c.HistoryRetention, err = history.LoadRetention()
	if err != nil {
		return Config{}, err
	}
	return c, nil
}

func origin(value, scheme string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != scheme || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawPath != "" || u.ForceQuery ||
		u.RawQuery != "" || strings.Contains(value, "#") {
		return "", fmt.Errorf("APP_BASE_URL must be a valid %s origin", scheme)
	}
	if scheme == "http" && !loopback(u.Hostname()) {
		return "", fmt.Errorf("development requires a loopback APP_BASE_URL")
	}
	port := u.Port()
	if port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 || strconv.Itoa(number) != port {
			return "", fmt.Errorf("APP_BASE_URL has an invalid port")
		}
	}
	if scheme == "https" && port == "443" || scheme == "http" && port == "80" {
		u.Host = strings.TrimSuffix(u.Host, ":"+port)
	}
	return scheme + "://" + strings.ToLower(u.Host), nil
}

func loopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// FileSecret supports a mounted credential without storing the value in the
// container environment. Error messages identify only the configuration key.
func FileSecret(key string, fallback string) (string, error) {
	path := os.Getenv(key)
	if path == "" {
		return fallback, nil
	}
	if fallback != "" {
		return "", fmt.Errorf("%s conflicts with the environment credential", key)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
		return "", fmt.Errorf("cannot load %s", key)
	}
	content, err := os.ReadFile(path)
	if err != nil || len(content) > 4096 {
		return "", fmt.Errorf("cannot load %s", key)
	}
	value := strings.TrimSuffix(strings.TrimSuffix(string(content), "\n"), "\r")
	if value == "" || strings.ContainsAny(value, "\x00\r\n") {
		return "", fmt.Errorf("invalid credential in %s", key)
	}
	return value, nil
}
