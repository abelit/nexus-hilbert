package ci

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Semantic errors for the host/platform/cluster models and their relations.
// They wrap errs.ErrInvalid so HTTP handlers answer 400 deterministically.
var (
	ErrHostSemantics     = fmt.Errorf("%w: invalid host semantics", errs.ErrInvalid)
	ErrPlatformSemantics = fmt.Errorf("%w: invalid platform semantics", errs.ErrInvalid)
	ErrClusterSemantics  = fmt.Errorf("%w: invalid cluster semantics", errs.ErrInvalid)
	ErrRelationSemantics = fmt.Errorf("%w: invalid relation semantics", errs.ErrInvalid)
)

// SemanticWriteMode tells validation whether the write is a create (required
// kind/type must be present) or an update/patch (only supplied/inherited state
// is checked).
type SemanticWriteMode int

const (
	SemanticWriteCreate SemanticWriteMode = iota
	SemanticWriteUpdate
	SemanticWriteProjection
)

// Controlled values for the host/platform/cluster models.
var (
	hostKinds = map[string]bool{
		"physical_server": true, "virtual_machine": true, "cloud_instance": true,
	}
	tenancies = map[string]bool{
		"shared": true, "dedicated_host": true, "bare_metal": true,
	}
	hypervisorTypes = map[string]bool{
		"kvm": true, "vmware": true, "hyperv": true, "xen": true, "hci": true, "other": true,
	}
	platformTypes = map[string]bool{
		"bare_metal": true, "virtualization": true, "hci": true,
		"private_cloud": true, "public_cloud": true, "other": true,
	}
	clusterTypes = map[string]bool{
		"virtualization": true, "hci": true, "kubernetes": true, "database": true, "other": true,
	}
)

// ValidateEntitySemantics validates the AIOps cross-field rules of one CI
// write. It is pure so ordinary writes, imports and projections all call the
// same decision. Models without the target attributes are left alone: a
// deployment may keep legacy host models until it adopts the new contract.
func ValidateEntitySemantics(set *AttributeSet, values map[model.ID]any, mode SemanticWriteMode) error {
	if set == nil {
		return nil
	}
	switch set.Type.Name {
	case "service_endpoint":
		return checkIntegerRange(set, values, "listen_port", 1, 65535)
	case "deployment_group":
		return checkIntegerRange(set, values, "min_ready", 0, math.MaxInt32)
	case "monitor_target":
		return checkIntegerRange(set, values, "refresh_seconds", 1, math.MaxInt32)
	case "slo":
		return checkIntegerRange(set, values, "window_seconds", 1, math.MaxInt32)
	case "message_topic":
		return checkIntegerRange(set, values, "partition_count", 1, math.MaxInt32)
	case "host":
		return validateHostSemantics(set, values, mode)
	case "platform":
		return validatePlatformSemantics(set, values, mode)
	case "cluster":
		return validateClusterSemantics(set, values, mode)
	default:
		return nil
	}
}

func checkIntegerRange(set *AttributeSet, values map[model.ID]any, name string, min, max int) error {
	if raw, ok := fieldValue(set, values, name); ok {
		n, valid := numericValue(raw)
		if !valid || n != math.Trunc(n) || n < float64(min) || n > float64(max) {
			return fmt.Errorf("%w: %s must be an integer between %d and %d", errs.ErrInvalid, name, min, max)
		}
	}
	return nil
}

