// Package infrasync is the manager-side read model for infrastructure sync.
// It exposes stable source identities, revisions and tombstones for devices
// and Kubernetes clusters/nodes without leaking runtime or credential fields.
package infrasync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	devicemodel "github.com/abelit/nexus-hilbert/internal/manager/model/device"
)

// Entity names returned in SnapshotPage.Entity. They align with the CMDB
// source_entity_type vocabulary.
const (
	EntityDevice        = "device"
	EntityNetworkDevice = "network_device"
	EntityK8sCluster    = "k8s_cluster"
	EntityK8sNode       = "k8s_node"
)

// Snapshot page size bounds. The usecase clamps caller limits into this range.
const (
	DefaultSnapshotLimit = 100
	MaxSnapshotLimit     = 500
)

// DeviceRecord is the persistence-neutral device row needed by the snapshot.
type DeviceRecord struct {
	ID                 uint64
	Fingerprint        string
	Name               string
	Description        string
	Environment        *string
	Hostname           string
	OS                 string
	OSVersion          string
	Arch               string
	KernelVersion      string
	IPAddress          string
	CPUCount           int
	MemTotalBytes      uint64
	DiskTotalBytes     uint64
	Roles              uint8
	HostKind           string
	KindEvidenceSource string
	KindObservedAt     *time.Time
	KindConfidence     *float64
	UpdatedAt          time.Time
	Deleted            bool
	DeletedAt          *time.Time
}

// NetworkDeviceRecord is the persistence-neutral network device row: the shared
// device row plus its durable device_network profile.
type NetworkDeviceRecord struct {
	ID                 uint64
	Fingerprint        string
	Name               string
	Description        string
	Environment        *string
	Hostname           string
	IPAddress          string
	Roles              uint8
	DeviceKind         string
	Vendor             string
	Model              string
	SerialNumber       string
	ManagementAddress  string
	SysName            string
	SysDescription     string
	SnmpEngineID       string
	LldpChassisID      string
	LldpChassisSubtype string
	BridgeBaseMAC      string
	UpdatedAt          time.Time
	ProfileUpdatedAt   time.Time
	Deleted            bool
	DeletedAt          *time.Time
}

// K8sClusterRecord is the persistence-neutral cluster row needed by the snapshot.
type K8sClusterRecord struct {
	ID        uint64
	UID       string
	Name      string
	Version   string
	Mode      string
	UpdatedAt time.Time
	Deleted   bool
	DeletedAt *time.Time
}

// K8sNodeRecord is the persistence-neutral node row needed by the snapshot.
type K8sNodeRecord struct {
	ID              uint64
	ClusterUID      string
	NodeUID         string
	NodeName        string
	ProviderID      string
	KubeletVersion  string
	CapacityJSON    string
	AllocatableJSON string
	HostFingerprint string
	UpdatedAt       time.Time
}

// SnapshotItem is one entity in a snapshot page.
type SnapshotItem struct {
	SourceID   string
	Revision   string
	ObservedAt time.Time
	Deleted    bool
	DeletedAt  *time.Time
	Values     map[string]any
	// References carry same-source relation targets keyed by target model
	// (for example "host" -> device source id). They are not CI attributes.
	References map[string]string
}

// SnapshotPage is a cursor-paginated snapshot page.
type SnapshotPage struct {
	Entity     string
	SnapshotAt time.Time
	Items      []SnapshotItem
	NextCursor string
	Total      int64
}

// Repo supplies raw entity rows and a filtered total. limit is a fetch cap;
// callers request limit+1 to detect whether another page exists.
type Repo interface {
	ListDevices(ctx context.Context, afterID uint64, limit int) ([]DeviceRecord, int64, error)
	ListNetworkDevices(ctx context.Context, afterID uint64, limit int) ([]NetworkDeviceRecord, int64, error)
	ListK8sClusters(ctx context.Context, afterID uint64, limit int) ([]K8sClusterRecord, int64, error)
	ListK8sNodes(ctx context.Context, afterID uint64, limit int) ([]K8sNodeRecord, int64, error)
}

// Usecase builds snapshot pages from the repo.
type Usecase struct {
	repo Repo
	now  func() time.Time
}

// NewUsecase builds the snapshot usecase.
func NewUsecase(repo Repo) *Usecase {
	return &Usecase{
		repo: repo,
		now:  func() time.Time { return time.Now().UTC() },
	}
}

