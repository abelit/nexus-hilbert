package alert

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/ingest"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// IngestWebhookInput is the parsed (but not yet authenticated) Alertmanager
// v4 batch handed from the HTTP layer.
type IngestWebhookInput struct {
	Authorization   string
	Version         string
	TruncatedAlerts int
	Status          string
	Alerts          []json.RawMessage
}

// IngestWebhookService is the consumer-defined seam the Alertmanager webhook
// handler depends on. Implementations authenticate the machine bearer token,
// enforce per-source backpressure, and delegate to the shadow ingest usecase.
type IngestWebhookService interface {
	Enabled() bool
	Authorize(authorization string) bool
	Ingest(ctx context.Context, in IngestWebhookInput) (*ingest.Result, error)
}

// IngestWebhookOptions bounds one webhook receiver's request work: timeout,
// in-flight concurrency (backpressure), and per-source token-bucket rate.
type IngestWebhookOptions struct {
	Timeout       time.Duration
	MaxInflight   int
	RatePerSecond float64
	RateBurst     int
}

type ingestWebhookService struct {
	uc      *ingest.Usecase
	timeout time.Duration
	sem     chan struct{}
	limiter *rate.Limiter
}

// NewIngestWebhookService wraps the ingest usecase with request timeout,
// per-source in-flight backpressure, and a token-bucket rate limit.
func NewIngestWebhookService(uc *ingest.Usecase, opts IngestWebhookOptions) IngestWebhookService {
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Second
	}
	if opts.MaxInflight <= 0 {
		opts.MaxInflight = 4
	}
	if opts.RatePerSecond <= 0 {
		opts.RatePerSecond = 50
	}
	if opts.RateBurst <= 0 {
		opts.RateBurst = 100
	}
	return &ingestWebhookService{
		uc:      uc,
		timeout: opts.Timeout,
		sem:     make(chan struct{}, opts.MaxInflight),
		limiter: rate.NewLimiter(rate.Limit(opts.RatePerSecond), opts.RateBurst),
	}
}

func (s *ingestWebhookService) Enabled() bool {
	return s != nil && s.uc != nil && s.uc.Enabled()
}

func (s *ingestWebhookService) Authorize(authorization string) bool {
	if s == nil || s.uc == nil {
		return false
	}
	token, ok := parseBearerToken(authorization)
	if !ok {
		return false
	}
	return s.uc.Authenticate(token)
}

func (s *ingestWebhookService) Ingest(ctx context.Context, in IngestWebhookInput) (*ingest.Result, error) {
	if !s.Enabled() {
		return nil, errs.ErrNotFound
	}
	if !s.Authorize(in.Authorization) {
		return nil, errs.ErrUnauthorized
	}
	if in.Version != "4" {
		return nil, fmt.Errorf("%w: unsupported webhook version", errs.ErrInvalid)
	}
	if in.TruncatedAlerts < 0 {
		return nil, fmt.Errorf("%w: truncatedAlerts must be non-negative", errs.ErrInvalid)
	}
	if len(in.Alerts) > 500 {
		return nil, fmt.Errorf("%w: batch exceeds 500 items", errs.ErrInvalid)
	}
	if s.limiter != nil && !s.limiter.Allow() {
		return nil, errs.ErrBudgetExceeded
	}
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, errs.ErrBudgetExceeded
	default:
		return nil, errs.ErrBudgetExceeded
	}
	defer func() { <-s.sem }()
	reqCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	return s.uc.ApplyBatch(reqCtx, s.uc.Binding(), ingest.Envelope{
		Version:         in.Version,
		TruncatedAlerts: in.TruncatedAlerts,
		Status:          in.Status,
		Alerts:          in.Alerts,
	})
}

func parseBearerToken(authorization string) (string, bool) {
	const prefix = "Bearer "
	if !strings.HasPrefix(authorization, prefix) {
		return "", false
	}
	token := strings.TrimPrefix(authorization, prefix)
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", false
	}
	return token, true
}

// IngestControlService is the read-only control-health seam used by
// GET /alerts/control-signals. It exposes isolated control signals, expected
// control health, and bounded ingest gaps; it has no business write path.
type IngestControlService interface {
	ListControlSignals(ctx context.Context, caller Caller, filter ingest.ControlSignalFilter) (*ingest.ControlSignalsPage, error)
}

type ingestControlService struct {
	uc *ingest.Usecase
}

// NewIngestControlService wraps the ingest usecase for admin-only health reads.
func NewIngestControlService(uc *ingest.Usecase) IngestControlService {
	return &ingestControlService{uc: uc}
}

func (s *ingestControlService) ListControlSignals(ctx context.Context, caller Caller, filter ingest.ControlSignalFilter) (*ingest.ControlSignalsPage, error) {
	if caller.Role != "admin" {
		return nil, errs.ErrForbidden
	}
	if s == nil || s.uc == nil {
		return nil, errs.ErrNotWiredYet
	}
	return s.uc.ListControlSignals(ctx, filter)
}
