package collect

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

type Collector struct {
	docker *client.Client
	cpu    cpuTicks
	last   map[string]container.StatsResponse
}

func New(socket string) (*Collector, error) {
	if !strings.HasPrefix(socket, "/") || strings.Contains(socket, "://") {
		return nil, errors.New("CW_AGENT_DOCKER_SOCKET must be an absolute Unix socket path")
	}
	engine, err := client.New(client.WithHost("unix://" + socket))
	if err != nil {
		return nil, errors.New("cannot configure the local Docker client")
	}
	return &Collector{docker: engine}, nil
}

func (c *Collector) Close() error { return c.docker.Close() }

func (c *Collector) Sample(ctx context.Context, version string) Snapshot {
	snapshot := Snapshot{
		SchemaVersion: 1, AgentVersion: version, Host: hostMetrics(&c.cpu),
		Docker: "unavailable",
	}
	c.collectDocker(ctx, &snapshot)
	snapshot.CollectedAt = time.Now().UTC()
	return snapshot
}

func (c *Collector) collectDocker(ctx context.Context, snapshot *Snapshot) {
	result, err := c.docker.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		c.last = nil
		return
	}
	snapshot.Docker = "available"
	version, err := c.docker.ServerVersion(ctx, client.ServerVersionOptions{})
	if err == nil {
		snapshot.DockerVersion = fit(version.Version, 80)
	}
	items := result.Items
	slices.SortFunc(items, func(a, b container.Summary) int { return strings.Compare(a.ID, b.ID) })
	snapshot.Complete = len(items) <= MaxContainers
	items = items[:min(len(items), MaxContainers)]
	snapshot.Containers = make([]Container, len(items))
	next := make([]container.StatsResponse, len(items))
	indexes := make(chan int, len(items))
	for i, entry := range items {
		snapshot.Containers[i] = summarize(entry)
		indexes <- i
	}
	close(indexes)

	var workers sync.WaitGroup
	for range min(8, len(items)) {
		workers.Go(func() {
			for i := range indexes {
				if ctx.Err() != nil {
					return
				}
				item := &snapshot.Containers[i]
				c.inspect(ctx, item)
				if item.State == "running" {
					item.Stats, next[i] = c.stats(ctx, item.DockerID)
				}
			}
		})
	}
	workers.Wait()
	c.last = make(map[string]container.StatsResponse)
	for i, sample := range next {
		if !sample.Read.IsZero() {
			c.last[snapshot.Containers[i].DockerID] = sample
		}
	}
}

func fit(value string, limit int) string {
	value = strings.ToValidUTF8(strings.ReplaceAll(value, "\x00", ""), "")
	if len(value) <= limit {
		return value
	}
	return strings.ToValidUTF8(value[:limit], "")
}

var composeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

func summarize(entry container.Summary) Container {
	item := Container{
		DockerID: entry.ID, Name: entry.ID[:min(12, len(entry.ID))],
		Image: fit(entry.Image, 512), ImageID: fit(entry.ImageID, 128),
		State: state(string(entry.State)), Health: "unknown",
		CreatedAt: time.Unix(entry.Created, 0).UTC(),
		Labels:    make(map[string]string),
	}
	if entry.ImageManifestDescriptor != nil {
		item.ImageDigest = fit(entry.ImageManifestDescriptor.Digest.String(), 128)
	} else if _, digest, ok := strings.Cut(entry.Image, "@"); ok {
		item.ImageDigest = fit(digest, 128)
	}
	if len(entry.Names) > 0 {
		item.Name = fit(strings.TrimPrefix(entry.Names[0], "/"), 256)
	}
	if entry.Health != nil {
		item.Health = health(string(entry.Health.Status))
	}
	for _, key := range []string{"com.docker.compose.project", "com.docker.compose.service", "com.docker.compose.container-number"} {
		if value := entry.Labels[key]; composeName.MatchString(value) {
			item.Labels[key] = value
		}
	}
	for _, port := range entry.Ports[:min(len(entry.Ports), 32)] {
		ip := ""
		if port.IP.IsValid() {
			ip = port.IP.String()
		}
		item.Ports = append(item.Ports, Port{port.PrivatePort, port.PublicPort, string(port.Type), ip})
	}
	for _, mount := range entry.Mounts[:min(len(entry.Mounts), 32)] {
		item.Mounts = append(item.Mounts, Mount{
			Type: fit(string(mount.Type), 32), Destination: fit(mount.Destination, 512),
			Writable: mount.RW, VolumeName: fit(mount.Name, 128),
		})
	}
	return item
}

func state(value string) string {
	switch value {
	case "created", "running", "paused", "restarting", "exited", "dead":
		return value
	default:
		return "unknown"
	}
}

