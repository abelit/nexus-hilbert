// Package infraconnector implements the RFC-012 infrastructure sync
// connector. It reads read-only snapshots from the manager over HTTP and
// submits deterministic projection batches to the CMDB projection API.
//
// The package only depends on the standard library and shared_pkg helpers: it
// must never import a business domain (iam, manager, cmdb, edgeagent).
package infraconnector

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
)

// Environment variable names read by LoadConfig.
const (
	EnvManagerURL      = "NEXUS_HILBERT_INFRA_SYNC_MANAGER_URL"
	EnvCMDBURL         = "NEXUS_HILBERT_INFRA_SYNC_CMDB_URL"
	EnvAccessKey       = "NEXUS_HILBERT_INFRA_SYNC_ACCESS_KEY"
	EnvSecretKey       = "NEXUS_HILBERT_INFRA_SYNC_SECRET_KEY"
	EnvInterval        = "NEXUS_HILBERT_INFRA_SYNC_INTERVAL"
	EnvHTTPTimeout     = "NEXUS_HILBERT_INFRA_SYNC_HTTP_TIMEOUT"
	EnvBatchSize       = "NEXUS_HILBERT_INFRA_SYNC_BATCH_SIZE"
	EnvDryRun          = "NEXUS_HILBERT_INFRA_SYNC_DRY_RUN"
	EnvSourceSystem    = "NEXUS_HILBERT_INFRA_SYNC_SOURCE_SYSTEM"
	EnvDeviceModel     = "NEXUS_HILBERT_INFRA_SYNC_DEVICE_MODEL"
	EnvK8sClusterModel = "NEXUS_HILBERT_INFRA_SYNC_K8S_CLUSTER_MODEL"
	EnvK8sNodeModel    = "NEXUS_HILBERT_INFRA_SYNC_K8S_NODE_MODEL"
	EnvHTTPAddr        = "NEXUS_HILBERT_INFRA_SYNC_HTTP_ADDR"
)

// Defaults applied by LoadConfig when the corresponding variable is unset.
const (
	DefaultManagerURL      = "http://nexus-hilbert-manager:8080"
	DefaultCMDBURL         = "http://nexus-hilbert-cmdb:8082"
	DefaultInterval        = 5 * time.Minute
	DefaultHTTPTimeout     = 30 * time.Second
	DefaultBatchSize       = 200
	DefaultSourceSystem    = "manager"
	DefaultDeviceModel     = "host"
	DefaultK8sClusterModel = "k8s_cluster"
	DefaultK8sNodeModel    = "k8s_node"
	DefaultHTTPAddr        = ":8083"

	minBatchSize = 1
	maxBatchSize = 1000
	// maxSourceSystemLen matches the CMDB projection ledger column width.
	maxSourceSystemLen = 64
)

// Config is the resolved connector configuration. It is loaded once at
// startup by LoadConfig; secrets are never logged.
type Config struct {
	ManagerURL      string
	CMDBURL         string
	AccessKey       string
	SecretKey       string
	Interval        time.Duration
	HTTPTimeout     time.Duration
	BatchSize       int
	DryRun          bool
	SourceSystem    string
	DeviceModel     string
	K8sClusterModel string
	K8sNodeModel    string
	HTTPAddr        string
	// Sources is populated from the manager's runtime configuration. Nil means
	// legacy mode (device/k8s_cluster/k8s_node only).
	Sources []infrasyncspec.SourceMapping
}

