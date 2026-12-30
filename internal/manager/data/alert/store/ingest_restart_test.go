package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestIngestSQLiteRestartRecoversExpiredLease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "alert.db")
	open := func() *gorm.DB {
		db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		require.NoError(t, Migrate(db))
		return db
	}
	closeDB := func(db *gorm.DB) {
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	}
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	db1 := open()
	ing1 := NewIngestRepo(db1)
	uc := ingest.NewUsecase(ing1, shadowBinding(), nil)
	uc.SetClock(func() time.Time { return now })
	alert := json.RawMessage(`{"status":"firing","labels":{"alertname":"RestartLease","severity":"warning"},"startsAt":"2026-12-30T07:00:00Z"}`)
	_, err := uc.ApplyBatch(ctx, shadowBinding(), ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{alert}})
	require.NoError(t, err)
	claimed, err := ing1.ClaimTask(ctx, "shadow:default", []string{model.TaskKindShadowObserve}, "worker-before-restart", now, 30*time.Second)
	require.NoError(t, err)
	closeDB(db1)

	// Simulate process restart with a fresh handle: the unexpired lease must
	// not be reclaimed; after expiry it is taken over with generation+1.
	db2 := open()
	defer closeDB(db2)
	ing2 := NewIngestRepo(db2)
	_, err = ing2.ClaimTask(ctx, "shadow:default", []string{model.TaskKindShadowObserve}, "worker-after-restart", now.Add(10*time.Second), 30*time.Second)
	require.ErrorIs(t, err, errs.ErrNotFound)
	reclaimed, err := ing2.ClaimTask(ctx, "shadow:default", []string{model.TaskKindShadowObserve}, "worker-after-restart", now.Add(31*time.Second), 30*time.Second)
	require.NoError(t, err)
	require.Equal(t, claimed.ID, reclaimed.ID)
	require.EqualValues(t, claimed.LeaseGeneration+1, reclaimed.LeaseGeneration)
	require.ErrorIs(t, ing2.FinishTask(ctx, claimed.ID, claimed.LeaseGeneration, "worker-before-restart", model.TaskStateDone, ""), errs.ErrConflict)
	require.NoError(t, ing2.FinishTask(ctx, reclaimed.ID, reclaimed.LeaseGeneration, "worker-after-restart", model.TaskStateDone, ""))
	var tasks []model.Task
	require.NoError(t, db2.Find(&tasks).Error)
	require.Len(t, tasks, 1)
	require.Equal(t, model.TaskStateDone, tasks[0].State)
}