func health(value string) string {
	switch value {
	case "none", "starting", "healthy", "unhealthy":
		return value
	default:
		return "unknown"
	}
}

func validTime(value string) *time.Time {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || t.IsZero() {
		return nil
	}
	return ptr(t.UTC())
}

func (c *Collector) inspect(ctx context.Context, item *Container) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	result, err := c.docker.ContainerInspect(ctx, item.DockerID, client.ContainerInspectOptions{})
	if err != nil {
		return
	}
	info := result.Container
	item.Restarts = ptr(info.RestartCount)
	if info.State != nil {
		s := info.State
		item.State, item.Health = state(string(s.Status)), "none"
		if s.Health != nil {
			item.Health = health(string(s.Health.Status))
		}
		item.StartedAt, item.FinishedAt = validTime(s.StartedAt), validTime(s.FinishedAt)
		if item.State == "exited" || item.State == "dead" {
			item.ExitCode = ptr(s.ExitCode)
		}
	}
	if info.HostConfig != nil {
		limits := info.HostConfig.Resources
		if limits.Memory > 0 {
			item.MemoryLimit = ptr(uint64(limits.Memory))
		}
		if limits.NanoCPUs > 0 {
			item.CPULimit = ptr(float64(limits.NanoCPUs) / 1e9)
		} else if limits.CPUQuota > 0 && limits.CPUPeriod > 0 {
			item.CPULimit = ptr(float64(limits.CPUQuota) / float64(limits.CPUPeriod))
		}
	}
}

func (c *Collector) stats(ctx context.Context, id string) (*Stats, container.StatsResponse) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	result, err := c.docker.ContainerStats(ctx, id, client.ContainerStatsOptions{})
	if err != nil {
		return nil, container.StatsResponse{}
	}
	defer result.Body.Close()
	var sample container.StatsResponse
	if json.NewDecoder(io.LimitReader(result.Body, 2<<20)).Decode(&sample) != nil || sample.Read.IsZero() {
		return nil, container.StatsResponse{}
	}
	return statsDelta(c.last[id], sample), sample
}

func statsDelta(old, next container.StatsResponse) *Stats {
	s := &Stats{}
	current, previous := next.CPUStats, old.CPUStats
	cores := int(current.OnlineCPUs)
	if cores == 0 {
		cores = len(current.CPUUsage.PercpuUsage)
	}
	if !old.Read.IsZero() && cores > 0 && current.SystemUsage > previous.SystemUsage &&
		current.CPUUsage.TotalUsage >= previous.CPUUsage.TotalUsage {
		s.CPU = ptr(float64(current.CPUUsage.TotalUsage-previous.CPUUsage.TotalUsage) /
			float64(current.SystemUsage-previous.SystemUsage) * float64(cores) * 100)
	}
	if m := next.MemoryStats; m.Limit > 0 {
		usage := m.Usage
		cache, found := m.Stats["total_inactive_file"]
		if !found {
			cache = m.Stats["inactive_file"]
		}
		if cache <= usage {
			usage -= cache
		}
		s.Memory, s.MemoryLimit = ptr(usage), ptr(m.Limit)
	}
	s.NetworkRX, s.NetworkTX, s.BlockRead, s.BlockWrite = counters(next)
	rx, tx, read, write := counters(old)
	elapsed := next.Read.Sub(old.Read).Seconds()
	if !old.Read.IsZero() && elapsed > 0 {
		s.NetworkRXRate, s.NetworkTXRate = rate(rx, s.NetworkRX, elapsed), rate(tx, s.NetworkTX, elapsed)
		s.BlockReadRate, s.BlockWriteRate = rate(read, s.BlockRead, elapsed), rate(write, s.BlockWrite, elapsed)
	}
	return s
}

func counters(sample container.StatsResponse) (rx, tx, read, write *uint64) {
	if len(sample.Networks) > 0 {
		rx, tx = ptr(uint64(0)), ptr(uint64(0))
		for _, network := range sample.Networks {
			*rx += network.RxBytes
			*tx += network.TxBytes
		}
	}
	for _, entry := range sample.BlkioStats.IoServiceBytesRecursive {
		switch strings.ToLower(entry.Op) {
		case "read":
			if read == nil {
				read = ptr(uint64(0))
			}
			*read += entry.Value
		case "write":
			if write == nil {
				write = ptr(uint64(0))
			}
			*write += entry.Value
		}
	}
	return
}

func rate(old, next *uint64, seconds float64) *float64 {
	if old == nil || next == nil || *next < *old || seconds <= 0 || math.IsInf(seconds, 0) {
		return nil
	}
	return ptr(float64(*next-*old) / seconds)
}
