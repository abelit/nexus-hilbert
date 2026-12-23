package infrasync

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	settingmodel "github.com/abelit/nexus-hilbert/internal/manager/model/setting"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// Config is the admin-editable infrastructure sync configuration. It is
// persisted in system_settings under CategoryInfraSync and pulled by the
// standalone connector at runtime.
type Config struct {
	Enabled         bool   `json:"enabled"`
	IntervalSeconds int    `json:"interval_seconds"`
	DryRun          bool   `json:"dry_run"`
	DeviceModel     string `json:"device_model"`
	K8sClusterModel string `json:"k8s_cluster_model"`
	K8sNodeModel    string `json:"k8s_node_model"`
}

// DefaultConfig mirrors the connector startup defaults.
func DefaultConfig() Config {
	return Config{
		Enabled:         true,
		IntervalSeconds: 300,
		DryRun:          false,
		DeviceModel:     "host",
		K8sClusterModel: "k8s_cluster",
		K8sNodeModel:    "k8s_node",
	}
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
	for _, kv := range []struct {
		key string
		dst *string
	}{
		{settingmodel.KeyInfraSyncDeviceModel, &cfg.DeviceModel},
		{settingmodel.KeyInfraSyncK8sClusterModel, &cfg.K8sClusterModel},
		{settingmodel.KeyInfraSyncK8sNodeModel, &cfg.K8sNodeModel},
	} {
		value, found, err := s.store.Get(ctx, settingmodel.CategoryInfraSync, kv.key)
		if err != nil {
			return Config{}, err
		}
		if found && strings.TrimSpace(value) != "" {
			*kv.dst = strings.TrimSpace(value)
		}
	}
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

// Update validates and atomically persists the complete configuration tuple.
func (s *ConfigService) Update(ctx context.Context, cfg Config) (Config, error) {
	if err := ValidateConfig(cfg); err != nil {
		return Config{}, err
	}
	if s == nil || s.store == nil {
		return Config{}, errs.ErrNotWiredYet
	}
	rows := []settingmodel.Setting{
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncEnabled, Value: strconv.FormatBool(cfg.Enabled)},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncIntervalSeconds, Value: strconv.Itoa(cfg.IntervalSeconds)},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncDryRun, Value: strconv.FormatBool(cfg.DryRun)},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncDeviceModel, Value: strings.TrimSpace(cfg.DeviceModel)},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncK8sClusterModel, Value: strings.TrimSpace(cfg.K8sClusterModel)},
		{Category: settingmodel.CategoryInfraSync, Key: settingmodel.KeyInfraSyncK8sNodeModel, Value: strings.TrimSpace(cfg.K8sNodeModel)},
	}
	if err := s.store.SetBatch(ctx, rows); err != nil {
		return Config{}, err
	}
	return s.Get(ctx)
}

// ValidateConfig enforces the same bounds as the setting service validation so
// programmatic callers cannot persist an invalid configuration.
func ValidateConfig(cfg Config) error {
	if cfg.IntervalSeconds < 10 || cfg.IntervalSeconds > 86400 {
		return fmt.Errorf("%w: interval_seconds must be between 10 and 86400", errs.ErrInvalid)
	}
	for name, model := range map[string]string{
		"device_model":      cfg.DeviceModel,
		"k8s_cluster_model": cfg.K8sClusterModel,
		"k8s_node_model":    cfg.K8sNodeModel,
	} {
		model = strings.TrimSpace(model)
		if model == "" || len(model) > 64 {
			return fmt.Errorf("%w: %s must be 1-64 characters", errs.ErrInvalid, name)
		}
		for _, r := range model {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
				continue
			}
			return fmt.Errorf("%w: %s must contain only letters, digits, underscores or hyphens", errs.ErrInvalid, name)
		}
	}
	return nil
}
