package store

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestCaseAutoInvestigationScheduler(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	if sqlDB, err := repo.db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	now := time.Now().UTC().Truncate(time.Second)
	cr := NewCaseRepo(repo.db)
	inc := &model.Incident{
		Title: "disk", Rule: "DeviceDiskHigh", RuleName: "DeviceDiskHigh", Severity: "critical",
		Status: model.StatusOpen, DedupeKey: "native:auto:disk", LabelsJSON: `{"environment":"prod"}`,
		AnnotationsJSON: "{}", FirstFiredAt: now.Add(-time.Minute), LastFiredAt: now,
		SourceType: model.IncidentSourceNative,
	}
	require.NoError(t, repo.CreateIncident(ctx, inc))
	c := &model.Case{
		Scope: "active:default", PartitionKey: "active:default|prod|cluster-a", Anchor: "device:66", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP2, PeakPriority: model.CasePriorityP2,
		MaxActiveSeverity: "critical", PeakSeverity: "critical", DecisionJSON: "{}", MemberCount: 1, AnalysisVersion: 1,
		StartedAt: now.Add(-time.Minute), FirstMemberAt: now.Add(-time.Minute), LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, cr.CreateCase(ctx, c))
	ep := &model.Episode{
		Scope: "active:default", EpisodeKey: "auto-ep", SignalKey: "auto-sig", RuleName: "DeviceDiskHigh",
		Severity: "critical", State: model.EpisodeStateFiring, FiringSeen: true,
		StartSec: now.Add(-time.Minute).Unix(), ObservedCount: 1, CaseID: &c.ID, InstanceID: &inc.ID,
	}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))

	uc := cases.NewUsecase(cr)
	clock := now
	uc.SetClock(func() time.Time { return clock })
	uc.SetAIWorker(resultAIWorker{result: "```json\n{\"root_cause\":\"\",\"evidence\":[],\"suggested_actions\":[]}\n```"}, 1, time.Second)

	// Default disabled: no automatic report.
	n, err := uc.AutoInvestigateOnce(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)

	uc.SetAutoInvestigationEnabled(true)
	uc.SetAutoInvestigationStrategyResolver(func(c *model.Case) string { return c.InvestigationStrategy })
	require.NoError(t, repo.db.Model(&model.Case{}).Where("id = ?", c.ID).Update("investigation_strategy", "observe").Error)
	// P2 waits 30 seconds after first membership.
	clock = now.Add(-time.Minute).Add(20 * time.Second)
	n, err = uc.AutoInvestigateOnce(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)
	clock = now.Add(5 * time.Second)
	n, err = uc.AutoInvestigateOnce(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n, "observe-range case must not be auto investigated even when due")
	require.NoError(t, repo.db.Model(&model.Case{}).Where("id = ?", c.ID).Update("investigation_strategy", "case").Error)
	n, err = uc.AutoInvestigateOnce(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	rows, err := cr.ListCaseReports(ctx, c.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, model.CaseReportTriggerAutomatic, rows[0].Trigger)
	require.Equal(t, 0, rows[0].RunNo)
	require.Equal(t, model.CaseReportKindAI, rows[0].Kind)
	require.Contains(t, rows[0].FrozenPermissionsJSON, `"tenant_id":"default"`)

	require.Eventually(t, func() bool {
		rs, _ := cr.ListCaseReports(ctx, c.ID)
		return len(rs) == 1 && rs[0].Status == model.CaseReportStatusReady
	}, 2*time.Second, 20*time.Millisecond)

	// Same analysis version never queues a second automatic report.
	n, err = uc.AutoInvestigateOnce(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)

	// New analysis versions are allowed, but at most two auto reports per case per hour.
	require.NoError(t, repo.db.Model(&model.Case{}).Where("id = ?", c.ID).Update("analysis_version", 2).Error)
	n, err = uc.AutoInvestigateOnce(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Eventually(t, func() bool {
		rs, _ := cr.ListCaseReports(ctx, c.ID)
		return len(rs) == 2 && rs[0].AnalysisVersion == 2 && rs[0].Status == model.CaseReportStatusReady
	}, 2*time.Second, 20*time.Millisecond)
	require.NoError(t, repo.db.Model(&model.Case{}).Where("id = ?", c.ID).Update("analysis_version", 3).Error)
	clock = clock.Add(time.Minute)
	n, err = uc.AutoInvestigateOnce(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n, "hourly automatic investigation limit must cap per-case runs")

	// Resolved cases are not automatically investigated.
	c2 := &model.Case{
		Scope: "active:default", PartitionKey: "active:default|prod|cluster-a", Anchor: "device:67", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP0, PeakPriority: model.CasePriorityP0,
		DecisionJSON: "{}", MemberCount: 1, AnalysisVersion: 1,
		StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, cr.CreateCase(ctx, c2))
	ep2 := &model.Episode{
		Scope: "active:default", EpisodeKey: "auto-ep2", SignalKey: "auto-sig2", RuleName: "DeviceDiskHigh",
		Severity: "critical", State: model.EpisodeStateResolved, FiringSeen: true, ResolvedSeen: true,
		StartSec: now.Unix(), ObservedCount: 1, CaseID: &c2.ID,
	}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep2))
	clock = now.Add(10 * time.Minute)
	n, err = uc.AutoInvestigateOnce(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)
}

