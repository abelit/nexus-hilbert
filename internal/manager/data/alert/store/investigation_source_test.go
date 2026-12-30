package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

func TestInvestigationQueriesExcludeMirrorBeforeLimit(t *testing.T) {
	ctx := t.Context()
	repo := newTestRepo(t)
	ir := NewInvestigationRepo(repo.db)
	now := time.Now().UTC()
	device := uint64(42)
	mk := func(title string, at time.Time, source string) *model.Incident {
		inc := &model.Incident{
			Title: title, Scope: "host", ScopeType: model.RuleScopeHost, Rule: "r", RuleName: "R",
			Severity: "warning", Status: model.IncidentStatusOpen, Summary: "s", Description: "d",
			DedupeKey: "dedupe-" + title, LabelsJSON: "{}", AnnotationsJSON: "{}", EventCount: 1,
			DeviceID: &device, FirstFiredAt: at, LastFiredAt: at, SourceType: source,
		}
		require.NoError(t, repo.CreateIncident(ctx, inc))
		return inc
	}
	native := mk("native", now.Add(-3*time.Minute), model.RuleSourceBuiltin)
	mirror := mk("mirror", now.Add(-time.Minute), model.RuleSourcePrometheus)

	ids, err := ir.ListIncidentsWithoutReport(ctx, now.Add(-time.Hour), now, 1)
	require.NoError(t, err)
	require.Equal(t, []uint64{native.ID}, ids, "mirror must not consume the limit slot")

	target := &model.Incident{ID: 999, DeviceID: &device, LastFiredAt: now.Add(-2 * time.Minute)}
	related, err := ir.RelatedToIncident(ctx, target, 5*time.Minute, 10)
	require.NoError(t, err)
	for _, row := range related {
		require.NotEqual(t, mirror.ID, row.ID, "related alerts must exclude mirror incidents")
	}
	require.NotEmpty(t, related)
}

func TestInvestigationBackfillExcludesFutureAndMirrorBeforeLimit(t *testing.T) {
	ctx := t.Context()
	repo := newTestRepo(t)
	ir := NewInvestigationRepo(repo.db)
	now := time.Now().UTC()
	mk := func(title string, at time.Time, source string) *model.Incident {
		inc := &model.Incident{
			Title: title, Scope: "host", ScopeType: model.RuleScopeHost, Rule: "r", RuleName: "R",
			Severity: "warning", Status: model.IncidentStatusOpen, Summary: "s", Description: "d",
			DedupeKey: "dedupe-future-" + title, LabelsJSON: "{}", AnnotationsJSON: "{}", EventCount: 1,
			FirstFiredAt: at, LastFiredAt: at, SourceType: source,
		}
		require.NoError(t, repo.CreateIncident(ctx, inc))
		return inc
	}
	native := mk("native", now.Add(-2*time.Minute), model.RuleSourceBuiltin)
	_ = mk("future", now.Add(5*time.Minute), model.RuleSourceBuiltin)
	_ = mk("mirror", now.Add(-time.Minute), model.RuleSourcePrometheus)
	_ = mk("too-old", now.Add(-2*time.Hour), model.RuleSourceBuiltin)

	ids, err := ir.ListIncidentsWithoutReport(ctx, now.Add(-time.Hour), now, 10)
	require.NoError(t, err)
	require.Equal(t, []uint64{native.ID}, ids)
}
