package cases

import (
	"context"
	"encoding/json"
	"sort"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

// ReportTargetAccessChecker re-checks current CMDB read permission for every
// target CI frozen into a case report. Implementations must fail closed on
// transport/authorization errors and must not use cached background reads.
type ReportTargetAccessChecker interface {
	CanReadReportTargets(ctx context.Context, actor ReportActor, ciIDs []uint64) (bool, error)
}

func (u *Usecase) SetReportTargetAccessChecker(checker ReportTargetAccessChecker) {
	if u == nil {
		return
	}
	u.reportTargetAccess = checker
}

// ReportTargetsAccessible verifies that the current caller may still read all
// CI targets referenced by the report's frozen context. Missing checker keeps
// legacy behavior; a wired checker fails closed on denial or error.
func (u *Usecase) ReportTargetsAccessible(ctx context.Context, rep *model.CaseReport, actor ReportActor) bool {
	if u == nil || rep == nil || u.reportTargetAccess == nil {
		return true
	}
	if actor.Superuser {
		return true
	}
	ciIDs := u.reportTargetCIIDs(ctx, rep)
	if len(ciIDs) == 0 {
		return true
	}
	ok, err := u.reportTargetAccess.CanReadReportTargets(ctx, actor, ciIDs)
	if err != nil {
		return false
	}
	return ok
}

func (u *Usecase) reportTargetCIIDs(ctx context.Context, rep *model.CaseReport) []uint64 {
	set := map[uint64]struct{}{}
	var frozen FrozenCaseContext
	if rep != nil && rep.FrozenContextJSON != "" && json.Unmarshal([]byte(rep.FrozenContextJSON), &frozen) == nil {
		for i := range frozen.Resources {
			if id := frozen.Resources[i].CIID; id != nil && *id != 0 {
				set[*id] = struct{}{}
			}
		}
		for i := range frozen.PropagationEdges {
			if id := frozen.PropagationEdges[i].FromCIID; id != nil && *id != 0 {
				set[*id] = struct{}{}
			}
			if id := frozen.PropagationEdges[i].ToCIID; id != nil && *id != 0 {
				set[*id] = struct{}{}
			}
		}
	}
	if len(set) == 0 && u != nil && u.repo != nil && rep != nil && rep.CaseID != 0 {
		if resources, err := u.repo.ListCaseResourceMatches(ctx, rep.CaseID); err == nil {
			for i := range resources {
				if id := resources[i].CIID; id != nil && *id != 0 {
					set[*id] = struct{}{}
				}
			}
		}
	}
	out := make([]uint64, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