// SnapshotDevices returns one page of devices, including tombstones.
func (u *Usecase) SnapshotDevices(ctx context.Context, cursor uint64, limit int) (*SnapshotPage, error) {
	snapshotAt := u.now().UTC()
	effective := normalizeLimit(limit)
	records, total, err := u.repo.ListDevices(ctx, cursor, effective+1)
	if err != nil {
		return nil, err
	}
	records, next := trimPage(records, effective)
	items := make([]SnapshotItem, 0, len(records))
	for _, rec := range records {
		observed := observedAt(rec.UpdatedAt, rec.Deleted, rec.DeletedAt)
		values := map[string]any{
			"name":             rec.Name,
			"description":      rec.Description,
			"hostname":         rec.Hostname,
			"os":               rec.OS,
			"os_version":       rec.OSVersion,
			"arch":             rec.Arch,
			"kernel_version":   rec.KernelVersion,
			"ip_address":       rec.IPAddress,
			"cpu_count":        rec.CPUCount,
			"mem_total_bytes":  rec.MemTotalBytes,
			"disk_total_bytes": rec.DiskTotalBytes,
			"roles":            devicemodel.DecodeRoles(rec.Roles),
		}
		if rec.Environment != nil {
			values["environment"] = *rec.Environment
		}
		if rec.HostKind != "" {
			values["host_kind"] = rec.HostKind
			if rec.KindEvidenceSource != "" {
				values["kind_evidence_source"] = rec.KindEvidenceSource
			}
			if rec.KindObservedAt != nil {
				values["kind_observed_at"] = rec.KindObservedAt.UTC()
			}
			if rec.KindConfidence != nil {
				values["kind_confidence"] = *rec.KindConfidence
			}
		}
		items = append(items, SnapshotItem{
			SourceID:   DeviceSourceID(rec.Fingerprint),
			Revision:   revision(observed),
			ObservedAt: observed,
			Deleted:    rec.Deleted,
			DeletedAt:  deletedAt(rec.Deleted, rec.DeletedAt),
			Values:     values,
		})
	}
	return &SnapshotPage{
		Entity:     EntityDevice,
		SnapshotAt: snapshotAt,
		Items:      items,
		NextCursor: next,
		Total:      total,
	}, nil
}

// SnapshotNetworkDevices returns one page of promoted network devices and
// their static profile fields. Weakly identified devices (no strong fingerprint)
// are included with an empty SourceID so the connector skips them rather than
// silently merging on an address or name.
func (u *Usecase) SnapshotNetworkDevices(ctx context.Context, cursor uint64, limit int) (*SnapshotPage, error) {
	snapshotAt := u.now().UTC()
	effective := normalizeLimit(limit)
	records, total, err := u.repo.ListNetworkDevices(ctx, cursor, effective+1)
	if err != nil {
		return nil, err
	}
	records, next := trimPage(records, effective)
	items := make([]SnapshotItem, 0, len(records))
	for _, rec := range records {
		updated := rec.UpdatedAt
		if rec.ProfileUpdatedAt.After(updated) {
			updated = rec.ProfileUpdatedAt
		}
		observed := observedAt(updated, rec.Deleted, rec.DeletedAt)
		values := map[string]any{
			"name":                 rec.Name,
			"description":          rec.Description,
			"hostname":             rec.Hostname,
			"ip_address":           rec.IPAddress,
			"roles":                devicemodel.DecodeRoles(rec.Roles),
			"device_kind":          rec.DeviceKind,
			"vendor":               rec.Vendor,
			"model":                rec.Model,
			"serial_number":        rec.SerialNumber,
			"management_address":   rec.ManagementAddress,
			"sys_name":             rec.SysName,
			"sys_description":      rec.SysDescription,
			"snmp_engine_id":       rec.SnmpEngineID,
			"lldp_chassis_id":      rec.LldpChassisID,
			"lldp_chassis_subtype": rec.LldpChassisSubtype,
			"bridge_base_mac":      rec.BridgeBaseMAC,
		}
		if rec.Environment != nil {
			values["environment"] = *rec.Environment
		}
		items = append(items, SnapshotItem{
			SourceID:   NetworkDeviceSourceID(rec.Fingerprint),
			Revision:   revision(observed),
			ObservedAt: observed,
			Deleted:    rec.Deleted,
			DeletedAt:  deletedAt(rec.Deleted, rec.DeletedAt),
			Values:     values,
		})
	}
	return &SnapshotPage{
		Entity:     EntityNetworkDevice,
		SnapshotAt: snapshotAt,
		Items:      items,
		NextCursor: next,
		Total:      total,
	}, nil
}

// SnapshotK8sClusters returns one page of Kubernetes clusters, including tombstones.
func (u *Usecase) SnapshotK8sClusters(ctx context.Context, cursor uint64, limit int) (*SnapshotPage, error) {
	snapshotAt := u.now().UTC()
	effective := normalizeLimit(limit)
	records, total, err := u.repo.ListK8sClusters(ctx, cursor, effective+1)
	if err != nil {
		return nil, err
	}
	records, next := trimPage(records, effective)
	items := make([]SnapshotItem, 0, len(records))
	for _, rec := range records {
		observed := observedAt(rec.UpdatedAt, rec.Deleted, rec.DeletedAt)
		items = append(items, SnapshotItem{
			SourceID:   rec.UID,
			Revision:   revision(observed),
			ObservedAt: observed,
			Deleted:    rec.Deleted,
			DeletedAt:  deletedAt(rec.Deleted, rec.DeletedAt),
			Values: map[string]any{
				"cluster_uid": rec.UID,
				"name":        rec.Name,
				"version":     rec.Version,
				"mode":        rec.Mode,
			},
		})
	}
	return &SnapshotPage{
		Entity:     EntityK8sCluster,
		SnapshotAt: snapshotAt,
		Items:      items,
		NextCursor: next,
		Total:      total,
	}, nil
}

