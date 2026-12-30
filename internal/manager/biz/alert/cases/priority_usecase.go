package cases

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/prom"
)

// EvaluatePriority applies structured business-impact evidence to a case,
// enforcing immediate escalation, evidence freshness, five-minute downgrade
// stability, P0/P1 confirmation, manual override floors and audit history.
func (u *Usecase) EvaluatePriority(ctx context.Context, id, actorID uint64, in PriorityEvidenceInput) (*model.Case, *model.CasePriorityAssessment, error) {
	if u == nil || u.repo == nil {
		return nil, nil, errs.ErrNotWiredYet
	}
	if id == 0 || actorID == 0 {
		return nil, nil, fmt.Errorf("%w: case id and user id required", errs.ErrInvalid)
	}
	if err := in.Validate(); err != nil {
		return nil, nil, err
	}
	in.BusinessConsistency = strings.ToLower(strings.TrimSpace(in.BusinessConsistency))
	in.PolicyVersion = in.normalizedPolicyVersion()
	in.Reason = strings.TrimSpace(in.Reason)
	in.EvidenceRefs = cleanRefs(in.EvidenceRefs)

	var outCase *model.Case
	var outAssessment *model.CasePriorityAssessment
	err := u.repo.Transaction(ctx, func(txCtx context.Context) error {
		c, err := u.repo.GetCaseByID(txCtx, id)
		if err != nil {
			return err
		}
		if c.Status == model.CaseStatusClosed || c.Status == model.CaseStatusMerged {
			return fmt.Errorf("%w: case is %s", errs.ErrConflict, c.Status)
		}
		if in.ExpectedVersion > 0 && c.RowVersion != in.ExpectedVersion {
			return errs.ErrConflict
		}
		now := u.now().UTC()
		severity := strings.TrimSpace(c.MaxActiveSeverity)
		if severity == "" {
			severity = strings.TrimSpace(c.PeakSeverity)
		}
		eval := EvaluatePriority(severity, in, now)

		updates := map[string]any{}
		manualActive := c.PriorityManual != "" && validCasePriority(c.PriorityManual) &&
			(c.PriorityManualUntil == nil || now.Before(*c.PriorityManualUntil))
		expiredManual := c.PriorityManual != "" && !manualActive
		if expiredManual {
			updates["priority_manual"] = ""
			updates["priority_manual_until"] = nil
			updates["priority_manual_by"] = nil
			updates["priority_manual_reason"] = ""
			updates["priority_manual_evidence_json"] = ""
		}

		base := eval.SuggestedPriority
		manualOverride := false
		if manualActive && priorityRank(c.PriorityManual) < priorityRank(base) {
			base = c.PriorityManual
			manualOverride = true
		}

		applied := c.Priority
		pending := eval.PendingReview
		candidate := c.PriorityDowngradeCandidate
		since := c.PriorityDowngradeSince
		var confirmedBy *uint64

		switch {
		case priorityRank(base) < priorityRank(c.Priority):
			// Escalation is always immediate.
			applied = base
			candidate = ""
			since = nil
		case priorityRank(base) > priorityRank(c.Priority):
			if !eval.EvidenceSufficient {
				// Missing, conflicting or expired evidence never downgrades.
				candidate = ""
				since = nil
			} else if candidate != base || since == nil {
				candidate = base
				since = &now
			} else if now.Sub(*since) < priorityDowngradeWindow {
				// Stable evidence window has not elapsed yet.
			} else {
				needConfirm := c.Priority == model.CasePriorityP0 || c.Priority == model.CasePriorityP1
				if needConfirm && !in.ConfirmDowngrade {
					pending = true
				} else {
					applied = base
					candidate = ""
					since = nil
					if needConfirm {
						uid := actorID
						confirmedBy = &uid
					}
				}
			}
		default:
			applied = c.Priority
			candidate = ""
			since = nil
		}

		peak := moreUrgent(c.PeakPriority, applied)
		decisionChanged := applied != c.Priority || pending != c.PriorityPendingReview ||
			candidate != c.PriorityDowngradeCandidate || !sameTimePtr(since, c.PriorityDowngradeSince) || expiredManual
		if decisionChanged {
			updates["priority"] = applied
			updates["peak_priority"] = peak
			updates["priority_pending_review"] = pending
			updates["priority_downgrade_candidate"] = candidate
			updates["priority_downgrade_since"] = since
			if applied != c.Priority || expiredManual {
				updates["last_changed_at"] = now
			}
			if err := u.repo.UpdateCase(txCtx, c.ID, c.RowVersion, updates); err != nil {
				return err
			}
		}
		caseVersion := c.RowVersion
		if decisionChanged {
			caseVersion++
		}

		reason := in.Reason
		if reason == "" {
			reason = "priority evidence evaluation"
		}
		inputsJSON, _ := json.Marshal(in)
		assessment := &model.CasePriorityAssessment{
			Scope: c.Scope, CaseID: c.ID, CaseVersion: caseVersion,
			PolicyVersion: eval.PolicyVersion, InputsJSON: string(inputsJSON),
			EvidenceRefsJSON: mustJSON(eval.EvidenceRefs), EvidenceState: eval.EvidenceState,
			MatchedRule: eval.MatchedRule, SuggestedPriority: eval.SuggestedPriority,
			AppliedPriority: applied, PendingReview: pending, ManualOverride: manualOverride,
			ManualPriority: c.PriorityManual, ConfirmedBy: confirmedBy,
			ActorType: model.ActorTypeUser, ActorID: &actorID, Reason: reason, OccurredAt: now,
		}
		if expiredManual {
			assessment.ManualPriority = ""
		}
		if err := u.repo.CreateCasePriorityAssessment(txCtx, assessment); err != nil {
			return err
		}
		if applied != c.Priority {
			payload := map[string]any{
				"from": c.Priority, "to": applied, "reason": reason,
				"policy_version": eval.PolicyVersion, "evidence_state": eval.EvidenceState,
				"matched_rule": eval.MatchedRule, "suggested_priority": eval.SuggestedPriority,
				"applied_priority": applied, "evidence_refs": eval.EvidenceRefs,
				"manual_override": manualOverride, "pending_review": pending,
				"case_version": caseVersion,
			}
			if confirmedBy != nil {
				payload["confirmed_by"] = *confirmedBy
			}
			if err := u.appendEvent(txCtx, c.Scope, c.ID, model.CaseEventPriority, actorID, payload, now); err != nil {
				return err
			}
			dbx.AfterCommit(txCtx, func() { prom.IncAlertCaseOutcome("priority_changed") })
		}
		outCase, err = u.repo.GetCaseByID(txCtx, c.ID)
		if err != nil {
			return err
		}
		outAssessment = assessment
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return outCase, outAssessment, nil
}

func cleanRefs(refs []string) []string {
	out := make([]string, 0, len(refs))
	seen := map[string]struct{}{}
	for _, ref := range refs {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		if _, ok := seen[ref]; ok {
			continue
		}
		seen[ref] = struct{}{}
		out = append(out, ref)
	}
	return out
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func sameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
