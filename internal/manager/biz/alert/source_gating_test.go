package alert

import (
	"context"
	"errors"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/notify"
)

type fakeWorkflowDispatcher struct {
	calls int
}

func (f *fakeWorkflowDispatcher) OnAlertFired(uint64, string, string, string, uint64, uint64, map[string]string, time.Time) {
	f.calls++
}

func notifyMessageForTest() notify.Message {
	return notify.Message{Subject: "probe", Severity: notify.SeverityCritical, OccurredAt: time.Now().UTC()}
}

func TestRecordFiringRejectsShadowMirrorSource(t *testing.T) {
	repo := newFakeRepo()
	uc := NewUsecase(repo, nil)
	inv := &fakeInvestigator{}
	wf := &fakeWorkflowDispatcher{}
	uc.SetInvestigator(inv)
	uc.SetWorkflowDispatcher(wf)

	_, err := uc.RecordFiring(context.Background(), FiringInput{
		ScopeType:  model.RuleScopeGlobal,
		Rule:       "prometheus:MySQLInstanceDown",
		Severity:   "disaster",
		OccurredAt: time.Now().UTC(),
		SourceType: model.RuleSourcePrometheus,
	})
	if !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("RecordFiring mirror shadow error = %v, want ErrForbidden", err)
	}
	if len(repo.incidents) != 0 || len(repo.events) != 0 {
		t.Fatalf("shadow mirror wrote formal state: incidents=%d events=%d", len(repo.incidents), len(repo.events))
	}
	if len(inv.incidents) != 0 || wf.calls != 0 {
		t.Fatalf("shadow mirror dispatched side effects: inv=%d workflow=%d", len(inv.incidents), wf.calls)
	}
}

func TestRecordFiringDoesNotBumpForeignSourceRow(t *testing.T) {
	repo := newFakeRepo()
	existing := &model.Incident{
		ID: 7, ScopeType: model.RuleScopeGlobal, Rule: "r", Severity: "warning",
		Status: model.IncidentStatusOpen, DedupeKey: "global:r",
		SourceType: model.RuleSourcePrometheus,
	}
	repo.incidents[7] = existing
	repo.byDedupe["global:r"] = existing
	uc := NewUsecase(repo, nil)
	_, err := uc.RecordFiring(context.Background(), FiringInput{
		ScopeType: model.RuleScopeGlobal, Rule: "r", Severity: "warning",
		OccurredAt: time.Now().UTC(),
	})
	if !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("native firing over mirror row error = %v, want ErrForbidden", err)
	}
	if repo.bumpCalls != 0 {
		t.Fatalf("native firing bumped foreign row %d times", repo.bumpCalls)
	}
}

func TestMaybeNotifyBlocksMirrorIncident(t *testing.T) {
	repo := newFakeRepo()
	inc := &model.Incident{
		ID: 11, ScopeType: model.RuleScopeGlobal, Rule: "r", Severity: "critical",
		Status: model.IncidentStatusOpen, SourceType: model.RuleSourcePrometheus,
		FirstFiredAt: time.Now().UTC(), LastFiredAt: time.Now().UTC(),
	}
	uc := NewUsecase(repo, nil)
	notifier := &fakeNotifier{}
	uc.MaybeNotify(context.Background(), &FiringResult{Incident: inc}, notifyMessageForTest(), NotifyOpts{
		Notifier:        notifier,
		DefaultChannels: []string{"synthetic-channel"},
	})
	if len(notifier.msgs) != 0 || len(notifier.channels) != 0 {
		t.Fatalf("mirror incident sent notifications: msgs=%d channels=%d", len(notifier.msgs), len(notifier.channels))
	}
	if len(repo.deliveries) != 0 || len(repo.notifiedCalls) != 0 {
		t.Fatalf("mirror incident wrote delivery/notified state: deliveries=%d notified=%d", len(repo.deliveries), len(repo.notifiedCalls))
	}
	if len(repo.events) != 0 {
		t.Fatalf("mirror incident wrote events: %d", len(repo.events))
	}
}

func TestSystemResolveDoesNotCloseMirrorIncident(t *testing.T) {
	repo := newFakeRepo()
	inc := &model.Incident{
		ID: 9, ScopeType: model.RuleScopeGlobal, Rule: "r", Severity: "warning",
		Status: model.IncidentStatusOpen, DedupeKey: "global:r",
		SourceType: model.RuleSourcePrometheus,
	}
	repo.incidents[9] = inc
	repo.byDedupe["global:r"] = inc
	uc := NewUsecase(repo, nil)
	changed, err := uc.SystemResolveIncident(context.Background(), "global:r", "recovered", time.Now().UTC())
	if err != nil {
		t.Fatalf("SystemResolveIncident: %v", err)
	}
	if changed {
		t.Fatal("SystemResolveIncident changed a mirror incident")
	}
	if inc.Status != model.IncidentStatusOpen {
		t.Fatalf("mirror incident status = %q, want open", inc.Status)
	}
}

type raceForeignIncidentRepo struct {
	*fakeRepo
	existing *model.Incident
	lookups  int
}

func (r *raceForeignIncidentRepo) GetIncidentByDedupeKey(ctx context.Context, key string) (*model.Incident, error) {
	r.lookups++
	if r.lookups == 1 {
		return nil, errs.ErrNotFound
	}
	return r.existing, nil
}

func (r *raceForeignIncidentRepo) CreateIncident(context.Context, *model.Incident) error {
	return errs.ErrConflict
}

func TestRecordFiringRaceDoesNotBumpForeignSourceRow(t *testing.T) {
	base := newFakeRepo()
	existing := &model.Incident{
		ID: 8, ScopeType: model.RuleScopeGlobal, Rule: "r", Severity: "warning",
		Status: model.IncidentStatusOpen, DedupeKey: "global:r",
		SourceType: model.RuleSourcePrometheus,
	}
	base.incidents[8] = existing
	base.byDedupe["global:r"] = existing
	repo := &raceForeignIncidentRepo{fakeRepo: base, existing: existing}
	uc := NewUsecase(repo, nil)
	inv := &fakeInvestigator{}
	wf := &fakeWorkflowDispatcher{}
	uc.SetInvestigator(inv)
	uc.SetWorkflowDispatcher(wf)
	_, err := uc.RecordFiring(context.Background(), FiringInput{
		ScopeType: model.RuleScopeGlobal, Rule: "r", Severity: "warning",
		OccurredAt: time.Now().UTC(),
	})
	if !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("race native firing over mirror row error = %v, want ErrForbidden", err)
	}
	if base.bumpCalls != 0 || len(base.events) != 0 {
		t.Fatalf("race mutated foreign row: bumps=%d events=%d", base.bumpCalls, len(base.events))
	}
	if len(inv.incidents) != 0 || wf.calls != 0 {
		t.Fatalf("race dispatched side effects: inv=%d workflow=%d", len(inv.incidents), wf.calls)
	}
}
