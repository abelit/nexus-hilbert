package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	// Clear all NEXUS_HILBERT_* vars so we test defaults deterministically.
	vars := []string{
		"NEXUS_HILBERT_HTTP_ADDR", "NEXUS_HILBERT_METRICS_ADDR", "NEXUS_HILBERT_TUNNEL_ADDR",
		"NEXUS_HILBERT_K8S_EVENT_RETENTION", "NEXUS_HILBERT_K8S_EVENT_MAX_PER_CLUSTER",
		"NEXUS_HILBERT_K8S_EVENT_CLEANUP_INTERVAL",
		"NEXUS_HILBERT_K8S_CHART_TLS_INSECURE",
		"NEXUS_HILBERT_DB_DIALECT", "NEXUS_HILBERT_DB_DSN", "NEXUS_HILBERT_DB_PATH",
		"NEXUS_HILBERT_DB_MAX_OPEN_CONNS", "NEXUS_HILBERT_DB_MAX_IDLE_CONNS",
		"NEXUS_HILBERT_JWT_SECRET", "NEXUS_HILBERT_JWT_ACCESS_TTL", "NEXUS_HILBERT_JWT_REFRESH_TTL",
		"NEXUS_HILBERT_OPENAI_API_KEY", "NEXUS_HILBERT_OPENAI_MODEL", "NEXUS_HILBERT_OPENAI_BASE_URL",
		"NEXUS_HILBERT_MINIMAX_API_KEY", "NEXUS_HILBERT_MINIMAX_MODEL", "NEXUS_HILBERT_MINIMAX_BASE_URL", "NEXUS_HILBERT_MINIMAX_MODELS",
		"NEXUS_HILBERT_XIAOMI_API_KEY", "NEXUS_HILBERT_XIAOMI_MODEL", "NEXUS_HILBERT_XIAOMI_BASE_URL", "NEXUS_HILBERT_XIAOMI_MODELS",
		"NEXUS_HILBERT_ADMIN_EMAIL", "NEXUS_HILBERT_ADMIN_PASSWORD",
		"NEXUS_HILBERT_EDGE_CLOUD_ADDR", "NEXUS_HILBERT_EDGE_ACCESS_KEY", "NEXUS_HILBERT_EDGE_SECRET_KEY",
		"NEXUS_HILBERT_EDGE_COLLECTOR_MODE", "NEXUS_HILBERT_EDGE_SCRAPE_CONFIG_FILE", "NEXUS_HILBERT_EDGE_COLLECTOR_INTERVAL",
		"NEXUS_HILBERT_FRONTIER_ADDR", "NEXUS_HILBERT_FRONTIER_SERVICE_NAME",
		"NEXUS_HILBERT_PROM_ENABLED", "NEXUS_HILBERT_PROM_URL", "NEXUS_HILBERT_PROM_REMOTE_WRITE_URL", "NEXUS_HILBERT_PROM_QUERY_URL",
		"NEXUS_HILBERT_LOG_QUERY_URL", "NEXUS_HILBERT_TRACE_QUERY_URL",
		"NEXUS_HILBERT_NOTIFY_ENABLED", "NEXUS_HILBERT_NOTIFY_DEFAULT_CHANNELS", "NEXUS_HILBERT_NOTIFY_TIMEOUT",
		"NEXUS_HILBERT_NOTIFY_LOG_ENABLED", "NEXUS_HILBERT_NOTIFY_LOG_NAME",
		"NEXUS_HILBERT_NOTIFY_WEBHOOK_ENABLED", "NEXUS_HILBERT_NOTIFY_WEBHOOK_NAME", "NEXUS_HILBERT_NOTIFY_WEBHOOK_URL", "NEXUS_HILBERT_NOTIFY_WEBHOOK_SECRET",
		"NEXUS_HILBERT_NOTIFY_SLACK_ENABLED", "NEXUS_HILBERT_NOTIFY_SLACK_NAME", "NEXUS_HILBERT_NOTIFY_SLACK_WEBHOOK_URL",
		"NEXUS_HILBERT_NOTIFY_FEISHU_ENABLED", "NEXUS_HILBERT_NOTIFY_FEISHU_NAME", "NEXUS_HILBERT_NOTIFY_FEISHU_WEBHOOK_URL", "NEXUS_HILBERT_NOTIFY_FEISHU_SECRET",
		"NEXUS_HILBERT_NOTIFY_DINGTALK_ENABLED", "NEXUS_HILBERT_NOTIFY_DINGTALK_NAME", "NEXUS_HILBERT_NOTIFY_DINGTALK_WEBHOOK_URL", "NEXUS_HILBERT_NOTIFY_DINGTALK_SECRET",
		"NEXUS_HILBERT_ALERT_ENABLED", "NEXUS_HILBERT_ALERT_COOLDOWN", "NEXUS_HILBERT_ALERT_CPU_PERCENT", "NEXUS_HILBERT_ALERT_MEM_PERCENT",
		"NEXUS_HILBERT_ALERT_DISK_USED_PERCENT", "NEXUS_HILBERT_ALERT_LOAD1", "NEXUS_HILBERT_ALERT_NATIVE_EPISODES_ENABLED", "NEXUS_HILBERT_ALERT_RESOURCE_RESOLVE_ENABLED", "NEXUS_HILBERT_ALERT_CASES_ENABLED", "NEXUS_HILBERT_ALERT_CASE_AI_ENABLED", "NEXUS_HILBERT_ALERT_CASE_AI_DAILY_LIMIT", "NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_STRATEGY", "NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_FAMILY_STRATEGIES", "NEXUS_HILBERT_ALERT_INVESTIGATION_MAX_CONCURRENT",
		"NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN", "NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS",
		"NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_DOMAIN_ID", "NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ORIGIN_ID",
		"NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_MODE", "NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ACTIVE_WRITES", "NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_UID",
		"NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_LABEL", "NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_MAP",
		"NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ALLOWED_ENVIRONMENTS", "NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_EXPECTED_CONTROLS",
		"NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_WATCHDOG_REPEAT", "NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_WATCHDOG_GRACE",
		"NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_REQUEST_TIMEOUT", "NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_MAX_INFLIGHT",
		"NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_RATE_PER_SECOND", "NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_RATE_BURST",
	}
	for _, k := range vars {
		t.Setenv(k, "")
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr default = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.MetricsAddr != ":9100" {
		t.Errorf("MetricsAddr default = %q, want :9100", cfg.MetricsAddr)
	}
	if cfg.TunnelAddr != ":40012" {
		t.Errorf("TunnelAddr default = %q, want :40012", cfg.TunnelAddr)
	}
	if cfg.K8sEventRetention != 24*time.Hour {
		t.Errorf("K8sEventRetention default = %v, want 24h", cfg.K8sEventRetention)
	}
	if cfg.K8sEventMaxPerCluster != 5000 {
		t.Errorf("K8sEventMaxPerCluster default = %d, want 5000", cfg.K8sEventMaxPerCluster)
	}
	if cfg.K8sEventCleanupInterval != time.Hour {
		t.Errorf("K8sEventCleanupInterval default = %v, want 1h", cfg.K8sEventCleanupInterval)
	}
	if cfg.K8sChartTLSInsecure {
		t.Errorf("K8sChartTLSInsecure default = true, want false")
	}
	if cfg.DB.Dialect != "mysql" {
		t.Errorf("DB.Dialect default = %q, want mysql", cfg.DB.Dialect)
	}
	wantDSN := "nexus_hilbert:nexus_hilbert@tcp(127.0.0.1:3306)/nexus_hilbert?parseTime=true&charset=utf8mb4&loc=Local"
	if cfg.DB.DSN != wantDSN {
		t.Errorf("DB.DSN default = %q, want %q", cfg.DB.DSN, wantDSN)
	}
	if cfg.DB.Path != "./data/nexus_hilbert.db" {
		t.Errorf("DB.Path default = %q, want ./data/nexus_hilbert.db", cfg.DB.Path)
	}
	if cfg.DB.MaxOpenConns != 50 || cfg.DB.MaxIdleConns != 10 {
		t.Errorf("DB pool defaults = %d/%d, want 50/10", cfg.DB.MaxOpenConns, cfg.DB.MaxIdleConns)
	}
	if cfg.JWT.AccessTTL != 15*time.Minute {
		t.Errorf("JWT.AccessTTL default = %v, want 15m", cfg.JWT.AccessTTL)
	}
	if cfg.JWT.RefreshTTL != 7*24*time.Hour {
		t.Errorf("JWT.RefreshTTL default = %v, want 168h", cfg.JWT.RefreshTTL)
	}
	if cfg.OpenAI.Model != "gpt-5.4" {
		t.Errorf("OpenAI.Model default = %q, want gpt-5.4", cfg.OpenAI.Model)
	}
	if cfg.LLM.MiniMax.Model != "MiniMax-M2.7" {
		t.Errorf("LLM.MiniMax.Model default = %q, want MiniMax-M2.7", cfg.LLM.MiniMax.Model)
	}
	if cfg.LLM.Xiaomi.Model != "mimo-v2.5-pro" {
		t.Errorf("LLM.Xiaomi.Model default = %q, want mimo-v2.5-pro", cfg.LLM.Xiaomi.Model)
	}
	if cfg.Admin.Email != "" {
		t.Errorf("Admin.Email default = %q, want empty", cfg.Admin.Email)
	}
	if cfg.Admin.Password != "" {
		t.Errorf("Admin.Password default = %q, want empty", cfg.Admin.Password)
	}
	if cfg.Logs.URL != "http://loki:3100" {
		t.Errorf("Logs.URL default = %q, want embedded loki", cfg.Logs.URL)
	}
	if cfg.Traces.URL != "http://tempo:3200" {
		t.Errorf("Traces.URL default = %q, want embedded tempo", cfg.Traces.URL)
	}
	if cfg.FrontierClient.Addr != "frontier:40011" {
		t.Errorf("FrontierClient.Addr default = %q, want frontier:40011", cfg.FrontierClient.Addr)
	}
	if cfg.FrontierClient.ServiceName != "nexus-hilbert-manager" {
		t.Errorf("FrontierClient.ServiceName default = %q, want nexus-hilbert-manager", cfg.FrontierClient.ServiceName)
	}
	if cfg.Edge.CollectorMode != "off" {
		t.Errorf("Edge.CollectorMode default = %q, want off", cfg.Edge.CollectorMode)
	}
	if cfg.Edge.ScrapeConfigFile != "/etc/nexus-hilbert/scrape.yaml" {
		t.Errorf("Edge.ScrapeConfigFile default = %q, want /etc/nexus-hilbert/scrape.yaml", cfg.Edge.ScrapeConfigFile)
	}
	if cfg.Edge.CollectorInterval != 10*time.Second {
		t.Errorf("Edge.CollectorInterval default = %v, want 10s", cfg.Edge.CollectorInterval)
	}
	if cfg.Prom.Enabled {
		t.Errorf("Prom.Enabled default = true, want false")
	}
	if cfg.Prom.URL != "http://prometheus:9090" {
		t.Errorf("Prom.URL default = %q, want http://prometheus:9090", cfg.Prom.URL)
	}
	if cfg.Prom.RemoteWriteURL != "" {
		t.Errorf("Prom.RemoteWriteURL default = %q, want empty", cfg.Prom.RemoteWriteURL)
	}
	if cfg.Prom.QueryURL != "" {
		t.Errorf("Prom.QueryURL default = %q, want empty", cfg.Prom.QueryURL)
	}
	if !cfg.Notification.Enabled {
		t.Errorf("Notification.Enabled default = false, want true (notifications allowed by default; configured channels deliver)")
	}
	if cfg.Notification.Timeout != 10*time.Second {
		t.Errorf("Notification.Timeout default = %v, want 10s", cfg.Notification.Timeout)
	}
	if len(cfg.Notification.DefaultChannels) != 0 {
		t.Errorf("Notification.DefaultChannels default = %#v, want empty (log channel removed 2026-05)", cfg.Notification.DefaultChannels)
	}
	if cfg.Notification.Webhook.Enabled {
		t.Errorf("Notification.Webhook.Enabled default = true, want false")
	}
	if cfg.Notification.Slack.Enabled {
		t.Errorf("Notification.Slack.Enabled default = true, want false")
	}
	if cfg.Notification.Feishu.Enabled {
		t.Errorf("Notification.Feishu.Enabled default = true, want false")
	}
	if cfg.Notification.DingTalk.Enabled {
		t.Errorf("Notification.DingTalk.Enabled default = true, want false")
	}
	if !cfg.Alert.Enabled {
		t.Errorf("Alert.Enabled default = false, want true")
	}
	if cfg.Alert.Cooldown != 10*time.Minute {
		t.Errorf("Alert.Cooldown default = %v, want 10m", cfg.Alert.Cooldown)
	}
	if cfg.Alert.CPUPercent != 90 {
		t.Errorf("Alert.CPUPercent default = %v, want 90", cfg.Alert.CPUPercent)
	}
	if cfg.Alert.MemPercent != 90 {
		t.Errorf("Alert.MemPercent default = %v, want 90", cfg.Alert.MemPercent)
	}
	if cfg.Alert.DiskUsedPercent != 90 {
		t.Errorf("Alert.DiskUsedPercent default = %v, want 90", cfg.Alert.DiskUsedPercent)
	}
	if cfg.Alert.Load1 != 0 {
		t.Errorf("Alert.Load1 default = %v, want 0", cfg.Alert.Load1)
	}
}

