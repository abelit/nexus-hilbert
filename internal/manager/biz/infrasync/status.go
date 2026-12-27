package infrasync

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	infrasyncmodel "github.com/abelit/nexus-hilbert/internal/manager/model/infrasync"
)

// ProjectionStatusQuery identifies one CMDB external identity to inspect.
type ProjectionStatusQuery struct {
	EntityType string `json:"entity_type"`
	SourceID   string `json:"source_id"`
}

// ProjectionStatus is the CMDB-side identity + latest ledger outcome for one
// source entity.
type ProjectionStatus struct {
	EntityType    string     `json:"entity_type"`
	SourceID      string     `json:"source_id"`
	State         string     `json:"state"`
	CIID          *uint64    `json:"ci_id"`
	Reason        string     `json:"reason"`
	BatchID       string     `json:"batch_id"`
	IdentityState string     `json:"identity_state"`
	ObservedAt    *time.Time `json:"observed_at"`
	LastSeenAt    *time.Time `json:"last_seen_at"`
	ProjectedAt   *time.Time `json:"projected_at"`
}

// K8sNodeSource maps a device row to the k8s_node projection identity that
// actually owns its CMDB CI.
type K8sNodeSource struct {
	NodeID   uint64 `json:"node_id"`
	SourceID string `json:"source_id"`
}

// K8sNodeSourceResolver resolves device → k8s_node identities in one batch.
type K8sNodeSourceResolver interface {
	LookupK8sNodeSources(ctx context.Context, deviceIDs []uint64) (map[uint64]K8sNodeSource, error)
}

// CMDBStatusProvider queries CMDB projection statuses for a batch of entities.
type CMDBStatusProvider interface {
	QueryProjectionStatuses(ctx context.Context, sourceSystem string, items []ProjectionStatusQuery) ([]ProjectionStatus, error)
}

// RequestStatusStore supplies the latest manual request per target.
type RequestStatusStore interface {
	LatestByTargets(ctx context.Context, targetType string, targetIDs []uint64) (map[uint64]*infrasyncmodel.SyncRequest, error)
}

// SyncStatus is the UI-facing status for one infrastructure entity. The state
// is one of synced, pending, syncing, conflict, rejected, failed, never,
// suppressed, retired, unavailable.
type SyncStatus struct {
	State        string     `json:"state"`
	CIID         *uint64    `json:"ci_id,omitempty"`
	Reason       string     `json:"reason,omitempty"`
	BatchID      string     `json:"batch_id,omitempty"`
	RequestID    *uint64    `json:"request_id,omitempty"`
	LastSyncedAt *time.Time `json:"last_synced_at,omitempty"`
	ObservedAt   *time.Time `json:"observed_at,omitempty"`
	LastSeenAt   *time.Time `json:"last_seen_at,omitempty"`
}

const statusQueryBatchSize = 500

// Target pairs a local row ID with its stable source identity.
type Target struct {
	ID       uint64
	SourceID string
}

// StatusService merges CMDB projection state with manager manual request state.
type StatusService struct {
	provider     CMDBStatusProvider
	requests     RequestStatusStore
	sourceSystem string
}

func NewStatusService(provider CMDBStatusProvider, requests RequestStatusStore, sourceSystem string) *StatusService {
	if strings.TrimSpace(sourceSystem) == "" {
		sourceSystem = "manager"
	}
	return &StatusService{provider: provider, requests: requests, sourceSystem: sourceSystem}
}

// ForTargets returns a status for every target, never failing the caller: a
// CMDB outage is represented explicitly as state "unavailable".
func (s *StatusService) ForTargets(ctx context.Context, targetType string, targets []Target) map[uint64]SyncStatus {
	out := make(map[uint64]SyncStatus, len(targets))
	if len(targets) == 0 {
		return out
	}
	queries := make([]ProjectionStatusQuery, 0, len(targets))
	byKey := make(map[string]uint64, len(targets))
	for _, t := range targets {
		key := targetType + "\x00" + t.SourceID
		byKey[key] = t.ID
		if strings.TrimSpace(t.SourceID) == "" {
			out[t.ID] = SyncStatus{State: "never"}
			continue
		}
		queries = append(queries, ProjectionStatusQuery{EntityType: targetType, SourceID: t.SourceID})
	}

	if len(queries) > 0 {
		if s.provider == nil {
			for _, t := range targets {
				if _, ok := out[t.ID]; !ok {
					out[t.ID] = SyncStatus{State: "unavailable", Reason: "cmdb_not_configured"}
				}
			}
		} else {
			seen := make(map[string]bool, len(queries))
			failed := false
			for start := 0; start < len(queries) && !failed; start += statusQueryBatchSize {
				end := start + statusQueryBatchSize
				if end > len(queries) {
					end = len(queries)
				}
				statuses, err := s.provider.QueryProjectionStatuses(ctx, s.sourceSystem, queries[start:end])
				if err != nil {
					failed = true
					break
				}
				for _, st := range statuses {
					key := targetType + "\x00" + st.SourceID
					id, ok := byKey[key]
					if !ok {
						continue
					}
					seen[key] = true
					out[id] = syncStatusFromCMDB(st)
				}
			}
			if failed {
				for _, t := range targets {
					if _, ok := out[t.ID]; !ok {
						out[t.ID] = SyncStatus{State: "unavailable", Reason: "cmdb_unavailable"}
					}
				}
			} else {
				for _, q := range queries {
					key := targetType + "\x00" + q.SourceID
					if seen[key] {
						continue
					}
					out[byKey[key]] = SyncStatus{State: "never"}
				}
			}
		}
	}

	if s.requests != nil {
		ids := make([]uint64, 0, len(targets))
		for _, t := range targets {
			ids = append(ids, t.ID)
		}
		if latest, err := s.requests.LatestByTargets(ctx, targetType, ids); err == nil {
			for id, req := range latest {
				if req == nil {
					continue
				}
				base := out[id]
				out[id] = mergeRequestStatus(base, req)
			}
		}
	}
	return out
}

