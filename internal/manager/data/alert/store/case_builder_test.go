package store

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestCaseBuilderCreatesAndJoinsCaseByAnchorAndFamily(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	dev1 := uint64(7)
	dev2 := uint64(8)
	inc1 := &model.Incident{
		DeviceID: &dev1, Title: "disk1", Rule: "DeviceDiskHigh", RuleName: "DeviceDiskHigh",
		Severity: "critical", Status: model.StatusOpen, DedupeKey: "native:dev7:disk",
		LabelsJSON: `{"environment":"prod"}`, AnnotationsJSON: "{}", FirstFiredAt: now, LastFiredAt: now,
		SourceType: model.IncidentSourceNative,
	}
	inc2 := &model.Incident{
		DeviceID: &dev1, Title: "disk2", Rule: "KubeDiskPressure", RuleName: "KubeDiskPressure",
		Severity: "warning", Status: model.StatusOpen, DedupeKey: "native:dev7:disk2",
		LabelsJSON: `{"environment":"prod"}`, AnnotationsJSON: "{}", FirstFiredAt: now, LastFiredAt: now,
		SourceType: model.IncidentSourceNative,
	}
	inc3 := &model.Incident{
		DeviceID: &dev2, Title: "disk3", Rule: "DeviceDiskHigh", RuleName: "DeviceDiskHigh",
		Severity: "warning", Status: model.StatusOpen, DedupeKey: "native:dev8:disk",
		LabelsJSON: `{"environment":"prod"}`, AnnotationsJSON: "{}", FirstFiredAt: now, LastFiredAt: now,
		SourceType: model.IncidentSourceNative,
	}
	for _, inc := range []*model.Incident{inc1, inc2, inc3} {
		require.NoError(t, repo.CreateIncident(ctx, inc))
	}
	ir := NewIngestRepo(repo.db)
	episodes := []*model.Episode{
		{Scope: "active:default", EpisodeKey: "e1", SignalKey: "s1", RuleName: "DeviceDiskHigh", Severity: "critical", State: model.EpisodeStateFiring, FiringSeen: true, StartSec: now.Add(-time.Minute).Unix(), ObservedCount: 1, InstanceID: &inc1.ID},
		{Scope: "active:default", EpisodeKey: "e2", SignalKey: "s2", RuleName: "KubeDiskPressure", Severity: "warning", State: model.EpisodeStateFiring, FiringSeen: true, StartSec: now.Unix(), ObservedCount: 1, InstanceID: &inc2.ID},
		{Scope: "active:default", EpisodeKey: "e3", SignalKey: "s3", RuleName: "DeviceDiskHigh", Severity: "warning", State: model.EpisodeStateFiring, FiringSeen: true, StartSec: now.Unix(), ObservedCount: 1, InstanceID: &inc3.ID},
	}
	for _, ep := range episodes {
		require.NoError(t, ir.CreateEpisode(ctx, ep))
	}
	builder := cases.NewBuilder(NewCaseRepo(repo.db), cases.BuilderOptions{BatchSize: 10})
	n, err := builder.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 3, n)

	var cs []model.Case
	require.NoError(t, repo.db.Order("id").Find(&cs).Error)
	require.Len(t, cs, 2)
	require.Equal(t, model.CasePriorityP2, cs[0].Priority)
	require.Equal(t, 2, cs[0].MemberCount)
	require.Equal(t, model.CasePriorityP3, cs[1].Priority)
	require.Equal(t, 1, cs[1].MemberCount)

	var stored []model.Episode
	require.NoError(t, repo.db.Order("id").Find(&stored).Error)
	require.NotNil(t, stored[0].CaseID)
	require.Equal(t, stored[0].CaseID, stored[1].CaseID)
	require.NotNil(t, stored[2].CaseID)
	require.NotEqual(t, stored[0].CaseID, stored[2].CaseID)

	var events []model.CaseEvent
	require.NoError(t, repo.db.Order("case_id, seq").Find(&events).Error)
	require.NotEmpty(t, events)
	for _, ev := range events {
		require.NotZero(t, ev.Seq)
	}
}

