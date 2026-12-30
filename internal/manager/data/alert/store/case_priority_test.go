package store

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func mkPriorityEvidence(now time.Time, mutate func(*cases.PriorityEvidenceInput)) cases.PriorityEvidenceInput {
	at := now.Add(-time.Minute)
	until := now.Add(10 * time.Minute)
	in := cases.PriorityEvidenceInput{
		PolicyVersion:       cases.PriorityPolicyV1,
		BusinessConsistency: cases.PriorityEvidenceConsistent,
		ProductionTarget:    true,
		EvidenceAt:          &at,
		EvidenceValidUntil:  &until,
		EvidenceRefs:        []string{"probe:target-1"},
		Reason:              "business probe result",
	}
	if mutate != nil {
		mutate(&in)
	}
	return in
}

func TestCasePriorityEscalationAndP0DowngradeProtection(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:1", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3,
		DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, cr.CreateCase(ctx, c))
	uc := cases.NewUsecase(cr)
	clock := now
	uc.SetClock(func() time.Time { return clock })

	p0 := mkPriorityEvidence(now, func(in *cases.PriorityEvidenceInput) {
		in.CoreTarget = true
		in.CoreBusinessAllPathsDown = true
		in.IndependentObservationCorroborated = true
	})
	got, assessment, err := uc.EvaluatePriority(ctx, c.ID, 7, p0)
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP0, got.Priority)
	require.Equal(t, model.CasePriorityP0, got.PeakPriority)
	require.Equal(t, "rule_1_core_all_paths_down", assessment.MatchedRule)
	require.Equal(t, model.CasePriorityP0, assessment.SuggestedPriority)
	require.Equal(t, model.CasePriorityP0, assessment.AppliedPriority)
	rows, err := cr.ListCasePriorityAssessments(ctx, c.ID, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)

	lowRisk := func(at time.Time) cases.PriorityEvidenceInput {
		return mkPriorityEvidence(at, func(in *cases.PriorityEvidenceInput) {
			in.LowRiskVerified = true
			in.NoCurrentBusinessImpact = true
			in.SufficientHandlingWindow = true
		})
	}

	// First low-risk observation only starts the 5-minute stability window.
	clock = now.Add(time.Minute)
	got, assessment, err = uc.EvaluatePriority(ctx, c.ID, 7, lowRisk(clock))
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP0, got.Priority)
	require.Equal(t, model.CasePriorityP4, assessment.SuggestedPriority)
	require.Equal(t, model.CasePriorityP4, got.PriorityDowngradeCandidate)
	require.NotNil(t, got.PriorityDowngradeSince)

	// Less than five minutes is not enough.
	clock = now.Add(5 * time.Minute)
	got, _, err = uc.EvaluatePriority(ctx, c.ID, 7, lowRisk(clock))
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP0, got.Priority)

	// Five minutes elapsed, but P0 requires explicit confirmation.
	clock = now.Add(6 * time.Minute)
	got, assessment, err = uc.EvaluatePriority(ctx, c.ID, 7, lowRisk(clock))
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP0, got.Priority)
	require.True(t, got.PriorityPendingReview)
	require.Equal(t, model.CasePriorityP4, assessment.SuggestedPriority)

	confirmed := lowRisk(clock)
	confirmed.ConfirmDowngrade = true
	got, assessment, err = uc.EvaluatePriority(ctx, c.ID, 7, confirmed)
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP4, got.Priority)
	require.Equal(t, model.CasePriorityP0, got.PeakPriority)
	require.Equal(t, model.CasePriorityP4, assessment.AppliedPriority)
	require.NotNil(t, assessment.ConfirmedBy)
	require.EqualValues(t, 7, *assessment.ConfirmedBy)
	require.Empty(t, got.PriorityDowngradeCandidate)
	require.Nil(t, got.PriorityDowngradeSince)
}

func TestCasePriorityStaleEvidenceBlocksDowngrade(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:2", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP2, PeakPriority: model.CasePriorityP2,
		DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, cr.CreateCase(ctx, c))
	uc := cases.NewUsecase(cr)
	clock := now
	uc.SetClock(func() time.Time { return clock })

	lowRisk := func(at time.Time) cases.PriorityEvidenceInput {
		return mkPriorityEvidence(at, func(in *cases.PriorityEvidenceInput) {
			in.LowRiskVerified = true
			in.NoCurrentBusinessImpact = true
			in.SufficientHandlingWindow = true
		})
	}
	_, _, err := uc.EvaluatePriority(ctx, c.ID, 7, lowRisk(clock))
	require.NoError(t, err)
	clock = now.Add(6 * time.Minute)

	stale := lowRisk(clock)
	expired := clock.Add(-time.Second)
	stale.EvidenceValidUntil = &expired
	got, assessment, err := uc.EvaluatePriority(ctx, c.ID, 7, stale)
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP2, got.Priority)
	require.Equal(t, cases.PriorityEvidenceStateStale, assessment.EvidenceState)
	require.Empty(t, got.PriorityDowngradeCandidate, "stale evidence must reset stability window")

	// Re-observe valid evidence: the 5-minute window starts over.
	clock = now.Add(7 * time.Minute)
	got, _, err = uc.EvaluatePriority(ctx, c.ID, 7, lowRisk(clock))
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP2, got.Priority)
	require.NotNil(t, got.PriorityDowngradeSince)
	require.True(t, got.PriorityDowngradeSince.Equal(clock))
	clock = now.Add(12*time.Minute + time.Second)
	got, _, err = uc.EvaluatePriority(ctx, c.ID, 7, lowRisk(clock))
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP4, got.Priority)
}

