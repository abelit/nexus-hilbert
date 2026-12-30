package ingest

import (
	"context"
	"errors"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type workerStubRepo struct {
	Repo
	queue    []*model.Task
	claims   int
	finished []finishedTask
	released []releasedTask
}

type finishedTask struct {
	ID         uint64
	Generation uint64
	Owner      string
	State      string
	ErrorClass string
}

type releasedTask struct {
	ID         uint64
	Generation uint64
	Owner      string
	NotBefore  time.Time
	ErrorClass string
}

func (r *workerStubRepo) ClaimTask(_ context.Context, scope string, kinds []string, workerID string, now time.Time, lease time.Duration) (*model.Task, error) {
	r.claims++
	if len(r.queue) == 0 {
		return nil, errs.ErrNotFound
	}
	task := r.queue[0]
	r.queue = r.queue[1:]
	if task.Scope != scope {
		return nil, errs.ErrInvalid
	}
	if task.LeaseGeneration == 0 {
		task.LeaseGeneration = 1
	}
	if task.Attempts == 0 {
		task.Attempts = 1
	}
	task.LeaseOwner = workerID
	return task, nil
}

func (r *workerStubRepo) FinishTask(_ context.Context, taskID, generation uint64, owner, state, errorClass string) error {
	r.finished = append(r.finished, finishedTask{ID: taskID, Generation: generation, Owner: owner, State: state, ErrorClass: errorClass})
	return nil
}

func (r *workerStubRepo) ReleaseTask(_ context.Context, taskID, generation uint64, owner string, notBefore time.Time, errorClass string) error {
	r.released = append(r.released, releasedTask{ID: taskID, Generation: generation, Owner: owner, NotBefore: notBefore, ErrorClass: errorClass})
	return nil
}

func workerBinding() SourceBinding {
	return SourceBinding{
		TokenDigests:           [][32]byte{TokenDigest("token")},
		CurrentTokenConfigured: true,
		DomainID:               "default", OriginID: "origin-a", Mode: model.RunModeShadow,
	}
}

func TestTaskWorkerProcessesShadowsAndStopsAtEmpty(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	repo := &workerStubRepo{queue: []*model.Task{
		{ID: 1, Scope: "shadow:default", Kind: model.TaskKindShadowObserve},
		{ID: 2, Scope: "shadow:default", Kind: model.TaskKindShadowObserve},
	}}
	uc := NewUsecase(repo, workerBinding(), nil)
	uc.SetClock(func() time.Time { return now })
	worker := NewTaskWorker(uc, TaskWorkerOptions{WorkerID: "worker-1", Lease: 30 * time.Second})
	processed, err := worker.RunOnce(context.Background())
	if err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	if processed != 2 || repo.claims != 3 {
		t.Fatalf("processed=%d claims=%d", processed, repo.claims)
	}
	if len(repo.finished) != 2 || repo.finished[0].State != model.TaskStateDone || repo.finished[1].State != model.TaskStateDone {
		t.Fatalf("finished = %+v", repo.finished)
	}
	if len(repo.released) != 0 {
		t.Fatalf("released = %+v", repo.released)
	}
}

func TestTaskWorkerDisabledBindingDoesNotClaim(t *testing.T) {
	binding := workerBinding()
	binding.CurrentTokenConfigured = false
	repo := &workerStubRepo{queue: []*model.Task{{ID: 1, Scope: "shadow:default", Kind: model.TaskKindShadowObserve}}}
	uc := NewUsecase(repo, binding, nil)
	worker := NewTaskWorker(uc, TaskWorkerOptions{})
	processed, err := worker.RunOnce(context.Background())
	if err != nil || processed != 0 || repo.claims != 0 {
		t.Fatalf("disabled worker processed=%d claims=%d err=%v", processed, repo.claims, err)
	}
	if err := worker.Loop(context.Background()); err != nil {
		t.Fatalf("disabled Loop: %v", err)
	}
}

func TestTaskWorkerRetriesThenFailsUnsupportedKind(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	repo := &workerStubRepo{queue: []*model.Task{
		{ID: 10, Scope: "shadow:default", Kind: "future_kind", Attempts: 1},
		{ID: 11, Scope: "shadow:default", Kind: "future_kind", Attempts: 5},
	}}
	uc := NewUsecase(repo, workerBinding(), nil)
	uc.SetClock(func() time.Time { return now })
	worker := NewTaskWorker(uc, TaskWorkerOptions{WorkerID: "worker-1", MaxAttempts: 5, RetryBackoff: 30 * time.Second})
	processed, err := worker.RunOnce(context.Background())
	if err != nil || processed != 2 {
		t.Fatalf("processed=%d err=%v", processed, err)
	}
	if len(repo.released) != 1 || repo.released[0].ID != 10 || repo.released[0].ErrorClass != "unsupported_task_kind" ||
		!repo.released[0].NotBefore.Equal(now.Add(30*time.Second)) {
		t.Fatalf("released = %+v", repo.released)
	}
	if len(repo.finished) != 1 || repo.finished[0].ID != 11 || repo.finished[0].State != model.TaskStateFailed ||
		repo.finished[0].ErrorClass != "unsupported_task_kind" {
		t.Fatalf("finished = %+v", repo.finished)
	}
}

func TestTaskWorkerIgnoresLeaseConflictOnCompletion(t *testing.T) {
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	repo := &conflictFinishRepo{workerStubRepo: workerStubRepo{queue: []*model.Task{{ID: 3, Scope: "shadow:default", Kind: model.TaskKindShadowObserve}}}}
	uc := NewUsecase(repo, workerBinding(), nil)
	uc.SetClock(func() time.Time { return now })
	worker := NewTaskWorker(uc, TaskWorkerOptions{})
	processed, err := worker.RunOnce(context.Background())
	if err != nil || processed != 1 {
		t.Fatalf("lease loss on finish should be non-fatal: processed=%d err=%v", processed, err)
	}
}

type conflictFinishRepo struct {
	workerStubRepo
}

func (r *conflictFinishRepo) FinishTask(context.Context, uint64, uint64, string, string, string) error {
	return errs.ErrConflict
}

func TestTaskWorkerReturnsClaimError(t *testing.T) {
	repo := &claimErrorRepo{}
	uc := NewUsecase(repo, workerBinding(), nil)
	worker := NewTaskWorker(uc, TaskWorkerOptions{})
	if _, err := worker.RunOnce(context.Background()); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
}

type claimErrorRepo struct{ Repo }

func (r *claimErrorRepo) ClaimTask(context.Context, string, []string, string, time.Time, time.Duration) (*model.Task, error) {
	return nil, errs.ErrConflict
}
