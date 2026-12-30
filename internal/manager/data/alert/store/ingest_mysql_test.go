package store

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	driver "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/envcompat"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// newMySQLIngestTestPair creates a throwaway database and two independent
// gorm handles to exercise the MySQL locking paths across connections (two
// manager replicas). It is skipped unless NEXUS_HILBERT_TEST_MYSQL_DSN points
// at a disposable MySQL 8 server; never use a production database here.
func newMySQLIngestTestPair(t *testing.T) (*Repo, *Repo) {
	t.Helper()
	dsn := envcompat.Get("TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set NEXUS_HILBERT_TEST_MYSQL_DSN to run MySQL ingest tests")
	}
	cfg, err := driver.ParseDSN(dsn)
	require.NoError(t, err)
	cfg.DBName = ""
	cfg.ParseTime = true
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	cfg.Params["sql_mode"] = "'ONLY_FULL_GROUP_BY,STRICT_TRANS_TABLES,NO_ZERO_IN_DATE,NO_ZERO_DATE,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION'"
	quiet := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	admin, err := gorm.Open(gormmysql.Open(cfg.FormatDSN()), quiet)
	require.NoError(t, err)
	adminSQL, err := admin.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = adminSQL.Close() })
	cfg.DBName = "ongrid_ingest_test_" + uuid.New().String()
	require.NoError(t, admin.Exec("CREATE DATABASE `"+cfg.DBName+"` CHARACTER SET utf8mb4").Error)
	t.Cleanup(func() {
		require.NoError(t, admin.Exec("DROP DATABASE `"+cfg.DBName+"`").Error)
	})
	open := func() *Repo {
		db, err := gorm.Open(gormmysql.Open(cfg.FormatDSN()), quiet)
		require.NoError(t, err)
		sqlDB, err := db.DB()
		require.NoError(t, err)
		sqlDB.SetMaxOpenConns(5)
		sqlDB.SetMaxIdleConns(2)
		t.Cleanup(func() { _ = sqlDB.Close() })
		return NewRepo(db)
	}
	r1 := open()
	r2 := open()
	require.NoError(t, Migrate(r1.db))
	return r1, r2
}

func TestIngestMySQLConcurrentReplicasSameSignal(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	r1, r2 := newMySQLIngestTestPair(t)
	b := shadowBinding()
	b.OriginID = "origin-mysql-race"
	uc1 := ingest.NewUsecase(NewIngestRepo(r1.db), b, nil)
	uc2 := ingest.NewUsecase(NewIngestRepo(r2.db), b, nil)
	uc1.SetClock(func() time.Time { return now })
	uc2.SetClock(func() time.Time { return now })
	labels := map[string]string{"alertname": "MySQLReplicaRace", "severity": "critical", "instance": "db-1"}
	alert := alertJSON(t, labels, "firing", "2026-12-30T07:00:00Z", "", nil)
	env := ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{alert}}
	uc3 := ingest.NewUsecase(NewIngestRepo(r1.db), b, nil)
	uc4 := ingest.NewUsecase(NewIngestRepo(r2.db), b, nil)
	uc3.SetClock(func() time.Time { return now })
	uc4.SetClock(func() time.Time { return now })
	usecases := []*ingest.Usecase{uc1, uc2, uc3, uc4}
	start := make(chan struct{})
	results := make([]*ingest.Result, len(usecases))
	errsCh := make([]error, len(usecases))
	var wg sync.WaitGroup
	for i, uc := range usecases {
		wg.Add(1)
		go func(i int, uc *ingest.Usecase) {
			defer wg.Done()
			<-start
			results[i], errsCh[i] = uc.ApplyBatch(ctx, b, env)
		}(i, uc)
	}
	close(start)
	wg.Wait()
	var created, duplicate, control, quarantined int
	for i := range usecases {
		require.NoError(t, errsCh[i])
		require.NotNil(t, results[i])
		created += results[i].Created
		duplicate += results[i].Duplicate
		control += results[i].Control
		quarantined += results[i].Quarantined
	}
	require.Equal(t, 1, created, "exactly one replica creates the episode")
	require.Equal(t, len(usecases)-1, duplicate, "other replicas observe a duplicate")
	require.Zero(t, control)
	require.Zero(t, quarantined)

	var heads []model.SignalHead
	var episodes []model.Episode
	var tasks []model.Task
	require.NoError(t, r1.db.Find(&heads).Error)
	require.NoError(t, r1.db.Find(&episodes).Error)
	require.NoError(t, r1.db.Find(&tasks).Error)
	require.Len(t, heads, 1)
	require.Len(t, episodes, 1)
	require.Len(t, tasks, 1)
	require.Equal(t, model.EpisodeStateFiring, episodes[0].State)
}

