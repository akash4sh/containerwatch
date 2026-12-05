package telemetry

import (
	"errors"
	"math"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var dockerID = regexp.MustCompile(`^[a-f0-9]{64}$`)
var labelValue = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

func text(s string, max int) bool {
	return len(s) <= max && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

func nonnegative(values ...*float64) bool {
	for _, value := range values {
		if value != nil && (*value < 0 || math.IsNaN(*value) || math.IsInf(*value, 0)) {
			return false
		}
	}
	return true
}

func (s Snapshot) Validate(now time.Time) error {
	if s.SchemaVersion != 1 || s.CollectedAt.Before(now.Add(-2*time.Minute)) ||
		s.CollectedAt.After(now.Add(time.Minute)) || len(s.Containers) > MaxContainers ||
		(s.Docker != "available" && s.Docker != "unavailable") ||
		(s.Docker == "unavailable" && (len(s.Containers) > 0 || s.Complete)) ||
		s.IntervalSeconds < 5 || s.IntervalSeconds > 600 || s.AgentVersion == "" ||
		!text(s.AgentVersion, 100) || !text(s.DockerVersion, 80) {
		return errors.New("Invalid telemetry version, timestamp, or inventory.")
	}
	h := s.Host
	if h.Cores < 1 || h.Cores > 65536 || len(h.Filesystems) > 64 ||
		(len(h.Load) != 0 && len(h.Load) != 3) || !text(h.Kernel, 256) ||
		!nonnegative(h.CPU, h.Uptime) || (h.CPU != nil && *h.CPU > 100) ||
		(h.Memory != nil && h.Available != nil && *h.Available > *h.Memory) {
		return errors.New("Invalid host metrics.")
	}
	for _, load := range h.Load {
		if !nonnegative(&load) {
			return errors.New("Invalid host load.")
		}
	}
	for _, fs := range h.Filesystems {
		if fs.Mount == "" || !text(fs.Mount, 512) || fs.Available > fs.Total || fs.Used > fs.Total {
			return errors.New("Invalid filesystem metrics.")
		}
	}
	seen := make(map[string]bool, len(s.Containers))
	for _, item := range s.Containers {
		if seen[item.DockerID] || !item.valid() {
			return errors.New("Invalid or duplicate container.")
		}
		seen[item.DockerID] = true
	}
	return nil
}

func (c Container) valid() bool {
	if !dockerID.MatchString(c.DockerID) || c.Name == "" || !text(c.Name, 256) ||
		!text(c.Image, 512) || !text(c.ImageID, 128) || !text(c.ImageDigest, 128) || c.CreatedAt.IsZero() ||
		!slices.Contains([]string{"created", "running", "paused", "restarting", "exited", "dead", "unknown"}, c.State) ||
		!slices.Contains([]string{"none", "healthy", "unhealthy", "starting", "unknown"}, c.Health) ||
		len(c.Ports) > 32 || len(c.Mounts) > 32 || !nonnegative(c.CPULimit) ||
		c.Restarts != nil && *c.Restarts < 0 {
		return false
	}
	for key, value := range c.Labels {
		if (key != "com.docker.compose.project" && key != "com.docker.compose.service" && key != "com.docker.compose.container-number") || !labelValue.MatchString(value) {
			return false
		}
	}
	for _, p := range c.Ports {
		if !slices.Contains([]string{"tcp", "udp", "sctp"}, p.Protocol) ||
			(p.IP != "" && net.ParseIP(p.IP) == nil) {
			return false
		}
	}
	for _, m := range c.Mounts {
		if !text(m.Type, 32) || !text(m.Destination, 512) || !text(m.VolumeName, 128) {
			return false
		}
	}
	s := c.Stats
	return s == nil || nonnegative(s.CPU, s.NetworkRXRate, s.NetworkTXRate, s.BlockReadRate, s.BlockWriteRate)
}
