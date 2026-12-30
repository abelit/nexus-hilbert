package store

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestCaseIdempotencyStoreBeginCompleteReplayAndExpiry(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	cr := NewCaseRepo(repo.db)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	expires := now.Add(30 * 24 * time.Hour)

	rec, created, err := cr.BeginCaseIdempotency(ctx, "user:7", "POST /v1/alert-cases/1/claim", "key-1", "hash-a", now, expires)
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, model.CaseIdempotencyInProgress, rec.Status)

	existing, created, err := cr.BeginCaseIdempotency(ctx, "user:7", "POST /v1/alert-cases/1/claim", "key-1", "hash-b", now.Add(time.Second), expires)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, rec.ID, existing.ID)
	require.Equal(t, "hash-a", existing.RequestHash, "original request hash must be retained for conflict detection")

	require.NoError(t, cr.CompleteCaseIdempotency(ctx, rec.ID, 200, []byte(`{"id":1}`), now.Add(time.Second)))
	replay, created, err := cr.BeginCaseIdempotency(ctx, "user:7", "POST /v1/alert-cases/1/claim", "key-1", "hash-a", now.Add(2*time.Second), expires)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, model.CaseIdempotencyCompleted, replay.Status)
	require.Equal(t, 200, replay.ResponseStatus)
	require.Equal(t, `{"id":1}`, replay.ResponseBody)

	require.NoError(t, cr.DeleteCaseIdempotency(ctx, rec.ID))
	fresh, created, err := cr.BeginCaseIdempotency(ctx, "user:7", "POST /v1/alert-cases/1/claim", "key-1", "hash-a", now.Add(3*time.Second), expires)
	require.NoError(t, err)
	require.True(t, created)
	require.NotEqual(t, rec.ID, fresh.ID)

	// An expired record is replaced by a fresh reservation.
	expiredAt := now.Add(-time.Second)
	err = repo.db.Model(&model.CaseIdempotencyKey{}).Where("id = ?", fresh.ID).
		Update("expires_at", expiredAt).Error
	require.NoError(t, err)
	renewed, created, err := cr.BeginCaseIdempotency(ctx, "user:7", "POST /v1/alert-cases/1/claim", "key-1", "hash-a", now, expires)
	require.NoError(t, err)
	require.True(t, created)
	require.NotEqual(t, fresh.ID, renewed.ID)
}