func TestLoadTelemetryURLCanBeExplicitlyDisabled(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_LOG_QUERY_URL", "off")
	t.Setenv("NEXUS_HILBERT_TRACE_QUERY_URL", "disabled")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Logs.URL != "" {
		t.Errorf("Logs.URL = %q, want empty when disabled", cfg.Logs.URL)
	}
	if cfg.Traces.URL != "" {
		t.Errorf("Traces.URL = %q, want empty when disabled", cfg.Traces.URL)
	}
}

// TestLoadPromOverrides exercises the new Prom env vars.
func TestLoadPromOverrides(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_PROM_ENABLED", "true")
	t.Setenv("NEXUS_HILBERT_PROM_URL", "http://prom-staging:9090")
	t.Setenv("NEXUS_HILBERT_PROM_REMOTE_WRITE_URL", "http://victoriametrics:8428/api/v1/write")
	t.Setenv("NEXUS_HILBERT_PROM_QUERY_URL", "http://thanos-query:9090")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Prom.Enabled {
		t.Errorf("Prom.Enabled = false, want true")
	}
	if cfg.Prom.URL != "http://prom-staging:9090" {
		t.Errorf("Prom.URL = %q", cfg.Prom.URL)
	}
	if cfg.Prom.RemoteWriteURL != "http://victoriametrics:8428/api/v1/write" {
		t.Errorf("Prom.RemoteWriteURL = %q", cfg.Prom.RemoteWriteURL)
	}
	if cfg.Prom.QueryURL != "http://thanos-query:9090" {
		t.Errorf("Prom.QueryURL = %q", cfg.Prom.QueryURL)
	}
}

