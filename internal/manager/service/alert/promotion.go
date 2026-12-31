package alert

import (
	"context"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// IngestPromotionService is the admin-only M2.5 control seam for copying
// verified shadow rounds and watermarks into the active scope.
type IngestPromotionService interface {
	PromoteShadowToActive(ctx context.Context, caller Caller, domainID string) (*ingest.PromotionResult, error)
}

type ingestPromotionService struct {
	repo ingest.PromotionRepo
}

func NewIngestPromotionService(repo ingest.PromotionRepo) IngestPromotionService {
	return &ingestPromotionService{repo: repo}
}

func (s *ingestPromotionService) PromoteShadowToActive(ctx context.Context, caller Caller, domainID string) (*ingest.PromotionResult, error) {
	if caller.Role != "admin" {
		return nil, errs.ErrForbidden
	}
	if s == nil || s.repo == nil {
		return nil, errs.ErrNotWiredYet
	}
	domainID = strings.TrimSpace(domainID)
	if domainID == "" {
		domainID = "default"
	}
	return ingest.PromoteShadowToActive(ctx, s.repo, domainID)
}
