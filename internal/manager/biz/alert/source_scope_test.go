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

func TestListEventsAllowsMirrorParent(t *testing.T) {
	repo := newFakeRepo()
	repo.incidents[5] = mirrorIncident(5)
	ep := uint64(77)
	repo.events = append(repo.events, &model.Event{IncidentID: 5, EpisodeID: &ep, EventType: model.EventTypeFiring})
	uc := NewUsecase(repo, nil)
	got, err := uc.ListEvents(context.Background(), 5, 10)
	if err != nil {
		t.Fatalf("ListEvents(mirror) err = %v", err)
	}
	if len(got) != 1 || got[0].EpisodeID == nil || *got[0].EpisodeID != 77 {
		t.Fatalf("ListEvents(mirror) = %+v", got)
	}
}

func TestMirrorLocalMutationsRequireCurrentEpisode(t *testing.T) {
	repo := newFakeRepo()
	inc := mirrorIncident(5)
	repo.incidents[5] = inc
	repo.episodes[5] = 77
	uc := NewUsecase(repo, nil)
	ctx := context.Background()

	if err := uc.AckIncidentWithEpisode(ctx, 5, 9, "taken", 76); !errors.Is(err, errs.ErrConflict) {
		t.Fatalf("stale episode ack err = %v, want ErrConflict", err)
	}
	if inc.Status != model.IncidentStatusOpen || len(repo.events) != 0 {
		t.Fatalf("stale mutation changed state: status=%q events=%d", inc.Status, len(repo.events))
	}
	if err := uc.AckIncidentWithEpisode(ctx, 5, 9, "taken", 77); err != nil {
		t.Fatalf("AckIncidentWithEpisode: %v", err)
	}
	if inc.Status != model.IncidentStatusAcknowledged {
		t.Fatalf("status = %q, want acknowledged", inc.Status)
	}
	if len(repo.events) != 1 || repo.events[0].EpisodeID == nil || *repo.events[0].EpisodeID != 77 ||
		repo.events[0].ActorType != model.ActorTypeUser || repo.events[0].EventType != model.EventTypeAcknowledged {
		t.Fatalf("ack event = %+v", repo.events)
	}
	if err := uc.ResolveIncidentWithEpisode(ctx, 5, 9, "fixed", 77); err != nil {
		t.Fatalf("ResolveIncidentWithEpisode: %v", err)
	}
	if inc.Status != model.IncidentStatusResolved {
		t.Fatalf("status = %q, want resolved", inc.Status)
	}
	if len(repo.events) != 2 || repo.events[1].EpisodeID == nil || *repo.events[1].EpisodeID != 77 {
		t.Fatalf("resolve event = %+v", repo.events)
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
