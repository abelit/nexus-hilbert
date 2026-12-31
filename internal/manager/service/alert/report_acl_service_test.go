package alert

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	casesbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	store "github.com/abelit/nexus-hilbert/internal/manager/data/alert/store"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

type staticReportTargetChecker struct{ allow bool }

func (c staticReportTargetChecker) CanReadReportTargets(context.Context, casesbiz.ReportActor, []uint64) (bool, error) {
	return c.allow, nil
}

func TestCaseReportListFiltersOnCurrentCMDBTargetAccess(t *testing.T) {
	ctx := context.Background()
	db := newScopeTestDB(t)
	caseRepo := store.NewCaseRepo(db)
	now := time.Now().UTC()
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:acl", FaultFamily: "disk",
		Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3,
		MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
	}
	require.NoError(t, caseRepo.CreateCase(ctx, c))
	ci := uint64(42)
	frozen := casesbiz.FrozenCaseContext{Resources: []casesbiz.FrozenResourceMatch{{CIID: &ci}}}
	frozenBytes, err := json.Marshal(frozen)
	require.NoError(t, err)
	rawFrozen := string(frozenBytes)
	rep := &model.CaseReport{
		Scope: c.Scope, CaseID: c.ID, AnalysisVersion: 1, RunNo: 1,
		FrozenContextJSON:     rawFrozen,
		FrozenPermissionsJSON: `{"version":1,"data_scope":"active:default","tenant_id":"default","allowed_roles":["admin","user","viewer"],"evidence_roles":["admin","user"]}`,
		Kind:                  model.CaseReportKindDeterministic, Status: model.CaseReportStatusReady,
	}
	require.NoError(t, caseRepo.CreateCaseReport(ctx, rep))
	uc := casesbiz.NewUsecase(caseRepo)
	uc.SetReportTargetAccessChecker(staticReportTargetChecker{allow: false})
	svc := NewCaseService(uc)
	caller := Caller{UserID: 9, Role: "user", TenantID: "default"}
	rows, err := svc.ListCaseReports(ctx, caller, c.ID)
	require.NoError(t, err)
	require.Empty(t, rows, "current CMDB target denial must hide the report")
	uc.SetReportTargetAccessChecker(staticReportTargetChecker{allow: true})
	rows, err = svc.ListCaseReports(ctx, caller, c.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
}
