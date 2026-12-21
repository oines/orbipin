// Package opsmetrics accumulates operational counts. Requests never wait for
// storage, append individual observations, or submit arbitrary metric labels.
package opsmetrics

import (
	"slices"
	"sync"
	"time"
)

// Fixed upper bounds in ms, shared by all samples. Append a new format version
// before changing these bounds. The overflow bucket reports the observed max.
var bounds = [...]int64{
	1, 2, 3, 5, 8, 10, 15, 20, 25, 30, 40, 50, 75, 100, 125, 150, 200, 250, 300, 400,
	500, 750, 1000, 1250, 1500, 2000, 2500, 3000, 4000, 5000, 6000, 7000, 8000, 10000,
	15000, 20000, 30000, 40000, 50000, 60000, 90000, 120000, 300000, 600000,
}

type histogram struct {
	Bins [len(bounds) + 1]int64
	Max  int64
}

func (h *histogram) observe(ms int64) {
	idx, _ := slices.BinarySearch(bounds[:], ms)
	h.Bins[idx]++
	h.Max = max(h.Max, ms)
}

func (h *histogram) add(other histogram) {
	for i, n := range other.Bins {
		h.Bins[i] += n
	}
	h.Max = max(h.Max, other.Max)
}

func (h *histogram) count() (n int64) {
	for _, v := range h.Bins {
		n += v
	}
	return
}

// Compute percentiles from merged bucket counts, never from an average of
// minute percentiles. Call only when count() > 0.
func (h *histogram) percentile(p int64) int64 {
	rank := (h.count()*p + 99) / 100
	for i, n := range h.Bins {
		rank -= n
		if rank <= 0 && i < len(bounds) {
			return min(h.Max, bounds[i])
		}
	}
	return h.Max
}

// Fetch records only totals for one invocation, including unsuccessful calls.
type Fetch struct {
	Attempts, Failed, ResponseBytes, Blocked int64
}

// Usage is saved to a separate table under the workspace's ordinary RLS.
// It is deliberately never part of the JSON snapshot.
type Usage struct {
	Attempts, ScriptMS, Fetches, ResponseBytes int64
}

type Outcome int

const (
	Success Outcome = iota
	Timeout
	SandboxFailure
	WorkerExit
	Quota
	ScriptFailure
)

type Sample struct {
	ElapsedMS                                                  int64
	HTTP, Script, Schedule, Publish                            histogram
	ClientError, ServerError, Limited, Unauthorized, Forbidden int64
	ScriptMS, Timeouts, SandboxErrors, Exits, Limits, Errors   int64
	Fetch                                                      Fetch
	Host                                                       Host
}

type Collector struct {
	mu     sync.Mutex
	sample Sample
	users  map[string]Usage
}

// There is one HTTP server and one execution scheduler per hosted process.
var Local Collector

func (c *Collector) HTTP(status int, elapsed time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sample.HTTP.observe(elapsed.Round(time.Millisecond).Milliseconds())
	if status >= 500 {
		c.sample.ServerError++
	} else if status >= 400 {
		c.sample.ClientError++
		switch status {
		case 429:
			c.sample.Limited++
		case 401:
			c.sample.Unauthorized++
		case 403:
			c.sample.Forbidden++
		}
	}
}