// TestLoadAlertmanagerOverrides exercises the Alertmanager sample-source env
// vars.
func TestLoadAlertmanagerOverrides(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_URL", "http://alertmanager:9093/")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_BEARER_TOKEN", "am-token")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_BASIC_USER", "am-user")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_BASIC_PASSWORD", "am-pass")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_TLS_INSECURE", "true")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_TLS_CA_FILE", "/etc/ssl/am-ca.pem")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Alertmanager.URL != "http://alertmanager:9093" {
		t.Errorf("Alertmanager.URL = %q", cfg.Alertmanager.URL)
	}
	if cfg.Alertmanager.BearerToken != "am-token" {
		t.Errorf("Alertmanager.BearerToken = %q", cfg.Alertmanager.BearerToken)
	}
	if cfg.Alertmanager.BasicUser != "am-user" || cfg.Alertmanager.BasicPassword != "am-pass" {
		t.Errorf("Alertmanager basic = %q/%q", cfg.Alertmanager.BasicUser, cfg.Alertmanager.BasicPassword)
	}
	if !cfg.Alertmanager.TLSInsecure || cfg.Alertmanager.TLSCAPath != "/etc/ssl/am-ca.pem" {
		t.Errorf("Alertmanager TLS = insecure:%v ca:%q", cfg.Alertmanager.TLSInsecure, cfg.Alertmanager.TLSCAPath)
	}
}

