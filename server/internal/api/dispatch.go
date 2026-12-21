package api

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/sandbox"
)

const (
	deliveryWorkers = 4
	jobDrainTimeout = 10 * time.Second
)

// Queues live in Postgres. Local notifications are only hints: the next
// deadline scan also handles restarts, dropped notifications and retries.
func (h *Hosted) notifySched(id string) {
	select {
	case h.wakeSched <- id:
	default:
	}
}

func (h *Hosted) notifyDeliver(id string) {
	select {
	case h.wakeDeliver <- id:
	default:
	}
}

// LastScan reports progress of the actual scheduler, including idle scans.
func (h *Hosted) LastScan() time.Time {
	return time.UnixMilli(h.lastScan.Load())
}

func (h *Hosted) Run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { h.runScheduler(ctx) })
	wg.Go(func() { h.runDelivery(ctx) })
	wg.Go(func() { h.touches.Run(ctx) })
	wg.Go(func() { h.limits.runSweep(ctx) })
	wg.Wait()
}

func (h *Hosted) runScheduler(ctx context.Context) {
	h.dispatchSchedules(ctx, h.db.DueScheduleWorkspaces, h.runScheduledJob)
}

// A worker owns its slot from the first database check through settlement.
// Once PostgreSQL has reserved a program, another slot can safely look for
// other idle programs in the same workspace.
func (h *Hosted) runScheduledJob(ctx context.Context, id string, claimed func() context.Context) {
	svc := h.ephemeral(id).svc
	if err := svc.EnqueueDue(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) || ctx.Err() != nil {
			return
		}
		log.Print("schedule update failed")
	}
	job, err := svc.ClaimOneDueJob(ctx)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
			log.Print("job claim failed")
		}
		return
	}
	if job == nil {
		return
	}
	ctx = claimed()
	if err := svc.ExecuteJob(ctx, *job); err != nil {
		if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
			log.Print("job execution failed")
		}
		return
	}
	h.notifyDeliver(id)
}

func (h *Hosted) dispatchSchedules(ctx context.Context,
	due func(context.Context, int64) ([]string, error),
	run func(context.Context, string, func() context.Context),
) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var wg sync.WaitGroup
	// Stop scanning and claiming immediately. Leased jobs may finish within
	// the service stop budget while the sandbox is still available. Account
	// deletion continues to cancel individual workers throughout the drain.
	executions, stopExecutions := context.WithCancel(context.WithoutCancel(ctx))
	defer func() {
		timer := time.AfterFunc(jobDrainTimeout, stopExecutions)
		wg.Wait()
		timer.Stop()
		stopExecutions()
	}()

	// Only this loop touches the queue. Coalesce hints during a claim, but
	// don't lose a new request arriving just as an empty claim returns.
	var queue []string
	pending := map[string]bool{}
	claiming := map[string]bool{}
	enqueue := func(id string) {
		if !pending[id] && !claiming[id] {
			queue = append(queue, id)
		}
		pending[id] = true
	}
	scan := func() {
		ids, err := due(ctx, model.NowMs())
		if err != nil {
			if ctx.Err() == nil {
				log.Print("could not load scheduled work")
			}
			return
		}
		h.lastScan.Store(time.Now().UnixMilli())
		for _, id := range ids {
			enqueue(id)
		}
	}

	type stage int
	const (
		empty stage = iota
		claimed
		finished
	)
	type progress struct {
		id string
		at stage
	}
	// A worker reports at most twice. Even during shutdown every worker can
	// report and exit without waiting for the dispatcher to read its messages.
	updates := make(chan progress, 2*sandbox.ExecutionSlots)
	occupied := 0
	scan()
	for ctx.Err() == nil {
		for len(queue) > 0 && occupied < sandbox.ExecutionSlots && ctx.Err() == nil {
			id := queue[0]
			queue = queue[1:]
			delete(pending, id)
			claiming[id] = true
			occupied++
			wg.Go(func() {
				last := empty
				h.runs.background(executions, id, func(jobCtx context.Context) {
					// Until the lease commits, also honor scheduler shutdown.
					claimCtx, cancel := context.WithCancel(jobCtx)
					defer cancel()
					stop := context.AfterFunc(ctx, cancel)
					defer stop()
					if ctx.Err() != nil {
						return
					}
					run(claimCtx, id, func() context.Context {
						stop()
						updates <- progress{id, claimed}
						last = finished
						return jobCtx
					})
				})
				updates <- progress{id, last}
			})
		}
		select {
		case <-ctx.Done():
			return
		case id := <-h.wakeSched:
			enqueue(id)
		case <-tick.C:
			scan()
		case update := <-updates:
			id := update.id
			if update.at != claimed {
				occupied--
			}
			if update.at == finished {
				// A follow-up job for the same program may now be eligible.
				enqueue(id)
				continue
			}
			delete(claiming, id)
			// Give waiting workspaces their turn before claiming again.
			// Empty probes wait for another hint, completion or scan.
			if update.at == claimed || pending[id] {
				pending[id] = true
				queue = append(queue, id)
			}
		}
	}
}

