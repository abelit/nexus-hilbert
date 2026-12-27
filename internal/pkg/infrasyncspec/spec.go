// Package infrasyncspec defines the infrastructure sync source catalog and the
// configuration contract shared by the manager settings API, the standalone
// connector, and the console. It imports no business domain so both the
// manager and the HTTP-only connector can use it.
package infrasyncspec

import (
	"fmt"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Source model identifiers (the "infrastructure-side model" choices).
const (
	SourceDevice        = "device"
	SourceNetworkDevice = "network_device"
	SourceK8sCluster    = "k8s_cluster"
	SourceK8sNode       = "k8s_node"
)

// FieldMapping renames one source snapshot field to a target CMDB attribute.
type FieldMapping struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// SourceMapping is one infrastructure-model → CMDB-model mapping.
type SourceMapping struct {
	SourceType  string         `json:"source_type"`
	Enabled     bool           `json:"enabled"`
	TargetModel string         `json:"target_model"`
	Fields      []FieldMapping `json:"fields"`
}

// FieldSpec describes one source field available from the manager snapshot.
type FieldSpec struct {
	Key           string `json:"key"`
	DefaultTarget string `json:"default_target"`
	ValueType     string `json:"value_type"`
}

// SourceSpec is one selectable infrastructure model and its available fields.
type SourceSpec struct {
	Key                string      `json:"key"`
	DefaultTargetModel string      `json:"default_target_model"`
	Fields             []FieldSpec `json:"fields"`
}

const (
	valueText     = "text"
	valueNumber   = "number"
	valueListText = "list_text"
)

func field(key, target, valueType string) FieldSpec {
	return FieldSpec{Key: key, DefaultTarget: target, ValueType: valueType}
}

var catalog = []SourceSpec{
	{
		Key: SourceDevice, DefaultTargetModel: "host",
		Fields: []FieldSpec{
			field("name", "name", valueText),
			field("description", "description", valueText),
			field("hostname", "hostname", valueText),
			field("environment", "device_environment", valueText),
			field("os", "os", valueText),
			field("os_version", "os_version", valueText),
			field("arch", "arch", valueText),
			field("kernel_version", "kernel_version", valueText),
			field("host_kind", "host_kind", valueText),
			field("kind_evidence_source", "kind_evidence_source", valueText),
			field("kind_observed_at", "kind_observed_at", valueText),
			field("kind_confidence", "kind_confidence", valueNumber),
			field("ip_address", "ip_address", valueText),
			field("cpu_count", "cpu_count", valueNumber),
			field("mem_total_bytes", "mem_total_bytes", valueText),
			field("disk_total_bytes", "disk_total_bytes", valueText),
			field("roles", "roles", valueListText),
		},
	},
	{
		Key: SourceNetworkDevice, DefaultTargetModel: "network_device",
		Fields: []FieldSpec{
			field("name", "name", valueText),
			field("description", "description", valueText),
			field("hostname", "hostname", valueText),
			field("environment", "device_environment", valueText),
			field("ip_address", "ip_address", valueText),
			field("roles", "roles", valueListText),
			field("device_kind", "device_kind", valueText),
			field("vendor", "vendor", valueText),
			field("model", "model", valueText),
			field("serial_number", "serial_number", valueText),
			field("management_address", "management_address", valueText),
			field("sys_name", "sys_name", valueText),
			field("sys_description", "sys_description", valueText),
			field("snmp_engine_id", "snmp_engine_id", valueText),
			field("lldp_chassis_id", "lldp_chassis_id", valueText),
			field("lldp_chassis_subtype", "lldp_chassis_subtype", valueText),
			field("bridge_base_mac", "bridge_base_mac", valueText),
		},
	},
	{
		Key: SourceK8sCluster, DefaultTargetModel: "k8s_cluster",
		Fields: []FieldSpec{
			field("cluster_uid", "cluster_uid", valueText),
			field("name", "name", valueText),
			field("version", "version", valueText),
			field("mode", "mode", valueText),
		},
	},
	{
		Key: SourceK8sNode, DefaultTargetModel: "k8s_node",
		Fields: []FieldSpec{
			field("cluster_uid", "cluster_uid", valueText),
			field("node_uid", "node_uid", valueText),
			field("node_name", "node_name", valueText),
			field("provider_id", "provider_id", valueText),
			field("kubelet_version", "kubelet_version", valueText),
			field("capacity_json", "capacity_json", valueText),
			field("allocatable_json", "allocatable_json", valueText),
		},
	},
}

// Catalog returns a copy of the selectable source-model catalog.
func Catalog() []SourceSpec {
	out := make([]SourceSpec, len(catalog))
	for i, src := range catalog {
		out[i] = src
		out[i].Fields = append([]FieldSpec(nil), src.Fields...)
	}
	return out
}

// Lookup returns the catalog entry for sourceType.
func Lookup(sourceType string) (SourceSpec, bool) {
	for _, src := range catalog {
		if src.Key == sourceType {
			copy := src
			copy.Fields = append([]FieldSpec(nil), src.Fields...)
			return copy, true
		}
	}
	return SourceSpec{}, false
}

// DefaultSources builds one enabled default mapping per infrastructure model.
func DefaultSources() []SourceMapping {
	out := make([]SourceMapping, 0, len(catalog))
	for _, src := range catalog {
		fields := make([]FieldMapping, 0, len(src.Fields))
		for _, f := range src.Fields {
			fields = append(fields, FieldMapping{Source: f.Key, Target: f.DefaultTarget})
		}
		out = append(out, SourceMapping{
			SourceType:  src.Key,
			Enabled:     true,
			TargetModel: src.DefaultTargetModel,
			Fields:      fields,
		})
	}
	return out
}

// DefaultFields returns the default field mappings for one source model.
func DefaultFields(sourceType string) ([]FieldMapping, bool) {
	src, ok := Lookup(sourceType)
	if !ok {
		return nil, false
	}
	out := make([]FieldMapping, 0, len(src.Fields))
	for _, f := range src.Fields {
		out = append(out, FieldMapping{Source: f.Key, Target: f.DefaultTarget})
	}
	return out, true
}

// IsSourceType reports whether sourceType is a supported infrastructure model.
func IsSourceType(sourceType string) bool {
	_, ok := Lookup(sourceType)
	return ok
}

// SourceTypes returns the catalog keys in display order.
func SourceTypes() []string {
	out := make([]string, 0, len(catalog))
	for _, src := range catalog {
		out = append(out, src.Key)
	}
	return out
}

// ValidModelName checks the CMDB model identifier shape.
func ValidModelName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

// NormalizeSources trims identifiers and copies slices.
func NormalizeSources(sources []SourceMapping) []SourceMapping {
	if sources == nil {
		return nil
	}
	out := make([]SourceMapping, 0, len(sources))
	for _, src := range sources {
		clean := SourceMapping{
			SourceType:  strings.TrimSpace(src.SourceType),
			Enabled:     src.Enabled,
			TargetModel: strings.TrimSpace(src.TargetModel),
			Fields:      make([]FieldMapping, 0, len(src.Fields)),
		}
		for _, f := range src.Fields {
			clean.Fields = append(clean.Fields, FieldMapping{
				Source: strings.TrimSpace(f.Source),
				Target: strings.TrimSpace(f.Target),
			})
		}
		out = append(out, clean)
	}
	return out
}

// ValidateSources checks the config shape that does not require querying CMDB.
func ValidateSources(sources []SourceMapping) error {
	seenSources := make(map[string]bool, len(sources))
	for i, src := range sources {
		sourceType := strings.TrimSpace(src.SourceType)
		spec, ok := Lookup(sourceType)
		if !ok {
			return fmt.Errorf("%w: sources[%d].source_type %q is not supported", errs.ErrInvalid, i, src.SourceType)
		}
		if seenSources[sourceType] {
			return fmt.Errorf("%w: source model %q is configured more than once", errs.ErrInvalid, sourceType)
		}
		seenSources[sourceType] = true
		if !ValidModelName(src.TargetModel) {
			return fmt.Errorf("%w: sources[%d].target_model must be 1-64 letters, digits, underscores or hyphens", errs.ErrInvalid, i)
		}
		if src.Enabled && len(src.Fields) == 0 {
			return fmt.Errorf("%w: enabled source %q needs at least one field mapping", errs.ErrInvalid, sourceType)
		}
		if len(src.Fields) > len(spec.Fields) {
			return fmt.Errorf("%w: source %q has too many field mappings", errs.ErrInvalid, sourceType)
		}
		validSourceFields := make(map[string]bool, len(spec.Fields))
		for _, f := range spec.Fields {
			validSourceFields[f.Key] = true
		}
		seenFieldSources := make(map[string]bool, len(src.Fields))
		seenFieldTargets := make(map[string]bool, len(src.Fields))
		for j, mapping := range src.Fields {
			if !validSourceFields[mapping.Source] {
				return fmt.Errorf("%w: sources[%d].fields[%d].source %q is not available for %s", errs.ErrInvalid, i, j, mapping.Source, sourceType)
			}
			if seenFieldSources[mapping.Source] {
				return fmt.Errorf("%w: source field %q is mapped more than once", errs.ErrInvalid, mapping.Source)
			}
			seenFieldSources[mapping.Source] = true
			if !ValidModelName(mapping.Target) {
				return fmt.Errorf("%w: sources[%d].fields[%d].target must be a valid CMDB attribute name", errs.ErrInvalid, i, j)
			}
			if seenFieldTargets[mapping.Target] {
				return fmt.Errorf("%w: target attribute %q is mapped more than once", errs.ErrInvalid, mapping.Target)
			}
			seenFieldTargets[mapping.Target] = true
		}
	}
	return nil
}
