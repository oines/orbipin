package core

import (
	"context"
	"fmt"
	"hash/fnv"
	"log"
	"sync"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

const (
	workers          = 4
	cronJitterWindow = 50_000 // Spread minute-aligned cron bursts across 0..50s.
)

func cronJitterMs(triggerID string) int64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(triggerID))
	return int64(h.Sum32() % cronJitterWindow)
}

type scheduleQueue interface {
	DueScheduleTriggers(nowMs int64) ([]model.Trigger, error)
	AdvanceSchedule(job store.EnqueueJobData, slot, next int64) error
	ClaimDueJobs(nowMs, leaseMs int64, limit int) ([]model.Job, error)
}

type scheduler struct {
	queue   scheduleQueue
	now     func() int64
	expire  func(int64) error
	execute func(context.Context, model.Job) error
	leaseMs int64
	jitter  bool
}

func (s *Service) scheduler() scheduler {
	return scheduler{
		queue: s.Store, now: s.now, expire: s.expireSurfaces, execute: s.ExecuteJob,
		leaseMs: max(120_000, s.runTimeout().Milliseconds()+30_000),
		jitter:  s.Store.Hosted(),
	}
}

func (s *Service) EnqueueDue(ctx context.Context) error {
	return s.scheduler().enqueueDue(ctx)
}

func (sc scheduler) enqueueDue(ctx context.Context) error {
	now := sc.now()
	triggers, err := sc.queue.DueScheduleTriggers(now)
	if err != nil {
		return err
	}
	for _, t := range triggers {
		if err := ctx.Err(); err != nil {
			return err
		}
		if t.NextRunAtMs == nil {
			continue
		}
		slot := *t.NextRunAtMs
		next, err := nextRunForTrigger(t, now)
		if err != nil {
			// Isolate a corrupt schedule so unrelated programs still run.
			log.Printf("invalid schedule %s: %v", t.ID, err)
			continue
		}
		runAt := now
		if t.Kind == "cron" && sc.jitter {
			if target := slot + cronJitterMs(t.ID); target > runAt {
				runAt = target
			}
		}
		job := store.EnqueueJobData{
			ProgramID: t.ProgramID, TriggerID: &t.ID, Kind: "trigger",
			Payload: mustJSON(map[string]any{
				"triggerId": t.ID, "kind": t.Kind, "config": t.Config, "scheduledAtMs": slot,
			}),
			IdempotencyKey: fmt.Sprintf("trigger:%s:%d", t.ID, slot),
			RunAtMs:        runAt,
		}
		if err := sc.queue.AdvanceSchedule(job, slot, next); err != nil {
			return err
		}
	}
	return sc.expire(now)
}

// ClaimOneDueJob reserves one idle program for an available execution slot.
// A nil job means nothing can run yet, including work behind an active lease.
func (s *Service) ClaimOneDueJob(ctx context.Context) (*model.Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sc := s.scheduler()
	jobs, err := sc.queue.ClaimDueJobs(sc.now(), sc.leaseMs, 1)
	if err != nil || len(jobs) == 0 {
		return nil, err
	}
	return &jobs[0], nil
}

// ExecuteDueJobs drains synchronously for tooling. Claim only what can be
// started immediately so an error never strands the rest of a claimed batch.
func (s *Service) ExecuteDueJobs(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = workers
	}
	for n := 0; n < limit; n++ {
		job, err := s.ClaimOneDueJob(ctx)
		if err != nil || job == nil {
			return n, err
		}
		if err := s.ExecuteJob(ctx, *job); err != nil {
			return n + 1, err
		}
	}
	return limit, nil
}

func (s *Service) Run(ctx context.Context) { s.scheduler().run(ctx) }

// Each leased job reserves its program in SQLite. Workers can execute different
// programs concurrently while all invocations of a given program serialize.
func (sc scheduler) run(ctx context.Context) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	active := make(chan struct{}, workers)
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := sc.enqueueDue(ctx); err != nil && ctx.Err() == nil {
				log.Printf("advance schedules: %v", err)
			}
			free := cap(active) - len(active)
			if free == 0 || ctx.Err() != nil {
				continue
			}
			jobs, err := sc.queue.ClaimDueJobs(sc.now(), sc.leaseMs, free)
			if err != nil {
				log.Printf("claim jobs: %v", err)
				continue
			}
			for _, job := range jobs {
				active <- struct{}{}
				wg.Go(func() {
					defer func() { <-active }()
					if err := sc.execute(ctx, job); err != nil {
						log.Printf("execute job %s: %v", job.ID, err)
					}
				})
			}
		}
	}
}
