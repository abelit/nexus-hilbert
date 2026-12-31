package alert

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	bizalert "github.com/abelit/nexus-hilbert/internal/manager/biz/alert"
	casesbiz "github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	store "github.com/abelit/nexus-hilbert/internal/manager/data/alert/store"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func newScopeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, store.Migrate(db))
	return db
}

func seedScopedIncidents(t *testing.T, repo *store.Repo) (defaultID, teamID uint64) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	mk := func(domain, dedupe string) uint64 {
		inc := &model.Incident{
			Title: "incident", Scope: model.RuleScopeGlobal, ScopeType: model.RuleScopeGlobal,
			DomainID: domain, Rule: "rule-" + domain, RuleName: "Rule", Severity: "critical",
			Status: model.StatusOpen, Summary: "summary", DedupeKey: dedupe, LabelsJSON: "{}", AnnotationsJSON: "{}",
			EventCount: 1, FirstFiredAt: now, LastFiredAt: now, SourceType: model.RuleSourceBuiltin,
		}
		require.NoError(t, repo.CreateIncident(ctx, inc))
		return inc.ID
	}
	defaultID = mk("default", "scope-default")
	teamID = mk("team-a", "scope-team-a")
	return defaultID, teamID
}

func TestIncidentServiceScopesReadsAndMutationsByDomain(t *testing.T) {
	db := newScopeTestDB(t)
	repo := store.NewRepo(db)
	defaultID, teamID := seedScopedIncidents(t, repo)
	uc := bizalert.NewUsecase(repo, slog.Default())
	svc := New(uc, repo, nil, slog.Default())
	ctx := context.Background()

	teamCaller := Caller{UserID: 7, Role: "user", TenantID: "team-a"}
	rows, err := svc.ListIncidents(ctx, teamCaller, IncidentFilter{})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, teamID, rows[0].ID)
	total, err := svc.CountIncidents(ctx, teamCaller, IncidentFilter{})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)

	_, err = svc.GetIncident(ctx, teamCaller, defaultID)
	require.ErrorIs(t, err, errs.ErrNotFound)
	_, err = svc.GetIncidentModel(ctx, teamCaller, defaultID)
	require.ErrorIs(t, err, errs.ErrNotFound)
	_, err = svc.ListIncidentEvents(ctx, teamCaller, defaultID, 10)
	require.ErrorIs(t, err, errs.ErrNotFound)
	_, err = svc.GetIncident(ctx, teamCaller, teamID)
	require.NoError(t, err)

	// Mutations must not cross the caller's domain.
	_, err = svc.AcknowledgeIncident(ctx, teamCaller, defaultID, IncidentMutationInput{Note: "cross"})
	require.ErrorIs(t, err, errs.ErrNotFound)
	_, err = svc.ResolveIncident(ctx, teamCaller, defaultID, IncidentMutationInput{Note: "cross"})
	require.ErrorIs(t, err, errs.ErrNotFound)
	_, err = svc.SilenceIncident(ctx, teamCaller, defaultID, IncidentSilenceInput{Until: "1h", Reason: "cross"})
	require.ErrorIs(t, err, errs.ErrNotFound)

	// Default tenant sees only default and superuser can see both.
	defaultCaller := Caller{UserID: 8, Role: "user"}
	rows, err = svc.ListIncidents(ctx, defaultCaller, IncidentFilter{})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, defaultID, rows[0].ID)
	superCaller := Caller{UserID: 1, Role: "admin", IsSuperuser: true}
	rows, err = svc.ListIncidents(ctx, superCaller, IncidentFilter{})
	require.NoError(t, err)
	require.Len(t, rows, 2)
}

func TestCaseServiceScopesReadsAndActionsByDomain(t *testing.T) {
	db := newScopeTestDB(t)
	caseRepo := store.NewCaseRepo(db)
	now := time.Now().UTC()
	mk := func(scope, anchor string) uint64 {
		c := &model.Case{
			Scope: scope, PartitionKey: scope + "|prod|cluster-a", Anchor: anchor, FaultFamily: "disk",
			Status: model.CaseStatusOpen, Priority: model.CasePriorityP3, PeakPriority: model.CasePriorityP3,
			MemberCount: 1, StartedAt: now, FirstMemberAt: now, LastChangedAt: now, RowVersion: 1,
		}
		require.NoError(t, caseRepo.CreateCase(context.Background(), c))
		return c.ID
	}
	defaultID := mk("active:default", "device:1")
	teamID := mk("active:team-a", "device:2")
	svc := NewCaseService(casesbiz.NewUsecase(caseRepo))
	ctx := context.Background()
	teamCaller := Caller{UserID: 7, Role: "user", TenantID: "team-a"}

	result, err := svc.ListCases(ctx, teamCaller, CaseFilter{})
	require.NoError(t, err)
	require.EqualValues(t, 1, result.Total)
	require.Len(t, result.Items, 1)
	require.Equal(t, teamID, result.Items[0].ID)

	_, err = svc.GetCase(ctx, teamCaller, defaultID)
	require.ErrorIs(t, err, errs.ErrForbidden)
	_, err = svc.ClaimCase(ctx, teamCaller, defaultID, 1)
	require.ErrorIs(t, err, errs.ErrForbidden)
	err = svc.requireCaseAccess(ctx, teamCaller, defaultID)
	require.True(t, errors.Is(err, errs.ErrForbidden))
	_, err = svc.GetCase(ctx, teamCaller, teamID)
	require.NoError(t, err)

	superCaller := Caller{UserID: 1, Role: "admin", TenantID: "default", IsSuperuser: true}
	result, err = svc.ListCases(ctx, superCaller, CaseFilter{})
	require.NoError(t, err)
	require.EqualValues(t, 2, result.Total)
	_, err = svc.GetCase(ctx, superCaller, defaultID)
	require.NoError(t, err)
}
