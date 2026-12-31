package cases

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestEvaluateRecoveryEnforcesThresholdsAndFreshness(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	recovered := now.Add(-6 * time.Minute)
	until := now.Add(-time.Minute)
	c := &model.Case{RecoveredAt: &recovered, ObservationUntil: &until}
	maxErr := 0.05
	policy := &model.CaseRecoveryPolicy{
		RequireAvailabilityProbe: true, MaxErrorRate: &maxErr, WindowSeconds: 600,
	}
	passed := model.RecoveryCheckPassed
	okRate := 0.01
	badRate := 0.2
	checks := []model.CaseRecoveryCheck{
		{CheckType: model.RecoveryCheckTypeMetric, Status: passed, ErrorRate: &okRate, ObservedAt: now.Add(-time.Minute)},
		{CheckType: model.RecoveryCheckTypeAvailability, Status: passed, ObservedAt: now.Add(-time.Minute)},
	}
	require.Equal(t, recoveryPass, evaluateRecovery(policy, c, checks, now))

	checks[0].ErrorRate = &badRate
	require.Equal(t, recoveryFail, evaluateRecovery(policy, c, checks, now))

	// Missing availability probe must wait, not pass.
	checks[0].ErrorRate = &okRate
	checks = checks[:1]
	require.Equal(t, recoveryWait, evaluateRecovery(policy, c, checks, now))

	// Expired evidence must wait.
	expired := now.Add(-time.Second)
	checks = append(checks, model.CaseRecoveryCheck{
		CheckType: model.RecoveryCheckTypeAvailability, Status: passed,
		ObservedAt: now.Add(-time.Minute), ValidUntil: &expired,
	})
	require.Equal(t, recoveryWait, evaluateRecovery(policy, c, checks, now))

	// A failed required check overrides any older passing check.
	checks = append(checks, model.CaseRecoveryCheck{
		CheckType: model.RecoveryCheckTypeAvailability, Status: model.RecoveryCheckFailed,
		ObservedAt: now.Add(-10 * time.Second),
	})
	require.Equal(t, recoveryFail, evaluateRecovery(policy, c, checks, now))
}
