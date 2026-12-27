package infrasync

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	settingmodel "github.com/abelit/nexus-hilbert/internal/manager/model/setting"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
)

// Config is the admin-editable infrastructure sync configuration. It is
// persisted in system_settings under CategoryInfraSync and pulled by the
// standalone connector at runtime.
type Config struct {
	Enabled         bool `json:"enabled"`
	IntervalSeconds int  `json:"interval_seconds"`
	DryRun          bool `json:"dry_run"`
	// DeviceModel, K8sClusterModel and K8sNodeModel are derived legacy fields
	// kept for older connectors and API clients. New callers should use Sources.
	DeviceModel     string                        `json:"device_model"`
	K8sClusterModel string                        `json:"k8s_cluster_model"`
	K8sNodeModel    string                        `json:"k8s_node_model"`
	Sources         []infrasyncspec.SourceMapping `json:"sources"`
}

// DefaultConfig mirrors the connector startup defaults and ships preconfigured
// mappings for host devices, network devices, K8s clusters and K8s nodes.
func DefaultConfig() Config {
	cfg := Config{
		Enabled:         true,
		IntervalSeconds: 300,
		DryRun:          false,
		DeviceModel:     "host",
		K8sClusterModel: "k8s_cluster",
		K8sNodeModel:    "k8s_node",
		Sources:         infrasyncspec.DefaultSources(),
	}
	return deriveLegacyModels(cfg)
}

// ConfigStore is the subset of the manager setting service this feature needs.
type ConfigStore interface {
	Get(ctx context.Context, category, key string) (string, bool, error)
	SetBatch(ctx context.Context, settings []settingmodel.Setting) error
}

// ConfigService reads and writes the infra sync settings.
type ConfigService struct {
	store ConfigStore
}

func NewConfigService(store ConfigStore) *ConfigService {
	return &ConfigService{store: store}
}

// Get returns the persisted configuration with defaults for absent rows.
func (s *ConfigService) Get(ctx context.Context) (Config, error) {
	cfg := DefaultConfig()
	if s == nil || s.store == nil {
		return cfg, nil
	}
	enabled, err := s.boolValue(ctx, settingmodel.KeyInfraSyncEnabled, cfg.Enabled)
	if err != nil {
		return Config{}, err
	}
	cfg.Enabled = enabled
	dryRun, err := s.boolValue(ctx, settingmodel.KeyInfraSyncDryRun, cfg.DryRun)
	if err != nil {
		return Config{}, err
	}
	cfg.DryRun = dryRun
	rawInterval, found, err := s.store.Get(ctx, settingmodel.CategoryInfraSync, settingmodel.KeyInfraSyncIntervalSeconds)
	if err != nil {
		return Config{}, err
	}
	if found && strings.TrimSpace(rawInterval) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(rawInterval))
		if err != nil {
			return Config{}, fmt.Errorf("infra sync: invalid interval_seconds: %w", err)
		}
		cfg.IntervalSeconds = n
	}

	legacy := map[string]*string{
		settingmodel.KeyInfraSyncDeviceModel:     &cfg.DeviceModel,
		settingmodel.KeyInfraSyncK8sClusterModel: &cfg.K8sClusterModel,
		settingmodel.KeyInfraSyncK8sNodeModel:    &cfg.K8sNodeModel,
	}
	for key, dst := range legacy {
		value, found, err := s.store.Get(ctx, settingmodel.CategoryInfraSync, key)
		if err != nil {
			return Config{}, err
		}
		if found && strings.TrimSpace(value) != "" {
			*dst = strings.TrimSpace(value)
		}
	}

	rawSources, hasSources, err := s.store.Get(ctx, settingmodel.CategoryInfraSync, settingmodel.KeyInfraSyncSources)
	if err != nil {
		return Config{}, err
	}
	if hasSources && strings.TrimSpace(rawSources) != "" {
		var sources []infrasyncspec.SourceMapping
		if err := json.Unmarshal([]byte(rawSources), &sources); err != nil {
			return Config{}, fmt.Errorf("infra sync: invalid sources: %w", err)
		}
		cfg.Sources = infrasyncspec.NormalizeSources(sources)
	} else {
		// Backward compatibility: an older install only has the flat model
		// keys. Keep its chosen target models and fill the new field defaults.
		sources := infrasyncspec.DefaultSources()
		for i := range sources {
			switch sources[i].SourceType {
			case infrasyncspec.SourceDevice:
				if strings.TrimSpace(cfg.DeviceModel) != "" {
					sources[i].TargetModel = strings.TrimSpace(cfg.DeviceModel)
				}
			case infrasyncspec.SourceK8sCluster:
				if strings.TrimSpace(cfg.K8sClusterModel) != "" {
					sources[i].TargetModel = strings.TrimSpace(cfg.K8sClusterModel)
				}
			case infrasyncspec.SourceK8sNode:
				if strings.TrimSpace(cfg.K8sNodeModel) != "" {
					sources[i].TargetModel = strings.TrimSpace(cfg.K8sNodeModel)
				}
			}
		}
		cfg.Sources = sources
	}
	cfg = PrepareConfig(cfg)
	if err := ValidateConfig(cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (s *ConfigService) boolValue(ctx context.Context, key string, def bool) (bool, error) {
	raw, found, err := s.store.Get(ctx, settingmodel.CategoryInfraSync, key)
	if err != nil {
		return false, err
	}
	if !found || strings.TrimSpace(raw) == "" {
		return def, nil
	}
	v, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false, fmt.Errorf("infra sync: invalid %s: %w", key, err)
	}
	return v, nil
}

