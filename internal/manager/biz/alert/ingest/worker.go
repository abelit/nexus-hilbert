package ingest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// TaskWorkerOptions configures the isolated shadow task worker. Tasks are
// claimed with a lease and optimistic generation; expired leases are safely
// reclaimed after a restart or crash.
type TaskWorkerOptions struct {
	WorkerID     string
	Lease        time.Duration
	Tick         time.Duration
	RetryBackoff time.Duration
	MaxAttempts  int
	BatchSize    int
	Wake         <-chan struct{}
	Log          *slog.Logger
}

// TaskWorker drains durable shadow tasks from the isolated alert_tasks table.
// M1 only handles shadow_observe tasks, which have no business side effects.
type TaskWorker struct {
	uc           *Usecase
	workerID     string
	lease        time.Duration
	tick         time.Duration
	retryBackoff time.Duration
	maxAttempts  int
	batchSize    int
	wake         <-chan struct{}
	log          *slog.Logger
}

func NewTaskWorker(uc *Usecase, opts TaskWorkerOptions) *TaskWorker {
	if opts.WorkerID == "" {
		host, _ := os.Hostname()
		if host == "" {
			host = "manager"
		}
		opts.WorkerID = fmt.Sprintf("%s-%d", host, os.Getpid())
	}
	if opts.Lease <= 0 {
		opts.Lease = time.Minute
	}
	if opts.Tick <= 0 {
		opts.Tick = 15 * time.Second
	}
	if opts.RetryBackoff <= 0 {
		opts.RetryBackoff = 30 * time.Second
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 5
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = 50
	}
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	return &TaskWorker{
		uc:           uc,
		workerID:     opts.WorkerID,
		lease:        opts.Lease,
		tick:         opts.Tick,
		retryBackoff: opts.RetryBackoff,
		maxAttempts:  opts.MaxAttempts,
		batchSize:    opts.BatchSize,
		wake:         opts.Wake,
		log:          opts.Log,
	}
}

// Loop processes due tasks on wake hints and on a periodic ticker so restart
// recovery and expired leases are picked up without a wake signal.
func (w *TaskWorker) Loop(ctx context.Context) error {
	if w == nil || w.uc == nil || w.uc.repo == nil {
		return nil
	}
	if !w.uc.Enabled() {
		return nil
	}
	ticker := time.NewTicker(w.tick)
	defer ticker.Stop()
	w.runAndLog(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			w.runAndLog(ctx)
		case <-w.wake:
			w.runAndLog(ctx)
		}
	}
}

func (w *TaskWorker) runAndLog(ctx context.Context) {
	if _, err := w.RunOnce(ctx); err != nil &&
		!errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		w.log.Warn("alert ingest task worker pass failed", slog.Any("err", err))
	}
}

// RunOnce claims and processes up to BatchSize due tasks. It returns the
// number of leased tasks handled. A not-found result is normal (queue empty).
func (w *TaskWorker) RunOnce(ctx context.Context) (int, error) {
	if w == nil || w.uc == nil || w.uc.repo == nil || !w.uc.Enabled() {
		return 0, nil
	}
	scope := w.uc.binding.Scope()
	processed := 0
	conflicts := 0
	for processed < w.batchSize {
		now := w.uc.now().UTC()
		task, err := w.uc.repo.ClaimTask(ctx, scope, []string{model.TaskKindShadowObserve}, w.workerID, now, w.lease)
		if errors.Is(err, errs.ErrNotFound) {
			return processed, nil
		}
		if errors.Is(err, errs.ErrConflict) {
			conflicts++
			if conflicts >= 3 {
				return processed, err
			}
			continue
		}
		if err != nil {
			return processed, err
		}
		processed++
		processErr := w.process(ctx, task)
		if processErr == nil {
			if err := w.uc.repo.FinishTask(ctx, task.ID, task.LeaseGeneration, w.workerID, model.TaskStateDone, ""); err != nil {
				if !errors.Is(err, errs.ErrConflict) {
					return processed, err
				}
				w.log.Warn("alert ingest task lease lost before completion",
					slog.Uint64("task_id", task.ID), slog.Uint64("lease_generation", task.LeaseGeneration))
			}
			continue
		}
		errorClass := "process_error"
		if errors.Is(processErr, errUnsupportedTaskKind) {
			errorClass = "unsupported_task_kind"
		}
		if errors.Is(processErr, context.Canceled) || errors.Is(processErr, context.DeadlineExceeded) {
			// Shutdown: hand the task back immediately so another worker can
			// resume after restart without waiting for the lease to expire.
			releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			_ = w.uc.repo.ReleaseTask(releaseCtx, task.ID, task.LeaseGeneration, w.workerID, w.uc.now().UTC(), "interrupted")
			cancel()
			continue
		}
		if task.Attempts >= w.maxAttempts {
			if err := w.uc.repo.FinishTask(ctx, task.ID, task.LeaseGeneration, w.workerID, model.TaskStateFailed, errorClass); err != nil && !errors.Is(err, errs.ErrConflict) {
				return processed, err
			}
			continue
		}
		backoff := time.Duration(task.Attempts) * w.retryBackoff
		notBefore := w.uc.now().UTC().Add(backoff)
		if err := w.uc.repo.ReleaseTask(ctx, task.ID, task.LeaseGeneration, w.workerID, notBefore, errorClass); err != nil && !errors.Is(err, errs.ErrConflict) {
			return processed, err
		}
	}
	return processed, nil
}

var errUnsupportedTaskKind = errors.New("unsupported alert task kind")

func (w *TaskWorker) process(_ context.Context, task *model.Task) error {
	if task.Scope != w.uc.binding.Scope() {
		return fmt.Errorf("%w: scope mismatch", errUnsupportedTaskKind)
	}
	switch task.Kind {
	case model.TaskKindShadowObserve:
		// M1 shadow observe has no external side effects; the durable task
		// marker is completed so the watermark and task state are verifiable.
		return nil
	case model.TaskKindMirrorResolve:
		// M2.1 creates the durable marker in the same transaction as the
		// formal mirror instance. M2.3 will attach asynchronous resource
		// resolution here; until then the no-side-effect completion keeps the
		// queue drained and lease semantics verifiable.
		return nil
	default:
		return fmt.Errorf("%w: %s", errUnsupportedTaskKind, task.Kind)
	}
}
