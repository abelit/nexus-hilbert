package store

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestInvestigationBudgetSharedLimitReleaseAndExpiry(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	gateA := NewInvestigationBudget(repo.db)
	gateB := NewInvestigationBudget(repo.db)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	lease := now.Add(5 * time.Minute)

	ok, err := gateA.Acquire(ctx, "native:1", "native_investigation", "owner-a", 2, now, lease)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = gateB.Acquire(ctx, "case_ai:2", "case_ai", "owner-b", 2, now, lease)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = gateB.Acquire(ctx, "native:3", "native_investigation", "owner-c", 2, now, lease)
	require.NoError(t, err)
	require.False(t, ok, "shared budget must be exhausted by both native and case work")

	// Re-acquiring an existing key must not double count.
	ok, err = gateA.Acquire(ctx, "native:1", "native_investigation", "other-owner", 2, now, lease)
	require.NoError(t, err)
	require.False(t, ok)

	require.NoError(t, gateA.Release(ctx, "native:1", "owner-a"))
	ok, err = gateB.Acquire(ctx, "case_ai:3", "case_ai", "owner-d", 2, now, lease)
	require.NoError(t, err)
	require.True(t, ok, "released capacity must be reusable across replicas and kinds")

	// Expired leases are reclaimed without manual release.
	ok, err = gateA.Acquire(ctx, "native:4", "native_investigation", "owner-e", 2, now.Add(10*time.Minute), now.Add(15*time.Minute))
	require.NoError(t, err)
	require.True(t, ok)
}
