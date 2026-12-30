package cases

import (
	"errors"
	"fmt"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/notify"
)

const (
	// PriorityPolicyV1 is the first versioned M3 business-impact policy.
	PriorityPolicyV1 = "m3-priority-v1"

	PriorityEvidenceConsistent  = "consistent"
	PriorityEvidenceConflicting = "conflicting"

	PriorityEvidenceStateValid       = "valid"
	PriorityEvidenceStateMissing     = "missing"
	PriorityEvidenceStateConflicting = "conflicting"
	PriorityEvidenceStateStale       = "stale"

	priorityDowngradeWindow = 5 * time.Minute
)

// ErrPriorityConflictReviewRequired is returned when a manual priority change
// lowers a case below the priority supported by the latest stored evidence
// without an explicit conflict review.
var ErrPriorityConflictReviewRequired = errors.New("priority lowers below stored evidence; conflict review required")

// PriorityEvidenceInput is the structured evidence submitted for RFC-014
// section 4.3 adjudication. Missing or expired evidence is never treated as
// low-risk proof.
type PriorityEvidenceInput struct {
	PolicyVersion string `json:"policy_version"`

	BusinessConsistency string `json:"business_consistency"`

	ProductionTarget                   bool `json:"production_target"`
	CoreTarget                         bool `json:"core_target"`
	KeyProductionTarget                bool `json:"key_production_target"`
	CoreBusinessAllPathsDown           bool `json:"core_business_all_paths_down"`
	IndependentObservationCorroborated bool `json:"independent_observation_corroborated"`
	CommanderConfirmed                 bool `json:"commander_confirmed"`
	ImportantProductionInterrupted     bool `json:"important_production_interrupted"`
	CoreServiceSevereDegradation       bool `json:"core_service_severe_degradation"`
	ImportantServiceDegraded           bool `json:"important_service_degraded"`
	CriticalRedundancyLost             bool `json:"critical_redundancy_lost"`
	CriticalResourceRecentRisk         bool `json:"critical_resource_recent_risk"`
	LowRiskVerified                    bool `json:"low_risk_verified"`
	NoCurrentBusinessImpact            bool `json:"no_current_business_impact"`
	SufficientHandlingWindow           bool `json:"sufficient_handling_window"`
	ScopedLocalAnomaly                 bool `json:"scoped_local_anomaly"`
	IsolatedTestInstance               bool `json:"isolated_test_instance"`

	EvidenceAt         *time.Time `json:"evidence_at,omitempty"`
	EvidenceValidUntil *time.Time `json:"evidence_valid_until,omitempty"`
	EvidenceRefs       []string   `json:"evidence_refs,omitempty"`

	Reason           string `json:"reason,omitempty"`
	ConfirmDowngrade bool   `json:"confirm_downgrade,omitempty"`
	ExpectedVersion  uint64 `json:"expected_version,omitempty"`
}

// PriorityEvaluation is the deterministic result of applying the ordered
// P0-P4 rules. Actual priority may differ because of downgrade protection,
// manual overrides, or missing confirmation; callers record both values.
type PriorityEvaluation struct {
	PolicyVersion      string     `json:"policy_version"`
	EvidenceState      string     `json:"evidence_state"`
	EvidenceSufficient bool       `json:"evidence_sufficient"`
	SuggestedPriority  string     `json:"suggested_priority"`
	MatchedRule        string     `json:"matched_rule"`
	PendingReview      bool       `json:"pending_review"`
	UnknownInputs      []string   `json:"unknown_inputs,omitempty"`
	EvidenceRefs       []string   `json:"evidence_refs,omitempty"`
	EvaluatedAt        time.Time  `json:"evaluated_at"`
}

func (in PriorityEvidenceInput) normalizedPolicyVersion() string {
	v := strings.TrimSpace(in.PolicyVersion)
	if v == "" {
		return PriorityPolicyV1
	}
	return v
}

// Normalized validates the policy version and business-consistency value.
func (in PriorityEvidenceInput) Validate() error {
	if in.normalizedPolicyVersion() != PriorityPolicyV1 {
		return fmt.Errorf("%w: unsupported priority policy version %q", errs.ErrInvalid, in.PolicyVersion)
	}
	switch strings.ToLower(strings.TrimSpace(in.BusinessConsistency)) {
	case "", "unknown", PriorityEvidenceConsistent, PriorityEvidenceConflicting:
		return nil
	default:
		return fmt.Errorf("%w: invalid business consistency %q", errs.ErrInvalid, in.BusinessConsistency)
	}
}

