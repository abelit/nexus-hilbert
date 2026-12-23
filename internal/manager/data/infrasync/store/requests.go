package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	infrasyncmodel "github.com/abelit/nexus-hilbert/internal/manager/model/infrasync"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// RequestRepo is the GORM-backed manual sync request store.
type RequestRepo struct {
	db *gorm.DB
}

func NewRequestRepo(db *gorm.DB) *RequestRepo { return &RequestRepo{db: db} }

var _ biz.RequestStore = (*RequestRepo)(nil)
var _ biz.RequestStatusStore = (*RequestRepo)(nil)

// Migrate creates the infra_sync_requests table (additive, no existing table
// changes).
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&infrasyncmodel.SyncRequest{})
}

func (r *RequestRepo) Create(ctx context.Context, req *infrasyncmodel.SyncRequest) error {
	if req == nil {
		return errs.ErrInvalid
	}
	if err := r.db.WithContext(ctx).Create(req).Error; err != nil {
		return err
	}
	return nil
}

func (r *RequestRepo) Get(ctx context.Context, id uint64) (*infrasyncmodel.SyncRequest, error) {
	var req infrasyncmodel.SyncRequest
	if err := r.db.WithContext(ctx).First(&req, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &req, nil
}

func (r *RequestRepo) FindActive(ctx context.Context, targetType string, targetID uint64) (*infrasyncmodel.SyncRequest, error) {
	var req infrasyncmodel.SyncRequest
	err := r.db.WithContext(ctx).
		Where("target_type = ? AND target_id = ? AND status IN ?", targetType, targetID,
			[]string{infrasyncmodel.RequestStatusPending, infrasyncmodel.RequestStatusRunning}).
		Order("id DESC").
		First(&req).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &req, nil
}

func (r *RequestRepo) LatestByTargets(ctx context.Context, targetType string, targetIDs []uint64) (map[uint64]*infrasyncmodel.SyncRequest, error) {
	out := make(map[uint64]*infrasyncmodel.SyncRequest, len(targetIDs))
	if len(targetIDs) == 0 {
		return out, nil
	}
	var rows []infrasyncmodel.SyncRequest
	if err := r.db.WithContext(ctx).
		Where("target_type = ? AND target_id IN ?", targetType, targetIDs).
		Order("id DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		row := rows[i]
		if _, exists := out[row.TargetID]; exists {
			continue
		}
		out[row.TargetID] = &row
	}
	return out, nil
}

const staleClaimAfter = 10 * time.Minute

// Claim atomically moves the oldest pending request to running. Stale running
// rows (for example after a connector crash) are returned to pending first.
func (r *RequestRepo) Claim(ctx context.Context, connectorID string, now time.Time) (*infrasyncmodel.SyncRequest, error) {
	now = now.UTC()
	var claimed *infrasyncmodel.SyncRequest
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		staleBefore := now.Add(-staleClaimAfter)
		if err := tx.Model(&infrasyncmodel.SyncRequest{}).
			Where("status = ? AND claimed_at IS NOT NULL AND claimed_at < ?", infrasyncmodel.RequestStatusRunning, staleBefore).
			Updates(map[string]any{
				"status":     infrasyncmodel.RequestStatusPending,
				"claimed_by": "",
				"claimed_at": nil,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}
		for attempt := 0; attempt < 8; attempt++ {
			var req infrasyncmodel.SyncRequest
			err := tx.Where("status = ?", infrasyncmodel.RequestStatusPending).
				Order("id ASC").
				First(&req).Error
			if err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return nil
				}
				return err
			}
			res := tx.Model(&infrasyncmodel.SyncRequest{}).
				Where("id = ? AND status = ?", req.ID, infrasyncmodel.RequestStatusPending).
				Updates(map[string]any{
					"status":     infrasyncmodel.RequestStatusRunning,
					"claimed_by": connectorID,
					"claimed_at": now,
					"updated_at": now,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				continue
			}
			req.Status = infrasyncmodel.RequestStatusRunning
			req.ClaimedBy = connectorID
			claimedAt := now
			req.ClaimedAt = &claimedAt
			req.UpdatedAt = now
			claimed = &req
			return nil
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (r *RequestRepo) Complete(ctx context.Context, id uint64, connectorID, status, message, batchID string, ciID *uint64, now time.Time) (*infrasyncmodel.SyncRequest, error) {
	now = now.UTC()
	var updated *infrasyncmodel.SyncRequest
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var req infrasyncmodel.SyncRequest
		if err := tx.First(&req, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errs.ErrNotFound
			}
			return err
		}
		if req.Status != infrasyncmodel.RequestStatusRunning {
			return errs.ErrConflict
		}
		if strings.TrimSpace(req.ClaimedBy) != "" && connectorID != "" && req.ClaimedBy != connectorID {
			return errs.ErrConflict
		}
		res := tx.Model(&infrasyncmodel.SyncRequest{}).
			Where("id = ? AND status = ?", id, infrasyncmodel.RequestStatusRunning).
			Updates(map[string]any{
				"status":      status,
				"message":     message,
				"batch_id":    batchID,
				"ci_id":       ciID,
				"finished_at": now,
				"updated_at":  now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errs.ErrConflict
		}
		req.Status = status
		req.Message = message
		req.BatchID = batchID
		req.CIID = ciID
		finished := now
		req.FinishedAt = &finished
		req.UpdatedAt = now
		updated = &req
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// TargetResolver resolves local rows to stable source identities without
// crossing into other manager data packages.
type TargetResolver struct {
	db *gorm.DB
}

func NewTargetResolver(db *gorm.DB) *TargetResolver { return &TargetResolver{db: db} }

var _ biz.TargetResolver = (*TargetResolver)(nil)

func (r *TargetResolver) Resolve(ctx context.Context, targetType string, targetID uint64) (string, string, error) {
	if r == nil || r.db == nil {
		return "", "", errs.ErrNotWiredYet
	}
	switch targetType {
	case infrasyncmodel.TargetDevice:
		var row struct {
			Fingerprint string `gorm:"column:fingerprint"`
			Name        string `gorm:"column:name"`
			Hostname    string `gorm:"column:hostname"`
		}
		err := r.db.WithContext(ctx).Table("devices").
			Select("fingerprint, name, hostname").
			Where("id = ? AND delete_marker = 0", targetID).
			Take(&row).Error
		if err != nil {
			return "", "", mapNotFound(err)
		}
		if strings.TrimSpace(row.Fingerprint) == "" {
			return "", "", errs.ErrInvalid
		}
		name := row.Name
		if strings.TrimSpace(name) == "" {
			name = row.Hostname
		}
		return biz.DeviceSourceID(row.Fingerprint), name, nil
	case infrasyncmodel.TargetNetworkDevice:
		var row struct {
			Fingerprint string `gorm:"column:fingerprint"`
			Name        string `gorm:"column:name"`
			Hostname    string `gorm:"column:hostname"`
			SysName     string `gorm:"column:sys_name"`
		}
		err := r.db.WithContext(ctx).Table("devices").
			Select("devices.fingerprint AS fingerprint, devices.name AS name, devices.hostname AS hostname, device_network.sys_name AS sys_name").
			Joins("JOIN device_network ON device_network.device_id = devices.id").
			Where("devices.id = ? AND devices.delete_marker = 0", targetID).
			Take(&row).Error
		if err != nil {
			return "", "", mapNotFound(err)
		}
		sourceID := biz.NetworkDeviceSourceID(row.Fingerprint)
		if sourceID == "" {
			return "", "", fmt.Errorf("%w: network device has no strong network identity", errs.ErrInvalid)
		}
		name := row.Name
		if strings.TrimSpace(name) == "" {
			name = row.SysName
		}
		if strings.TrimSpace(name) == "" {
			name = row.Hostname
		}
		return sourceID, name, nil
	case infrasyncmodel.TargetK8sCluster:
		var row struct {
			UID  *string `gorm:"column:uid"`
			Name string  `gorm:"column:name"`
		}
		err := r.db.WithContext(ctx).Table("k8s_clusters").
			Select("uid, name").
			Where("id = ? AND delete_marker = 0", targetID).
			Take(&row).Error
		if err != nil {
			return "", "", mapNotFound(err)
		}
		if row.UID == nil || strings.TrimSpace(*row.UID) == "" {
			return "", "", errs.ErrInvalid
		}
		return biz.K8sClusterSourceID(strings.TrimSpace(*row.UID)), row.Name, nil
	case infrasyncmodel.TargetK8sNode:
		var row struct {
			ClusterUID *string `gorm:"column:cluster_uid"`
			NodeUID    string  `gorm:"column:node_uid"`
			NodeName   string  `gorm:"column:node_name"`
		}
		err := r.db.WithContext(ctx).Table("k8s_nodes AS nodes").
			Select("clusters.uid AS cluster_uid, nodes.node_uid AS node_uid, nodes.node_name AS node_name").
			Joins("JOIN k8s_clusters AS clusters ON clusters.id = nodes.cluster_id AND clusters.delete_marker = 0").
			Where("nodes.id = ?", targetID).
			Take(&row).Error
		if err != nil {
			return "", "", mapNotFound(err)
		}
		if row.ClusterUID == nil || strings.TrimSpace(*row.ClusterUID) == "" || strings.TrimSpace(row.NodeUID) == "" {
			return "", "", errs.ErrInvalid
		}
		return biz.K8sNodeSourceID(strings.TrimSpace(*row.ClusterUID), strings.TrimSpace(row.NodeUID)), row.NodeName, nil
	default:
		return "", "", errs.ErrInvalid
	}
}

func mapNotFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errs.ErrNotFound
	}
	return err
}
