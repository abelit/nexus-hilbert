package cases

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestAutoInvestigationDueTimes(t *testing.T) {
	start := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	mk := func(priority string) *model.Case {
		return &model.Case{Priority: priority, StartedAt: start, FirstMemberAt: start}
	}
	for _, tc := range []struct {
		priority string
		wantDue  time.Time
		wantOK   bool
	}{
		{model.CasePriorityP0, start, true},
		{model.CasePriorityP1, start, true},
		{model.CasePriorityP2, start.Add(30 * time.Second), true},
		{model.CasePriorityP3, start.Add(15 * time.Minute), true},
		{model.CasePriorityP4, time.Time{}, false},
	} {
		due, ok := autoInvestigationDueAt(mk(tc.priority))
		require.Equal(t, tc.wantOK, ok, tc.priority)
		require.True(t, due.Equal(tc.wantDue), tc.priority)
	}
}
