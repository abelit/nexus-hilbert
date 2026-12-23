// Package infrasync holds manager-side persistence entities for the
// infrastructure → CMDB sync control plane.
package infrasync

import "time"

// Manual sync request statuses.
const (
	RequestStatusPending   = "pending"
	RequestStatusRunning   = "running"
	RequestStatusSucceeded = "succeeded"
	RequestStatusDryRun    = "dry_run"
	RequestStatusConflict  = "conflict"
	RequestStatusRejected  = "rejected"
	RequestStatusFailed    = "failed"
)

// Target types accepted by manual sync requests.
const (
	TargetDevice        = "device"
	TargetNetworkDevice = "network_device"
	TargetK8sCluster    = "k8s_cluster"
	TargetK8sNode       = "k8s_node"
)

// SyncRequest is one operator-triggered single-entity projection request. The
// connector claims pending rows, applies one projection batch and reports the
// terminal outcome back here. Rows are append-only history (finished rows are
// never deleted), so the UI can show the latest request alongside the CMDB
// identity state.
type SyncRequest struct {
	ID               uint64     `gorm:"primaryKey;autoIncrement"`
	TargetType       string     `gorm:"column:target_type;size:32;not null;index:idx_infra_sync_requests_target,priority:1"`
	TargetID         uint64     `gorm:"column:target_id;not null;index:idx_infra_sync_requests_target,priority:2"`
	SourceID         string     `gorm:"column:source_id;size:128;not null;default:''"`
	TargetName       string     `gorm:"column:target_name;size:255;not null;default:''"`
	Status           string     `gorm:"column:status;size:16;not null;default:'pending';index:idx_infra_sync_requests_status"`
	RequestedBy      uint64     `gorm:"column:requested_by;not null;default:0"`
	RequestedByEmail string     `gorm:"column:requested_by_email;size:255;not null;default:''"`
	RequestedAt      time.Time  `gorm:"column:requested_at;not null"`
	ClaimedAt        *time.Time `gorm:"column:claimed_at"`
	ClaimedBy        string     `gorm:"column:claimed_by;size:128;not null;default:''"`
	FinishedAt       *time.Time `gorm:"column:finished_at"`
	Message          string     `gorm:"column:message;size:1024;not null;default:''"`
	BatchID          string     `gorm:"column:batch_id;size:128;not null;default:''"`
	CIID             *uint64    `gorm:"column:ci_id"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
}

func (SyncRequest) TableName() string { return "infra_sync_requests" }
