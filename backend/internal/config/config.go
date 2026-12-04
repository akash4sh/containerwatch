package config

import (
	"fmt"
	"github.com/akash4sh/containerwatch/backend/internal/history"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	DatabaseURL      string
	Address          string
	Origin           string
	Secure           bool
	LogLevel         slog.Level
	SessionTTL       time.Duration
	HeartbeatTimeout time.Duration
	HistoryRetention history.Retention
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
