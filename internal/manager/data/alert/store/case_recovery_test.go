package store

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestRecoveryVerifierPassesAfterObservationAndFailsImmediately(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	caseRepo := NewCaseRepo(repo.db)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	require.NoError(t, caseRepo.UpsertRecoveryPolicy(ctx, &model.CaseRecoveryPolicy{
		DomainID: "default", ServiceKey: "device:1", PolicyVersion: "v1",
		RequireAvailabilityProbe: true, WindowSeconds: 600, Enabled: true,
	}))

	mkObserving := func(anchor string, owner *uint64, recovered, until time.Time) *model.Case {
		c := &model.Case{
			Scope: "active:default", PartitionKey: "p", Anchor: anchor, FaultFamily: "disk",
			Status: model.CaseStatusObserving, Priority: model.CasePriorityP2, PeakPriority: model.CasePriorityP2,
			OwnerUserID: owner, MemberCount: 1, AnalysisVersion: 1,
			StartedAt: recovered.Add(-time.Minute), FirstMemberAt: recovered.Add(-time.Minute),
			RecoveredAt: &recovered, ObservationUntil: &until, LastChangedAt: recovered, RowVersion: 1,
		}
		require.NoError(t, caseRepo.CreateCase(ctx, c))
		return c
	}

	// Case 1: observation elapsed and availability probe passed -> pending_close.
	passRecovered := now.Add(-6 * time.Minute)
	passUntil := now.Add(-time.Minute)
	passCase := mkObserving("device:1", nil, passRecovered, passUntil)
	// Case 2: observation still running but a required probe failed -> revert immediately.
	owner := uint64(9)
	failRecovered := now.Add(-2 * time.Minute)
	failUntil := now.Add(3 * time.Minute)
	failCase := mkObserving("device:1", &owner, failRecovered, failUntil)

	uc := cases.NewUsecase(caseRepo)
	uc.SetClock(func() time.Time { return now })
	_, err := uc.CreateRecoveryCheck(ctx, passCase.ID, 7, cases.RecoveryCheckInput{
		CheckType: model.RecoveryCheckTypeAvailability, Status: model.RecoveryCheckPassed,
		ObservedAt: now.Add(-time.Minute), PolicyVersion: "v1",
	})
	require.NoError(t, err)
	_, err = uc.CreateRecoveryCheck(ctx, failCase.ID, 7, cases.RecoveryCheckInput{
		CheckType: model.RecoveryCheckTypeAvailability, Status: model.RecoveryCheckFailed,
		ObservedAt: now.Add(-30 * time.Second), PolicyVersion: "v1",
	})
	require.NoError(t, err)
	// A non-policy case is left untouched.
	otherUntil := now.Add(-time.Minute)
	other := mkObserving("device:999", nil, passRecovered, otherUntil)

	changed, err := uc.VerifyRecoveryOnce(ctx, 50)
	require.NoError(t, err)
	require.Equal(t, 2, changed)

	got, err := caseRepo.GetCaseByID(ctx, passCase.ID)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusPendingClose, got.Status)

	gotFail, err := caseRepo.GetCaseByID(ctx, failCase.ID)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusAcknowledged, gotFail.Status)
	require.Equal(t, 2, gotFail.AnalysisVersion)
	require.Nil(t, gotFail.ObservationUntil)
	require.Nil(t, gotFail.RecoveredAt)
	require.NotNil(t, gotFail.OwnerUserID)
	require.Equal(t, owner, *gotFail.OwnerUserID)

	gotOther, err := caseRepo.GetCaseByID(ctx, other.ID)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusObserving, gotOther.Status, "no policy must leave the case for manual verification")
}