func validateHostSemantics(set *AttributeSet, values map[model.ID]any, mode SemanticWriteMode) error {
	if !hasAttribute(set, AttrHostKind) {
		return nil
	}
	kindRaw, kindPresent := fieldValue(set, values, AttrHostKind)
	kind := strings.TrimSpace(fmt.Sprint(kindRaw))
	if !kindPresent {
		if mode == SemanticWriteCreate || mode == SemanticWriteProjection {
			return fmt.Errorf("%w: host_kind is required", ErrHostSemantics)
		}
		if _, supplied := rawFieldValue(set, values, AttrHostKind); supplied {
			return fmt.Errorf("%w: host_kind must not be empty", ErrHostSemantics)
		}
		kind = ""
	} else if !hostKinds[kind] {
		return fmt.Errorf("%w: host_kind %q is not allowed", ErrHostSemantics, kind)
	}

	tenancy := ""
	if tenancyRaw, tenancyPresent := fieldValue(set, values, AttrTenancy); tenancyPresent {
		tenancy = strings.TrimSpace(fmt.Sprint(tenancyRaw))
		if !tenancies[tenancy] {
			return fmt.Errorf("%w: tenancy %q is not allowed", ErrHostSemantics, tenancy)
		}
	}

	if hypervisorRaw, present := fieldValue(set, values, AttrHypervisorType); present {
		hypervisor := strings.TrimSpace(fmt.Sprint(hypervisorRaw))
		if !hypervisorTypes[hypervisor] {
			return fmt.Errorf("%w: hypervisor_type %q is not allowed (cloud is a platform_type, not a hypervisor_type)", ErrHostSemantics, hypervisor)
		}
	}

	if raw, present := fieldValue(set, values, AttrKindConfidence); present {
		confidence, ok := numericValue(raw)
		if !ok || math.IsNaN(confidence) || confidence < 0 || confidence > 1 {
			return fmt.Errorf("%w: kind_confidence must be a number in [0,1]", ErrHostSemantics)
		}
	}
	if raw, present := fieldValue(set, values, AttrKindObservedAt); present {
		if !validTimeValue(raw) {
			return fmt.Errorf("%w: kind_observed_at must be a timestamp", ErrHostSemantics)
		}
	}

	if kind == "" {
		return nil
	}

	switch kind {
	case "physical_server":
		if tenancy == "shared" {
			return fmt.Errorf("%w: physical_server cannot use tenancy=shared", ErrHostSemantics)
		}
		if tenancy == "bare_metal" || tenancy == "dedicated_host" {
			if hasAttribute(set, "cloud_provider") && strings.TrimSpace(textField(set, values, "cloud_provider")) == "" {
				return fmt.Errorf("%w: physical_server with tenancy=%s requires cloud_provider evidence", ErrHostSemantics, tenancy)
			}
		}
		if tenancy != "bare_metal" && tenancy != "dedicated_host" {
			for _, field := range []string{"cloud_provider", "cloud_account", "instance_id", "dedicated_host_id"} {
				if strings.TrimSpace(textField(set, values, field)) != "" {
					return fmt.Errorf("%w: physical_server cloud field %s requires tenancy=bare_metal or dedicated_host", ErrHostSemantics, field)
				}
			}
		}
	case "virtual_machine":
		if tenancy != "" {
			return fmt.Errorf("%w: virtual_machine must not set tenancy", ErrHostSemantics)
		}
	case "cloud_instance":
		if tenancy == "bare_metal" {
			return fmt.Errorf("%w: cloud_instance cannot use tenancy=bare_metal", ErrHostSemantics)
		}
		if tenancy == "dedicated_host" && strings.TrimSpace(textField(set, values, "dedicated_host_id")) == "" {
			return fmt.Errorf("%w: cloud_instance with tenancy=dedicated_host requires dedicated_host_id", ErrHostSemantics)
		}
		for _, field := range []string{"cloud_provider", "cloud_account", "region", "instance_id"} {
			if hasAttribute(set, field) && strings.TrimSpace(textField(set, values, field)) == "" {
				return fmt.Errorf("%w: cloud_instance requires %s", ErrHostSemantics, field)
			}
		}
	}
	return nil
}

func validatePlatformSemantics(set *AttributeSet, values map[model.ID]any, mode SemanticWriteMode) error {
	if !hasAttribute(set, AttrPlatformType) {
		return nil
	}
	raw, present := fieldValue(set, values, AttrPlatformType)
	platformType := strings.TrimSpace(fmt.Sprint(raw))
	if !present {
		if mode == SemanticWriteCreate || mode == SemanticWriteProjection {
			return fmt.Errorf("%w: platform_type is required", ErrPlatformSemantics)
		}
		if _, supplied := rawFieldValue(set, values, AttrPlatformType); supplied {
			return fmt.Errorf("%w: platform_type must not be empty", ErrPlatformSemantics)
		}
		return nil
	}
	if !platformTypes[platformType] {
		return fmt.Errorf("%w: platform_type %q is not allowed", ErrPlatformSemantics, platformType)
	}
	if platformType == "public_cloud" {
		for _, field := range []string{"account", "region"} {
			if hasAttribute(set, field) && strings.TrimSpace(textField(set, values, field)) == "" {
				return fmt.Errorf("%w: public_cloud platform requires %s", ErrPlatformSemantics, field)
			}
		}
	}
	return nil
}

