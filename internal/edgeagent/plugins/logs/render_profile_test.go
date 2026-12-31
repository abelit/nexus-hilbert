package logs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/abelit/nexus-hilbert/internal/edgeagent/plugins"
	"github.com/abelit/nexus-hilbert/internal/pkg/envcompat"
	"gopkg.in/yaml.v3"
)

func renderProfileConfig(t *testing.T, cfg plugins.PluginConfig, profile plugins.Profile, workDir string) map[string]interface{} {
	t.Helper()
	body, err := renderWithProfile(cfg, profile, workDir)
	if err != nil {
		t.Fatalf("renderWithProfile: %v", err)
	}
	var root map[string]interface{}
	if err := yaml.Unmarshal(body, &root); err != nil {
		t.Fatalf("invalid rendered YAML: %v\n%s", err, body)
	}
	return root
}

func baseWindowsLogsConfig(t *testing.T) plugins.PluginConfig {
	t.Helper()
	return plugins.PluginConfig{
		Enabled:  true,
		EdgeID:   42,
		Endpoint: "https://manager.example.com/loki/api/v1/push",
		Spec: map[string]interface{}{
			"file_paths": []interface{}{"/var/log/nexus-app.log"},
		},
	}
}

func TestRenderProfileWindowsSuppressesJournald(t *testing.T) {
	for _, profile := range []plugins.Profile{
		{GOOS: "windows"},
		{Legacy: true, GOOS: "windows"},
	} {
		t.Run("legacy="+map[bool]string{true: "true", false: "false"}[profile.Legacy], func(t *testing.T) {
			root := renderProfileConfig(t, baseWindowsLogsConfig(t), profile, t.TempDir())
			receivers := object(t, root, "receivers")
			if _, exists := receivers["journald/system"]; exists {
				t.Fatal("windows logs config must not render journald receiver")
			}
			foundFilelog := false
			for id := range receivers {
				if strings.HasPrefix(id, "filelog/") {
					foundFilelog = true
				}
			}
			if !foundFilelog {
				t.Fatalf("receivers = %#v, want filelog receiver", receivers)
			}
		})
	}
}

func TestRenderProfileWindowsRequiresFileSources(t *testing.T) {
	for _, profile := range []plugins.Profile{
		{GOOS: "windows"},
		{Legacy: true, GOOS: "windows"},
	} {
		cfg := plugins.PluginConfig{
			Enabled:  true,
			EdgeID:   42,
			Endpoint: "https://manager.example.com/loki/api/v1/push",
			Spec:     map[string]interface{}{},
		}
		_, err := renderWithProfile(cfg, profile, t.TempDir())
		if err == nil {
			t.Fatalf("profile %+v: render succeeded, want Windows source error", profile)
		}
		if !strings.Contains(err.Error(), "Windows") || !strings.Contains(err.Error(), "at least one log file source") {
			t.Fatalf("profile %+v: error = %q", profile, err)
		}
	}
}

func TestRenderProfileLegacyWindowsConfig(t *testing.T) {
	workDir := t.TempDir()
	root := renderProfileConfig(t, baseWindowsLogsConfig(t), plugins.Profile{Legacy: true, GOOS: "windows"}, workDir)

	guard := object(t, object(t, root, "processors"), "transform/guard")
	if _, exists := guard["flatten_data"]; exists {
		t.Fatal("legacy transform processor must not include flatten_data")
	}
	logStatements := list(t, guard["log_statements"])
	// Collector v0.94 requires ContextStatements maps; unwrap statements.
	if len(logStatements) == 1 {
		if entry, ok := logStatements[0].(map[string]interface{}); ok {
			if nested, ok := entry["statements"]; ok {
				if entry["context"] != "log" {
					t.Fatalf("legacy statement context = %v, want log", entry["context"])
				}
				logStatements = list(t, nested)
			}
		}
	}
	statements := logStatements
	cacheIdx, attrIdx := -1, -1
	for i, raw := range statements {
		statement, ok := raw.(string)
		if !ok {
			continue
		}
		if strings.Contains(statement, "IsEmpty(") {
			t.Fatalf("legacy statement uses unsupported IsEmpty: %q", statement)
		}
		if strings.Contains(statement, `cache["trace_id"]`) && strings.HasPrefix(statement, "set(trace_id") && cacheIdx < 0 {
			cacheIdx = i
		}
		if strings.Contains(statement, `attributes["trace_id"]`) && strings.HasPrefix(statement, "set(trace_id") && attrIdx < 0 {
			attrIdx = i
		}
	}
	if cacheIdx < 0 || attrIdx < 0 || cacheIdx > attrIdx {
		t.Fatalf("legacy trace_id statement order: cache=%d attr=%d; want cache before attr", cacheIdx, attrIdx)
	}

	storage := object(t, object(t, root, "extensions"), "file_storage/logs")
	for _, key := range []string{"create_directory", "recreate", "max_size"} {
		if _, exists := storage[key]; exists {
			t.Fatalf("legacy file_storage must not include %q", key)
		}
	}
	directory := scalar(t, storage, "directory")
	if !filepath.IsAbs(directory) || !strings.HasPrefix(directory, workDir) {
		t.Fatalf("legacy storage directory = %q, want absolute under %q", directory, workDir)
	}
	compaction := object(t, storage, "compaction")
	if _, exists := compaction["cleanup_on_start"]; exists {
		t.Fatal("legacy compaction must not include cleanup_on_start")
	}
	compactionDir := scalar(t, compaction, "directory")
	if !filepath.IsAbs(compactionDir) || !strings.HasPrefix(compactionDir, workDir) {
		t.Fatalf("legacy compaction directory = %q, want absolute under %q", compactionDir, workDir)
	}
	for _, dir := range []string{directory, compactionDir} {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			t.Fatalf("legacy storage directory %q was not created: %v", dir, err)
		}
	}

	loki := object(t, object(t, root, "exporters"), "otlphttp/builtin_loki")
	queue := object(t, loki, "sending_queue")
	for _, key := range []string{"sizer", "block_on_overflow"} {
		if _, exists := queue[key]; exists {
			t.Fatalf("legacy loki sending_queue must not include %q", key)
		}
	}
}

