package collect

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

func TestHostCPU(t *testing.T) {
	old, ok := readCPU("cpu 100 5 100 200 5 0 0 0 99 99")
	if !ok {
		t.Fatal("cannot parse CPU counters")
	}
	next, _ := readCPU("cpu 120 5 120 260 5 0 0 0 99 99")
	if value := cpuUsage(old, next); value == nil || *value != 40 {
		t.Fatal("incorrect host CPU delta")
	}
	if cpuUsage(cpuTicks{}, next) != nil || cpuUsage(next, old) != nil {
		t.Fatal("reported CPU for missing or reset counters")
	}
}

func TestContainerStatsDelta(t *testing.T) {
	now := time.Now()
	old := container.StatsResponse{
		Read:     now,
		CPUStats: container.CPUStats{SystemUsage: 100, CPUUsage: container.CPUUsage{TotalUsage: 20}},
		Networks: map[string]container.NetworkStats{"eth0": {RxBytes: 20, TxBytes: 90}},
	}
	next := container.StatsResponse{
		Read:        now.Add(2 * time.Second),
		CPUStats:    container.CPUStats{SystemUsage: 300, OnlineCPUs: 2, CPUUsage: container.CPUUsage{TotalUsage: 70}},
		MemoryStats: container.MemoryStats{Usage: 500, Limit: 1000, Stats: map[string]uint64{"inactive_file": 100}},
		Networks:    map[string]container.NetworkStats{"eth0": {RxBytes: 40, TxBytes: 5}},
	}
	stats := statsDelta(old, next)
	if stats.CPU == nil || *stats.CPU != 50 || stats.Memory == nil || *stats.Memory != 400 ||
		stats.NetworkRXRate == nil || *stats.NetworkRXRate != 10 || stats.NetworkTXRate != nil || stats.BlockRead != nil {
		t.Fatal("incorrect usage, rate, or unavailable value")
	}
	if statsDelta(container.StatsResponse{}, next).CPU != nil {
		t.Fatal("reported CPU without a baseline")
	}
}

func TestInventoryLabelAllowlist(t *testing.T) {
	item := summarize(container.Summary{
		ID: "test", Labels: map[string]string{"com.docker.compose.project": "example", "private": "sensitive"},
	})
	if len(item.Labels) != 1 || item.Labels["com.docker.compose.project"] != "example" {
		t.Fatal("container label allowlist failed")
	}
	if _, err := New("tcp://example.test:2375"); err == nil {
		t.Fatal("remote Docker socket accepted")
	}
}