// runDelivery drains APNs widget, Live Activity and alert queues independently
// of script execution, fanning out across workspaces over shared HTTP/2.
func (h *Hosted) runDelivery(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var (
		mu      sync.Mutex
		pending = map[string]bool{}
		active  = map[string]bool{}
		dirty   = map[string]bool{}
		queue   []string
		cond    = sync.NewCond(&mu)
	)
	enqueue := func(id string) {
		mu.Lock()
		if active[id] {
			dirty[id] = true
		} else if !pending[id] {
			pending[id] = true
			queue = append(queue, id)
			cond.Signal()
		}
		mu.Unlock()
	}
	scan := func() {
		ids, err := h.db.DueDeliveryWorkspaces(ctx, model.NowMs())
		if err != nil {
			if ctx.Err() == nil {
				log.Print("could not load delivery work")
			}
			return
		}
		for _, id := range ids {
			enqueue(id)
		}
	}
	var wg sync.WaitGroup
	for range deliveryWorkers {
		wg.Go(func() {
			for {
				mu.Lock()
				for len(queue) == 0 && ctx.Err() == nil {
					cond.Wait()
				}
				if ctx.Err() != nil {
					mu.Unlock()
					return
				}
				id := queue[0]
				queue = queue[1:]
				delete(pending, id)
				active[id] = true
				mu.Unlock()

				s := h.ephemeral(id)
				h.runs.background(ctx, id, s.svc.DrainDelivery)

				mu.Lock()
				delete(active, id)
				if dirty[id] {
					delete(dirty, id)
					if !pending[id] {
						pending[id] = true
						queue = append(queue, id)
						cond.Signal()
					}
				}
				mu.Unlock()
			}
		})
	}
	defer func() {
		mu.Lock()
		cond.Broadcast()
		mu.Unlock()
		wg.Wait()
	}()
	scan()
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-h.wakeDeliver:
			enqueue(id)
		case <-tick.C:
			scan()
		}
	}
}

// workspaceRuns tracks only currently executing background contexts per
// workspace so account deletion cancels in-flight work while idle accounts
// retain zero memory.
type workspaceRuns struct {
	mu      sync.Mutex
	cancels map[string]map[*context.CancelFunc]struct{}
}

func newWorkspaceRuns() *workspaceRuns {
	return &workspaceRuns{cancels: make(map[string]map[*context.CancelFunc]struct{})}
}

func (r *workspaceRuns) background(parent context.Context, ws string, work func(context.Context)) {
	if parent.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	entry := &cancel
	r.mu.Lock()
	set := r.cancels[ws]
	if set == nil {
		set = make(map[*context.CancelFunc]struct{})
		r.cancels[ws] = set
	}
	set[entry] = struct{}{}
	r.mu.Unlock()
	defer func() {
		cancel()
		r.mu.Lock()
		if cur := r.cancels[ws]; cur != nil {
			delete(cur, entry)
			if len(cur) == 0 {
				delete(r.cancels, ws)
			}
		}
		r.mu.Unlock()
	}()
	work(ctx)
}

func (r *workspaceRuns) cancel(ws string) {
	r.mu.Lock()
	set := r.cancels[ws]
	delete(r.cancels, ws)
	r.mu.Unlock()
	for fn := range set {
		(*fn)()
	}
}
