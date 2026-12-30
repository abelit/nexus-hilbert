package alert

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// stubIngestRepo satisfies ingest.Repo through the embedded nil interface;
// the rate-limit tests only exercise empty batches, which never reach repo.
type stubIngestRepo struct{ ingest.Repo }

func (stubIngestRepo) ListControlSignals(context.Context, string, string, string, string) ([]model.ControlSignal, error) {
	return nil, nil
}

func (stubIngestRepo) ListProcessingStates(context.Context, string, []string) ([]model.ProcessingState, error) {
	return nil, nil
}

func TestIngestWebhookRateLimit(t *testing.T) {
	binding := ingest.SourceBinding{
		TokenDigests:           [][32]byte{ingest.TokenDigest("token")},
		CurrentTokenConfigured: true,
		DomainID:               "default", OriginID: "origin-a", Mode: model.RunModeShadow,
	}
	uc := ingest.NewUsecase(stubIngestRepo{}, binding, nil)
	svc := NewIngestWebhookService(uc, IngestWebhookOptions{
		Timeout: time.Second, MaxInflight: 1, RatePerSecond: 0.001, RateBurst: 1,
	})
	in := IngestWebhookInput{Authorization: "Bearer token", Version: "4", Alerts: []json.RawMessage{}}
	ctx := context.Background()
	if _, err := svc.Ingest(ctx, in); err != nil {
		t.Fatalf("first request: %v", err)
	}
	if _, err := svc.Ingest(ctx, in); !errors.Is(err, errs.ErrBudgetExceeded) {
		t.Fatalf("second request err = %v, want ErrBudgetExceeded", err)
	}
	if !svc.Authorize("Bearer token") || svc.Authorize("Bearer wrong") {
		t.Fatal("authorization mismatch")
	}
}

func TestIngestControlServiceRequiresAdmin(t *testing.T) {
	binding := ingest.SourceBinding{
		TokenDigests:           [][32]byte{ingest.TokenDigest("token")},
		CurrentTokenConfigured: true,
		DomainID:               "default", OriginID: "origin-a", Mode: model.RunModeShadow,
	}
	svc := NewIngestControlService(ingest.NewUsecase(stubIngestRepo{}, binding, nil))
	ctx := context.Background()
	if _, err := svc.ListControlSignals(ctx, Caller{UserID: 2, Role: "user"}, ingest.ControlSignalFilter{}); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("non-admin err = %v, want ErrForbidden", err)
	}
	page, err := svc.ListControlSignals(ctx, Caller{UserID: 1, Role: "admin"}, ingest.ControlSignalFilter{})
	if err != nil {
		t.Fatalf("admin query: %v", err)
	}
	if !page.Enabled || page.Health.Status != ingest.ControlHealthNeverSeen {
		t.Fatalf("page = %+v", page)
	}
}