func TestCasePriorityManualFloorExpiryAndConflictReview(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	cr := NewCaseRepo(repo.db)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:3", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3,
		DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, cr.CreateCase(ctx, c))
	uc := cases.NewUsecase(cr)
	clock := now
	uc.SetClock(func() time.Time { return clock })

	expires := now.Add(10 * time.Minute)
	manual, err := uc.AdjustPriorityWithOptions(ctx, c.ID, model.CasePriorityP0, "commander declared P0", 7, 1, cases.PriorityOverrideOptions{
		ExpiresAt: &expires, EvidenceRefs: []string{"page:incident-1"},
	})
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP0, manual.Priority)
	require.Equal(t, model.CasePriorityP0, manual.PriorityManual)
	require.NotNil(t, manual.PriorityManualUntil)
	require.Equal(t, "commander declared P0", manual.PriorityManualReason)
	require.Contains(t, manual.PriorityManualEvidenceJSON, "page:incident-1")

	lowRisk := func(at time.Time) cases.PriorityEvidenceInput {
		return mkPriorityEvidence(at, func(in *cases.PriorityEvidenceInput) {
			in.LowRiskVerified = true
			in.NoCurrentBusinessImpact = true
			in.SufficientHandlingWindow = true
		})
	}
	clock = now.Add(time.Minute)
	got, assessment, err := uc.EvaluatePriority(ctx, c.ID, 7, lowRisk(clock))
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP0, got.Priority, "active manual raise is a floor")
	require.True(t, assessment.ManualOverride)
	require.False(t, assessment.PendingReview)

	// Expiry removes the manual floor; the downgrade guard still applies.
	clock = now.Add(11 * time.Minute)
	got, assessment, err = uc.EvaluatePriority(ctx, c.ID, 7, lowRisk(clock))
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP0, got.Priority)
	require.False(t, assessment.ManualOverride)
	require.Empty(t, got.PriorityManual)
	require.Nil(t, got.PriorityManualUntil)
	require.Equal(t, model.CasePriorityP4, got.PriorityDowngradeCandidate)

	// Once enough stable evidence exists, manual lowering below evidence needs conflict review.
	clock = now.Add(16*time.Minute + time.Second)
	confirmed := lowRisk(clock)
	confirmed.ConfirmDowngrade = true
	got, _, err = uc.EvaluatePriority(ctx, c.ID, 7, confirmed)
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP4, got.Priority)

	// Evidence is now P1, but an operator tries to set P3 without conflict review.
	at := clock.Add(-time.Minute)
	until := clock.Add(10 * time.Minute)
	p1 := cases.PriorityEvidenceInput{
		PolicyVersion: cases.PriorityPolicyV1, BusinessConsistency: cases.PriorityEvidenceConsistent,
		ProductionTarget: true, CoreTarget: true, CoreServiceSevereDegradation: true,
		EvidenceAt: &at, EvidenceValidUntil: &until, EvidenceRefs: []string{"probe:severe"}, Reason: "severe degradation",
	}
	got, _, err = uc.EvaluatePriority(ctx, c.ID, 7, p1)
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP1, got.Priority)
	_, err = uc.AdjustPriorityWithOptions(ctx, c.ID, model.CasePriorityP3, "lower manually", 7, got.RowVersion, cases.PriorityOverrideOptions{})
	require.ErrorIs(t, err, cases.ErrPriorityConflictReviewRequired)
	lowered, err := uc.AdjustPriorityWithOptions(ctx, c.ID, model.CasePriorityP3, "conflict reviewed", 7, got.RowVersion, cases.PriorityOverrideOptions{ConflictReviewed: true, EvidenceRefs: []string{"review:1"}})
	require.NoError(t, err)
	require.Equal(t, model.CasePriorityP3, lowered.Priority)
}

func TestMigrateNormalizesLegacyPriorityManualColumns(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:legacy", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3,
		DecisionJSON: "{}", MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, NewCaseRepo(repo.db).CreateCase(ctx, c))
	require.NoError(t, repo.db.Exec(
		"UPDATE alert_cases SET priority_manual_reason = NULL, priority_manual_evidence_json = NULL WHERE id = ?", c.ID,
	).Error)
	require.NoError(t, Migrate(repo.db))
	got, err := NewCaseRepo(repo.db).GetCaseByID(ctx, c.ID)
	require.NoError(t, err)
	require.Empty(t, got.PriorityManualReason)
	require.Empty(t, got.PriorityManualEvidenceJSON)
}
