// Package store is the GORM-backed implementation of biz/infrasync.Repo.
// It reads the existing devices, k8s_clusters and k8s_nodes tables without
// changing their schema.
package store

import (
	"context"
	"time"

	"gorm.io/gorm"

	biz "github.com/abelit/nexus-hilbert/internal/manager/biz/infrasync"
	devicemodel "github.com/abelit/nexus-hilbert/internal/manager/model/device"
	k8smodel "github.com/abelit/nexus-hilbert/internal/manager/model/k8s"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

// Repo is the GORM-backed biz/infrasync.Repo.
type Repo struct {
	db *gorm.DB
}

// NewRepo constructs the repo around an opened *gorm.DB.
func NewRepo(db *gorm.DB) *Repo { return &Repo{db: db} }

var _ biz.Repo = (*Repo)(nil)

// deviceScope includes live rows and tombstones, except tombstones shadowed
// by a live row with the same fingerprint.
func (r *Repo) deviceScope(ctx context.Context) *gorm.DB {
	return dbx.WithContext(ctx, r.db).Unscoped().Model(&devicemodel.Device{}).
		Where("devices.delete_marker = 0 OR NOT EXISTS (" +
			"SELECT 1 FROM devices live WHERE live.fingerprint = devices.fingerprint AND live.delete_marker = 0)")
}

// ListDevices lists devices by id after afterID, including tombstone rows.
func (r *Repo) ListDevices(ctx context.Context, afterID uint64, limit int) ([]biz.DeviceRecord, int64, error) {
	var total int64
	if err := r.deviceScope(ctx).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	q := r.deviceScope(ctx).Where("devices.id > ?", afterID).Order("devices.id ASC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []devicemodel.Device
	if err := q.Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]biz.DeviceRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, biz.DeviceRecord{
			ID:             row.ID,
			Fingerprint:    row.Fingerprint,
			Name:           row.Name,
			Description:    row.Description,
			Environment:    row.Environment,
			Hostname:       row.Hostname,
			OS:             row.OS,
			OSVersion:      row.OSVersion,
			Arch:           row.Arch,
			KernelVersion:  row.KernelVersion,
			IPAddress:      row.IPAddress,
			CPUCount:       row.CPUCount,
			MemTotalBytes:  row.MemTotalBytes,
			DiskTotalBytes: row.DiskTotalBytes,
			Roles:          row.Roles,
			UpdatedAt:      row.UpdatedAt,
			Deleted:        row.DeleteMarker != 0,
			DeletedAt:      row.DeletedAt,
		})
	}
	return out, total, nil
}

func (r *Repo) clusterScope(ctx context.Context) *gorm.DB {
	return dbx.WithContext(ctx, r.db).Unscoped().Model(&k8smodel.Cluster{}).
		Where("k8s_clusters.uid IS NOT NULL AND k8s_clusters.uid <> ''").
		Where("k8s_clusters.delete_marker = 0 OR NOT EXISTS (" +
			"SELECT 1 FROM k8s_clusters live WHERE live.uid = k8s_clusters.uid AND live.delete_marker = 0)")
}

// ListK8sClusters lists clusters with a bound UID by id after afterID,
// including tombstones not shadowed by a live row with the same UID.
func (r *Repo) ListK8sClusters(ctx context.Context, afterID uint64, limit int) ([]biz.K8sClusterRecord, int64, error) {
	var total int64
	if err := r.clusterScope(ctx).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	q := r.clusterScope(ctx).Where("k8s_clusters.id > ?", afterID).Order("k8s_clusters.id ASC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []k8smodel.Cluster
	if err := q.Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]biz.K8sClusterRecord, 0, len(rows))
	for _, row := range rows {
		uid := ""
		if row.UID != nil {
			uid = *row.UID
		}
		out = append(out, biz.K8sClusterRecord{
			ID:        row.ID,
			UID:       uid,
			Name:      row.Name,
			Version:   row.Version,
			Mode:      row.Mode,
			UpdatedAt: row.UpdatedAt,
			Deleted:   row.DeleteMarker != 0,
			DeletedAt: row.DeletedAt,
		})
	}
	return out, total, nil
}

func (r *Repo) nodeScope(ctx context.Context) *gorm.DB {
	return dbx.WithContext(ctx, r.db).Table("k8s_nodes AS nodes").
		Joins("JOIN k8s_clusters AS clusters ON clusters.id = nodes.cluster_id " +
			"AND clusters.delete_marker = 0 AND clusters.uid IS NOT NULL AND clusters.uid <> ''").
		Where("nodes.node_uid <> ''")
}

type nodeRow struct {
	ID              uint64    `gorm:"column:id"`
	ClusterUID      string    `gorm:"column:cluster_uid"`
	NodeUID         string    `gorm:"column:node_uid"`
	NodeName        string    `gorm:"column:node_name"`
	ProviderID      string    `gorm:"column:provider_id"`
	KubeletVersion  string    `gorm:"column:kubelet_version"`
	CapacityJSON    string    `gorm:"column:capacity_json"`
	AllocatableJSON string    `gorm:"column:allocatable_json"`
	UpdatedAt       time.Time `gorm:"column:updated_at"`
}

// ListK8sNodes lists live nodes of live clusters that have a bound UID.
func (r *Repo) ListK8sNodes(ctx context.Context, afterID uint64, limit int) ([]biz.K8sNodeRecord, int64, error) {
	var total int64
	if err := r.nodeScope(ctx).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	q := r.nodeScope(ctx).
		Select("nodes.id AS id, clusters.uid AS cluster_uid, nodes.node_uid AS node_uid, "+
			"nodes.node_name AS node_name, nodes.provider_id AS provider_id, "+
			"nodes.kubelet_version AS kubelet_version, nodes.capacity_json AS capacity_json, "+
			"nodes.allocatable_json AS allocatable_json, nodes.updated_at AS updated_at").
		Where("nodes.id > ?", afterID).
		Order("nodes.id ASC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []nodeRow
	if err := q.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]biz.K8sNodeRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, biz.K8sNodeRecord{
			ID:              row.ID,
			ClusterUID:      row.ClusterUID,
			NodeUID:         row.NodeUID,
			NodeName:        row.NodeName,
			ProviderID:      row.ProviderID,
			KubeletVersion:  row.KubeletVersion,
			CapacityJSON:    row.CapacityJSON,
			AllocatableJSON: row.AllocatableJSON,
			UpdatedAt:       row.UpdatedAt,
		})
	}
	return out, total, nil
}