func TestRecoveryVerifierRequiresFreshPassingChecks(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	caseRepo := NewCaseRepo(repo.db)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	require.NoError(t, caseRepo.UpsertRecoveryPolicy(ctx, &model.CaseRecoveryPolicy{
		DomainID: "default", ServiceKey: "device:2", PolicyVersion: "v1",
		RequireAvailabilityProbe: true, RequireCriticalTransaction: true,
		WindowSeconds: 600, Enabled: true,
	}))
	recovered := now.Add(-6 * time.Minute)
	until := now.Add(-time.Minute)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:2", FaultFamily: "disk",
		Status: model.CaseStatusObserving, Priority: model.CasePriorityP2, PeakPriority: model.CasePriorityP2,
		MemberCount: 1, StartedAt: recovered, FirstMemberAt: recovered,
		RecoveredAt: &recovered, ObservationUntil: &until, LastChangedAt: recovered, RowVersion: 1,
	}
	require.NoError(t, caseRepo.CreateCase(ctx, c))
	uc := cases.NewUsecase(caseRepo)
	uc.SetClock(func() time.Time { return now })
	_, err := uc.CreateRecoveryCheck(ctx, c.ID, 7, cases.RecoveryCheckInput{
		CheckType: model.RecoveryCheckTypeAvailability, Status: model.RecoveryCheckPassed,
		ObservedAt: now.Add(-time.Minute),
	})
	require.NoError(t, err)
	// Critical transaction probe has not been recorded: stay observing.
	changed, err := uc.VerifyRecoveryOnce(ctx, 50)
	require.NoError(t, err)
	require.Zero(t, changed)
	got, err := caseRepo.GetCaseByID(ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusObserving, got.Status)

	// Expired evidence cannot pass either: valid_until is after observed_at
	// (so creation succeeds) but already before the evaluation time.
	expired := now.Add(-time.Second)
	_, err = uc.CreateRecoveryCheck(ctx, c.ID, 7, cases.RecoveryCheckInput{
		CheckType: model.RecoveryCheckTypeTransaction, Status: model.RecoveryCheckPassed,
		ObservedAt: now.Add(-2 * time.Minute), ValidUntil: &expired,
	})
	require.NoError(t, err)
	changed, err = uc.VerifyRecoveryOnce(ctx, 50)
	require.NoError(t, err)
	require.Zero(t, changed)
	got, err = caseRepo.GetCaseByID(ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusObserving, got.Status)

	// A fresh passing transaction completes the required evidence set.
	_, err = uc.CreateRecoveryCheck(ctx, c.ID, 7, cases.RecoveryCheckInput{
		CheckType: model.RecoveryCheckTypeTransaction, Status: model.RecoveryCheckPassed,
		ObservedAt: now.Add(-30 * time.Second),
	})
	require.NoError(t, err)
	changed, err = uc.VerifyRecoveryOnce(ctx, 50)
	require.NoError(t, err)
	require.Equal(t, 1, changed)
	got, err = caseRepo.GetCaseByID(ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusPendingClose, got.Status)
}

type fakeRecoveryQueryRunner struct {
	values map[string]float64
	miss   map[string]bool
	errs   map[string]error
	calls  int
}

func (f *fakeRecoveryQueryRunner) QueryScalar(_ context.Context, expr string, _ time.Time) (float64, bool, error) {
	f.calls++
	if err := f.errs[expr]; err != nil {
		return 0, false, err
	}
	if f.miss[expr] {
		return 0, false, nil
	}
	v, ok := f.values[expr]
	return v, ok, nil
}