func TestLoadAlertNativeEpisodesGate(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_ALERT_NATIVE_EPISODES_ENABLED", "true")
	t.Setenv("NEXUS_HILBERT_ALERT_RESOURCE_RESOLVE_ENABLED", "true")
	t.Setenv("NEXUS_HILBERT_ALERT_CASES_ENABLED", "true")
	t.Setenv("NEXUS_HILBERT_ALERT_CASE_AI_ENABLED", "true")
	t.Setenv("NEXUS_HILBERT_ALERT_CASE_AI_DAILY_LIMIT", "20")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Alert.NativeEpisodesEnabled || !cfg.Alert.ResourceResolveEnabled || !cfg.Alert.CasesEnabled || !cfg.Alert.CaseAIEnabled {
		t.Fatalf("native episodes/resource resolve/cases/ai = %v/%v/%v/%v, want all true", cfg.Alert.NativeEpisodesEnabled, cfg.Alert.ResourceResolveEnabled, cfg.Alert.CasesEnabled, cfg.Alert.CaseAIEnabled)
	}
}

func TestLoadAlertIngestOverrides(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN", " current-token ")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS", "old-1, old-2")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_DOMAIN_ID", "prod")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ORIGIN_ID", "am-a")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_MODE", "SHADOW")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ACTIVE_WRITES", "true")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_UID", "cluster-uid-1")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_LABEL", "k8s_cluster")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_MAP", "prod=cluster-uid-1")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ALLOWED_ENVIRONMENTS", "prod,staging")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_EXPECTED_CONTROLS", "Watchdog,InfoInhibitor")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_WATCHDOG_REPEAT", "6h")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_WATCHDOG_GRACE", "20m")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_REQUEST_TIMEOUT", "3s")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_MAX_INFLIGHT", "7")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_RATE_PER_SECOND", "12.5")
	t.Setenv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_RATE_BURST", "25")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	got := cfg.AlertIngest
	if got.Token != "current-token" || len(got.PreviousTokens) != 2 || got.PreviousTokens[0] != "old-1" || got.PreviousTokens[1] != "old-2" {
		t.Errorf("tokens = %q / %v", got.Token, got.PreviousTokens)
	}
	if got.DomainID != "prod" || got.OriginID != "am-a" || got.Mode != "shadow" {
		t.Errorf("ids/mode = %q/%q/%q", got.DomainID, got.OriginID, got.Mode)
	}
	if !got.ActiveWritesEnabled {
		t.Error("ActiveWritesEnabled = false, want true")
	}
	if got.ClusterUID != "cluster-uid-1" || got.ClusterLabel != "k8s_cluster" || got.ClusterMap != "prod=cluster-uid-1" {
		t.Errorf("cluster = %q/%q/%q", got.ClusterUID, got.ClusterLabel, got.ClusterMap)
	}
	if len(got.AllowedEnvironments) != 2 || got.AllowedEnvironments[0] != "prod" || got.AllowedEnvironments[1] != "staging" {
		t.Errorf("allowed envs = %v", got.AllowedEnvironments)
	}
	if len(got.ExpectedControls) != 2 || got.ExpectedControls[0] != "Watchdog" || got.ExpectedControls[1] != "InfoInhibitor" {
		t.Errorf("expected controls = %v", got.ExpectedControls)
	}
	if got.WatchdogRepeat != 6*time.Hour || got.WatchdogGrace != 20*time.Minute || got.RequestTimeout != 3*time.Second || got.MaxInflight != 7 {
		t.Errorf("durations/inflight = %v/%v/%v/%d", got.WatchdogRepeat, got.WatchdogGrace, got.RequestTimeout, got.MaxInflight)
	}
	if got.RatePerSecond != 12.5 || got.RateBurst != 25 {
		t.Errorf("rate limit = %v/%d", got.RatePerSecond, got.RateBurst)
	}
}