func TestRenderProfileLegacyElasticsearchConfig(t *testing.T) {
	workDir := t.TempDir()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "es-api-key")
	if err := os.WriteFile(keyPath, []byte("id:secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := plugins.PluginConfig{
		Enabled: true,
		EdgeID:  42,
		Spec: map[string]interface{}{
			"backend":                    backendExternalES,
			"backend_generation":         uint64(3),
			"elasticsearch_endpoints":    []interface{}{"https://es.example.com:9200"},
			"elasticsearch_api_key_file": keyPath,
			"elasticsearch_dataset":      "nexus_hilbert.host",
			"elasticsearch_namespace":    "default",
			"file_paths":                 []interface{}{"/var/log/nexus-app.log"},
		},
	}
	root := renderProfileConfig(t, cfg, plugins.Profile{Legacy: true, GOOS: "windows"}, workDir)
	exporter := object(t, object(t, root, "exporters"), "elasticsearch/generation_3")
	mapping := object(t, exporter, "mapping")
	if scalar(t, mapping, "mode") != "ecs" {
		t.Fatalf("legacy mapping = %#v, want mode ecs", mapping)
	}
	if _, exists := mapping["allowed_modes"]; exists {
		t.Fatal("legacy mapping must not include allowed_modes")
	}
	retry := object(t, exporter, "retry")
	if _, exists := retry["max_requests"]; !exists {
		t.Fatalf("legacy retry = %#v, want max_requests", retry)
	}
	for _, key := range []string{"max_retries", "retry_on_status"} {
		if _, exists := retry[key]; exists {
			t.Fatalf("legacy retry must not include %q", key)
		}
	}
	flush := object(t, exporter, "flush")
	if _, exists := flush["bytes"]; !exists {
		t.Fatalf("legacy flush = %#v, want bytes", flush)
	}
	if _, exists := flush["interval"]; !exists {
		t.Fatalf("legacy flush = %#v, want interval", flush)
	}
	if _, exists := exporter["compression"]; exists {
		t.Fatal("legacy elasticsearch exporter must not include compression")
	}
	queue := object(t, exporter, "sending_queue")
	if _, exists := queue["batch"]; exists {
		t.Fatal("legacy elasticsearch sending_queue must not include batch")
	}
}

func TestLegacyRenderedConfigsAcceptedByCollector(t *testing.T) {
	binary := strings.TrimSpace(envcompat.Get("TEST_LEGACY_OTELCOL_BINARY"))
	if binary == "" {
		t.Skip("TEST_LEGACY_OTELCOL_BINARY is not set")
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "es-api-key")
	if err := os.WriteFile(keyPath, []byte("id:secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]plugins.PluginConfig{
		"builtin-loki": {
			Enabled: true, EdgeID: 42, Endpoint: "https://manager.example.com/loki/api/v1/push",
			AuthUser: "edge", AuthPass: "secret",
			Spec: map[string]interface{}{"file_paths": []interface{}{"/var/log/nexus-app.log"}},
		},
		"external-elasticsearch": {
			Enabled: true, EdgeID: 42,
			Spec: map[string]interface{}{
				"backend":                    backendExternalES,
				"backend_generation":         uint64(3),
				"elasticsearch_endpoints":    []interface{}{"https://es.example.com:9200"},
				"elasticsearch_api_key_file": keyPath,
				"elasticsearch_dataset":      "nexus_hilbert.host",
				"elasticsearch_namespace":    "default",
				"file_paths":                 []interface{}{"/var/log/nexus-app.log"},
			},
		},
	}
	profile := plugins.Profile{Legacy: true, GOOS: "windows"}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			raw, err := renderWithProfile(cfg, profile, t.TempDir())
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			configPath := filepath.Join(t.TempDir(), "otelcol.yaml")
			if err := os.WriteFile(configPath, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			output, err := exec.CommandContext(ctx, binary, "validate", "--config="+configPath).CombinedOutput()
			if err != nil {
				t.Fatalf("legacy collector rejected config: %v\n%s\n%s", err, output, raw)
			}
		})
	}
}