func syncStatusFromCMDB(st ProjectionStatus) SyncStatus {
	status := SyncStatus{
		State:        st.State,
		CIID:         st.CIID,
		Reason:       st.Reason,
		BatchID:      st.BatchID,
		ObservedAt:   st.ObservedAt,
		LastSeenAt:   st.LastSeenAt,
		LastSyncedAt: st.ProjectedAt,
	}
	if status.State == "" {
		status.State = "never"
	}
	return status
}

func mergeRequestStatus(base SyncStatus, req *infrasyncmodel.SyncRequest) SyncStatus {
	requestID := req.ID
	switch req.Status {
	case infrasyncmodel.RequestStatusPending:
		base.State = "pending"
		base.RequestID = &requestID
		base.Reason = "queued"
		return base
	case infrasyncmodel.RequestStatusRunning:
		base.State = "syncing"
		base.RequestID = &requestID
		base.Reason = "running"
		return base
	default:
		// A newer successful CMDB projection wins over an older failed
		// request (for example after the scheduled sync recovered).
		if base.State == "synced" && req.FinishedAt != nil && base.LastSyncedAt != nil && base.LastSyncedAt.After(*req.FinishedAt) {
			return base
		}
		// A manually deleted CI stays suppressed after an automatic sync
		// rejection; an explicit successful manual sync clears it.
		if (base.State == "suppressed" || base.State == "retired") &&
			(req.Status == infrasyncmodel.RequestStatusRejected ||
				req.Status == infrasyncmodel.RequestStatusConflict ||
				req.Status == infrasyncmodel.RequestStatusFailed) {
			base.RequestID = &requestID
			if req.Message != "" {
				base.Reason = req.Message
			}
			return base
		}
		base.RequestID = &requestID
		if req.BatchID != "" {
			base.BatchID = req.BatchID
		}
		if req.Message != "" {
			base.Reason = req.Message
		}
		switch req.Status {
		case infrasyncmodel.RequestStatusSucceeded:
			base.State = "synced"
			if base.CIID == nil && req.CIID != nil {
				base.CIID = req.CIID
			}
			base.LastSyncedAt = req.FinishedAt
		case infrasyncmodel.RequestStatusDryRun:
			base.State = "dry_run"
		case infrasyncmodel.RequestStatusConflict:
			base.State = "conflict"
		case infrasyncmodel.RequestStatusRejected:
			base.State = "rejected"
		default:
			base.State = "failed"
		}
		return base
	}
}

// CMDBStatusClient adapts the caller-authenticated CMDB HTTP client (whose
// Post method is injected as JSONPoster) to CMDBStatusProvider.
type JSONPoster interface {
	Post(ctx context.Context, path string, body any) (json.RawMessage, error)
}

type CMDBStatusClient struct {
	poster JSONPoster
}

func NewCMDBStatusClient(poster JSONPoster) *CMDBStatusClient {
	if poster == nil {
		return nil
	}
	return &CMDBStatusClient{poster: poster}
}

var _ CMDBStatusProvider = (*CMDBStatusClient)(nil)

func (c *CMDBStatusClient) QueryProjectionStatuses(ctx context.Context, sourceSystem string, items []ProjectionStatusQuery) ([]ProjectionStatus, error) {
	if c == nil || c.poster == nil {
		return nil, fmt.Errorf("infra sync: cmdb status client not configured")
	}
	body := struct {
		SourceSystem string                  `json:"source_system"`
		Items        []ProjectionStatusQuery `json:"items"`
	}{SourceSystem: sourceSystem, Items: items}
	raw, err := c.poster.Post(ctx, "/projection/v1/statuses", body)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Items []struct {
			EntityType    string  `json:"entity_type"`
			SourceID      string  `json:"source_id"`
			State         string  `json:"state"`
			CIID          *uint64 `json:"ci_id"`
			Reason        string  `json:"reason"`
			BatchID       string  `json:"batch_id"`
			IdentityState string  `json:"identity_state"`
			ObservedAt    string  `json:"observed_at"`
			LastSeenAt    string  `json:"last_seen_at"`
			ProjectedAt   string  `json:"projected_at"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("infra sync: decode CMDB statuses: %w", err)
	}
	out := make([]ProjectionStatus, 0, len(resp.Items))
	for _, it := range resp.Items {
		st := ProjectionStatus{
			EntityType:    it.EntityType,
			SourceID:      it.SourceID,
			State:         it.State,
			CIID:          it.CIID,
			Reason:        it.Reason,
			BatchID:       it.BatchID,
			IdentityState: it.IdentityState,
		}
		if st.ObservedAt, err = parseOptionalTime(it.ObservedAt); err != nil {
			return nil, err
		}
		if st.LastSeenAt, err = parseOptionalTime(it.LastSeenAt); err != nil {
			return nil, err
		}
		if st.ProjectedAt, err = parseOptionalTime(it.ProjectedAt); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

func parseOptionalTime(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return nil, fmt.Errorf("infra sync: parse CMDB timestamp %q: %w", raw, err)
	}
	utc := t.UTC()
	return &utc, nil
}