// SnapshotK8sNodes returns one page of live Kubernetes nodes whose cluster
// has a bound UID.
func (u *Usecase) SnapshotK8sNodes(ctx context.Context, cursor uint64, limit int) (*SnapshotPage, error) {
	snapshotAt := u.now().UTC()
	effective := normalizeLimit(limit)
	records, total, err := u.repo.ListK8sNodes(ctx, cursor, effective+1)
	if err != nil {
		return nil, err
	}
	records, next := trimPage(records, effective)
	items := make([]SnapshotItem, 0, len(records))
	for _, rec := range records {
		observed := rec.UpdatedAt.UTC()
		item := SnapshotItem{
			SourceID:   K8sNodeSourceID(rec.ClusterUID, rec.NodeUID),
			Revision:   revision(observed),
			ObservedAt: observed,
			Values: map[string]any{
				"cluster_uid":      rec.ClusterUID,
				"node_uid":         rec.NodeUID,
				"node_name":        rec.NodeName,
				"provider_id":      rec.ProviderID,
				"kubelet_version":  rec.KubeletVersion,
				"capacity_json":    rec.CapacityJSON,
				"allocatable_json": rec.AllocatableJSON,
			},
		}
		if fp := strings.TrimSpace(rec.HostFingerprint); fp != "" {
			item.References = map[string]string{"host": DeviceSourceID(fp)}
		}
		items = append(items, item)
	}
	return &SnapshotPage{
		Entity:     EntityK8sNode,
		SnapshotAt: snapshotAt,
		Items:      items,
		NextCursor: next,
		Total:      total,
	}, nil
}

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return DefaultSnapshotLimit
	}
	if limit > MaxSnapshotLimit {
		return MaxSnapshotLimit
	}
	return limit
}

// trimPage keeps at most limit records. When the repo returned an extra row,
// the last kept row's ID becomes the next cursor.
func trimPage[T interface {
	DeviceRecord | NetworkDeviceRecord | K8sClusterRecord | K8sNodeRecord
}](records []T, limit int) ([]T, string) {
	if len(records) <= limit {
		return records, ""
	}
	records = records[:limit]
	return records, strconv.FormatUint(recordID(records[len(records)-1]), 10)
}

func recordID[T interface {
	DeviceRecord | NetworkDeviceRecord | K8sClusterRecord | K8sNodeRecord
}](rec T) uint64 {
	switch v := any(rec).(type) {
	case DeviceRecord:
		return v.ID
	case NetworkDeviceRecord:
		return v.ID
	case K8sClusterRecord:
		return v.ID
	case K8sNodeRecord:
		return v.ID
	default:
		return 0
	}
}

// DeviceSourceID derives the stable manager source identifier for a device
// fingerprint. The same derivation is used by snapshots and manual requests.
func DeviceSourceID(fingerprint string) string {
	sum := sha256.Sum256([]byte("device:" + fingerprint))
	return hex.EncodeToString(sum[:])
}

func observedAt(updatedAt time.Time, deleted bool, deletedAt *time.Time) time.Time {
	if deleted && deletedAt != nil {
		return deletedAt.UTC()
	}
	return updatedAt.UTC()
}

func revision(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }

func deletedAt(deleted bool, at *time.Time) *time.Time {
	if !deleted || at == nil {
		return nil
	}
	utc := at.UTC()
	return &utc
}

// NetworkDeviceSourceID derives the stable source identifier for a promoted
// network device. Only a strong promoted fingerprint ("network-identity:...")
// qualifies; candidate ids or weak address/name identity return an empty id.
func NetworkDeviceSourceID(fingerprint string) string {
	fingerprint = strings.TrimSpace(fingerprint)
	if !strings.HasPrefix(fingerprint, "network-identity:") || len(fingerprint) <= len("network-identity:") {
		return ""
	}
	sum := sha256.Sum256([]byte("network_device:" + fingerprint))
	return hex.EncodeToString(sum[:])
}

// K8sClusterSourceID is the source identifier of a Kubernetes cluster (its UID).
func K8sClusterSourceID(uid string) string { return uid }

// K8sNodeSourceID is the source identifier of a Kubernetes node. It returns
// an empty string when either identifier is missing so callers never query
// CMDB for a placeholder source identity.
func K8sNodeSourceID(clusterUID, nodeUID string) string {
	if strings.TrimSpace(clusterUID) == "" || strings.TrimSpace(nodeUID) == "" {
		return ""
	}
	return clusterUID + "/" + nodeUID
}
