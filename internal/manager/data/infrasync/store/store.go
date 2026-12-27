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
			ID:                 row.ID,
			Fingerprint:        row.Fingerprint,
			Name:               row.Name,
			Description:        row.Description,
			Environment:        row.Environment,
			Hostname:           row.Hostname,
			OS:                 row.OS,
			OSVersion:          row.OSVersion,
			Arch:               row.Arch,
			KernelVersion:      row.KernelVersion,
			IPAddress:          row.IPAddress,
			CPUCount:           row.CPUCount,
			MemTotalBytes:      row.MemTotalBytes,
			DiskTotalBytes:     row.DiskTotalBytes,
			Roles:              row.Roles,
			HostKind:           row.HostKind,
			KindEvidenceSource: row.KindEvidenceSource,
			KindObservedAt:     row.KindObservedAt,
			KindConfidence:     row.KindConfidence,
			UpdatedAt:          row.UpdatedAt,
			Deleted:            row.DeleteMarker != 0,
			DeletedAt:          row.DeletedAt,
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
	HostFingerprint string    `gorm:"column:host_fingerprint"`
	UpdatedAt       time.Time `gorm:"column:updated_at"`
}

// ListK8sNodes lists live nodes of live clusters that have a bound UID.
func (r *Repo) ListK8sNodes(ctx context.Context, afterID uint64, limit int) ([]biz.K8sNodeRecord, int64, error) {
	var total int64
	if err := r.nodeScope(ctx).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	q := r.nodeScope(ctx).
		Joins("LEFT JOIN devices AS host_devices ON host_devices.id = nodes.device_id AND host_devices.delete_marker = 0").
		Select("nodes.id AS id, clusters.uid AS cluster_uid, nodes.node_uid AS node_uid, "+
			"nodes.node_name AS node_name, nodes.provider_id AS provider_id, "+
			"nodes.kubelet_version AS kubelet_version, nodes.capacity_json AS capacity_json, "+
			"nodes.allocatable_json AS allocatable_json, COALESCE(host_devices.fingerprint, '') AS host_fingerprint, "+
			"nodes.updated_at AS updated_at").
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
			HostFingerprint: row.HostFingerprint,
			UpdatedAt:       row.UpdatedAt,
		})
	}
	return out, total, nil
}

type networkDeviceRow struct {
	ID                 uint64     `gorm:"column:id"`
	Fingerprint        string     `gorm:"column:fingerprint"`
	Name               string     `gorm:"column:name"`
	Description        string     `gorm:"column:description"`
	Environment        *string    `gorm:"column:environment"`
	Hostname           string     `gorm:"column:hostname"`
	IPAddress          string     `gorm:"column:ip_address"`
	Roles              uint8      `gorm:"column:roles"`
	DeviceKind         string     `gorm:"column:device_kind"`
	Vendor             string     `gorm:"column:vendor"`
	Model              string     `gorm:"column:model"`
	SerialNumber       string     `gorm:"column:serial_number"`
	ManagementAddress  string     `gorm:"column:management_address"`
	SysName            string     `gorm:"column:sys_name"`
	SysDescription     string     `gorm:"column:sys_description"`
	SnmpEngineID       string     `gorm:"column:snmp_engine_id"`
	LldpChassisID      string     `gorm:"column:lldp_chassis_id"`
	LldpChassisSubtype string     `gorm:"column:lldp_chassis_subtype"`
	BridgeBaseMAC      string     `gorm:"column:bridge_base_mac"`
	UpdatedAt          time.Time  `gorm:"column:updated_at"`
	ProfileUpdatedAt   time.Time  `gorm:"column:profile_updated_at"`
	DeleteMarker       int64      `gorm:"column:delete_marker"`
	DeletedAt          *time.Time `gorm:"column:deleted_at"`
}

func (r *Repo) networkDeviceScope(ctx context.Context) *gorm.DB {
	return r.deviceScope(ctx).
		Joins("JOIN device_network ON device_network.device_id = devices.id")
}

