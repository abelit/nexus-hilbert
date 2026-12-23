package infraconnector

import (
	"strings"
	"testing"
	"time"
)

func mapGetenv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func validEnv() map[string]string {
	return map[string]string{
		EnvAccessKey: "ak_test",
		EnvSecretKey: "sk_test_secret",
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := LoadConfig(mapGetenv(validEnv()))
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.ManagerURL != DefaultManagerURL {
		t.Errorf("ManagerURL = %q, want %q", cfg.ManagerURL, DefaultManagerURL)
	}
	if cfg.CMDBURL != DefaultCMDBURL {
		t.Errorf("CMDBURL = %q, want %q", cfg.CMDBURL, DefaultCMDBURL)
	}
	if cfg.Interval != 5*time.Minute {
		t.Errorf("Interval = %v, want 5m", cfg.Interval)
	}
	if cfg.HTTPTimeout != 30*time.Second {
		t.Errorf("HTTPTimeout = %v, want 30s", cfg.HTTPTimeout)
	}
	if cfg.BatchSize != 200 {
		t.Errorf("BatchSize = %d, want 200", cfg.BatchSize)
	}
	if cfg.DryRun {
		t.Error("DryRun = true, want false")
	}
	if cfg.SourceSystem != "manager" {
		t.Errorf("SourceSystem = %q, want manager", cfg.SourceSystem)
	}
	if cfg.DeviceModel != "host" || cfg.K8sClusterModel != "k8s_cluster" || cfg.K8sNodeModel != "k8s_node" {
		t.Errorf("models = %q/%q/%q", cfg.DeviceModel, cfg.K8sClusterModel, cfg.K8sNodeModel)
	}
	if cfg.HTTPAddr != ":8083" {
		t.Errorf("HTTPAddr = %q, want :8083", cfg.HTTPAddr)
	}
	if cfg.AccessKey != "ak_test" || cfg.SecretKey != "sk_test_secret" {
		t.Errorf("credentials not loaded")
	}
}

func TestLoadConfigRequiresCredentials(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		wantVar string
	}{
		{"missing access key", map[string]string{EnvSecretKey: "sk"}, EnvAccessKey},
		{"missing secret key", map[string]string{EnvAccessKey: "ak"}, EnvSecretKey},
		{"blank access key", map[string]string{EnvAccessKey: "   ", EnvSecretKey: "sk"}, EnvAccessKey},
		{"blank secret key", map[string]string{EnvAccessKey: "ak", EnvSecretKey: "\t"}, EnvSecretKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadConfig(mapGetenv(tc.env))
			if err == nil {
				t.Fatal("LoadConfig() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.wantVar) {
				t.Fatalf("error %q does not mention %s", err, tc.wantVar)
			}
			if strings.Contains(err.Error(), "sk_test_secret") {
				t.Fatalf("error %q leaked secret", err)
			}
		})
	}
}

func TestLoadConfigValidation(t *testing.T) {
	cases := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{"zero interval", EnvInterval, "0s", EnvInterval},
		{"negative interval", EnvInterval, "-1m", EnvInterval},
		{"bad interval", EnvInterval, "soon", EnvInterval},
		{"zero timeout", EnvHTTPTimeout, "0s", EnvHTTPTimeout},
		{"bad timeout", EnvHTTPTimeout, "later", EnvHTTPTimeout},
		{"batch zero", EnvBatchSize, "0", EnvBatchSize},
		{"batch too big", EnvBatchSize, "1001", EnvBatchSize},
		{"batch not int", EnvBatchSize, "many", EnvBatchSize},
		{"dry run invalid", EnvDryRun, "maybe", EnvDryRun},
		{"manager ftp", EnvManagerURL, "ftp://manager:8080", EnvManagerURL},
		{"manager no scheme", EnvManagerURL, "manager:8080", EnvManagerURL},
		{"manager no host", EnvManagerURL, "http://", EnvManagerURL},
		{"cmdb invalid", EnvCMDBURL, "://bad", EnvCMDBURL},
		{"cmdb query", EnvCMDBURL, "http://cmdb:8082?x=1", EnvCMDBURL},
		{"source system too long", EnvSourceSystem, strings.Repeat("s", 65), EnvSourceSystem},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := validEnv()
			env[tc.key] = tc.value
			_, err := LoadConfig(mapGetenv(env))
			if err == nil {
				t.Fatal("LoadConfig() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q does not mention %s", err, tc.wantErr)
			}
		})
	}
}

func TestLoadConfigBoundaries(t *testing.T) {
	for _, size := range []string{"1", "1000"} {
		env := validEnv()
		env[EnvBatchSize] = size
		cfg, err := LoadConfig(mapGetenv(env))
		if err != nil {
			t.Fatalf("batch size %s: %v", size, err)
		}
		if got := cfg.BatchSize; got == 0 {
			t.Fatalf("batch size %s parsed as %d", size, got)
		}
	}
}

func TestLoadConfigOverridesAndURLTrim(t *testing.T) {
	env := validEnv()
	env[EnvManagerURL] = " https://manager.example/base/ "
	env[EnvCMDBURL] = "http://cmdb.example:8082///"
	env[EnvAccessKey] = " ak_custom "
	env[EnvSecretKey] = " sk_custom "
	env[EnvInterval] = "45s"
	env[EnvHTTPTimeout] = "5s"
	env[EnvBatchSize] = "50"
	env[EnvDryRun] = "true"
	env[EnvSourceSystem] = "manager-prod"
	env[EnvDeviceModel] = "host_prod"
	env[EnvK8sClusterModel] = "k8s_cluster_prod"
	env[EnvK8sNodeModel] = "k8s_node_prod"
	env[EnvHTTPAddr] = "127.0.0.1:9093"

	cfg, err := LoadConfig(mapGetenv(env))
	if err != nil {
		t.Fatalf("LoadConfig() error = %v", err)
	}
	if cfg.ManagerURL != "https://manager.example/base" {
		t.Errorf("ManagerURL = %q", cfg.ManagerURL)
	}
	if cfg.CMDBURL != "http://cmdb.example:8082" {
		t.Errorf("CMDBURL = %q", cfg.CMDBURL)
	}
	if cfg.AccessKey != "ak_custom" || cfg.SecretKey != "sk_custom" {
		t.Errorf("credentials = %q/%q", cfg.AccessKey, cfg.SecretKey)
	}
	if cfg.Interval != 45*time.Second || cfg.HTTPTimeout != 5*time.Second {
		t.Errorf("durations = %v/%v", cfg.Interval, cfg.HTTPTimeout)
	}
	if cfg.BatchSize != 50 || !cfg.DryRun {
		t.Errorf("batch/dry = %d/%v", cfg.BatchSize, cfg.DryRun)
	}
	if cfg.SourceSystem != "manager-prod" || cfg.DeviceModel != "host_prod" ||
		cfg.K8sClusterModel != "k8s_cluster_prod" || cfg.K8sNodeModel != "k8s_node_prod" {
		t.Errorf("names = %q/%q/%q/%q", cfg.SourceSystem, cfg.DeviceModel, cfg.K8sClusterModel, cfg.K8sNodeModel)
	}
	if cfg.HTTPAddr != "127.0.0.1:9093" {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
}