func validateClusterSemantics(set *AttributeSet, values map[model.ID]any, mode SemanticWriteMode) error {
	if !hasAttribute(set, AttrClusterType) {
		return nil
	}
	raw, present := fieldValue(set, values, AttrClusterType)
	clusterType := strings.TrimSpace(fmt.Sprint(raw))
	if !present {
		if mode == SemanticWriteCreate || mode == SemanticWriteProjection {
			return fmt.Errorf("%w: cluster_type is required", ErrClusterSemantics)
		}
		if _, supplied := rawFieldValue(set, values, AttrClusterType); supplied {
			return fmt.Errorf("%w: cluster_type must not be empty", ErrClusterSemantics)
		}
		return nil
	}
	if !clusterTypes[clusterType] {
		return fmt.Errorf("%w: cluster_type %q is not allowed", ErrClusterSemantics, clusterType)
	}
	return nil
}

// ValidateRelationSemantics checks the cross-field constraints a model-pair
// rule cannot express: host kinds, tenancy, platform kinds and physical-only
// location. It is pure and is called before the relation write transaction.
func ValidateRelationSemantics(relationTypeName, firstModel, secondModel string, firstSet, secondSet *AttributeSet, firstValues, secondValues map[model.ID]any) error {
	switch relationTypeName {
	case "POWERED_BY":
		if firstModel == "host" && secondModel == "pdu" && (!hasAttribute(firstSet, AttrHostKind) || textField(firstSet, firstValues, AttrHostKind) != "physical_server") {
			return fmt.Errorf("%w: host POWERED_BY pdu requires a physical_server", ErrRelationSemantics)
		}
	case "RUNS_ON":
		return validateRunsOnSemantics(firstModel, secondModel, firstSet, secondSet, firstValues, secondValues)
	case "DEPLOYED_TO":
		return validateDeployedToSemantics(firstModel, secondModel, firstSet, secondSet, firstValues, secondValues)
	case "HAS_MEMBER":
		if firstModel == "cluster" && secondModel == "k8s_node" {
			if hasAttribute(firstSet, AttrClusterType) {
				clusterType := strings.TrimSpace(textField(firstSet, firstValues, AttrClusterType))
				if clusterType != "kubernetes" {
					return fmt.Errorf("%w: HAS_MEMBER cluster->k8s_node requires cluster_type=kubernetes, got %q", ErrRelationSemantics, clusterType)
				}
			}
		}
		if (firstModel == "platform" || firstModel == "cluster") && secondModel == "host" {
			kind, hasAttr, err := hostKindField(secondSet, secondValues)
			if err != nil {
				return err
			}
			if hasAttr && kind != "physical_server" {
				return fmt.Errorf("%w: HAS_MEMBER target must be physical_server, got %q", ErrRelationSemantics, kind)
			}
		}
	case "HAS_LOCATION":
		if firstModel == "dcim_rack" && secondModel == "host" {
			kind, hasAttr, err := hostKindField(secondSet, secondValues)
			if err != nil {
				return err
			}
			if hasAttr && kind != "physical_server" {
				return fmt.Errorf("%w: HAS_LOCATION target must be physical_server, got %q", ErrRelationSemantics, kind)
			}
		}
	}
	return nil
}

