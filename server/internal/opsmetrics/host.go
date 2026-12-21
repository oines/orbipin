package opsmetrics

import (
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// Host stores deltas for cumulative kernel counters and point-in-time gauges.
// Missing samples are different from a measured zero, especially for OOMs.
type Host struct {
	Total, Busy                                    int64
	Memory, Disk, RX, TX, SandboxUS, OOM, Database *int64
}

// Reading holds kernel counters in memory only. busy and total count
// ticks across the whole machine. Linux already includes guest in user/nice.
type Reading struct {
	total, busy            int64
	rx, tx, sandboxUS, oom *int64
	memory, disk           *int64
}

func readNumber(s string) *int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

func field(body, key string) *int64 {
	for line := range strings.SplitSeq(body, "\n") {
		parts := strings.Fields(line)
		if len(parts) > 1 && parts[0] == key {
			return readNumber(parts[1])
		}
	}
	return nil
}

func readKernel(root fs.FS) Reading {
	file := func(path string) string {
		data, _ := fs.ReadFile(root, path)
		return string(data)
	}
	var r Reading
	head, _, _ := strings.Cut(file("proc/stat"), "\n")
	if parts := strings.Fields(head); len(parts) >= 9 && parts[0] == "cpu" {
		for i, v := range parts[1:9] {
			n := readNumber(v)
			if n == nil {
				r.total, r.busy = 0, 0
				break
			}
			r.total += *n
			if i != 3 && i != 4 { // idle and iowait
				r.busy += *n
			}
		}
	}
	mem := file("proc/meminfo")
	total, available := field(mem, "MemTotal:"), field(mem, "MemAvailable:")
	if total != nil && *total > 0 && available != nil && *available <= *total {
		r.memory = new((*total - *available) * 1000 / *total)
	}
	for line := range strings.SplitSeq(file("proc/net/dev"), "\n") {
		name, body, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) == "lo" {
			continue
		}
		fields := strings.Fields(body)
		if len(fields) < 9 {
			continue
		}
		rx, tx := readNumber(fields[0]), readNumber(fields[8])
		if rx != nil && tx != nil {
			if r.rx == nil {
				r.rx, r.tx = new(int64), new(int64)
			}
			*r.rx += *rx
			*r.tx += *tx
		}
	}
	const group = "sys/fs/cgroup/system.slice/orbipin-sandbox.service/"
	r.sandboxUS = field(file(group+"cpu.stat"), "usage_usec")
	r.oom = field(file(group+"memory.events"), "oom_kill")
	return r
}

func ReadHost() Reading {
	r := readKernel(os.DirFS("/"))
	r.disk = diskUsage()
	return r
}

func delta(before, after *int64) *int64 {
	if before == nil || after == nil || *after < *before {
		return nil
	}
	return new(*after - *before)
}

func (r Reading) Since(prev Reading) Host {
	h := Host{
		Memory: r.memory, Disk: r.disk,
		RX: delta(prev.rx, r.rx), TX: delta(prev.tx, r.tx),
		SandboxUS: delta(prev.sandboxUS, r.sandboxUS), OOM: delta(prev.oom, r.oom),
	}
	if prev.total > 0 && r.total > prev.total && r.busy >= prev.busy {
		h.Total = r.total - prev.total
		h.Busy = min(h.Total, r.busy-prev.busy)
	}
	return h
}

func (r *Report) addHost(h Host) {
	a, v := &r.sample.Host, r.values
	a.Total += h.Total
	a.Busy += h.Busy
	if h.Memory != nil {
		v["memory_peak_permille"] = max(v["memory_peak_permille"], *h.Memory)
	}
	if h.Disk != nil {
		v["disk_peak_permille"] = max(v["disk_peak_permille"], *h.Disk)
	}
	if h.RX != nil {
		v["network_rx_bytes"] += *h.RX
	}
	if h.TX != nil {
		v["network_tx_bytes"] += *h.TX
	}
	if h.OOM != nil {
		v["sandbox_oom"] += *h.OOM
	}
	if h.SandboxUS != nil {
		r.sandboxUS += *h.SandboxUS
		v["sandbox_cpu_ms"] = r.sandboxUS / 1000
	}
	if h.Database != nil {
		v["db_bytes"] = *h.Database // ordered by sample start
	}
}
