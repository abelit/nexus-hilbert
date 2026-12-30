package cases

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestEvaluatePriorityOrderedRules(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	at := now.Add(-time.Minute)
	until := now.Add(10 * time.Minute)
	base := PriorityEvidenceInput{
		PolicyVersion:      PriorityPolicyV1,
		BusinessConsistency: PriorityEvidenceConsistent,
		EvidenceAt:         &at,
		EvidenceValidUntil: &until,
		EvidenceRefs:       []string{"probe:e1"},
	}

	cases := []struct {
		name      string
		severity  string
		mutate    func(*PriorityEvidenceInput)
		wantPrio  string
		wantRule  string
		wantPend  bool
		wantState string
	}{
		{
			name: "p0 core production all paths down corroborated",
			severity: "critical",
			mutate: func(in *PriorityEvidenceInput) {
				in.ProductionTarget = true
				in.CoreTarget = true
				in.CoreBusinessAllPathsDown = true
				in.IndependentObservationCorroborated = true
			},
			wantPrio: model.CasePriorityP0, wantRule: "rule_1_core_all_paths_down", wantState: PriorityEvidenceStateValid,
		},
		{
			name: "p0 commander confirmation",
			severity: "disaster",
			mutate: func(in *PriorityEvidenceInput) {
				in.ProductionTarget = true
				in.CoreTarget = true
				in.CoreBusinessAllPathsDown = true
				in.CommanderConfirmed = true
			},
			wantPrio: model.CasePriorityP0, wantRule: "rule_1_core_all_paths_down", wantState: PriorityEvidenceStateValid,
		},
		{
			name: "p1 warning can form p1 on core degradation",
			severity: "warning",
			mutate: func(in *PriorityEvidenceInput) {
				in.ProductionTarget = true
				in.CoreTarget = true
				in.CoreServiceSevereDegradation = true
			},
			wantPrio: model.CasePriorityP1, wantRule: "rule_2_important_production_interruption", wantState: PriorityEvidenceStateValid,
		},
		{
			name: "p2 critical redundancy lost",
			severity: "critical",
			mutate: func(in *PriorityEvidenceInput) {
				in.ProductionTarget = true
				in.CriticalRedundancyLost = true
			},
			wantPrio: model.CasePriorityP2, wantRule: "rule_3_important_degradation_or_redundancy_loss", wantState: PriorityEvidenceStateValid,
		},
		{
			name: "p4 verified low risk",
			severity: "warning",
			mutate: func(in *PriorityEvidenceInput) {
				in.LowRiskVerified = true
				in.NoCurrentBusinessImpact = true
				in.SufficientHandlingWindow = true
			},
			wantPrio: model.CasePriorityP4, wantRule: "rule_5_verified_low_risk", wantState: PriorityEvidenceStateValid,
		},
		{
			name: "p3 scoped local anomaly",
			severity: "warning",
			mutate: func(in *PriorityEvidenceInput) {
				in.ProductionTarget = true
				in.ScopedLocalAnomaly = true
			},
			wantPrio: model.CasePriorityP3, wantRule: "rule_6_scoped_local_anomaly", wantState: PriorityEvidenceStateValid,
		},
		{
			name: "missing evidence critical falls back to p2 pending",
			severity: "critical",
			mutate: func(in *PriorityEvidenceInput) {
				in.BusinessConsistency = ""
				in.EvidenceAt = nil
				in.EvidenceValidUntil = nil
			},
			wantPrio: model.CasePriorityP2, wantRule: "rule_4_impact_evidence_missing_or_conflicting", wantPend: true, wantState: PriorityEvidenceStateMissing,
		},
		{
			name: "missing evidence warning falls back to p3 pending",
			severity: "warning",
			mutate: func(in *PriorityEvidenceInput) {
				in.BusinessConsistency = ""
				in.EvidenceAt = nil
				in.EvidenceValidUntil = nil
			},
			wantPrio: model.CasePriorityP3, wantRule: "rule_4_impact_evidence_missing_or_conflicting", wantPend: true, wantState: PriorityEvidenceStateMissing,
		},
		{
			name: "conflicting evidence disaster falls back to p2 pending",
			severity: "disaster",
			mutate: func(in *PriorityEvidenceInput) {
				in.BusinessConsistency = PriorityEvidenceConflicting
			},
			wantPrio: model.CasePriorityP2, wantRule: "rule_4_impact_evidence_missing_or_conflicting", wantPend: true, wantState: PriorityEvidenceStateConflicting,
		},
		{
			name: "stale evidence does not allow low risk downgrade",
			severity: "critical",
			mutate: func(in *PriorityEvidenceInput) {
				in.LowRiskVerified = true
				in.NoCurrentBusinessImpact = true
				in.SufficientHandlingWindow = true
				expired := now.Add(-time.Second)
				in.EvidenceValidUntil = &expired
			},
			wantPrio: model.CasePriorityP2, wantRule: "rule_4_impact_evidence_missing_or_conflicting", wantPend: true, wantState: PriorityEvidenceStateStale,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			in.EvidenceRefs = append([]string(nil), base.EvidenceRefs...)
			if tc.mutate != nil {
				tc.mutate(&in)
			}
			require.NoError(t, in.Validate())
			got := EvaluatePriority(tc.severity, in, now)
			require.Equal(t, tc.wantPrio, got.SuggestedPriority)
			require.Equal(t, tc.wantRule, got.MatchedRule)
			require.Equal(t, tc.wantPend, got.PendingReview)
			require.Equal(t, tc.wantState, got.EvidenceState)
			require.Equal(t, tc.wantState == PriorityEvidenceStateValid, got.EvidenceSufficient)
		})
	}
}

func TestEvaluatePriorityRejectsUnknownPolicyOrConsistency(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	in := PriorityEvidenceInput{PolicyVersion: "v-unknown", BusinessConsistency: PriorityEvidenceConsistent}
	require.ErrorIs(t, in.Validate(), errs.ErrInvalid)
	in = PriorityEvidenceInput{PolicyVersion: PriorityPolicyV1, BusinessConsistency: "maybe"}
	require.ErrorIs(t, in.Validate(), errs.ErrInvalid)
	require.Equal(t, PriorityPolicyV1, PriorityEvidenceInput{}.normalizedPolicyVersion())
	require.NotZero(t, EvaluatePriority("critical", PriorityEvidenceInput{}, now))
}
