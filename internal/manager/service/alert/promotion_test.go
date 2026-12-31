package alert

import (
	"context"
	"errors"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

type fakePromotionRepo struct {
	ingest.PromotionRepo
	heads []model.SignalHead
}

func (r *fakePromotionRepo) Transaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}
func (r *fakePromotionRepo) ListSignalHeadsByScope(context.Context, string) ([]model.SignalHead, error) {
	return r.heads, nil
}

func TestIngestPromotionServiceAdminAndDefaultDomain(t *testing.T) {
	svc := NewIngestPromotionService(&fakePromotionRepo{})
	if _, err := svc.PromoteShadowToActive(context.Background(), Caller{UserID: 7, Role: "user"}, "default"); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("non-admin err = %v, want forbidden", err)
	}
	res, err := svc.PromoteShadowToActive(context.Background(), Caller{UserID: 1, Role: "admin"}, "")
	if err != nil {
		t.Fatalf("admin default promotion: %v", err)
	}
	if res == nil {
		t.Fatal("nil result")
	}
	if _, err := svc.PromoteShadowToActive(context.Background(), Caller{UserID: 1, Role: "admin"}, "prod"); !errors.Is(err, errs.ErrForbidden) {
		t.Fatalf("non-default err = %v, want forbidden", err)
	}
}
