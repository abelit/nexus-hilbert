package cases

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

type fakeReportTargetChecker struct {
	calls int
	ids   []uint64
	ok    bool
	err   error
}

func (f *fakeReportTargetChecker) CanReadReportTargets(_ context.Context, _ ReportActor, ciIDs []uint64) (bool, error) {
	f.calls++
	f.ids = append([]uint64(nil), ciIDs...)
	return f.ok, f.err
}

func TestReportTargetsAccessibleRechecksFrozenResourceAndEdgeCIs(t *testing.T) {
	fromCI, toCI, resourceCI := uint64(10), uint64(20), uint64(30)
	frozen := FrozenCaseContext{
		Resources:        []FrozenResourceMatch{{CIID: &resourceCI}},
		PropagationEdges: []FrozenPropagationEdge{{FromCIID: &fromCI, ToCIID: &toCI}},
	}
	raw, err := json.Marshal(frozen)
	require.NoError(t, err)
	rep := &model.CaseReport{CaseID: 7, FrozenContextJSON: string(raw)}
	checker := &fakeReportTargetChecker{ok: true}
	uc := NewUsecase(nil)
	uc.SetReportTargetAccessChecker(checker)
	actor := ReportActor{UserID: 9, Role: "user", TenantID: "default"}
	require.True(t, uc.ReportTargetsAccessible(context.Background(), rep, actor))
	require.Equal(t, 1, checker.calls)
	require.Equal(t, []uint64{10, 20, 30}, checker.ids)

	checker.ok = false
	require.False(t, uc.ReportTargetsAccessible(context.Background(), rep, actor))
	checker.ok = true
	checker.err = errors.New("cmdb unavailable")
	require.False(t, uc.ReportTargetsAccessible(context.Background(), rep, actor), "errors fail closed")

	// Superuser explicitly bypasses the per-target re-check.
	checker.calls = 0
	require.True(t, uc.ReportTargetsAccessible(context.Background(), rep, ReportActor{UserID: 1, Role: "admin", Superuser: true}))
	require.Zero(t, checker.calls)
}

func TestReportTargetsAccessibleSkipsWhenNoCIOrNoChecker(t *testing.T) {
	rep := &model.CaseReport{CaseID: 7, FrozenContextJSON: `{}`}
	checker := &fakeReportTargetChecker{ok: false}
	uc := NewUsecase(nil)
	require.True(t, uc.ReportTargetsAccessible(context.Background(), rep, ReportActor{UserID: 9}))
	uc.SetReportTargetAccessChecker(checker)
	require.True(t, uc.ReportTargetsAccessible(context.Background(), rep, ReportActor{UserID: 9}))
	require.Zero(t, checker.calls)
}