// TestLoadEdgeCollectorOverrides exercises the new env vars added for the
// embedded/scrape mode split.
func TestLoadEdgeCollectorOverrides(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_EDGE_COLLECTOR_MODE", "scrape")
	t.Setenv("NEXUS_HILBERT_EDGE_SCRAPE_CONFIG_FILE", "/opt/nexus-hilbert/scrape.yaml")
	t.Setenv("NEXUS_HILBERT_EDGE_COLLECTOR_INTERVAL", "30s")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Edge.CollectorMode != "scrape" {
		t.Errorf("Edge.CollectorMode = %q", cfg.Edge.CollectorMode)
	}
	if cfg.Edge.ScrapeConfigFile != "/opt/nexus-hilbert/scrape.yaml" {
		t.Errorf("Edge.ScrapeConfigFile = %q", cfg.Edge.ScrapeConfigFile)
	}
	if cfg.Edge.CollectorInterval != 30*time.Second {
		t.Errorf("Edge.CollectorInterval = %v", cfg.Edge.CollectorInterval)
	}
}

func TestLoadK8sEventRetentionOverrides(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_K8S_EVENT_RETENTION", "48h")
	t.Setenv("NEXUS_HILBERT_K8S_EVENT_MAX_PER_CLUSTER", "10000")
	t.Setenv("NEXUS_HILBERT_K8S_EVENT_CLEANUP_INTERVAL", "30m")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.K8sEventRetention != 48*time.Hour {
		t.Errorf("K8sEventRetention = %v, want 48h", cfg.K8sEventRetention)
	}
	if cfg.K8sEventMaxPerCluster != 10000 {
		t.Errorf("K8sEventMaxPerCluster = %d, want 10000", cfg.K8sEventMaxPerCluster)
	}
	if cfg.K8sEventCleanupInterval != 30*time.Minute {
		t.Errorf("K8sEventCleanupInterval = %v, want 30m", cfg.K8sEventCleanupInterval)
	}
}

func TestLoadK8sChartTLSInsecureOverride(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_K8S_CHART_TLS_INSECURE", "true")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.K8sChartTLSInsecure {
		t.Errorf("K8sChartTLSInsecure = false, want true")
	}
}

func TestLoadNotificationOverrides(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_NOTIFY_ENABLED", "true")
	t.Setenv("NEXUS_HILBERT_NOTIFY_DEFAULT_CHANNELS", "slack, feishu;webhook")
	t.Setenv("NEXUS_HILBERT_NOTIFY_TIMEOUT", "15s")
	t.Setenv("NEXUS_HILBERT_NOTIFY_WEBHOOK_ENABLED", "true")
	t.Setenv("NEXUS_HILBERT_NOTIFY_WEBHOOK_NAME", "ops-webhook")
	t.Setenv("NEXUS_HILBERT_NOTIFY_WEBHOOK_URL", "https://example.com/notify")
	t.Setenv("NEXUS_HILBERT_NOTIFY_WEBHOOK_SECRET", "webhook-secret")
	t.Setenv("NEXUS_HILBERT_NOTIFY_SLACK_ENABLED", "true")
	t.Setenv("NEXUS_HILBERT_NOTIFY_SLACK_WEBHOOK_URL", "https://hooks.slack.test/services/xxx")
	t.Setenv("NEXUS_HILBERT_NOTIFY_FEISHU_ENABLED", "true")
	t.Setenv("NEXUS_HILBERT_NOTIFY_FEISHU_WEBHOOK_URL", "https://open.feishu.test/hook/xxx")
	t.Setenv("NEXUS_HILBERT_NOTIFY_FEISHU_SECRET", "feishu-secret")
	t.Setenv("NEXUS_HILBERT_NOTIFY_DINGTALK_ENABLED", "true")
	t.Setenv("NEXUS_HILBERT_NOTIFY_DINGTALK_WEBHOOK_URL", "https://oapi.dingtalk.test/robot/send")
	t.Setenv("NEXUS_HILBERT_NOTIFY_DINGTALK_SECRET", "dingtalk-secret")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Notification.Enabled {
		t.Errorf("Notification.Enabled = false, want true")
	}
	wantChannels := []string{"slack", "feishu", "webhook"}
	if len(cfg.Notification.DefaultChannels) != len(wantChannels) {
		t.Fatalf("Notification.DefaultChannels = %#v, want %#v", cfg.Notification.DefaultChannels, wantChannels)
	}
	for i, want := range wantChannels {
		if cfg.Notification.DefaultChannels[i] != want {
			t.Errorf("Notification.DefaultChannels[%d] = %q, want %q", i, cfg.Notification.DefaultChannels[i], want)
		}
	}
	if cfg.Notification.Timeout != 15*time.Second {
		t.Errorf("Notification.Timeout = %v, want 15s", cfg.Notification.Timeout)
	}
	if !cfg.Notification.Webhook.Enabled || cfg.Notification.Webhook.Name != "ops-webhook" {
		t.Errorf("Notification.Webhook = %+v", cfg.Notification.Webhook)
	}
	if cfg.Notification.Webhook.URL != "https://example.com/notify" {
		t.Errorf("Notification.Webhook.URL = %q", cfg.Notification.Webhook.URL)
	}
	if cfg.Notification.Webhook.Secret != "webhook-secret" {
		t.Errorf("Notification.Webhook.Secret not loaded")
	}
	if !cfg.Notification.Slack.Enabled || cfg.Notification.Slack.URL == "" {
		t.Errorf("Notification.Slack = %+v", cfg.Notification.Slack)
	}
	if !cfg.Notification.Feishu.Enabled || cfg.Notification.Feishu.Secret != "feishu-secret" {
		t.Errorf("Notification.Feishu = %+v", cfg.Notification.Feishu)
	}
	if !cfg.Notification.DingTalk.Enabled || cfg.Notification.DingTalk.Secret != "dingtalk-secret" {
		t.Errorf("Notification.DingTalk = %+v", cfg.Notification.DingTalk)
	}
}