// PrepareConfig normalizes a configuration and fills the legacy flat model
// fields from the selected source mappings. A nil Sources slice means the
// caller is using the legacy flat shape and defaults are derived from it; an
// explicit empty slice means no source mappings are configured.
func PrepareConfig(cfg Config) Config {
	if cfg.Sources == nil {
		sources := infrasyncspec.DefaultSources()
		for i := range sources {
			switch sources[i].SourceType {
			case infrasyncspec.SourceDevice:
				if strings.TrimSpace(cfg.DeviceModel) != "" {
					sources[i].TargetModel = strings.TrimSpace(cfg.DeviceModel)
				}
			case infrasyncspec.SourceK8sCluster:
				if strings.TrimSpace(cfg.K8sClusterModel) != "" {
					sources[i].TargetModel = strings.TrimSpace(cfg.K8sClusterModel)
				}
			case infrasyncspec.SourceK8sNode:
				if strings.TrimSpace(cfg.K8sNodeModel) != "" {
					sources[i].TargetModel = strings.TrimSpace(cfg.K8sNodeModel)
				}
			}
		}
		cfg.Sources = sources
	}
	cfg.Sources = infrasyncspec.NormalizeSources(cfg.Sources)
	if cfg.Sources == nil {
		cfg.Sources = []infrasyncspec.SourceMapping{}
	}
	ensureHostKindEvidenceMappings(cfg.Sources)
	return deriveLegacyModels(cfg)
}

// ensureHostKindEvidenceMappings upgrades already-persisted device→host
// mappings with the host classification evidence fields introduced after
// those configs were saved. Explicitly mapped source or target fields win.
func ensureHostKindEvidenceMappings(sources []infrasyncspec.SourceMapping) {
	for i := range sources {
		if sources[i].SourceType != infrasyncspec.SourceDevice || sources[i].TargetModel != "host" {
			continue
		}
		seenSource := make(map[string]bool, len(sources[i].Fields))
		seenTarget := make(map[string]bool, len(sources[i].Fields))
		for _, f := range sources[i].Fields {
			seenSource[f.Source] = true
			seenTarget[f.Target] = true
		}
		for _, f := range []infrasyncspec.FieldMapping{
			{Source: "host_kind", Target: "host_kind"},
			{Source: "kind_evidence_source", Target: "kind_evidence_source"},
			{Source: "kind_observed_at", Target: "kind_observed_at"},
			{Source: "kind_confidence", Target: "kind_confidence"},
		} {
			if seenSource[f.Source] || seenTarget[f.Target] {
				continue
			}
			sources[i].Fields = append(sources[i].Fields, f)
			seenSource[f.Source] = true
			seenTarget[f.Target] = true
		}
	}
}

func deriveLegacyModels(cfg Config) Config {
	cfg.DeviceModel = "host"
	cfg.K8sClusterModel = "k8s_cluster"
	cfg.K8sNodeModel = "k8s_node"
	for _, src := range cfg.Sources {
		target := strings.TrimSpace(src.TargetModel)
		if target == "" {
			continue
		}
		switch src.SourceType {
		case infrasyncspec.SourceDevice:
			cfg.DeviceModel = target
		case infrasyncspec.SourceK8sCluster:
			cfg.K8sClusterModel = target
		case infrasyncspec.SourceK8sNode:
			cfg.K8sNodeModel = target
		}
	}
	return cfg
}

// Update validates and atomically persists the complete configuration tuple.
func (s *ConfigService) Update(ctx context.Context, cfg Config) (Config, error) {
	cfg = PrepareConfig(cfg)
	if err := ValidateConfig(cfg); err != nil {
		return Config{}, err
	}
	if s == nil || s.store == nil {
		return Config{}, errs.ErrNotWiredYet
	}
	sourcesJSON, err := json.Marshal(cfg.Sources)
	if err != nil {
		return Config{}, fmt.Errorf("infra sync: encode sources: %w", err)
	}
	rows := []settingmodel.Setting{
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncEnabled, Value: strconv.FormatBool(cfg.Enabled)},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncIntervalSeconds, Value: strconv.Itoa(cfg.IntervalSeconds)},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncDryRun, Value: strconv.FormatBool(cfg.DryRun)},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncDeviceModel, Value: cfg.DeviceModel},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncK8sClusterModel, Value: cfg.K8sClusterModel},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncK8sNodeModel, Value: cfg.K8sNodeModel},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncSources, Value: string(sourcesJSON)},
	}
	if err := s.store.SetBatch(ctx, rows); err != nil {
		return Config{}, err
	}
	return s.Get(ctx)
}

// ValidateConfig enforces the local configuration shape; the handler also
// validates target models and attributes against CMDB before persisting.
func ValidateConfig(cfg Config) error {
	if cfg.IntervalSeconds < 10 || cfg.IntervalSeconds > 86400 {
		return fmt.Errorf("%w: interval_seconds must be between 10 and 86400", errs.ErrInvalid)
	}
	cfg = PrepareConfig(cfg)
	return infrasyncspec.ValidateSources(cfg.Sources)
}
