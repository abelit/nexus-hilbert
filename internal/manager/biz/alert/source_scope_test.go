package alert

import (
	"context"
	"errors"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func mirrorIncident(id uint64) *model.Incident {
	now := time.Now().UTC()
	return &model.Incident{
		ID: id, Title: "mirror", Scope: "global", ScopeType: model.RuleScopeGlobal,
		Rule: "prometheus:MySQLInstanceDown", RuleName: "MySQLInstanceDown",
		Severity: "disaster", Status: model.IncidentStatusOpen, Summary: "s",
		DedupeKey: "prometheus:v1:x", LabelsJSON: "{}", AnnotationsJSON: "{}",
		EventCount: 1, FirstFiredAt: now, LastFiredAt: now,
		SourceType: model.RuleSourcePrometheus,
	}
}

func TestGetIncidentHidesMirrorAndRawAccessorReturnsIt(t *testing.T) {
	repo := newFakeRepo()
	inc := mirrorIncident(5)
	repo.incidents[5] = inc
	uc := NewUsecase(repo, nil)
	if _, err := uc.GetIncident(context.Background(), 5); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("GetIncident(mirror) err = %v, want ErrNotFound", err)
	}
	got, err := uc.GetIncidentAnySource(context.Background(), 5)
	if err != nil || got == nil || got.ID != 5 {
		t.Fatalf("GetIncidentAnySource = (%v, %v), want incident 5", got, err)
	}
}

func TestListEventsHidesMirrorParent(t *testing.T) {
	repo := newFakeRepo()
	repo.incidents[5] = mirrorIncident(5)
	uc := NewUsecase(repo, nil)
	if _, err := uc.ListEvents(context.Background(), 5, 10); !errors.Is(err, errs.ErrNotFound) {
		t.Fatalf("ListEvents(mirror) err = %v, want ErrNotFound", err)
	}
}

func TestManualIncidentMutationsRejectMirror(t *testing.T) {
	repo := newFakeRepo()
	inc := mirrorIncident(5)
	repo.incidents[5] = inc
	uc := NewUsecase(repo, nil)
	ctx := context.Background()
	if err := uc.AckIncident(ctx, 5, 9, "note"); !errors.Is(err, errs.ErrForbidden) {
		t.Errorf("AckIncident(mirror) err = %v, want ErrForbidden", err)
	}
	if err := uc.ResolveIncident(ctx, 5, 9, "note"); !errors.Is(err, errs.ErrForbidden) {
		t.Errorf("ResolveIncident(mirror) err = %v, want ErrForbidden", err)
	}
	if err := uc.SilenceIncident(ctx, 5, 9, "1h", "reason"); !errors.Is(err, errs.ErrForbidden) {
		t.Errorf("SilenceIncident(mirror) err = %v, want ErrForbidden", err)
	}
	if inc.Status != model.IncidentStatusOpen || len(repo.events) != 0 || len(repo.silences) != 0 {
		t.Fatalf("mirror mutated: status=%q events=%d silences=%d", inc.Status, len(repo.events), len(repo.silences))
	}
}
