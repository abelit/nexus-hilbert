// Package budget defines the shared investigation concurrency contract used by
// native incident investigations and case-level AI reports.
package budget

import (
	"context"
	"time"
)

const (
	KindNative = "native_investigation"
	KindCaseAI = "case_ai"
)

// Gate enforces one deployment-wide concurrent investigation limit across all
// replicas and both investigation types. Acquire is atomic and lease-based;
// expired leases are reclaimed by later Acquire calls.
type Gate interface {
	Acquire(ctx context.Context, key, kind, owner string, limit int, now, leaseUntil time.Time) (bool, error)
	Release(ctx context.Context, key, owner string) error
}