func evidenceState(in PriorityEvidenceInput, now time.Time) (string, []string) {
	consistency := strings.ToLower(strings.TrimSpace(in.BusinessConsistency))
	switch consistency {
	case "":
		return PriorityEvidenceStateMissing, []string{"business_consistency"}
	case "unknown":
		return PriorityEvidenceStateMissing, []string{"business_consistency"}
	case PriorityEvidenceConflicting:
		return PriorityEvidenceStateConflicting, []string{"business_consistency"}
	case PriorityEvidenceConsistent:
	default:
		return PriorityEvidenceStateMissing, []string{"business_consistency"}
	}
	if in.EvidenceAt == nil || in.EvidenceAt.IsZero() {
		return PriorityEvidenceStateMissing, []string{"evidence_at"}
	}
	if in.EvidenceAt.After(now.Add(2 * time.Minute)) {
		return PriorityEvidenceStateMissing, []string{"evidence_at"}
	}
	if in.EvidenceValidUntil == nil || in.EvidenceValidUntil.IsZero() {
		return PriorityEvidenceStateMissing, []string{"evidence_valid_until"}
	}
	if !now.Before(*in.EvidenceValidUntil) {
		return PriorityEvidenceStateStale, []string{"evidence_expired"}
	}
	return PriorityEvidenceStateValid, nil
}

// EvaluatePriority applies RFC-014 section 4.3 rules in order. It is pure and
// deterministic for a given policy version, severity, inputs and clock.
func EvaluatePriority(severity string, in PriorityEvidenceInput, now time.Time) PriorityEvaluation {
	now = now.UTC()
	state, unknown := evidenceState(in, now)
	eval := PriorityEvaluation{
		PolicyVersion: in.normalizedPolicyVersion(),
		EvidenceState: state,
		EvidenceRefs:  append([]string(nil), in.EvidenceRefs...),
		EvaluatedAt:   now,
		UnknownInputs: unknown,
	}
	if state != PriorityEvidenceStateValid {
		eval.EvidenceSufficient = false
		eval.PendingReview = true
		eval.MatchedRule = "rule_4_impact_evidence_missing_or_conflicting"
		eval.SuggestedPriority = fallbackUnknownPriority(severity, in.KeyProductionTarget)
		return eval
	}
	eval.EvidenceSufficient = true

	switch {
	case in.ProductionTarget && in.CoreTarget && in.CoreBusinessAllPathsDown &&
		(in.IndependentObservationCorroborated || in.CommanderConfirmed):
		eval.SuggestedPriority = model.CasePriorityP0
		eval.MatchedRule = "rule_1_core_all_paths_down"
	case (in.ProductionTarget && in.ImportantProductionInterrupted) ||
		(in.CoreTarget && in.CoreServiceSevereDegradation):
		eval.SuggestedPriority = model.CasePriorityP1
		eval.MatchedRule = "rule_2_important_production_interruption"
	case in.ProductionTarget && (in.ImportantServiceDegraded || in.CriticalRedundancyLost || in.CriticalResourceRecentRisk):
		eval.SuggestedPriority = model.CasePriorityP2
		eval.MatchedRule = "rule_3_important_degradation_or_redundancy_loss"
	case in.LowRiskVerified && in.NoCurrentBusinessImpact && in.SufficientHandlingWindow:
		eval.SuggestedPriority = model.CasePriorityP4
		eval.MatchedRule = "rule_5_verified_low_risk"
	default:
		eval.SuggestedPriority = model.CasePriorityP3
		eval.MatchedRule = "rule_6_scoped_local_anomaly"
	}
	return eval
}

func fallbackUnknownPriority(severity string, keyProductionTarget bool) string {
	if keyProductionTarget {
		return model.CasePriorityP2
	}
	if isHighSeverity(severity) {
		return model.CasePriorityP2
	}
	return model.CasePriorityP3
}

func isHighSeverity(severity string) bool {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case string(notify.SeverityDisaster), string(notify.SeverityCritical):
		return true
	default:
		return false
	}
}

// PriorityOverrideOptions carries optional manual override evidence and deadline.
type PriorityOverrideOptions struct {
	ExpiresAt        *time.Time
	EvidenceRefs     []string
	ConflictReviewed bool
}

// PriorityAssessmentRecord is the persisted audit view returned to callers.
type PriorityAssessmentRecord = model.CasePriorityAssessment