func TestLoadAlertOverrides(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_ALERT_ENABLED", "false")
	t.Setenv("NEXUS_HILBERT_ALERT_COOLDOWN", "30m")
	t.Setenv("NEXUS_HILBERT_ALERT_CPU_PERCENT", "85.5")
	t.Setenv("NEXUS_HILBERT_ALERT_MEM_PERCENT", "88")
	t.Setenv("NEXUS_HILBERT_ALERT_DISK_USED_PERCENT", "92")
	t.Setenv("NEXUS_HILBERT_ALERT_LOAD1", "8")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Alert.Enabled {
		t.Errorf("Alert.Enabled = true, want false")
	}
	if cfg.Alert.Cooldown != 30*time.Minute {
		t.Errorf("Alert.Cooldown = %v, want 30m", cfg.Alert.Cooldown)
	}
	if cfg.Alert.CPUPercent != 85.5 {
		t.Errorf("Alert.CPUPercent = %v, want 85.5", cfg.Alert.CPUPercent)
	}
	if cfg.Alert.MemPercent != 88 {
		t.Errorf("Alert.MemPercent = %v, want 88", cfg.Alert.MemPercent)
	}
	if cfg.Alert.DiskUsedPercent != 92 {
		t.Errorf("Alert.DiskUsedPercent = %v, want 92", cfg.Alert.DiskUsedPercent)
	}
	if cfg.Alert.Load1 != 8 {
		t.Errorf("Alert.Load1 = %v, want 8", cfg.Alert.Load1)
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_DB_DIALECT", "sqlite")
	t.Setenv("NEXUS_HILBERT_DB_DSN", "u:p@tcp(db:3306)/nexus_hilbert")
	t.Setenv("NEXUS_HILBERT_DB_PATH", "/var/lib/nexus-hilbert/db.sqlite")
	t.Setenv("NEXUS_HILBERT_ADMIN_EMAIL", "root@example.com")
	t.Setenv("NEXUS_HILBERT_ADMIN_PASSWORD", "s3cret")
	t.Setenv("NEXUS_HILBERT_FRONTIER_ADDR", "frontier-staging:31011")
	t.Setenv("NEXUS_HILBERT_FRONTIER_SERVICE_NAME", "nexus-hilbert-manager-staging")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DB.Dialect != "sqlite" {
		t.Errorf("DB.Dialect = %q", cfg.DB.Dialect)
	}
	if cfg.DB.DSN != "u:p@tcp(db:3306)/nexus_hilbert" {
		t.Errorf("DB.DSN = %q", cfg.DB.DSN)
	}
	if cfg.DB.Path != "/var/lib/nexus-hilbert/db.sqlite" {
		t.Errorf("DB.Path = %q", cfg.DB.Path)
	}
	if cfg.Admin.Email != "root@example.com" {
		t.Errorf("Admin.Email = %q", cfg.Admin.Email)
	}
	if cfg.Admin.Password != "s3cret" {
		t.Errorf("Admin.Password = %q", cfg.Admin.Password)
	}
	if cfg.FrontierClient.Addr != "frontier-staging:31011" {
		t.Errorf("FrontierClient.Addr = %q", cfg.FrontierClient.Addr)
	}
	if cfg.FrontierClient.ServiceName != "nexus-hilbert-manager-staging" {
		t.Errorf("FrontierClient.ServiceName = %q", cfg.FrontierClient.ServiceName)
	}
}

func TestLoadUpgradeReleaseOverrides(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_RELEASE_API_URL", "https://mirror.example.com/latest.json")
	t.Setenv("NEXUS_HILBERT_RELEASE_API_URLS", "https://a.example.com/latest.json,https://b.example.com/latest.json")
	t.Setenv("NEXUS_HILBERT_RELEASE_DOWNLOAD_BASE", "https://mirror.example.com/releases/download")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Upgrade.ReleaseAPIURL != "https://mirror.example.com/latest.json" {
		t.Errorf("Upgrade.ReleaseAPIURL = %q", cfg.Upgrade.ReleaseAPIURL)
	}
	if got := strings.Join(cfg.Upgrade.ReleaseAPIURLs, ","); got != "https://a.example.com/latest.json,https://b.example.com/latest.json" {
		t.Errorf("Upgrade.ReleaseAPIURLs = %q", got)
	}
	if cfg.Upgrade.DownloadBase != "https://mirror.example.com/releases/download" {
		t.Errorf("Upgrade.DownloadBase = %q", cfg.Upgrade.DownloadBase)
	}
}

func TestLoadDBPool(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_DB_MAX_OPEN_CONNS", "20")
	t.Setenv("NEXUS_HILBERT_DB_MAX_IDLE_CONNS", "5")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DB.MaxOpenConns != 20 || cfg.DB.MaxIdleConns != 5 {
		t.Fatalf("DB pool overrides = %d/%d, want 20/5", cfg.DB.MaxOpenConns, cfg.DB.MaxIdleConns)
	}
	for _, key := range []string{"NEXUS_HILBERT_DB_MAX_OPEN_CONNS", "NEXUS_HILBERT_DB_MAX_IDLE_CONNS"} {
		for _, value := range []string{"-1", "0", "invalid", "1.5"} {
			t.Run(key+"/"+value, func(t *testing.T) {
				t.Setenv(key, value)
				if _, err := Load(); err == nil || !strings.Contains(err.Error(), key) {
					t.Fatalf("Load with %s=%s returned %v", key, value, err)
				}
			})
		}
	}
}

func TestLoadCMDBAPIURL(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_CMDB_API_URL", "http://nexus-hilbert-cmdb:8082")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CMDB.APIURL != "http://nexus-hilbert-cmdb:8082" {
		t.Fatalf("CMDB.APIURL = %q, want http://nexus-hilbert-cmdb:8082", cfg.CMDB.APIURL)
	}

	t.Setenv("NEXUS_HILBERT_CMDB_API_URL", "")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CMDB.APIURL != "" {
		t.Fatalf("CMDB.APIURL = %q, want empty", cfg.CMDB.APIURL)
	}
}