func TestRecoveryCollectorCreatesPrometheusChecksAndVerifierClosesLoop(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	caseRepo := NewCaseRepo(repo.db)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	recovered := now.Add(-6 * time.Minute)
	until := now.Add(-time.Minute)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:prom", FaultFamily: "disk",
		Status: model.CaseStatusObserving, Priority: model.CasePriorityP2, PeakPriority: model.CasePriorityP2,
		MemberCount: 1, StartedAt: recovered, FirstMemberAt: recovered,
		RecoveredAt: &recovered, ObservationUntil: &until, LastChangedAt: recovered, RowVersion: 1,
	}
	require.NoError(t, caseRepo.CreateCase(ctx, c))
	uc := cases.NewUsecase(caseRepo)
	uc.SetClock(func() time.Time { return now })
	maxErr := 0.05
	_, err := uc.UpsertRecoveryPolicy(ctx, "default", "device:prom", model.CaseRecoveryPolicy{
		RequireAvailabilityProbe: true,
		AvailabilityQuery:        "min(up{service=\"orders\"})",
		ErrorRateQuery:           "sum(rate(errors[5m]))",
		MaxErrorRate:             &maxErr,
		WindowSeconds:            600, Enabled: true,
	}, 1)
	require.NoError(t, err)
	runner := &fakeRecoveryQueryRunner{
		values: map[string]float64{
			"min(up{service=\"orders\"})": 1,
			"sum(rate(errors[5m]))":       0.01,
		},
	}
	uc.SetRecoveryQueryRunner(runner)
	created, err := uc.CollectRecoveryOnce(ctx, 50)
	require.NoError(t, err)
	require.Equal(t, 2, created)
	checks, err := caseRepo.ListCaseRecoveryChecks(ctx, c.ID, 10)
	require.NoError(t, err)
	require.Len(t, checks, 2)
	for _, ch := range checks {
		require.Equal(t, model.RecoveryCheckPassed, ch.Status)
		require.Equal(t, cases.RecoveryCheckSourcePrometheus, ch.Source)
	}
	// Repeated collection inside the minimum interval is deduplicated.
	created, err = uc.CollectRecoveryOnce(ctx, 50)
	require.NoError(t, err)
	require.Zero(t, created)

	changed, err := uc.VerifyRecoveryOnce(ctx, 50)
	require.NoError(t, err)
	require.Equal(t, 1, changed)
	got, err := caseRepo.GetCaseByID(ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusPendingClose, got.Status)
}

func TestRecoveryCollectorRecordsUnknownAndFailedQueryResults(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepo(t)
	caseRepo := NewCaseRepo(repo.db)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	recovered := now.Add(-2 * time.Minute)
	until := now.Add(3 * time.Minute)
	c := &model.Case{
		Scope: "active:default", PartitionKey: "p", Anchor: "device:promfail", FaultFamily: "disk",
		Status: model.CaseStatusObserving, Priority: model.CasePriorityP2, PeakPriority: model.CasePriorityP2,
		MemberCount: 1, StartedAt: recovered, FirstMemberAt: recovered,
		RecoveredAt: &recovered, ObservationUntil: &until, LastChangedAt: recovered, RowVersion: 1,
	}
	require.NoError(t, caseRepo.CreateCase(ctx, c))
	uc := cases.NewUsecase(caseRepo)
	uc.SetClock(func() time.Time { return now })
	_, err := uc.UpsertRecoveryPolicy(ctx, "default", "device:promfail", model.CaseRecoveryPolicy{
		RequireAvailabilityProbe: true, AvailabilityQuery: "min(up)", WindowSeconds: 600, Enabled: true,
	}, 1)
	require.NoError(t, err)
	runner := &fakeRecoveryQueryRunner{errs: map[string]error{"min(up)": context.DeadlineExceeded}}
	uc.SetRecoveryQueryRunner(runner)
	created, err := uc.CollectRecoveryOnce(ctx, 50)
	require.NoError(t, err)
	require.Equal(t, 1, created)
	checks, err := caseRepo.ListCaseRecoveryChecks(ctx, c.ID, 10)
	require.NoError(t, err)
	require.Len(t, checks, 1)
	require.Equal(t, model.RecoveryCheckUnknown, checks[0].Status)
	require.Equal(t, "prometheus_query_error", checks[0].Summary)

	// A subsequent failed probe reverts the observing case immediately.
	runner = &fakeRecoveryQueryRunner{values: map[string]float64{"min(up)": 0}}
	uc.SetClock(func() time.Time { return now.Add(time.Minute) })
	uc.SetRecoveryQueryRunner(runner)
	created, err = uc.CollectRecoveryOnce(ctx, 50)
	require.NoError(t, err)
	require.Equal(t, 1, created)
	changed, err := uc.VerifyRecoveryOnce(ctx, 50)
	require.NoError(t, err)
	require.Equal(t, 1, changed)
	got, err := caseRepo.GetCaseByID(ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, model.CaseStatusOpen, got.Status)
	require.Equal(t, 2, got.AnalysisVersion)
}
