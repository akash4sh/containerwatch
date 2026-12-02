package telemetry

import "time"

const MaxContainers = 256

type Snapshot struct {
	IntervalSeconds int         `json:"interval_seconds"`
	SchemaVersion   int         `json:"schema_version"`
	CollectedAt     time.Time   `json:"collected_at"`
	AgentVersion    string      `json:"agent_version"`
	Host            Host        `json:"host"`
	Docker          string      `json:"docker"`
	DockerVersion   string      `json:"docker_version,omitempty"`
	Containers      []Container `json:"containers"`
	Complete        bool        `json:"complete"`
}

type Host struct {
	CPU         *float64     `json:"cpu_percent"`
	Cores       int          `json:"cpu_cores"`
	Memory      *uint64      `json:"memory_total_bytes"`
	Available   *uint64      `json:"memory_available_bytes"`
	Uptime      *float64     `json:"uptime_seconds"`
	Load        []float64    `json:"load"`
	Kernel      string       `json:"kernel"`
	Filesystems []Filesystem `json:"filesystems"`
}

type Filesystem struct {
	Mount     string `json:"mount"`
	Total     uint64 `json:"total_bytes"`
	Used      uint64 `json:"used_bytes"`
	Available uint64 `json:"available_bytes"`
}

type Container struct {
	DockerID    string            `json:"docker_id"`
	Name        string            `json:"name"`
	Image       string            `json:"image"`
	ImageID     string            `json:"image_id,omitempty"`
	ImageDigest string            `json:"image_digest,omitempty"`
	State       string            `json:"state"`
	Health      string            `json:"health"`
	CreatedAt   time.Time         `json:"created_at"`
	StartedAt   *time.Time        `json:"started_at"`
	FinishedAt  *time.Time        `json:"finished_at"`
	ExitCode    *int              `json:"exit_code"`
	Restarts    *int              `json:"restart_count"`
	Ports       []Port            `json:"ports"`
	Mounts      []Mount           `json:"mounts"`
	Labels      map[string]string `json:"labels"`
	MemoryLimit *uint64           `json:"configured_memory_bytes"`
	CPULimit    *float64          `json:"configured_cpu_cores"`
	Stats       *Stats            `json:"stats"`
}

type Port struct {
	Private  uint16 `json:"private"`
	Public   uint16 `json:"public"`
	Protocol string `json:"protocol"`
	IP       string `json:"ip"`
}

type Mount struct {
	Type        string `json:"type"`
	Destination string `json:"destination"`
	Writable    bool   `json:"writable"`
	VolumeName  string `json:"volume_name,omitempty"`
}

type Stats struct {
	CPU            *float64 `json:"cpu_percent"`
	Memory         *uint64  `json:"memory_bytes"`
	MemoryLimit    *uint64  `json:"memory_limit_bytes"`
	NetworkRX      *uint64  `json:"network_rx_bytes"`
	NetworkTX      *uint64  `json:"network_tx_bytes"`
	BlockRead      *uint64  `json:"block_read_bytes"`
	BlockWrite     *uint64  `json:"block_write_bytes"`
	NetworkRXRate  *float64 `json:"network_rx_bytes_per_second"`
	NetworkTXRate  *float64 `json:"network_tx_bytes_per_second"`
	BlockReadRate  *float64 `json:"block_read_bytes_per_second"`
	BlockWriteRate *float64 `json:"block_write_bytes_per_second"`
}