func TestLoadCMDBQualityIntervals(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_CMDB_QUALITY_MONITOR_INTERVAL", "")
	t.Setenv("NEXUS_HILBERT_CMDB_QUALITY_SNAPSHOT_INTERVAL", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CMDBQuality.MonitorInterval != 5*time.Minute || cfg.CMDBQuality.SnapshotInterval != 0 {
		t.Fatalf("quality defaults = %s/%s", cfg.CMDBQuality.MonitorInterval, cfg.CMDBQuality.SnapshotInterval)
	}

	t.Setenv("NEXUS_HILBERT_CMDB_QUALITY_MONITOR_INTERVAL", "2m")
	t.Setenv("NEXUS_HILBERT_CMDB_QUALITY_SNAPSHOT_INTERVAL", "1h")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CMDBQuality.MonitorInterval != 2*time.Minute || cfg.CMDBQuality.SnapshotInterval != time.Hour {
		t.Fatalf("quality overrides = %s/%s", cfg.CMDBQuality.MonitorInterval, cfg.CMDBQuality.SnapshotInterval)
	}

	t.Setenv("NEXUS_HILBERT_CMDB_QUALITY_MONITOR_INTERVAL", "0")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CMDBQuality.MonitorInterval != 0 {
		t.Fatalf("disabled monitor interval = %s", cfg.CMDBQuality.MonitorInterval)
	}
}

func TestLoadCMDBACLMode(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_CMDB_ACL_MODE", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CMDBACL.Mode != "off" {
		t.Fatalf("default ACL mode = %q, want off", cfg.CMDBACL.Mode)
	}
	for _, tc := range []struct{ raw, want string }{
		{"shadow", "shadow"}, {" ENFORCE ", "enforce"}, {"off", "off"}, {"bogus", "off"}, {"0", "off"},
	} {
		t.Setenv("NEXUS_HILBERT_CMDB_ACL_MODE", tc.raw)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.CMDBACL.Mode != tc.want {
			t.Errorf("mode %q = %q, want %q", tc.raw, cfg.CMDBACL.Mode, tc.want)
		}
	}
}

