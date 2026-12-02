package collect

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

type cpuTicks struct{ all, idle uint64 }

func readCPU(line string) (cpuTicks, bool) {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuTicks{}, false
	}
	var ticks cpuTicks
	for i, field := range fields[1:min(len(fields), 9)] {
		t, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return cpuTicks{}, false
		}
		ticks.all += t
		if i == 3 || i == 4 {
			ticks.idle += t
		}
	}
	return ticks, ticks.all > 0
}

func cpuUsage(old, next cpuTicks) *float64 {
	if old.all == 0 || next.all <= old.all || next.idle < old.idle || next.idle-old.idle > next.all-old.all {
		return nil
	}
	return ptr(100 * float64((next.all-old.all)-(next.idle-old.idle)) / float64(next.all-old.all))
}

func ptr[T any](value T) *T { return &value }

func fields(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	return strings.Fields(string(data))
}

func hostMetrics(previous *cpuTicks) Host {
	h := Host{Cores: runtime.NumCPU(), Kernel: strings.Join(fields("/proc/sys/kernel/osrelease"), " ")}
	if data, err := os.ReadFile("/proc/stat"); err == nil {
		line, _, _ := strings.Cut(string(data), "\n")
		if next, ok := readCPU(line); ok {
			h.CPU = cpuUsage(*previous, next)
			*previous = next
		}
	}
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for line := range strings.SplitSeq(string(data), "\n") {
			p := strings.Fields(line)
			if len(p) != 3 || p[2] != "kB" {
				continue
			}
			n, err := strconv.ParseUint(p[1], 10, 54)
			if err != nil {
				continue
			}
			switch p[0] {
			case "MemTotal:":
				h.Memory = ptr(n * 1024)
			case "MemAvailable:":
				h.Available = ptr(n * 1024)
			}
		}
	}
	if f := fields("/proc/uptime"); len(f) > 0 {
		if n, err := strconv.ParseFloat(f[0], 64); err == nil {
			h.Uptime = ptr(n)
		}
	}
	if f := fields("/proc/loadavg"); len(f) >= 3 {
		for _, value := range f[:3] {
			n, err := strconv.ParseFloat(value, 64)
			if err != nil {
				h.Load = nil
				break
			}
			h.Load = append(h.Load, n)
		}
	}
	h.Filesystems = filesystems()
	return h
}

var mountEscapes = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

func filesystems() []Filesystem {
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	var result []Filesystem
	seen := make(map[string]bool)
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 4096), 1024*1024)
	for scan.Scan() && len(result) < 64 {
		p := strings.Fields(scan.Text())
		if len(p) < 10 {
			continue
		}
		path := mountEscapes.Replace(p[4])
		// Keep the root filesystem and block-backed mounts. Skip virtual filesystems.
		if (path != "/" && strings.HasPrefix(p[2], "0:")) || seen[path] || len(path) > 512 {
			continue
		}
		var s syscall.Statfs_t
		if err := syscall.Statfs(path, &s); err != nil || s.Blocks == 0 || s.Bsize <= 0 {
			continue
		}
		seen[path] = true
		size := uint64(s.Bsize)
		result = append(result, Filesystem{Mount: path, Total: s.Blocks * size, Used: (s.Blocks - min(s.Blocks, s.Bfree)) * size, Available: s.Bavail * size})
	}
	return result
}