func TestCaseBuilderCreatesIndependentCaseWhenCandidatesAmbiguous(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	dev := uint64(9)
	inc := &model.Incident{
		DeviceID: &dev, Title: "disk", Rule: "DeviceDiskHigh", RuleName: "DeviceDiskHigh",
		Severity: "warning", Status: model.StatusOpen, DedupeKey: "native:dev9:disk",
		LabelsJSON: `{"environment":"prod"}`, AnnotationsJSON: "{}", FirstFiredAt: now, LastFiredAt: now,
		SourceType: model.IncidentSourceNative,
	}
	require.NoError(t, repo.CreateIncident(ctx, inc))
	cr := NewCaseRepo(repo.db)
	existing1 := &model.Case{Scope: "active:default", PartitionKey: "active:default|prod|", Anchor: "device:9", FaultFamily: "disk", Status: model.CaseStatusOpen, FirstMemberAt: now.Add(-time.Minute), StartedAt: now.Add(-time.Minute), LastChangedAt: now.Add(-time.Minute), DecisionJSON: "{}", Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3, RowVersion: 1}
	existing2 := *existing1
	require.NoError(t, cr.CreateCase(ctx, existing1))
	require.NoError(t, cr.CreateCase(ctx, &existing2))

	ep := &model.Episode{Scope: "active:default", EpisodeKey: "amb", SignalKey: "ambi", RuleName: "DeviceDiskHigh", Severity: "warning", State: model.EpisodeStateFiring, FiringSeen: true, StartSec: now.Unix(), ObservedCount: 1, InstanceID: &inc.ID}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	builder := cases.NewBuilder(NewCaseRepo(repo.db), cases.BuilderOptions{BatchSize: 10})
	n, err := builder.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	var cs []model.Case
	require.NoError(t, repo.db.Order("id").Find(&cs).Error)
	require.Len(t, cs, 3)
	created := cs[2]
	require.True(t, created.PriorityPendingReview)
	require.Contains(t, created.DecisionJSON, "ambiguous_candidates")
	var fresh model.Episode
	require.NoError(t, repo.db.First(&fresh, ep.ID).Error)
	require.NotNil(t, fresh.CaseID)
	require.EqualValues(t, created.ID, *fresh.CaseID)
}

func TestCaseBuilderRecurrenceDuringObservationReopensSameCase(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	dev := uint64(11)
	inc := &model.Incident{DeviceID: &dev, Title: "disk", Rule: "DeviceDiskHigh", RuleName: "DeviceDiskHigh", Severity: "warning", Status: model.StatusOpen, DedupeKey: "native:dev11:disk", LabelsJSON: `{"environment":"prod"}`, AnnotationsJSON: "{}", FirstFiredAt: now, LastFiredAt: now, SourceType: model.IncidentSourceNative}
	require.NoError(t, repo.CreateIncident(ctx, inc))
	cr := NewCaseRepo(repo.db)
	owner := uint64(9)
	recovered := now.Add(-time.Minute)
	until := now.Add(4 * time.Minute)
	c := &model.Case{Scope: "active:default", PartitionKey: "active:default|prod|", Anchor: "device:11", FaultFamily: "disk", Status: model.CaseStatusObserving, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3, DecisionJSON: "{}", MemberCount: 1, OwnerUserID: &owner, StartedAt: now.Add(-2 * time.Minute), FirstMemberAt: now.Add(-2 * time.Minute), RecoveredAt: &recovered, ObservationUntil: &until, LastChangedAt: now.Add(-time.Minute), RowVersion: 1}
	require.NoError(t, cr.CreateCase(ctx, c))
	require.NoError(t, cr.CreateCaseReport(ctx, &model.CaseReport{
		Scope: c.Scope, CaseID: c.ID, AnalysisVersion: 1, RunNo: 0,
		Kind: model.CaseReportKindDeterministic, Status: model.CaseReportStatusReady,
	}))
	ep := &model.Episode{Scope: "active:default", EpisodeKey: "rec", SignalKey: "recs", RuleName: "DeviceDiskHigh", Severity: "warning", State: model.EpisodeStateFiring, FiringSeen: true, StartSec: now.Unix(), ObservedCount: 1, InstanceID: &inc.ID}
	require.NoError(t, NewIngestRepo(repo.db).CreateEpisode(ctx, ep))
	builder := cases.NewBuilder(NewCaseRepo(repo.db), cases.BuilderOptions{BatchSize: 10})
	n, err := builder.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	var got model.Case
	require.NoError(t, repo.db.First(&got, c.ID).Error)
	require.Equal(t, model.CaseStatusAcknowledged, got.Status)
	require.NotNil(t, got.OwnerUserID)
	require.EqualValues(t, 9, *got.OwnerUserID)
	require.Equal(t, 2, got.MemberCount)
	require.Nil(t, got.RecoveredAt)
	require.Nil(t, got.ObservationUntil)
	require.Equal(t, 2, got.AnalysisVersion)
	reports, err := cr.ListCaseReports(ctx, c.ID)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	require.NotNil(t, reports[0].SupersededAt)
	require.Equal(t, "recurrence", reports[0].SupersededReason)
	var fresh model.Episode
	require.NoError(t, repo.db.First(&fresh, ep.ID).Error)
	require.NotNil(t, fresh.CaseID)
	require.EqualValues(t, c.ID, *fresh.CaseID)
	var cs []model.Case
	require.NoError(t, repo.db.Find(&cs).Error)
	require.Len(t, cs, 1)
}
