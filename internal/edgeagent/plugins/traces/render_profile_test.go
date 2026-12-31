package traces

import (
	"context"
	"fmt"
	"net"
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

func tracesProfileConfig() plugins.PluginConfig {
	return plugins.PluginConfig{
		Enabled:  true,
		EdgeID:   42,
		Endpoint: "https://manager.example.com/v1/traces",
		AuthUser: "kt_access",
		AuthPass: "ks_secret",
		Spec: map[string]interface{}{
			"enable_k8sattributes":          true,
			"enable_logs":                   true,
			"enable_metrics":                true,
			"logs_endpoint":                 "https://manager.example.com/loki/api/v1/push",
			"metrics_remote_write_endpoint": "https://manager.example.com/prometheus/api/v1/write",
		},
	}
}

func TestRenderProfileTracesModernVsLegacy(t *testing.T) {
	modern, err := renderWithProfile(tracesProfileConfig(), plugins.Profile{GOOS: "windows"})
	if err != nil {
		t.Fatalf("modern render: %v", err)
	}
	if !strings.Contains(string(modern), "curve_preferences: [X25519]") {
		t.Fatal("modern traces config must keep curve_preferences")
	}

	legacy, err := renderWithProfile(tracesProfileConfig(), plugins.Profile{Legacy: true, GOOS: "windows"})
	if err != nil {
		t.Fatalf("legacy render: %v", err)
	}
	legacyText := string(legacy)
	if strings.Contains(legacyText, "curve_preferences") {
		t.Fatalf("legacy traces config must not include curve_preferences:\n%s", legacyText)
	}
	var parsed map[string]interface{}
	if err := yaml.Unmarshal(legacy, &parsed); err != nil {
		t.Fatalf("legacy traces config is invalid YAML: %v", err)
	}
	service, _ := parsed["service"].(map[string]interface{})
	telemetry, _ := service["telemetry"].(map[string]interface{})
	metrics, _ := telemetry["metrics"].(map[string]interface{})
	if address, ok := metrics["address"].(string); !ok || address != "" {
		t.Fatalf("legacy telemetry.metrics.address = %#v, want empty string to disable default :8888 listener", metrics["address"])
	}
	for _, want := range []string{
		"otlphttp/manager:", "otlphttp/loki_manager:", "logs_endpoint:",
		"prometheusremotewrite/manager:", "health_check:",
		"readers:", "enable_k8sattributes",
	} {
		if want == "enable_k8sattributes" {
			if !strings.Contains(legacyText, "k8sattributes") {
				t.Fatalf("legacy traces config missing k8sattributes processor")
			}
			continue
		}
		if !strings.Contains(legacyText, want) {
			t.Fatalf("legacy traces config missing %q:\n%s", want, legacyText)
		}
	}
}

func TestLegacyRenderedConfigsAcceptedByCollector(t *testing.T) {
	binary := strings.TrimSpace(envcompat.Get("TEST_LEGACY_OTELCOL_BINARY"))
	if binary == "" {
		t.Skip("TEST_LEGACY_OTELCOL_BINARY is not set")
	}
	raw, err := renderWithProfile(tracesProfileConfig(), plugins.Profile{Legacy: true, GOOS: "windows"})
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
		t.Fatalf("legacy collector rejected traces config: %v\n%s\n%s", err, output, raw)
	}
}

func TestLegacyCollectorStarts(t *testing.T) {
	binary := strings.TrimSpace(envcompat.Get("TEST_LEGACY_OTELCOL_BINARY"))
	if binary == "" {
		t.Skip("TEST_LEGACY_OTELCOL_BINARY is not set")
	}
	cfg := tracesProfileConfig()
	cfg.Spec = map[string]interface{}{
		"enable_logs":                   true,
		"enable_metrics":                true,
		"logs_endpoint":                 "https://manager.example.com/loki/api/v1/push",
		"metrics_remote_write_endpoint": "https://manager.example.com/prometheus/api/v1/write",
		"grpc_endpoint":                 fmt.Sprintf("127.0.0.1:%d", freeLocalPort(t)),
		"http_endpoint":                 fmt.Sprintf("127.0.0.1:%d", freeLocalPort(t)),
		"health_endpoint":               fmt.Sprintf("127.0.0.1:%d", freeLocalPort(t)),
		"collector_metrics_endpoint":    fmt.Sprintf("127.0.0.1:%d", freeLocalPort(t)),
	}
	raw, err := renderWithProfile(cfg, plugins.Profile{Legacy: true, GOOS: "windows"})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	configPath := filepath.Join(t.TempDir(), "otelcol.yaml")
	if err := os.WriteFile(configPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "--config="+configPath)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start legacy collector: %v", err)
	}
	time.Sleep(3 * time.Second)
	alive := cmd.ProcessState == nil
	if alive {
		_ = cmd.Process.Kill()
	}
	_ = cmd.Wait()
	output := out.String()
	if strings.Contains(output, "address already in use") || strings.Contains(output, ":8888") {
		t.Fatalf("legacy collector hit a port conflict or default :8888 listener:\n%s", output)
	}
	if !alive {
		t.Fatalf("legacy collector exited during startup:\n%s", output)
	}
}

func freeLocalPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pick free port: %v", err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}
