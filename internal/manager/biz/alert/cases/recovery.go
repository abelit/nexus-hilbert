package cases

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// RecoveryWorker periodically reclaims pending/expired case AI report leases.
type RecoveryWorker struct {
	uc    *Usecase
	tick  time.Duration
	limit int
	log   *slog.Logger
}

func NewRecoveryWorker(uc *Usecase, tick time.Duration, limit int, log *slog.Logger) *RecoveryWorker {
	if tick <= 0 {
		tick = 30 * time.Second
	}
	if limit <= 0 {
		limit = 20
	}
	if log == nil {
		log = slog.Default()
	}
	return &RecoveryWorker{uc: uc, tick: tick, limit: limit, log: log}
}

func (w *RecoveryWorker) Loop(ctx context.Context) error {
	if w == nil || w.uc == nil {
		return nil
	}
	ticker := time.NewTicker(w.tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := w.uc.RecoverAIReportsOnce(ctx, w.limit); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				w.log.Warn("case AI report recovery failed", slog.Any("err", err))
			}
		}
	}
}