// LoadConfig resolves the connector configuration from getenv. When getenv is
// nil, os.Getenv is used. Missing credentials, invalid URLs, non-positive
// intervals and out-of-range batch sizes fail startup rather than falling back
// to silent defaults.
func LoadConfig(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}

	cfg := Config{
		ManagerURL:      orDefault(getenv, EnvManagerURL, DefaultManagerURL),
		CMDBURL:         orDefault(getenv, EnvCMDBURL, DefaultCMDBURL),
		AccessKey:       strings.TrimSpace(getenv(EnvAccessKey)),
		SecretKey:       strings.TrimSpace(getenv(EnvSecretKey)),
		Interval:        DefaultInterval,
		HTTPTimeout:     DefaultHTTPTimeout,
		BatchSize:       DefaultBatchSize,
		DryRun:          false,
		SourceSystem:    orDefault(getenv, EnvSourceSystem, DefaultSourceSystem),
		DeviceModel:     orDefault(getenv, EnvDeviceModel, DefaultDeviceModel),
		K8sClusterModel: orDefault(getenv, EnvK8sClusterModel, DefaultK8sClusterModel),
		K8sNodeModel:    orDefault(getenv, EnvK8sNodeModel, DefaultK8sNodeModel),
		HTTPAddr:        orDefault(getenv, EnvHTTPAddr, DefaultHTTPAddr),
	}

	if cfg.AccessKey == "" {
		return Config{}, fmt.Errorf("infra connector: %s is required", EnvAccessKey)
	}
	if cfg.SecretKey == "" {
		return Config{}, fmt.Errorf("infra connector: %s is required", EnvSecretKey)
	}

	managerURL, err := validateBaseURL(EnvManagerURL, cfg.ManagerURL)
	if err != nil {
		return Config{}, err
	}
	cfg.ManagerURL = managerURL

	cmdbURL, err := validateBaseURL(EnvCMDBURL, cfg.CMDBURL)
	if err != nil {
		return Config{}, err
	}
	cfg.CMDBURL = cmdbURL

	if raw := strings.TrimSpace(getenv(EnvInterval)); raw != "" {
		interval, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("infra connector: %s must be a duration: %w", EnvInterval, err)
		}
		if interval <= 0 {
			return Config{}, fmt.Errorf("infra connector: %s must be greater than 0", EnvInterval)
		}
		cfg.Interval = interval
	}

	if raw := strings.TrimSpace(getenv(EnvHTTPTimeout)); raw != "" {
		timeout, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("infra connector: %s must be a duration: %w", EnvHTTPTimeout, err)
		}
		if timeout <= 0 {
			return Config{}, fmt.Errorf("infra connector: %s must be greater than 0", EnvHTTPTimeout)
		}
		cfg.HTTPTimeout = timeout
	}

	if raw := strings.TrimSpace(getenv(EnvBatchSize)); raw != "" {
		size, err := strconv.Atoi(raw)
		if err != nil {
			return Config{}, fmt.Errorf("infra connector: %s must be an integer", EnvBatchSize)
		}
		cfg.BatchSize = size
	}
	if cfg.BatchSize < minBatchSize || cfg.BatchSize > maxBatchSize {
		return Config{}, fmt.Errorf("infra connector: %s must be between %d and %d", EnvBatchSize, minBatchSize, maxBatchSize)
	}

	if raw := strings.TrimSpace(getenv(EnvDryRun)); raw != "" {
		dryRun, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("infra connector: %s must be true or false", EnvDryRun)
		}
		cfg.DryRun = dryRun
	}

	if len(cfg.SourceSystem) > maxSourceSystemLen {
		return Config{}, fmt.Errorf("infra connector: %s must be at most %d bytes", EnvSourceSystem, maxSourceSystemLen)
	}
	if cfg.DeviceModel == "" {
		return Config{}, fmt.Errorf("infra connector: %s must not be empty", EnvDeviceModel)
	}
	if cfg.K8sClusterModel == "" {
		return Config{}, fmt.Errorf("infra connector: %s must not be empty", EnvK8sClusterModel)
	}
	if cfg.K8sNodeModel == "" {
		return Config{}, fmt.Errorf("infra connector: %s must not be empty", EnvK8sNodeModel)
	}

	return cfg, nil
}

func orDefault(getenv func(string) string, key, def string) string {
	if value := strings.TrimSpace(getenv(key)); value != "" {
		return value
	}
	return def
}

func validateBaseURL(key, raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("infra connector: %s is not a valid URL: %w", key, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("infra connector: %s must use http or https", key)
	}
	if parsed.Host == "" {
		return "", fmt.Errorf("infra connector: %s must include a host", key)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("infra connector: %s must not include a query or fragment", key)
	}
	return trimmed, nil
}