func TestRecoverAIReportsCancelsSelfHealedAutomaticReport(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	if sqlDB, err := repo.db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	now := time.Now().UTC().Truncate(time.Second)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:68", FaultFamily: "disk",
		Status: model.CaseStatusObserving, Priority: model.CasePriorityP2, PeakPriority: model.CasePriorityP2,
		DecisionJSON: "{}", MemberCount: 1, AnalysisVersion: 1,
		StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, cr.CreateCase(ctx, c))
	rep := &model.CaseReport{
		Scope: c.Scope, CaseID: c.ID, AnalysisVersion: 1, RunNo: 0,
		Kind: model.CaseReportKindAI, Trigger: model.CaseReportTriggerAutomatic,
		Status: model.CaseReportStatusPending,
	}
	require.NoError(t, cr.CreateCaseReport(ctx, rep))
	uc := cases.NewUsecase(cr)
	uc.SetClock(func() time.Time { return now })
	uc.SetAIWorker(resultAIWorker{result: "{}"}, 1, time.Second)
	n, err := uc.RecoverAIReportsOnce(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 0, n)
	rows, err := cr.ListCaseReports(ctx, c.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, model.CaseReportStatusSkipped, rows[0].Status)
	require.Equal(t, "case_not_active", rows[0].StatusReason)
}

func TestCaseBuilderStoresInvestigationStrategyAtCreation(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	dev := uint64(77)
	inc := &model.Incident{
		DeviceID: &dev, Title: "disk", Rule: "DeviceDiskHigh", RuleName: "DeviceDiskHigh",
		Severity: "critical", Status: model.StatusOpen, DedupeKey: "native:dev77:disk",
		LabelsJSON: `{"environment":"prod"}`, AnnotationsJSON: "{}", FirstFiredAt: now, LastFiredAt: now,
		SourceType: model.IncidentSourceNative,
	}
	require.NoError(t, repo.CreateIncident(ctx, inc))
	ep := &model.Episode{
		Scope: "active:default", EpisodeKey: "strat-ep", SignalKey: "strat-sig", RuleName: "DeviceDiskHigh",
		Severity: "critical", State: model.EpisodeStateFiring, FiringSeen: true,
		StartSec: now.Unix(), ObservedCount: 1, InstanceID: &inc.ID,
	}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	builder := cases.NewBuilder(NewCaseRepo(repo.db), cases.BuilderOptions{
		BatchSize: 10,
		StrategyResolver: func(family string) string {
			if family == "disk" {
				return "case"
			}
			return "legacy"
		},
	})
	n, err := builder.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	var c model.Case
	require.NoError(t, repo.db.First(&c).Error)
	require.Equal(t, "case", c.InvestigationStrategy)
}

func TestCaseAIRespectsSharedInvestigationBudget(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	if sqlDB, err := repo.db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	now := time.Now().UTC().Truncate(time.Second)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:70", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP2, PeakPriority: model.CasePriorityP2,
		DecisionJSON: "{}", MemberCount: 1, AnalysisVersion: 1, InvestigationStrategy: "case",
		StartedAt: now.Add(-time.Minute), FirstMemberAt: now.Add(-time.Minute), LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, cr.CreateCase(ctx, c))
	ep := &model.Episode{
		Scope: "active:default", EpisodeKey: "budget-shared-ep", SignalKey: "budget-shared-sig", RuleName: "DeviceDiskHigh",
		Severity: "critical", State: model.EpisodeStateFiring, FiringSeen: true,
		StartSec: now.Add(-time.Minute).Unix(), ObservedCount: 1, CaseID: &c.ID,
	}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	gate := NewInvestigationBudget(repo.db)
	ok, err := gate.Acquire(ctx, "native:occupied", "native_investigation", "native-owner", 1, now, now.Add(5*time.Minute))
	require.NoError(t, err)
	require.True(t, ok)

	uc := cases.NewUsecase(cr)
	uc.SetClock(func() time.Time { return now })
	uc.SetAIWorker(resultAIWorker{result: "{}"}, 1, time.Second)
	uc.SetInvestigationBudget(gate, 1)
	_, err = uc.GenerateAIReport(ctx, c.ID, 9)
	require.NoError(t, err)
	rows, err := cr.ListCaseReports(ctx, c.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, model.CaseReportStatusSkipped, rows[0].Status)
	require.Equal(t, "shared_concurrency_limit", rows[0].StatusReason)

	require.NoError(t, gate.Release(ctx, "native:occupied", "native-owner"))
	_, err = uc.GenerateAIReport(ctx, c.ID, 9)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		rs, _ := cr.ListCaseReports(ctx, c.ID)
		for _, r := range rs {
			if r.RunNo == 2 && r.Status == model.CaseReportStatusReady {
				return true
			}
		}
		return false
	}, 2*time.Second, 20*time.Millisecond)
}
