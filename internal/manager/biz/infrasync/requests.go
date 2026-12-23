package infrasync

import (
	"context"
	"fmt"
	"strings"
	"time"

	infrasyncmodel "github.com/abelit/nexus-hilbert/internal/manager/model/infrasync"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// RequestStore persists manual sync requests.
type RequestStore interface {
	Create(ctx context.Context, req *infrasyncmodel.SyncRequest) error
	FindActive(ctx context.Context, targetType string, targetID uint64) (*infrasyncmodel.SyncRequest, error)
	Claim(ctx context.Context, connectorID string, now time.Time) (*infrasyncmodel.SyncRequest, error)
	Complete(ctx context.Context, id uint64, connectorID, status, message, batchID string, ciID *uint64, now time.Time) (*infrasyncmodel.SyncRequest, error)
}

// TargetResolver maps a local row ID to its stable source identity.
type TargetResolver interface {
	Resolve(ctx context.Context, targetType string, targetID uint64) (sourceID, name string, err error)
}

// RequestService validates and records manual sync requests and lets the
// connector claim/complete them.
type RequestService struct {
	store   RequestStore
	targets TargetResolver
	now     func() time.Time
}

func NewRequestService(store RequestStore, targets TargetResolver) *RequestService {
	return &RequestService{store: store, targets: targets, now: func() time.Time { return time.Now().UTC() }}
}

// RequestActor identifies the operator who triggered a manual sync.
type RequestActor struct {
	UserID uint64
	Email  string
}

// Create records a pending request, reusing an already queued/running request
// for the same target so repeated clicks do not flood the connector.
func (s *RequestService) Create(ctx context.Context, actor RequestActor, targetType string, targetID uint64) (*infrasyncmodel.SyncRequest, error) {
	if s == nil || s.store == nil || s.targets == nil {
		return nil, errs.ErrNotWiredYet
	}
	if !validTargetType(targetType) || targetID == 0 {
		return nil, fmt.Errorf("%w: target_type and target_id are required", errs.ErrInvalid)
	}
	sourceID, name, err := s.targets.Resolve(ctx, targetType, targetID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(sourceID) == "" {
		return nil, fmt.Errorf("%w: target has no stable source identity", errs.ErrInvalid)
	}
	active, err := s.store.FindActive(ctx, targetType, targetID)
	if err != nil {
		return nil, err
	}
	if active != nil {
		return active, nil
	}
	now := s.now().UTC()
	req := &infrasyncmodel.SyncRequest{
		TargetType:       targetType,
		TargetID:         targetID,
		SourceID:         strings.TrimSpace(sourceID),
		TargetName:       strings.TrimSpace(name),
		Status:           infrasyncmodel.RequestStatusPending,
		RequestedBy:      actor.UserID,
		RequestedByEmail: strings.TrimSpace(actor.Email),
		RequestedAt:      now,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := s.store.Create(ctx, req); err != nil {
		return nil, err
	}
	return req, nil
}

// Claim lets a connector claim the next pending request.
func (s *RequestService) Claim(ctx context.Context, connectorID string) (*infrasyncmodel.SyncRequest, error) {
	if s == nil || s.store == nil {
		return nil, errs.ErrNotWiredYet
	}
	connectorID = strings.TrimSpace(connectorID)
	if connectorID == "" || len(connectorID) > 128 {
		return nil, fmt.Errorf("%w: connector_id must be 1-128 characters", errs.ErrInvalid)
	}
	return s.store.Claim(ctx, connectorID, s.now().UTC())
}

// Complete records the terminal result of a claimed request.
func (s *RequestService) Complete(ctx context.Context, id uint64, connectorID, status, message, batchID string, ciID *uint64) (*infrasyncmodel.SyncRequest, error) {
	if s == nil || s.store == nil {
		return nil, errs.ErrNotWiredYet
	}
	if id == 0 {
		return nil, fmt.Errorf("%w: request id is required", errs.ErrInvalid)
	}
	switch status {
	case infrasyncmodel.RequestStatusSucceeded, infrasyncmodel.RequestStatusDryRun,
		infrasyncmodel.RequestStatusConflict, infrasyncmodel.RequestStatusRejected, infrasyncmodel.RequestStatusFailed:
	default:
		return nil, fmt.Errorf("%w: unsupported request status %q", errs.ErrInvalid, status)
	}
	message = strings.TrimSpace(message)
	if runes := []rune(message); len(runes) > 1024 {
		message = string(runes[:1024])
	}
	batchID = strings.TrimSpace(batchID)
	if len(batchID) > 128 {
		return nil, fmt.Errorf("%w: batch_id is too long", errs.ErrInvalid)
	}
	return s.store.Complete(ctx, id, strings.TrimSpace(connectorID), status, message, batchID, ciID, s.now().UTC())
}

func validTargetType(targetType string) bool {
	switch targetType {
	case infrasyncmodel.TargetDevice, infrasyncmodel.TargetNetworkDevice, infrasyncmodel.TargetK8sCluster, infrasyncmodel.TargetK8sNode:
		return true
	default:
		return false
	}
}