func TestIngestMySQLControlSignal(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	r1, _ := newMySQLIngestTestPair(t)
	b := shadowBinding()
	b.OriginID = "origin-mysql-control"
	b.ExpectedControls = []string{"Watchdog"}
	uc := ingest.NewUsecase(NewIngestRepo(r1.db), b, nil)
	uc.SetClock(func() time.Time { return now })
	alert := alertJSON(t, map[string]string{"alertname": "Watchdog", "severity": "none"}, "firing", "2026-12-30T07:00:00Z", "", nil)
	res, err := uc.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{alert}})
	require.NoError(t, err)
	require.Equal(t, 1, res.Control)
	var rows []model.ControlSignal
	require.NoError(t, r1.db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, model.ControlTypeWatchdog, rows[0].ControlType)
	require.Equal(t, model.ControlStateFiring, rows[0].State)
}

func TestIngestMySQLConcurrentTaskClaimAndLeaseExpiry(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	r1, r2 := newMySQLIngestTestPair(t)
	b := shadowBinding()
	b.OriginID = "origin-mysql-lease"
	uc1 := ingest.NewUsecase(NewIngestRepo(r1.db), b, nil)
	uc1.SetClock(func() time.Time { return now })
	alert := alertJSON(t, map[string]string{"alertname": "MySQLTaskLease", "severity": "warning", "instance": "db-2"}, "firing", "2026-12-30T07:00:00Z", "", nil)
	_, err := uc1.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{alert}})
	require.NoError(t, err)

	// Two replicas race to claim the single observed task.
	start := make(chan struct{})
	type claimOutcome struct {
		n   int
		err error
	}
	outcomes := make([]claimOutcome, 2)
	var wg sync.WaitGroup
	for i, repo := range []*Repo{r1, r2} {
		wg.Add(1)
		go func(i int, repo *Repo) {
			defer wg.Done()
			uc := ingest.NewUsecase(NewIngestRepo(repo.db), b, nil)
			uc.SetClock(func() time.Time { return now })
			worker := ingest.NewTaskWorker(uc, ingest.TaskWorkerOptions{WorkerID: "mysql-worker-" + uuid.NewString(), Lease: 30 * time.Second})
			<-start
			outcomes[i].n, outcomes[i].err = worker.RunOnce(ctx)
		}(i, repo)
	}
	close(start)
	wg.Wait()
	total := 0
	for _, out := range outcomes {
		require.NoError(t, out.err)
		total += out.n
	}
	require.Equal(t, 1, total, "a task must be leased and completed by one worker only")
	var task model.Task
	require.NoError(t, r1.db.First(&task).Error)
	require.Equal(t, model.TaskStateDone, task.State)
	require.Equal(t, 1, task.Attempts)
	require.EqualValues(t, 1, task.LeaseGeneration)

	// A task crashed mid-lease is reclaimed after expiry; the stale owner is fenced.
	alert2 := alertJSON(t, map[string]string{"alertname": "MySQLTaskLease", "severity": "warning", "instance": "db-2"}, "firing", "2026-12-30T07:10:00Z", "", nil)
	_, err = uc1.ApplyBatch(ctx, b, ingest.Envelope{Version: "4", Status: "firing", Alerts: []json.RawMessage{alert2}})
	require.NoError(t, err)
	ingRepo1 := NewIngestRepo(r1.db)
	ingRepo2 := NewIngestRepo(r2.db)
	claimedA, err := ingRepo1.ClaimTask(ctx, "shadow:default", []string{model.TaskKindShadowObserve}, "worker-a", now, 30*time.Second)
	require.NoError(t, err)
	_, err = ingRepo2.ClaimTask(ctx, "shadow:default", []string{model.TaskKindShadowObserve}, "worker-b", now.Add(10*time.Second), 30*time.Second)
	require.ErrorIs(t, err, errs.ErrNotFound)
	claimedB, err := ingRepo2.ClaimTask(ctx, "shadow:default", []string{model.TaskKindShadowObserve}, "worker-b", now.Add(31*time.Second), 30*time.Second)
	require.NoError(t, err)
	require.Equal(t, claimedA.ID, claimedB.ID)
	require.EqualValues(t, 2, claimedB.LeaseGeneration)
	require.ErrorIs(t, ingRepo1.FinishTask(ctx, claimedA.ID, claimedA.LeaseGeneration, "worker-a", model.TaskStateDone, ""), errs.ErrConflict)
	require.NoError(t, ingRepo2.FinishTask(ctx, claimedB.ID, claimedB.LeaseGeneration, "worker-b", model.TaskStateDone, ""))
}

func TestMySQLShadowMigrationIdempotentAndUnique(t *testing.T) {
	r1, _ := newMySQLIngestTestPair(t)
	require.NoError(t, Migrate(r1.db))
	for _, table := range []any{
		&model.SignalHead{}, &model.Episode{}, &model.ControlSignal{}, &model.ProcessingState{}, &model.Task{},
	} {
		require.True(t, r1.db.Migrator().HasTable(table), "missing table %T", table)
	}
	head := &model.SignalHead{Scope: "shadow:default", SignalKey: "mysql-abc", RowVersion: 1}
	require.NoError(t, r1.db.Create(head).Error)
	require.Error(t, r1.db.Create(&model.SignalHead{Scope: "shadow:default", SignalKey: "mysql-abc", RowVersion: 1}).Error)
}