func validateRunsOnSemantics(firstModel, secondModel string, firstSet, secondSet *AttributeSet, firstValues, secondValues map[model.ID]any) error {
	if firstModel == "host" && secondModel == "host" {
		if !hasAttribute(firstSet, AttrHostKind) && !hasAttribute(secondSet, AttrHostKind) {
			return nil // legacy deployment model without the new contract
		}
		firstKind, _, err := hostKindField(firstSet, firstValues)
		if err != nil {
			return err
		}
		if hasAttribute(firstSet, AttrHostKind) && firstKind == "" {
			return fmt.Errorf("%w: RUNS_ON source host is missing host_kind", ErrRelationSemantics)
		}
		if firstKind != "virtual_machine" && firstKind != "cloud_instance" {
			return fmt.Errorf("%w: RUNS_ON source must be virtual_machine or cloud_instance, got %q", ErrRelationSemantics, firstKind)
		}
		secondKind, _, err := hostKindField(secondSet, secondValues)
		if err != nil {
			return err
		}
		if hasAttribute(secondSet, AttrHostKind) && secondKind == "" {
			return fmt.Errorf("%w: RUNS_ON target host is missing host_kind", ErrRelationSemantics)
		}
		if secondKind != "physical_server" {
			return fmt.Errorf("%w: RUNS_ON target must be physical_server, got %q", ErrRelationSemantics, secondKind)
		}
		if firstKind == "cloud_instance" {
			tenancy := strings.TrimSpace(textField(firstSet, firstValues, AttrTenancy))
			if tenancy != "dedicated_host" {
				return fmt.Errorf("%w: cloud_instance RUNS_ON requires tenancy=dedicated_host (standard shared cloud placement is unknown)", ErrRelationSemantics)
			}
		}
		return nil
	}
	if secondModel == "host" && hasAttribute(secondSet, AttrHostKind) {
		// Non-host sources (service_instance/k8s_node) may run on any host kind,
		// but a classified target must not be an unclassified placeholder.
		if kind, _, err := hostKindField(secondSet, secondValues); err != nil {
			return err
		} else if kind == "" {
			return fmt.Errorf("%w: RUNS_ON target host is missing host_kind", ErrRelationSemantics)
		}
	}
	return nil
}

func validateDeployedToSemantics(firstModel, secondModel string, firstSet, secondSet *AttributeSet, firstValues, secondValues map[model.ID]any) error {
	if firstModel == "host" && secondModel == "platform" {
		if !hasAttribute(firstSet, AttrHostKind) && !hasAttribute(secondSet, AttrPlatformType) {
			return nil
		}
		firstKind, _, err := hostKindField(firstSet, firstValues)
		if err != nil {
			return err
		}
		if hasAttribute(firstSet, AttrHostKind) && firstKind == "" {
			return fmt.Errorf("%w: DEPLOYED_TO host is missing host_kind", ErrRelationSemantics)
		}
		platformType := strings.TrimSpace(textField(secondSet, secondValues, AttrPlatformType))
		if hasAttribute(secondSet, AttrPlatformType) && platformType == "" {
			return fmt.Errorf("%w: DEPLOYED_TO platform is missing platform_type", ErrRelationSemantics)
		}
		if platformType != "" && !platformTypes[platformType] {
			return fmt.Errorf("%w: platform_type %q is not allowed", ErrRelationSemantics, platformType)
		}
		if firstKind == "" || platformType == "" {
			return nil
		}
		switch firstKind {
		case "physical_server":
			tenancy := strings.TrimSpace(textField(firstSet, firstValues, AttrTenancy))
			if tenancy != "bare_metal" && tenancy != "dedicated_host" {
				return fmt.Errorf("%w: physical_server DEPLOYED_TO platform requires tenancy=bare_metal or dedicated_host", ErrRelationSemantics)
			}
			if platformType != "public_cloud" {
				return fmt.Errorf("%w: physical_server cloud exception requires platform_type=public_cloud, got %q", ErrRelationSemantics, platformType)
			}
		case "virtual_machine":
			if platformType != "virtualization" && platformType != "hci" && platformType != "private_cloud" {
				return fmt.Errorf("%w: virtual_machine cannot DEPLOYED_TO platform_type %q", ErrRelationSemantics, platformType)
			}
		case "cloud_instance":
			if platformType != "public_cloud" && platformType != "private_cloud" {
				return fmt.Errorf("%w: cloud_instance cannot DEPLOYED_TO platform_type %q", ErrRelationSemantics, platformType)
			}
		}
		return nil
	}
	if firstModel == "host" && secondModel == "cluster" {
		if hasAttribute(firstSet, AttrHostKind) {
			kind, _, err := hostKindField(firstSet, firstValues)
			if err != nil {
				return err
			}
			if kind == "" {
				return fmt.Errorf("%w: DEPLOYED_TO host is missing host_kind", ErrRelationSemantics)
			}
		}
		return nil
	}
	if (firstModel == "k8s_node" || firstModel == "k8s_workload") && secondModel == "k8s_cluster" {
		return nil
	}
	if (firstModel == "k8s_node" || firstModel == "k8s_workload") && secondModel == "cluster" {
		if hasAttribute(secondSet, AttrClusterType) {
			clusterType := strings.TrimSpace(textField(secondSet, secondValues, AttrClusterType))
			if clusterType != "kubernetes" {
				return fmt.Errorf("%w: %s DEPLOYED_TO cluster requires cluster_type=kubernetes, got %q", ErrRelationSemantics, firstModel, clusterType)
			}
		}
		return nil
	}
	if firstModel == "database" || firstModel == "cache" || firstModel == "message_queue" || firstModel == "cache_mw_cluster" {
		if secondModel == "platform" && hasAttribute(secondSet, AttrPlatformType) {
			platformType := strings.TrimSpace(textField(secondSet, secondValues, AttrPlatformType))
			if platformType == "" {
				return fmt.Errorf("%w: DEPLOYED_TO platform is missing platform_type", ErrRelationSemantics)
			}
			if !platformTypes[platformType] {
				return fmt.Errorf("%w: platform_type %q is not allowed", ErrRelationSemantics, platformType)
			}
		}
		return nil
	}
	if firstModel == "cluster" && secondModel == "platform" {
		if hasAttribute(secondSet, AttrPlatformType) {
			platformType := strings.TrimSpace(textField(secondSet, secondValues, AttrPlatformType))
			if platformType == "" {
				return fmt.Errorf("%w: DEPLOYED_TO platform is missing platform_type", ErrRelationSemantics)
			}
			if !platformTypes[platformType] {
				return fmt.Errorf("%w: platform_type %q is not allowed", ErrRelationSemantics, platformType)
			}
		}
	}
	return nil
}

