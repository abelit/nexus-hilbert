package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestMigrateShadowTablesIdempotent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, Migrate(db))
	require.NoError(t, Migrate(db))
	for _, table := range []any{
		&model.SignalHead{}, &model.Episode{}, &model.ControlSignal{}, &model.ProcessingState{}, &model.Task{},
	} {
		require.True(t, db.Migrator().HasTable(table), "missing table %T", table)
	}
	// Unique keys on the signal head must enforce scope+signal idempotency.
	head := &model.SignalHead{Scope: "shadow:default", SignalKey: "abc", RowVersion: 1}
	require.NoError(t, db.Create(head).Error)
	dup := &model.SignalHead{Scope: "shadow:default", SignalKey: "abc", RowVersion: 1}
	require.Error(t, db.Create(dup).Error)
	// Same signal key in a different scope is independent.
	other := &model.SignalHead{Scope: "active:default", SignalKey: "abc", RowVersion: 1}
	require.NoError(t, db.Create(other).Error)
}

func TestMigrateLegacySQLiteFileIsIdempotentAndPreservesData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	open := func() *gorm.DB {
		db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, err)
		return db
	}
	closeDB := func(db *gorm.DB) {
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	}
	// Simulate a database created before the five M1 shadow tables existed.
	legacy := open()
	require.NoError(t, legacy.AutoMigrate(&model.Rule{}, &model.Incident{}, &model.Event{}, &model.Channel{}, &model.Silence{}, &model.Delivery{}, &model.InvestigationReport{}))
	now := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	rule := &model.Rule{RuleKey: "legacy_sqlite_rule", Kind: model.RuleKindMetricRaw, Name: "Legacy", SourceType: model.RuleSourceBuiltin, ScopeType: model.RuleScopeGlobal, JoinMode: "all", Severity: "warning", Enabled: true, ConditionsJSON: "[]"}
	require.NoError(t, legacy.Create(rule).Error)
	inc := &model.Incident{Title: "legacy incident", Scope: "global", ScopeType: model.RuleScopeGlobal, Rule: rule.RuleKey, RuleName: rule.Name, Severity: "warning", Status: model.IncidentStatusOpen, Summary: "keep me", DedupeKey: "legacy-sqlite-dedupe", LabelsJSON: "{}", AnnotationsJSON: "{}", EventCount: 1, FirstFiredAt: now, LastFiredAt: now, SourceType: model.RuleSourceBuiltin}
	require.NoError(t, legacy.Create(inc).Error)
	closeDB(legacy)

	// Upgrade, reopen and repeat migration: old rows stay and shadow tables exist.
	db := open()
	require.NoError(t, Migrate(db))
	require.NoError(t, Migrate(db))
	var gotRule model.Rule
	var gotIncident model.Incident
	require.NoError(t, db.Where("rule_key = ?", rule.RuleKey).First(&gotRule).Error)
	require.NoError(t, db.Where("dedupe_key = ?", inc.DedupeKey).First(&gotIncident).Error)
	require.Equal(t, "keep me", gotIncident.Summary)
	for _, table := range []any{
		&model.SignalHead{}, &model.Episode{}, &model.ControlSignal{}, &model.ProcessingState{}, &model.Task{},
	} {
		require.True(t, db.Migrator().HasTable(table), "missing table %T", table)
	}
	closeDB(db)

	reopened := open()
	defer closeDB(reopened)
	require.NoError(t, Migrate(reopened))
	require.NoError(t, reopened.Create(&model.SignalHead{Scope: "shadow:default", SignalKey: "k", RowVersion: 1}).Error)
	require.Error(t, reopened.Create(&model.SignalHead{Scope: "shadow:default", SignalKey: "k", RowVersion: 1}).Error)
	require.NoError(t, reopened.Create(&model.Episode{Scope: "shadow:default", EpisodeKey: "e", SignalKey: "k", State: model.EpisodeStateFiring, RowVersion: 1}).Error)
	require.Error(t, reopened.Create(&model.Episode{Scope: "shadow:default", EpisodeKey: "e", SignalKey: "k", State: model.EpisodeStateFiring, RowVersion: 1}).Error)
	require.NoError(t, reopened.Create(&model.ControlSignal{Scope: "shadow:default", OriginID: "o", SignalKey: "c", ControlType: model.ControlTypeWatchdog, State: model.ControlStateFiring, RowVersion: 1}).Error)
	require.Error(t, reopened.Create(&model.ControlSignal{Scope: "shadow:default", OriginID: "o", SignalKey: "c", ControlType: model.ControlTypeWatchdog, State: model.ControlStateFiring, RowVersion: 1}).Error)
	require.NoError(t, reopened.Create(&model.ProcessingState{Scope: "shadow:default", Kind: "ingest_gap", PartitionKey: "p", PayloadJSON: "{}", RowVersion: 1}).Error)
	require.Error(t, reopened.Create(&model.ProcessingState{Scope: "shadow:default", Kind: "ingest_gap", PartitionKey: "p", PayloadJSON: "{}", RowVersion: 1}).Error)
	require.NoError(t, reopened.Create(&model.Task{Scope: "shadow:default", Kind: model.TaskKindShadowObserve, OperationKey: "op", PayloadJSON: "{}", State: model.TaskStatePending}).Error)
	require.Error(t, reopened.Create(&model.Task{Scope: "shadow:default", Kind: model.TaskKindShadowObserve, OperationKey: "op", PayloadJSON: "{}", State: model.TaskStatePending}).Error)
}
