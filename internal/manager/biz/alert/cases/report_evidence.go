package cases

import (
	"context"
	"fmt"
	"strconv"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/investigator"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// ReadCaseReportEvidence returns one bounded, redacted raw observation after
// re-checking current report permissions, tenant, evidence role and session
// ownership. Raw source content is never stored on the report row.
func (u *Usecase) ReadCaseReportEvidence(ctx context.Context, caseID, reportID uint64, sourceID string, actor ReportActor) (*model.EvidenceDetail, error) {
	if u == nil || u.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	if caseID == 0 || reportID == 0 || actor.UserID == 0 {
		return nil, fmt.Errorf("%w: case, report and caller required", errs.ErrInvalid)
	}
	rep, err := u.repo.GetCaseReportByID(ctx, caseID, reportID)
	if err != nil {
		return nil, err
	}
	c, err := u.repo.GetCaseByID(ctx, caseID)
	if err != nil {
		return nil, err
	}
	if rep.Scope != c.Scope {
		return nil, errs.ErrForbidden
	}
	if !ReportEvidenceAccessAllowed(rep, actor.UserID, actor.Role, actor.TenantID, actor.Superuser) {
		return nil, errs.ErrForbidden
	}
	if !u.ReportTargetsAccessible(ctx, rep, actor) {
		return nil, errs.ErrForbidden
	}
	if u.evidenceReader == nil {
		return nil, errs.ErrNotWiredYet
	}
	if rep.AuditSessionID == nil || rep.ReadyAt == nil || rep.EvidenceCheckJSON == "" {
		return nil, errs.ErrNotFound
	}
	idText := strconv.FormatUint(rep.ID, 10)
	inv := &model.InvestigationReport{
		ID: idText, AuditSessionID: rep.AuditSessionID, ReadyAt: rep.ReadyAt,
		EvidenceCheckJSON: &rep.EvidenceCheckJSON,
	}
	return investigator.ReadEvidenceDetail(ctx, u.evidenceReader, inv, idText, sourceID,
		actor.UserID, actor.Role == "admin" || actor.Superuser)
}