// hostKindField reads a host's classification. The bool reports whether the
// model carries host_kind at all; an empty kind on a model that carries the
// attribute is a validation error by the caller.
func hostKindField(set *AttributeSet, values map[model.ID]any) (string, bool, error) {
	if !hasAttribute(set, AttrHostKind) {
		return "", false, nil
	}
	raw, present := fieldValue(set, values, AttrHostKind)
	kind := strings.TrimSpace(fmt.Sprint(raw))
	if !present {
		return "", true, nil
	}
	if !hostKinds[kind] {
		return "", true, fmt.Errorf("%w: host_kind %q is not allowed", ErrRelationSemantics, kind)
	}
	return kind, true, nil
}

func hasAttribute(set *AttributeSet, name string) bool {
	if set == nil {
		return false
	}
	_, ok := set.ByName[name]
	return ok
}

// rawFieldValue returns the supplied value for an attribute by name and
// whether the key was supplied at all (even when nil/empty).
func rawFieldValue(set *AttributeSet, values map[model.ID]any, name string) (any, bool) {
	id, ok := set.ByName[name]
	if !ok {
		return nil, false
	}
	raw, ok := values[id]
	return raw, ok
}

func fieldValue(set *AttributeSet, values map[model.ID]any, name string) (any, bool) {
	raw, ok := rawFieldValue(set, values, name)
	if !ok || raw == nil {
		return nil, false
	}
	if s, ok := raw.(string); ok && strings.TrimSpace(s) == "" {
		return nil, false
	}
	return raw, true
}

func textField(set *AttributeSet, values map[model.ID]any, name string) string {
	raw, ok := fieldValue(set, values, name)
	if !ok {
		return ""
	}
	if s, ok := raw.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(raw))
}

func numericValue(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func validTimeValue(raw any) bool {
	switch v := raw.(type) {
	case time.Time:
		return true
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return false
		}
		for _, layout := range []string{time.RFC3339, time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02"} {
			if _, err := time.Parse(layout, s); err == nil {
				return true
			}
		}
		return false
	default:
		return false
	}
}