// ListNetworkDevices lists promoted network devices (including tombstones)
// joined with their durable device_network profile.
func (r *Repo) ListNetworkDevices(ctx context.Context, afterID uint64, limit int) ([]biz.NetworkDeviceRecord, int64, error) {
	var total int64
	if err := r.networkDeviceScope(ctx).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	q := r.networkDeviceScope(ctx).
		Select("devices.id AS id, devices.fingerprint AS fingerprint, devices.name AS name, "+
			"devices.description AS description, devices.environment AS environment, "+
			"devices.hostname AS hostname, devices.ip_address AS ip_address, devices.roles AS roles, "+
			"device_network.device_kind AS device_kind, device_network.vendor AS vendor, "+
			"device_network.model AS model, device_network.serial_number AS serial_number, "+
			"device_network.management_address AS management_address, device_network.sys_name AS sys_name, "+
			"device_network.sys_description AS sys_description, device_network.snmp_engine_id AS snmp_engine_id, "+
			"device_network.lldp_chassis_id AS lldp_chassis_id, "+
			"device_network.lldp_chassis_subtype AS lldp_chassis_subtype, "+
			"device_network.bridge_base_mac AS bridge_base_mac, devices.updated_at AS updated_at, "+
			"device_network.updated_at AS profile_updated_at, devices.delete_marker AS delete_marker, "+
			"devices.deleted_at AS deleted_at").
		Where("devices.id > ?", afterID).
		Order("devices.id ASC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []networkDeviceRow
	if err := q.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]biz.NetworkDeviceRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, biz.NetworkDeviceRecord{
			ID: row.ID, Fingerprint: row.Fingerprint, Name: row.Name, Description: row.Description,
			Environment: row.Environment, Hostname: row.Hostname, IPAddress: row.IPAddress, Roles: row.Roles,
			DeviceKind: row.DeviceKind, Vendor: row.Vendor, Model: row.Model, SerialNumber: row.SerialNumber,
			ManagementAddress: row.ManagementAddress, SysName: row.SysName, SysDescription: row.SysDescription,
			SnmpEngineID: row.SnmpEngineID, LldpChassisID: row.LldpChassisID,
			LldpChassisSubtype: row.LldpChassisSubtype, BridgeBaseMAC: row.BridgeBaseMAC,
			UpdatedAt: row.UpdatedAt, ProfileUpdatedAt: row.ProfileUpdatedAt,
			Deleted: row.DeleteMarker != 0, DeletedAt: row.DeletedAt,
		})
	}
	return out, total, nil
}

// LookupK8sNodeSources resolves devices that are linked to live Kubernetes
// node rows back to the k8s_node projection identity. The first node by id
// wins when a device is linked more than once.
func (r *Repo) LookupK8sNodeSources(ctx context.Context, deviceIDs []uint64) (map[uint64]biz.K8sNodeSource, error) {
	out := map[uint64]biz.K8sNodeSource{}
	if len(deviceIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		DeviceID   uint64 `gorm:"column:device_id"`
		NodeID     uint64 `gorm:"column:node_id"`
		ClusterUID string `gorm:"column:cluster_uid"`
		NodeUID    string `gorm:"column:node_uid"`
	}
	if err := dbx.WithContext(ctx, r.db).Table("k8s_nodes AS n").
		Select("n.device_id AS device_id, n.id AS node_id, c.uid AS cluster_uid, n.node_uid AS node_uid").
		Joins("JOIN k8s_clusters AS c ON c.id = n.cluster_id AND c.delete_marker = 0 AND c.uid IS NOT NULL AND c.uid <> ''").
		Where("n.device_id IN ? AND n.device_id IS NOT NULL AND n.node_uid <> ''", deviceIDs).
		Order("n.id ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if _, exists := out[row.DeviceID]; exists {
			continue
		}
		sourceID := biz.K8sNodeSourceID(row.ClusterUID, row.NodeUID)
		if sourceID == "" {
			continue
		}
		out[row.DeviceID] = biz.K8sNodeSource{NodeID: row.NodeID, SourceID: sourceID}
	}
	return out, nil
}