func (c *Collector) Script(workspace string, elapsed time.Duration, result Outcome, fetch Fetch) {
	ms := elapsed.Round(time.Millisecond).Milliseconds()
	c.mu.Lock()
	defer c.mu.Unlock()
	s := &c.sample
	s.Script.observe(ms)
	s.ScriptMS += ms
	s.Fetch.Attempts += fetch.Attempts
	s.Fetch.Failed += fetch.Failed
	s.Fetch.Blocked += fetch.Blocked
	s.Fetch.ResponseBytes += fetch.ResponseBytes
	switch result {
	case Timeout:
		s.Timeouts++
	case WorkerExit:
		s.Exits++
		s.SandboxErrors++
	case SandboxFailure:
		s.SandboxErrors++
	case Quota:
		s.Limits++
	case ScriptFailure:
		s.Errors++
	}
	if workspace == "" {
		return
	}
	if c.users == nil {
		c.users = make(map[string]Usage)
	}
	u, found := c.users[workspace]
	if !found && len(c.users) >= 4096 {
		// Bound memory even if a database outage delays the next drain.
		return
	}
	u.Attempts++
	u.ScriptMS += ms
	u.Fetches += fetch.Attempts
	u.ResponseBytes += fetch.ResponseBytes
	c.users[workspace] = u
}

func (c *Collector) Limit() {
	c.mu.Lock()
	c.sample.Limits++
	c.mu.Unlock()
}

func (c *Collector) Schedule(ms int64) {
	c.mu.Lock()
	c.sample.Schedule.observe(max(ms, 0))
	c.mu.Unlock()
}

func (c *Collector) Publish(ms int64) {
	c.mu.Lock()
	c.sample.Publish.observe(max(ms, 0))
	c.mu.Unlock()
}

// Drain detaches a bounded snapshot. The writer does all I/O after unlocking.
func (c *Collector) Drain() (Sample, map[string]Usage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, users := c.sample, c.users
	c.sample, c.users = Sample{}, nil
	return s, users
}

type Report struct {
	sandboxUS int64
	sample    Sample
	values    map[string]int64
}

func (r *Report) Add(s Sample) {
	if r.values == nil {
		r.values = make(map[string]int64)
	}
	v := r.values
	v["http_4xx"] += s.ClientError
	v["http_5xx"] += s.ServerError
	v["http_429"] += s.Limited
	v["http_401"] += s.Unauthorized
	v["http_403"] += s.Forbidden
	v["fetch_attempts"] += s.Fetch.Attempts
	v["fetch_failed"] += s.Fetch.Failed
	v["fetch_blocked"] += s.Fetch.Blocked
	v["fetch_response_bytes"] += s.Fetch.ResponseBytes
	v["script_errors"] += s.Errors
	v["script_timeouts"] += s.Timeouts
	v["script_total_ms"] += s.ScriptMS
	v["sandbox_errors"] += s.SandboxErrors
	v["sandbox_exits"] += s.Exits
	v["resource_limits"] += s.Limits
	a := &r.sample
	a.ElapsedMS += s.ElapsedMS
	a.HTTP.add(s.HTTP)
	a.Script.add(s.Script)
	a.Schedule.add(s.Schedule)
	a.Publish.add(s.Publish)
	r.addHost(s.Host)
}

func (r *Report) Values() map[string]int64 {
	if r.values == nil {
		return map[string]int64{}
	}
	a, v := &r.sample, r.values
	v["sample_seconds"] = a.ElapsedMS / 1000
	v["http_requests"] = a.HTTP.count()
	v["script_attempts"] = a.Script.count()
	v["schedule_starts"] = a.Schedule.count()
	if v["http_requests"] > 0 {
		v["http_p50_ms"] = a.HTTP.percentile(50)
		v["http_p95_ms"] = a.HTTP.percentile(95)
		v["http_p99_ms"] = a.HTTP.percentile(99)
	}
	if v["script_attempts"] > 0 {
		v["script_p50_ms"] = a.Script.percentile(50)
		v["script_p95_ms"] = a.Script.percentile(95)
		v["script_p99_ms"] = a.Script.percentile(99)
	}
	if v["schedule_starts"] > 0 {
		v["schedule_p95_ms"] = a.Schedule.percentile(95)
	}
	if a.Publish.count() > 0 {
		v["publish_p95_ms"] = a.Publish.percentile(95)
	}
	if a.Host.Total > 0 {
		v["cpu_permille"] = 1000 * a.Host.Busy / a.Host.Total
	}
	return v
}