func TestLoadCMDBACLAuditRetentionDays(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS", "")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CMDBACL.AuditRetentionDays != 180 {
		t.Fatalf("default retention days = %d, want 180", cfg.CMDBACL.AuditRetentionDays)
	}
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{"30", 30}, {" 365 ", 365}, {"0", 180}, {"-5", 180}, {"bogus", 180}, {"40000", 180},
	} {
		t.Setenv("NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS", tc.raw)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.CMDBACL.AuditRetentionDays != tc.want {
			t.Errorf("retention days %q = %d, want %d", tc.raw, cfg.CMDBACL.AuditRetentionDays, tc.want)
		}
	}
}

func TestEnvHelpersReadNewPrefix(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_CONFIG_STR", "new")
	if got := getEnv("NEXUS_HILBERT_CONFIG_STR", "def"); got != "new" {
		t.Fatalf("getEnv = %q, want new", got)
	}

	t.Setenv("NEXUS_HILBERT_CONFIG_BOOL", "true")
	if !getEnvBool("NEXUS_HILBERT_CONFIG_BOOL", false) {
		t.Fatal("getEnvBool did not read the new prefix")
	}

	t.Setenv("NEXUS_HILBERT_CONFIG_CSV", " a, b; c ")
	if got := strings.Join(getEnvCSV("NEXUS_HILBERT_CONFIG_CSV", nil), "|"); got != "a|b|c" {
		t.Fatalf("getEnvCSV = %q, want a|b|c", got)
	}

	t.Setenv("NEXUS_HILBERT_CONFIG_INT", "-3")
	if got := getEnvInt("NEXUS_HILBERT_CONFIG_INT", 7); got != -3 {
		t.Fatalf("getEnvInt = %d, want -3", got)
	}

	t.Setenv("NEXUS_HILBERT_CONFIG_FLOAT", "1.5")
	if got := getEnvFloat("NEXUS_HILBERT_CONFIG_FLOAT", 0); got != 1.5 {
		t.Fatalf("getEnvFloat = %v, want 1.5", got)
	}

	t.Setenv("NEXUS_HILBERT_CONFIG_DUR", "30")
	if got := getEnvDuration("NEXUS_HILBERT_CONFIG_DUR", time.Second); got != 30*time.Second {
		t.Fatalf("getEnvDuration = %v, want 30s", got)
	}

	t.Setenv("NEXUS_HILBERT_CONFIG_URL", "off")
	if got := getOptionalURL("NEXUS_HILBERT_CONFIG_URL", "http://def"); got != "" {
		t.Fatalf("getOptionalURL = %q, want empty for off", got)
	}

	t.Setenv("NEXUS_HILBERT_CONFIG_LEGACY", "legacy")
	if got := getEnv("NEXUS_HILBERT_CONFIG_LEGACY", "def"); got != "legacy" {
		t.Fatalf("getEnv legacy fallback = %q, want legacy", got)
	}
}

func TestLoadAlertCaseInvestigationStrategy(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_STRATEGY", "CASE")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Alert.CaseInvestigationStrategy != "case" {
		t.Fatalf("strategy = %q, want case", cfg.Alert.CaseInvestigationStrategy)
	}
	t.Setenv("NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_STRATEGY", "invalid")
	if _, err := Load(); err == nil {
		t.Fatal("invalid case investigation strategy must be rejected")
	}
}

func TestLoadAlertCaseInvestigationFamilyStrategies(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_STRATEGY", "observe")
	t.Setenv("NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_FAMILY_STRATEGIES", "Disk=CASE, network=legacy")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Alert.InvestigationStrategyForFamily("disk") != "case" ||
		cfg.Alert.InvestigationStrategyForFamily("network") != "legacy" ||
		cfg.Alert.InvestigationStrategyForFamily("pod") != "observe" {
		t.Fatalf("family strategies = %#v global=%q", cfg.Alert.CaseInvestigationFamilyStrategies, cfg.Alert.CaseInvestigationStrategy)
	}
	t.Setenv("NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_FAMILY_STRATEGIES", "disk=bogus")
	if _, err := Load(); err == nil {
		t.Fatal("invalid family strategy must be rejected")
	}
	t.Setenv("NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_FAMILY_STRATEGIES", "=case")
	if _, err := Load(); err == nil {
		t.Fatal("empty family must be rejected")
	}
}

func TestLoadAlertInvestigationMaxConcurrent(t *testing.T) {
	t.Setenv("NEXUS_HILBERT_ALERT_INVESTIGATION_MAX_CONCURRENT", "7")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Alert.InvestigationMaxConcurrent != 7 {
		t.Fatalf("max concurrent = %d, want 7", cfg.Alert.InvestigationMaxConcurrent)
	}
	t.Setenv("NEXUS_HILBERT_ALERT_INVESTIGATION_MAX_CONCURRENT", "0")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Alert.InvestigationMaxConcurrent != 5 {
		t.Fatalf("invalid floor should default to 5, got %d", cfg.Alert.InvestigationMaxConcurrent)
	}
}
