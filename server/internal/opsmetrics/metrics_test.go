package opsmetrics

import (
	"bytes"
	"encoding/json"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

func TestMergeSamplesNoUserLabels(t *testing.T) {
	var c Collector
	var r Report
	if len(r.Values()) != 0 {
		t.Fatal("missing samples should not produce any values")
	}
	for range 94 {
		c.HTTP(200, 2*time.Millisecond)
	}
	c.HTTP(401, 11*time.Millisecond)
	c.HTTP(403, 12*time.Millisecond)
	c.HTTP(429, 14*time.Millisecond)
	c.HTTP(500, 15*time.Millisecond)
	c.Script("private-workspace", time.Second, ScriptFailure, Fetch{Attempts: 2, Failed: 1, ResponseBytes: 21, Blocked: 2})
	c.Script("private-workspace", time.Second, Success, Fetch{Attempts: 1, ResponseBytes: 7})
	c.Schedule(100)
	c.Publish(200)
	first, accounts := c.Drain()
	want := Usage{Attempts: 2, ScriptMS: 2000, Fetches: 3, ResponseBytes: 28}
	if len(accounts) != 1 || accounts["private-workspace"] != want {
		t.Fatal("incorrect resource aggregation")
	}
	b, err := json.Marshal(first)
	if err != nil || bytes.Contains(b, []byte("private-workspace")) {
		t.Fatal("tenant identifier in global counters")
	}
	first.ElapsedMS = 58000
	r.Add(first)

	c.HTTP(200, 120*time.Millisecond)
	c.HTTP(200, 200*time.Millisecond)
	c.Script("", 2*time.Second, Timeout, Fetch{})
	c.Script("", 2*time.Second, SandboxFailure, Fetch{})
	c.Script("", 3*time.Second, Quota, Fetch{})
	c.Script("", 0, WorkerExit, Fetch{})
	c.Limit()
	second, users := c.Drain()
	if len(users) != 0 {
		t.Fatal("workspace state survived drain")
	}
	second.ElapsedMS = 60000
	r.Add(second)
	values := r.Values()
	for key, expected := range map[string]int64{
		"sample_seconds": 118, "http_requests": 100, "http_4xx": 3, "http_5xx": 1,
		"http_401": 1, "http_403": 1, "http_429": 1,
		"http_p50_ms": 2, "http_p95_ms": 15, "http_p99_ms": 125,
		"script_attempts": 6, "script_total_ms": 9000, "script_p50_ms": 1000, "script_p95_ms": 3000,
		"script_timeouts": 1, "script_errors": 1, "sandbox_errors": 2, "sandbox_exits": 1, "resource_limits": 2,
		"schedule_starts": 1, "schedule_p95_ms": 100, "publish_p95_ms": 200,
		"fetch_attempts": 3, "fetch_failed": 1, "fetch_blocked": 2, "fetch_response_bytes": 28,
	} {
		if values[key] != expected {
			t.Errorf("%s = %d, want %d", key, values[key], expected)
		}
	}
}

func TestConcurrentDrain(t *testing.T) {
	var c Collector
	var r Report
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 1000 {
				c.HTTP(200, time.Second)
				c.Script("ws", time.Second, Success, Fetch{})
			}
		})
	}
	for range 20 {
		s, _ := c.Drain()
		r.Add(s)
	}
	wg.Wait()
	s, _ := c.Drain()
	r.Add(s)
	if v := r.Values(); v["http_requests"] != 8000 || v["script_attempts"] != 8000 {
		t.Fatal("lost or duplicated sample during concurrent drain")
	}
}

func TestHostGapsAndCounterReset(t *testing.T) {
	var report Report
	report.Add(Sample{})
	for _, key := range []string{"cpu_permille", "disk_peak_permille", "memory_peak_permille", "sandbox_cpu_ms", "sandbox_oom", "network_rx_bytes", "http_p95_ms", "script_p95_ms", "publish_p95_ms"} {
		if _, ok := report.Values()[key]; ok {
			t.Fatalf("absent data reported as %s=0", key)
		}
	}
	kernel := fstest.MapFS{
		"proc/stat":    {Data: []byte("cpu 20 10 20 40 10 0 0 0 8 1\n")},
		"proc/meminfo": {Data: []byte("MemTotal: 1000 kB\nMemAvailable: 300 kB\n")},
		"proc/net/dev": {Data: []byte("Inter-| Receive\n lo: 400 0 0 0 0 0 0 0 600\n eth0: 100 0 0 0 0 0 0 0 150\n")},
		"sys/fs/cgroup/system.slice/orbipin-sandbox.service/cpu.stat":      {Data: []byte("usage_usec 30000\n")},
		"sys/fs/cgroup/system.slice/orbipin-sandbox.service/memory.events": {Data: []byte("oom 4\noom_kill 2\n")},
	}
	a := readKernel(kernel)
	kernel["proc/stat"].Data = []byte("cpu 40 10 25 105 20 0 0 0 8 1\n")
	kernel["proc/net/dev"].Data = []byte("eth0: 200 0 0 0 0 0 0 0 170\n")
	kernel["sys/fs/cgroup/system.slice/orbipin-sandbox.service/cpu.stat"].Data = []byte("usage_usec 37000\n")
	b := readKernel(kernel)
	b.disk = new(int64(515))
	report.Add(Sample{Host: b.Since(a)})
	values := report.Values()
	for key, want := range map[string]int64{"cpu_permille": 250, "memory_peak_permille": 700, "disk_peak_permille": 515, "network_rx_bytes": 100, "network_tx_bytes": 20, "sandbox_cpu_ms": 7, "sandbox_oom": 0} {
		if n, ok := values[key]; !ok || n != want {
			t.Fatalf("%s mismatch %v", key, values)
		}
	}
	if h := a.Since(b); h.SandboxUS != nil || h.RX != nil || h.Total != 0 {
		t.Fatal("reset underflowed")
	}
}
