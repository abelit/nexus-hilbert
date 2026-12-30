// Package config loads runtime configuration from environment variables.
//
// MVP uses plain os.Getenv + sensible defaults (no YAML/viper dep yet).
// See .env.example at the repo root for the full list of variables.
//
// Field grouping reflects the post-pivot stack: HTTP / metrics, DB (MySQL
// default, SQLite opt-in), JWT (iam), OpenAI (llm), Admin bootstrap (cloud
// only), Edge (nexus-hilbert-edge).
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/envcompat"
)

// Config is the top-level runtime configuration shared by nexus-hilbert and
// nexus-hilbert-edge. Fields unused by one binary are simply ignored.
type Config struct {
	ExternalMCP ExternalMCPConfig
	HTTPAddr    string
	MetricsAddr string
	TunnelAddr  string

	// PublicURL is the canonical https URL operators use to reach this
	// manager from outside the docker network. Used to compose data
	// plane endpoints handed out to edges:
	// e.g. logs plugin pushes to PublicURL + "/loki/api/v1/push".
	// env: NEXUS_HILBERT_PUBLIC_URL (no default — empty disables data plane
	// plugin endpoints, which then prevents edges from being able to
	// push logs/traces).
	PublicURL string

	// K8sEventRetention caps how long manager keeps Kubernetes Events in its
	// local snapshot store. The event's Kubernetes timestamp is used before
	// last_seen_at so old Events do not live forever just because the API still
	// returns them.
	// env: NEXUS_HILBERT_K8S_EVENT_RETENTION; default 24h.
	K8sEventRetention time.Duration
	// K8sEventMaxPerCluster caps retained Kubernetes Events per cluster.
	// env: NEXUS_HILBERT_K8S_EVENT_MAX_PER_CLUSTER; default 5000.
	K8sEventMaxPerCluster int
	// K8sEventCleanupInterval controls how often the manager applies the two
	// Kubernetes Event retention guards.
	// env: NEXUS_HILBERT_K8S_EVENT_CLEANUP_INTERVAL; default 1h.
	K8sEventCleanupInterval time.Duration
	// K8sChartTLSInsecure allows generated Kubernetes Edge Helm commands to
	// skip TLS verification when pulling the chart from a self-signed OCI
	// registry. Keep false unless the chart registry uses a private certificate.
	// env: NEXUS_HILBERT_K8S_CHART_TLS_INSECURE; default false.
	K8sChartTLSInsecure bool

	DB             DBConfig
	JWT            JWTConfig
	OpenAI         OpenAIConfig
	LLM            LLMConfig
	Admin          AdminConfig
	Edge           EdgeConfig
	FrontierClient FrontierClientConfig
	Prom           PromConfig
	Alertmanager   AlertmanagerConfig
	AlertIngest    AlertIngestConfig
	Grafana        GrafanaConfig
	Notification   NotificationConfig
	Alert          AlertConfig
	Logs           LogsConfig
	Traces         TracesConfig
	Profiles       ProfilesConfig
	Upgrade        SystemUpgradeConfig
	PacketCapture  PacketCaptureConfig
	Skills         SkillsConfig
	FileStorage    CMDBFileStorageConfig
	CMDBQuality    CMDBQualityConfig
	CMDBACL        CMDBACLConfig
	CMDB           CMDBConfig
	YidaForms      YidaFormsConfig
}

// CMDBConfig holds the manager-side connection to the standalone CMDB
// service. An empty APIURL disables the assistant's CMDB tools.
// YidaFormsConfig configures the nexus-laplace-dingtalk form component
// metadata lookup used by the alert-binding editor. Empty values disable the
// form-field picker (the editor still allows manual field IDs).
type YidaFormsConfig struct {
	// BaseURL is the dingtalk service root, e.g.
	// http://nexus-laplace-dingtalk.cgzair-aiops.svc.cluster.local:8000.
	// env: NEXUS_HILBERT_YIDA_FORMS_BASE_URL.
	BaseURL string
	// Token is the Bearer API key from the dingtalk service's secret_keys list.
	// env: NEXUS_HILBERT_YIDA_FORMS_TOKEN.
	Token string
}

type CMDBConfig struct {
	// APIURL is the CMDB service root (e.g. http://nexus-hilbert-cmdb:8082).
	// The client appends /api/v1/cmdb. env: NEXUS_HILBERT_CMDB_API_URL.
	APIURL string
	// ServiceReadEnabled lets background AIOps investigations without an
	// interactive caller use a read-only service identity
	// (cmdb:read machine token). When false, background calls stay
	// fail-closed (ErrNoCaller). env: NEXUS_HILBERT_CMDB_SERVICE_READ.
	ServiceReadEnabled bool
}

// CMDBFileStorageConfig holds process-level defaults for the standalone CMDB
// service's attachment store. The admin settings page can override the saved
// storage backend and S3 connection; these values are the first-boot local
// directory and the default kkFileView endpoint.
type CMDBFileStorageConfig struct {
	// LocalDir is the directory used when the local backend is selected.
	// env: NEXUS_HILBERT_CMDB_FILE_DIR; default /var/lib/nexus-hilbert/cmdb-files.
	LocalDir string
	// Backend is the first-boot storage backend (local or s3). env:
	// NEXUS_HILBERT_CMDB_FILE_BACKEND; default local.
	Backend string
	// S3* are first-boot S3 defaults. They prefill the admin form even when
	// the local backend is active, so switching to S3 is one click.
	// env: NEXUS_HILBERT_CMDB_S3_*.
	S3EndpointURL string
	S3AccessKey   string
	S3SecretKey   string
	S3BucketName  string
	S3Region      string
	S3UseSSL      bool
	// PreviewURL is the browser-facing kkFileView endpoint. env:
	// NEXUS_HILBERT_CMDB_FILE_PREVIEW_URL; empty derives from NEXUS_HILBERT_PUBLIC_URL.
	PreviewURL string
	// FileFetchBaseURL is the base kkFileView uses to fetch the signed
	// capability URL. env: NEXUS_HILBERT_CMDB_FILE_FETCH_BASE_URL; empty falls back
	// to the frontend build-time base or the browser origin.
	FileFetchBaseURL string
	// PreviewInternalURL is how the CMDB process reaches the bundled
	// kkFileView for the settings "test connection" action. env:
	// NEXUS_HILBERT_CMDB_FILE_PREVIEW_INTERNAL_URL.
	PreviewInternalURL string
	// MaxFileSizeMB bounds one attachment before the saved setting exists.
	// env: NEXUS_HILBERT_CMDB_FILE_MAX_MB; default 50.
	MaxFileSizeMB int
}

// CMDBQualityConfig configures the standalone CMDB service's periodic data
// quality monitor. MonitorInterval also drives optional trend snapshots.
// env: NEXUS_HILBERT_CMDB_QUALITY_MONITOR_INTERVAL (default 5m; 0 disables)
// env: NEXUS_HILBERT_CMDB_QUALITY_SNAPSHOT_INTERVAL (default 0; 0 disables)
type CMDBQualityConfig struct {
	MonitorInterval  time.Duration
	SnapshotInterval time.Duration
}

// CMDBACLConfig controls RFC-013 access control. Mode is off (default, current
// compatibility), shadow (evaluate and log/audit would-deny but allow), or
// enforce (deny decisions at wired entry points). AuditRetentionDays is the
// explicit maintenance cleanup default (180 days when unset). env:
// NEXUS_HILBERT_CMDB_ACL_MODE, NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS.
type CMDBACLConfig struct {
	Mode               string
	AuditRetentionDays int
}

// ExternalMCPConfig controls the independent PAT-authenticated integration.
type ExternalMCPConfig struct {
	Enabled        bool
	WritesEnabled  bool
	AllowedOrigins []string
}

// SkillsConfig wires the manager-side subprocess skill loader. The
// loader scans each directory for skill.json manifests and registers
// them as ScopeManager SubprocessSkills (see internal/skill/loader.go).
//
// Default ExternalDirs is empty unless NEXUS_HILBERT_SKILLS_EXTERNAL_DIRS is
// set; on the deployed image the compose env block points it at
// /etc/nexus-hilbert/skills.
type SkillsConfig struct {
	// ExternalDirs is the comma-/colon-separated list of allowlist
	// roots the loader walks at startup. Each must be an absolute
	// path; relative or non-existent entries are skipped with a log
	// line.
	// env: NEXUS_HILBERT_SKILLS_EXTERNAL_DIRS; default empty.
	ExternalDirs []string
}

// LogsConfig wires the manager-side Loki query proxy. When
// URL is empty the Logs page returns 503 and the SPA shows a "logs
// disabled" state. Built-in deployments default URL to
// http://loki:3100 via the manager docker-compose env block.
type LogsConfig struct {
	// URL is the Loki API root the manager talks to for query_range /
	// labels / label values. env: NEXUS_HILBERT_LOG_QUERY_URL; defaults from
	// docker-compose env block to http://loki:3100.
	URL string
}

// TracesConfig wires the manager-side Tempo query proxy. Mirrors
// LogsConfig — same role for the trace signal. When URL is empty the
// Traces page returns 503 and the SPA shows a "traces disabled" state.
// Built-in deployments default URL to http://tempo:3200 via the manager
// docker-compose env block.
type TracesConfig struct {
	// URL is the Tempo HTTP listener root the manager talks to for
	// /api/search, /api/traces/<id>, and /api/search/tag/<tag>/values.
	// env: NEXUS_HILBERT_TRACE_QUERY_URL; defaults from docker-compose env
	// block to http://tempo:3200.
	URL string
}

// ProfilesConfig wires the manager-side Pyroscope query proxy.
type ProfilesConfig struct {
	URL string
}

// SystemUpgradeConfig supplies the default release feed for the Settings →
// Upgrade page. Admins can override both values in the UI; the env values here
// are the fallback when no system_settings row exists.
type SystemUpgradeConfig struct {
	// ReleaseAPIURL is a single release metadata URL.
	// env: NEXUS_HILBERT_RELEASE_API_URL; default built-in GitHub source.
	ReleaseAPIURL string
	// ReleaseAPIURLs is the ordered fallback list, comma/semicolon separated.
	// It takes precedence over ReleaseAPIURL when set.
	// env: NEXUS_HILBERT_RELEASE_API_URLS; default built-in GitHub sources.
	ReleaseAPIURLs []string
	// DownloadBase is prepended to versioned package names in the generated
	// upgrade commands.
	// env: NEXUS_HILBERT_RELEASE_DOWNLOAD_BASE; default GitHub Releases.
	DownloadBase string
}

// PacketCaptureConfig wires optional private packet dissection. Manager still
// stores and serves the raw PCAP when the parser is disabled; configured parser
// output is a Wireshark-style packet list / protocol tree / hex view.
type PacketCaptureConfig struct {
	// RawDir is the manager-owned private raw PCAP directory.
	// env: NEXUS_HILBERT_PACKET_CAPTURE_RAW_DIR; default inside the container data dir.
	RawDir string
	// ParserURL is the private pcap-parser HTTP root, for example
	// http://pcap-parser:8080. Empty disables parser integration.
	// env: NEXUS_HILBERT_PACKET_PARSER_URL; default empty.
	ParserURL string
	// PublicArtifactURL is the manager URL that the private parser can call
	// back to download a short-lived raw PCAP capability. Defaults to
	// NEXUS_HILBERT_PUBLIC_URL when empty.
	// env: NEXUS_HILBERT_PACKET_PARSER_ARTIFACT_BASE_URL; default empty.
	ParserArtifactBaseURL string
	// ParserTokenSecret signs short-lived raw download capabilities and
	// short-lived raw download capabilities. Empty disables parser integration.
	// env: NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET; default empty.
	ParserTokenSecret string
	// ParserManagerPrivateKeyFile is an Ed25519 PKIX private key PEM file used
	// to sign the pcap-parser manager_request_token. The parser receives the
	// corresponding public key.
	// env: NEXUS_HILBERT_PACKET_PARSER_MANAGER_PRIVATE_KEY_FILE; default empty.
	ParserManagerPrivateKeyFile string
	// ParserCAFile verifies the private parser service certificate.
	// env: NEXUS_HILBERT_PACKET_PARSER_CA_FILE; default empty uses system roots.
	ParserCAFile string
	// ParserTimeout caps a single parser request.
	// env: NEXUS_HILBERT_PACKET_PARSER_TIMEOUT; default 2m.
	ParserTimeout time.Duration
	// ParserMaxPackets/ParserMaxBytes cap parser output separately from
	// capture limits.
	// env: NEXUS_HILBERT_PACKET_PARSER_MAX_PACKETS / NEXUS_HILBERT_PACKET_PARSER_MAX_BYTES.
	ParserMaxPackets uint64
	ParserMaxBytes   uint64
	// ParserIncludeHex asks pcap-parser for Packet Bytes data.
	// env: NEXUS_HILBERT_PACKET_PARSER_INCLUDE_HEX; default true.
	ParserIncludeHex bool
}

// GrafanaConfig holds first-boot seed values for the Grafana integration.
// Runtime values (root URL, SA token) are read from system_settings and
// can be edited live in the UI; this struct only sets defaults applied
// when the corresponding rows are missing on first start.
type GrafanaConfig struct {
	// InternalRootURL is the URL the manager uses to reach Grafana via
	// the docker network. The compose-shipped Grafana lives at
	// http://grafana:3000/grafana (the /grafana sub-path comes from
	// GF_SERVER_SERVE_FROM_SUB_PATH=true). Operators pointing at a
	// real external Grafana override this in the UI on first run.
	// env: NEXUS_HILBERT_GRAFANA_INTERNAL_URL; default http://grafana:3000/grafana.
	InternalRootURL string

	// BootstrapUser / BootstrapPassword are the admin credentials the
	// manager uses ONCE at first boot to auto-create the nexus-hilbert SA +
	// token via the Grafana admin API. Only set for the embedded Grafana
	// shipped in our compose; for a customer-supplied external Grafana
	// these stay empty and bootstrap is skipped — the operator pastes
	// a manually-created token into the UI.
	// env: NEXUS_HILBERT_GRAFANA_BOOTSTRAP_USER (default admin) and
	//      NEXUS_HILBERT_GRAFANA_BOOTSTRAP_PASSWORD (no default — empty disables).
	BootstrapUser     string
	BootstrapPassword string

	// TLSInsecure skips cert verification when calling Grafana from the
	// manager. Symmetric with PromConfig.TLSInsecure — needed when
	// pointing at an external Grafana behind a self-signed cert.
	// env: NEXUS_HILBERT_GRAFANA_TLS_INSECURE; default false.
	TLSInsecure bool
}

// NotificationConfig controls outbound notifications for alerts, scheduled
// tasks, and future AIOps proactive recommendations.
//
// The concrete delivery adapters live in internal/pkg/notify. Keeping only
// plain configuration here avoids coupling config loading to any transport
// client.
type NotificationConfig struct {
	// Enabled gates all outbound notification sends.
	// env: NEXUS_HILBERT_NOTIFY_ENABLED; default true (configured channels deliver
	// out of the box; set false to mute all notifications).
	Enabled bool
	// DefaultChannels is the ordered channel name list used when a caller
	// does not specify explicit destinations.
	// env: NEXUS_HILBERT_NOTIFY_DEFAULT_CHANNELS; comma-separated; default empty.
	DefaultChannels []string
	// Timeout is the per-channel send timeout.
	// env: NEXUS_HILBERT_NOTIFY_TIMEOUT; default 10s.
	Timeout time.Duration

	// "log" channel was removed in 2026-05; alert_events table is the
	// authoritative audit. Webhook / IM channels remain.
	Webhook  NotifyWebhookConfig
	Slack    NotifyWebhookConfig
	Feishu   NotifyWebhookConfig
	DingTalk NotifyWebhookConfig
}

// NotifyWebhookConfig covers webhook-style channels. Slack, Feishu, and
// DingTalk use different payload shapes, but the endpoint/secret material
// they need is the same at config level.
type NotifyWebhookConfig struct {
	Enabled bool
	Name    string
	URL     string
	Secret  string
}

// AlertConfig controls built-in host monitoring alert evaluation. The
// evaluator consumes the closed-set HostMetricPoint fast path, so these
// rules work in both embedded and scrape collector modes.
type AlertConfig struct {
	// Enabled gates built-in host alert evaluation.
	// env: NEXUS_HILBERT_ALERT_ENABLED; default true.
	Enabled bool
	// Cooldown suppresses duplicate notifications for the same edge+rule.
	// env: NEXUS_HILBERT_ALERT_COOLDOWN; default 10m.
	Cooldown time.Duration
	// CPUPercent fires when cpu_pct >= threshold. 0 disables the rule.
	// env: NEXUS_HILBERT_ALERT_CPU_PERCENT; default 90.
	CPUPercent float64
	// MemPercent fires when mem_pct >= threshold. 0 disables the rule.
	// env: NEXUS_HILBERT_ALERT_MEM_PERCENT; default 90.
	MemPercent float64
	// DiskUsedPercent fires when disk_used_pct >= threshold. 0 disables the rule.
	// env: NEXUS_HILBERT_ALERT_DISK_USED_PERCENT; default 90.
	DiskUsedPercent float64
	// Load1 fires when load1 >= threshold. 0 disables the rule.
	// env: NEXUS_HILBERT_ALERT_LOAD1; default 0.
	Load1 float64
	// EvaluatorInterval is how often the pipeline evaluator scans edges
	// and queries Prom for `up` / remote_write health.
	// env: NEXUS_HILBERT_ALERT_EVAL_INTERVAL; default 5m (was 30s pre-2026-05-31 —
	// too noisy on long-firing rules, an always-true rule racked up
	// ~3900 alert_events in 32h). Notification cadence is independently
	// bounded by Alert.Cooldown so stretching this doesn't multiply
	// notifications — only the storage + evaluator-CPU side.
	EvaluatorInterval time.Duration
	// EdgeOfflineThreshold is the heartbeat staleness above which an edge
	// counts as offline.
	// env: NEXUS_HILBERT_ALERT_EDGE_OFFLINE_THRESHOLD; default 90s.
	EdgeOfflineThreshold time.Duration
	// PromIngestFailLimit is the consecutive remote_write failure count at
	// or above which the prom_ingest_fail rule fires.
	// env: NEXUS_HILBERT_ALERT_PROM_INGEST_FAIL_LIMIT; default 5.
	PromIngestFailLimit int
	// NativeEpisodesEnabled gates the M2.2 asynchronous native-event to
	// alert_episodes scanner. Default false until M0/M1 gates are closed.
	// env: NEXUS_HILBERT_ALERT_NATIVE_EPISODES_ENABLED; default false.
	NativeEpisodesEnabled bool
	// ResourceResolveEnabled gates the M2.3 asynchronous episode resource
	// identity resolver. Default false until CMDB/ACL gates are closed.
	// env: NEXUS_HILBERT_ALERT_RESOURCE_RESOLVE_ENABLED; default false.
	ResourceResolveEnabled bool
	// CasesEnabled gates the M3 fault case builder. Default false until M2
	// gates are closed.
	// env: NEXUS_HILBERT_ALERT_CASES_ENABLED; default false.
	CasesEnabled bool
	// CaseAIEnabled gates the M4 case-level AI report worker. Default false.
	// env: NEXUS_HILBERT_ALERT_CASE_AI_ENABLED; default false.
	CaseAIEnabled bool
	// CaseAIDailyLimit caps case-level AI report jobs per scope per UTC day.
	// env: NEXUS_HILBERT_ALERT_CASE_AI_DAILY_LIMIT; default 20.
	CaseAIDailyLimit int
	// CaseInvestigationStrategy selects the M4 single-investigation entry:
	// legacy keeps native per-incident auto investigations, observe disables
	// both automatic paths, and case routes automatic investigations only
	// through queued case reports. Default legacy until M3 gates close.
	// env: NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_STRATEGY; default legacy.
	CaseInvestigationStrategy string
	// CaseInvestigationFamilyStrategies optionally overrides the investigation
	// strategy per canonical fault family (for example disk=case, network=observe).
	// env: NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_FAMILY_STRATEGIES; default empty.
	CaseInvestigationFamilyStrategies map[string]string
	// InvestigationMaxConcurrent is the deployment-wide concurrent AI
	// investigation limit shared by native and case reports across replicas.
	// env: NEXUS_HILBERT_ALERT_INVESTIGATION_MAX_CONCURRENT; default 5.
	InvestigationMaxConcurrent int
}

// InvestigationStrategyForFamily resolves the configured M4 strategy for one
// fault family, falling back to the deployment default.
func (a AlertConfig) InvestigationStrategyForFamily(family string) string {
	family = strings.ToLower(strings.TrimSpace(family))
	if s := strings.ToLower(strings.TrimSpace(a.CaseInvestigationFamilyStrategies[family])); s != "" {
		return s
	}
	if s := strings.ToLower(strings.TrimSpace(a.CaseInvestigationStrategy)); s != "" {
		return s
	}
	return "legacy"
}

// PromConfig points the manager at a cloud-side Prometheus instance for
// remote_write ingestion (open-set edge samples) and PromQL queries
// (driven by the AI tool registry).
//
// When Enabled is false the manager runs without Prom: the
// push_prom_samples tunnel handler is still installed but silently drops
// every batch (so edges keep working), and the query_promql AI tool is
// not registered.
type PromConfig struct {
	// Enabled gates all Prom wiring. env: NEXUS_HILBERT_PROM_ENABLED; default false.
	Enabled bool
	// URL is the Prom server root, e.g. "http://prometheus:9090".
	// env: NEXUS_HILBERT_PROM_URL; default "http://prometheus:9090".
	URL string
	// RemoteWriteURL, when set, is the exact remote_write endpoint. This
	// supports Prometheus-compatible TSDBs whose write path is not rooted at
	// /api/v1/write (for example Mimir/Cortex-style gateways).
	// env: NEXUS_HILBERT_PROM_REMOTE_WRITE_URL; default empty.
	RemoteWriteURL string
	// QueryURL is the Prometheus-compatible HTTP API root used by query_promql.
	// If empty it falls back to URL.
	// env: NEXUS_HILBERT_PROM_QUERY_URL; default empty.
	QueryURL string

	// TLSInsecure skips TLS cert verification when talking to the TSDB.
	// env: NEXUS_HILBERT_PROM_TLS_INSECURE; default false.
	TLSInsecure bool

	// TLSCAPath is the path to a PEM file with the root CA used to verify
	// the TSDB's cert. Empty = use system roots.
	// env: NEXUS_HILBERT_PROM_TLS_CA_FILE; default empty.
	TLSCAPath string
}

// AlertmanagerConfig configures the optional Alertmanager API used by the
// alert-binding editor to fetch active alerts as a sample payload. Leaving URL
// empty disables the Alertmanager sample source; Prometheus sample sources do
// not depend on this struct.
type AlertmanagerConfig struct {
	// URL is the Alertmanager root, e.g. http://alertmanager:9093.
	// env: NEXUS_HILBERT_ALERTMANAGER_URL; default empty.
	URL string
	// BearerToken and BasicUser/BasicPassword are optional API auth values.
	// env: NEXUS_HILBERT_ALERTMANAGER_BEARER_TOKEN,
	// NEXUS_HILBERT_ALERTMANAGER_BASIC_USER,
	// NEXUS_HILBERT_ALERTMANAGER_BASIC_PASSWORD.
	BearerToken   string
	BasicUser     string
	BasicPassword string
	// TLSInsecure and TLSCAPath mirror PromConfig for self-signed endpoints.
	// env: NEXUS_HILBERT_ALERTMANAGER_TLS_INSECURE,
	// NEXUS_HILBERT_ALERTMANAGER_TLS_CA_FILE.
	TLSInsecure bool
	TLSCAPath   string
}

// AlertIngestConfig configures the inbound Alertmanager webhook / ingest
// path. It is separate from AlertmanagerConfig (outbound sample client
// credentials). An empty Token keeps the webhook disabled (404). Shadow is
// the default; active formal writes additionally require ActiveWritesEnabled.
type AlertIngestConfig struct {
	Token               string        // env: NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN
	PreviousTokens      []string      // env: ..._TOKEN_PREVIOUS (CSV, rotation)
	DomainID            string        // env: ..._DOMAIN_ID; default default
	OriginID            string        // env: ..._ORIGIN_ID; default alertmanager-default
	Mode                string        // env: ..._MODE; default shadow
	ActiveWritesEnabled bool          // env: ..._ACTIVE_WRITES; explicit M2 formal-write gate, default false
	ClusterUID          string        // env: ..._CLUSTER_UID; default default
	ClusterLabel        string        // env: ..._CLUSTER_LABEL; default cluster
	ClusterMap          string        // env: ..._CLUSTER_MAP; CSV labelValue=clusterUID
	AllowedEnvironments []string      // env: ..._ALLOWED_ENVIRONMENTS (CSV)
	ExpectedControls    []string      // env: ..._EXPECTED_CONTROLS (CSV); default Watchdog
	WatchdogRepeat      time.Duration // env: ..._WATCHDOG_REPEAT; default 12h
	WatchdogGrace       time.Duration // env: ..._WATCHDOG_GRACE; default 15m
	RequestTimeout      time.Duration // env: ..._REQUEST_TIMEOUT; default 5s
	MaxInflight         int           // env: ..._MAX_INFLIGHT; default 4
	RatePerSecond       float64       // env: ..._RATE_PER_SECOND; default 50 (per source)
	RateBurst           int           // env: ..._RATE_BURST; default 100
}

// FrontierClientConfig drives the manager-side service-end SDK that dials
// the upstream github.com/singchia/frontier broker. The broker itself is
// a separate docker container; this struct only describes how to reach it.
type FrontierClientConfig struct {
	// Addr is the frontier service-bound listen, reached over the docker
	// network, e.g. "frontier:40011".
	Addr string
	// ServiceName is the identifier reported to the frontier on connect
	// via fbsvc.OptionServiceName. Defaults to "nexus-hilbert-manager".
	ServiceName string
	// Disabled skips the long-lived service-end dial to the frontier
	// broker entirely. Set by NEXUS_HILBERT_FRONTIER_DISABLED=true. The e2e
	// harness uses it to bring the manager up without a real geminio
	// broker — features that require fbClient (webssh, edge reverse
	// calls) error at call site rather than failing manager startup.
	Disabled bool
}

// DBConfig selects the backend (MySQL by default, SQLite opt-in) and
// carries the parameters for whichever is active. Only the fields matching
// Dialect are consulted at Open time; the others may be empty.
type DBConfig struct {
	// Dialect selects the backend: "mysql" (default) or "sqlite".
	// An empty string is treated as "mysql" for defensive defaults.
	Dialect string
	// DSN is the MySQL Data Source Name used when Dialect == "mysql".
	// Example: "nexus-hilbert:nexus-hilbert@tcp(127.0.0.1:3306)/nexus-hilbert?parseTime=true&charset=utf8mb4&loc=Local".
	DSN string
	// Path is the sqlite database file path used when Dialect == "sqlite".
	// The special value ":memory:" is accepted for tests.
	Path string
	// MySQL pool limits per Manager. Zero uses the defaults below.
	MaxOpenConns int
	MaxIdleConns int
}

const (
	DefaultDBMaxOpenConns = 50
	DefaultDBMaxIdleConns = 10
)

// JWTConfig holds JWT signing / expiry parameters used by the iam bounded context.
type JWTConfig struct {
	Secret     string
	AccessTTL  time.Duration
	RefreshTTL time.Duration
}

// OpenAIConfig holds credentials / endpoint for the LLM client.
type OpenAIConfig struct {
	APIKey  string
	Model   string
	BaseURL string
}

// LLMProviderConfig is one configured LLM upstream beyond OpenAI. The
// SPA chat input's per-message model selector is populated from the
// configured-and-non-empty subset of these. All fields env-derived to
// keep the bootstrap path uniform with OpenAI; any provider with an
// empty APIKey is silently dropped from the catalog.
type LLMProviderConfig struct {
	APIKey  string
	Model   string   // default model
	BaseURL string   // optional base URL override
	Models  []string // closed-set of models exposed via /v1/aiops/models
}

// LLMConfig groups the multi-provider router config. OpenAI lives in
// its own top-level field for legacy reasons (see OpenAIConfig); the
// non-OpenAI providers cluster here.
type LLMConfig struct {
	Anthropic LLMProviderConfig
	Zhipu     LLMProviderConfig
	Gemini    LLMProviderConfig
	DeepSeek  LLMProviderConfig
	Kimi      LLMProviderConfig
	MiniMax   LLMProviderConfig
	Xiaomi    LLMProviderConfig
	// Default is the provider id used when a chat-send request does not
	// specify Provider. Empty → first configured provider (deterministic
	// alphabetical ordering, see llm.NewMultiClient).
	Default string
	// DailyTokenLimit is the global per-UTC-day token ceiling enforced
	// against the BudgetChecker callback. <=0 means unlimited (the
	// historical MVP default). Single-tenant scope — when the platform
	// goes multi-tenant the limit moves into per-org settings and this
	// stays as a safety-net global cap.
	// env: NEXUS_HILBERT_LLM_DAILY_TOKEN_LIMIT; default 0 (unlimited).
	DailyTokenLimit int
}

// AdminConfig holds bootstrap admin credentials. Used only by the cloud
// binary at startup to seed the first admin user in a self-managed deployment.
// If either field is empty, no bootstrap is attempted.
type AdminConfig struct {
	Email    string
	Password string
}

// EdgeConfig is consumed only by nexus-hilbert-edge to dial the cloud tunnel.
type EdgeConfig struct {
	CloudAddr        string
	AccessKey        string
	SecretKey        string
	ManagerPublicURL string

	// CollectorMode selects how the edge's periodic metric-push path
	// behaves. Defaults to "off" because the hostmetrics + procmetrics
	// plugins now expose host / per-process metrics to the manager via
	// direct Prometheus scrape — pushing duplicate samples via tunnel
	// produces noisy "nexus_hilbert_source=embedded" extra series in panel
	// legends.
	//
	// Values:
	//	off / "" — no periodic push; on-demand RPCs still work
	//	auto — legacy: embedded (gopsutil push) + optional scraper
	//	embedded — embedded push only
	//	scrape — multi-target HTTP scraper that polls /metrics
	//
	// env: NEXUS_HILBERT_EDGE_COLLECTOR_MODE
	CollectorMode string

	// ScrapeConfigFile is the absolute path to the yaml file describing
	// scrape targets. Only consulted when CollectorMode == "scrape".
	//
	// env: NEXUS_HILBERT_EDGE_SCRAPE_CONFIG_FILE; default /etc/nexus-hilbert/scrape.yaml
	ScrapeConfigFile string

	// CollectorInterval is how often the embedded collector takes a
	// snapshot. Scrape mode ignores this — each target carries its own
	// per-target interval in the yaml.
	//
	// env: NEXUS_HILBERT_EDGE_COLLECTOR_INTERVAL; default 10s
	CollectorInterval time.Duration

	// TLSCAFile is the path to a PEM CA file used to verify the frontier
	// broker's TLS cert. Empty = plaintext (no TLS). Set when the broker
	// has tls.enable=true in frontier.yaml.
	//
	// env: NEXUS_HILBERT_EDGE_TLS_CA_FILE; default empty.
	TLSCAFile string

	// TLSServerName overrides the TLS SNI / cert verification name.
	// Set when dialing by IP but the broker cert uses a DNS name.
	//
	// env: NEXUS_HILBERT_EDGE_TLS_SERVER_NAME; default empty.
	TLSServerName string

	// TLSRequired records that this edge was installed with TLS enabled
	// (installer writes NEXUS_HILBERT_EDGE_TLS_REQUIRED=1 next to the CA path).
	// When true, a missing TLSCAFile is a hard startup error instead of
	// a silent plaintext fallback — the tunnel credential channel must
	// never downgrade to cleartext unnoticed.
	//
	// env: NEXUS_HILBERT_EDGE_TLS_REQUIRED; default false.
	TLSRequired bool

	// SecretsFile is the path to the DPAPI-encrypted secrets.enc. When
	// set and the file exists, the broker token is loaded from it via
	// DPAPI. When the file is missing or decryption fails, fall back to
	// SecretKey (env var).
	//
	// env: NEXUS_HILBERT_EDGE_SECRETS_FILE; default empty (the platform default
	// from defaultSecretsFile() in paths_{windows,linux}.go applies).
	SecretsFile string
}

// Load reads env vars and returns a Config with defaults applied.
// It never returns a non-nil error in MVP; the signature leaves room
// for future validation (e.g. required fields).
func Load() (*Config, error) {
	c := &Config{
		HTTPAddr:                getEnv("NEXUS_HILBERT_HTTP_ADDR", ":8080"),
		MetricsAddr:             getEnv("NEXUS_HILBERT_METRICS_ADDR", ":9100"),
		TunnelAddr:              getEnv("NEXUS_HILBERT_TUNNEL_ADDR", ":40012"),
		PublicURL:               getEnv("NEXUS_HILBERT_PUBLIC_URL", ""),
		K8sEventRetention:       getEnvDuration("NEXUS_HILBERT_K8S_EVENT_RETENTION", 24*time.Hour),
		K8sEventMaxPerCluster:   getEnvInt("NEXUS_HILBERT_K8S_EVENT_MAX_PER_CLUSTER", 5000),
		K8sEventCleanupInterval: getEnvDuration("NEXUS_HILBERT_K8S_EVENT_CLEANUP_INTERVAL", time.Hour),
		K8sChartTLSInsecure:     getEnvBool("NEXUS_HILBERT_K8S_CHART_TLS_INSECURE", false),
		Logs:                    LogsConfig{URL: getOptionalURL("NEXUS_HILBERT_LOG_QUERY_URL", "http://loki:3100")},
		Traces:                  TracesConfig{URL: getOptionalURL("NEXUS_HILBERT_TRACE_QUERY_URL", "http://tempo:3200")},
		Profiles:                ProfilesConfig{URL: getOptionalURL("NEXUS_HILBERT_PROFILE_QUERY_URL", "http://pyroscope:4040")},
		Upgrade: SystemUpgradeConfig{
			ReleaseAPIURL:  strings.TrimSpace(getEnv("NEXUS_HILBERT_RELEASE_API_URL", "")),
			ReleaseAPIURLs: getEnvCSV("NEXUS_HILBERT_RELEASE_API_URLS", nil),
			DownloadBase:   strings.TrimSpace(getEnv("NEXUS_HILBERT_RELEASE_DOWNLOAD_BASE", "")),
		},
		CMDBQuality: CMDBQualityConfig{
			MonitorInterval:  getEnvDuration("NEXUS_HILBERT_CMDB_QUALITY_MONITOR_INTERVAL", 5*time.Minute),
			SnapshotInterval: getEnvDuration("NEXUS_HILBERT_CMDB_QUALITY_SNAPSHOT_INTERVAL", 0),
		},
		CMDBACL: CMDBACLConfig{
			Mode:               normalizeCMDBACLMode(getEnv("NEXUS_HILBERT_CMDB_ACL_MODE", "off")),
			AuditRetentionDays: normalizeCMDBACLAuditRetentionDays(getEnv("NEXUS_HILBERT_CMDB_AUDIT_RETENTION_DAYS", "")),
		},
		FileStorage: CMDBFileStorageConfig{
			LocalDir:           getEnv("NEXUS_HILBERT_CMDB_FILE_DIR", "/var/lib/nexus-hilbert/cmdb-files"),
			Backend:            getEnv("NEXUS_HILBERT_CMDB_FILE_BACKEND", "local"),
			S3EndpointURL:      getEnv("NEXUS_HILBERT_CMDB_S3_ENDPOINT_URL", ""),
			S3AccessKey:        getEnv("NEXUS_HILBERT_CMDB_S3_ACCESS_KEY", ""),
			S3SecretKey:        getEnv("NEXUS_HILBERT_CMDB_S3_SECRET_KEY", ""),
			S3BucketName:       getEnv("NEXUS_HILBERT_CMDB_S3_BUCKET_NAME", "cmdb-files"),
			S3Region:           getEnv("NEXUS_HILBERT_CMDB_S3_REGION", "us-east-1"),
			S3UseSSL:           getEnvBool("NEXUS_HILBERT_CMDB_S3_USE_SSL", true),
			PreviewURL:         getEnv("NEXUS_HILBERT_CMDB_FILE_PREVIEW_URL", ""),
			FileFetchBaseURL:   getEnv("NEXUS_HILBERT_CMDB_FILE_FETCH_BASE_URL", ""),
			PreviewInternalURL: getEnv("NEXUS_HILBERT_CMDB_FILE_PREVIEW_INTERNAL_URL", ""),
			MaxFileSizeMB:      getEnvInt("NEXUS_HILBERT_CMDB_FILE_MAX_MB", 50),
		},
		CMDB: CMDBConfig{
			APIURL:             strings.TrimSpace(getEnv("NEXUS_HILBERT_CMDB_API_URL", "")),
			ServiceReadEnabled: getEnvBool("NEXUS_HILBERT_CMDB_SERVICE_READ", false),
		},
		YidaForms: YidaFormsConfig{
			BaseURL: strings.TrimSpace(getEnv("NEXUS_HILBERT_YIDA_FORMS_BASE_URL", "")),
			Token:   strings.TrimSpace(getEnv("NEXUS_HILBERT_YIDA_FORMS_TOKEN", "")),
		},
		PacketCapture: PacketCaptureConfig{
			RawDir:                      getEnv("NEXUS_HILBERT_PACKET_CAPTURE_RAW_DIR", ""),
			ParserURL:                   getEnv("NEXUS_HILBERT_PACKET_PARSER_URL", ""),
			ParserArtifactBaseURL:       getEnv("NEXUS_HILBERT_PACKET_PARSER_ARTIFACT_BASE_URL", ""),
			ParserTokenSecret:           getEnv("NEXUS_HILBERT_PACKET_PARSER_TOKEN_SECRET", ""),
			ParserManagerPrivateKeyFile: getEnv("NEXUS_HILBERT_PACKET_PARSER_MANAGER_PRIVATE_KEY_FILE", ""),
			ParserCAFile:                getEnv("NEXUS_HILBERT_PACKET_PARSER_CA_FILE", ""),
			ParserTimeout:               getEnvDuration("NEXUS_HILBERT_PACKET_PARSER_TIMEOUT", 2*time.Minute),
			ParserMaxPackets:            uint64(getEnvInt("NEXUS_HILBERT_PACKET_PARSER_MAX_PACKETS", 1000)),
			ParserMaxBytes:              uint64(getEnvInt("NEXUS_HILBERT_PACKET_PARSER_MAX_BYTES", 64<<20)),
			ParserIncludeHex:            getEnvBool("NEXUS_HILBERT_PACKET_PARSER_INCLUDE_HEX", true),
		},
	}

	if strings.TrimSpace(c.FileStorage.PreviewURL) == "" {
		c.FileStorage.PreviewURL = "/file-preview/onlinePreview"
		if base := strings.TrimRight(strings.TrimSpace(c.PublicURL), "/"); base != "" {
			c.FileStorage.PreviewURL = base + "/file-preview/onlinePreview"
		}
	}

	c.DB.Dialect = getEnv("NEXUS_HILBERT_DB_DIALECT", "mysql")
	c.DB.DSN = getEnv(
		"NEXUS_HILBERT_DB_DSN",
		"nexus_hilbert:nexus_hilbert@tcp(127.0.0.1:3306)/nexus_hilbert?parseTime=true&charset=utf8mb4&loc=Local",
	)
	c.DB.Path = getEnv("NEXUS_HILBERT_DB_PATH", "./data/nexus_hilbert.db")
	for _, pool := range []struct {
		key      string
		value    *int
		fallback int
	}{
		{"NEXUS_HILBERT_DB_MAX_OPEN_CONNS", &c.DB.MaxOpenConns, DefaultDBMaxOpenConns},
		{"NEXUS_HILBERT_DB_MAX_IDLE_CONNS", &c.DB.MaxIdleConns, DefaultDBMaxIdleConns},
	} {
		*pool.value = pool.fallback
		if raw := os.Getenv(pool.key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("%s must be a positive integer", pool.key)
			}
			*pool.value = n
		}
	}

	c.JWT.Secret = getEnv("NEXUS_HILBERT_JWT_SECRET", "dev-insecure-secret-change-me")
	c.JWT.AccessTTL = getEnvDuration("NEXUS_HILBERT_JWT_ACCESS_TTL", 15*time.Minute)
	c.JWT.RefreshTTL = getEnvDuration("NEXUS_HILBERT_JWT_REFRESH_TTL", 7*24*time.Hour)

	c.OpenAI.APIKey = getEnv("NEXUS_HILBERT_OPENAI_API_KEY", "")
	c.OpenAI.Model = getEnv("NEXUS_HILBERT_OPENAI_MODEL", "gpt-5.4")
	c.OpenAI.BaseURL = getEnv("NEXUS_HILBERT_OPENAI_BASE_URL", "")

	// Multi-provider LLM config (HLD: ChatInput model selector). Each
	// provider is gated by its own API key — empty key = provider not
	// surfaced to the SPA's selector. BaseURL defaults are pre-baked at
	// the wiring site so operators can drop in just the API key.
	c.LLM.Anthropic.APIKey = getEnv("NEXUS_HILBERT_ANTHROPIC_API_KEY", "")
	c.LLM.Anthropic.Model = getEnv("NEXUS_HILBERT_ANTHROPIC_MODEL", "claude-sonnet-4-6")
	c.LLM.Anthropic.BaseURL = getEnv("NEXUS_HILBERT_ANTHROPIC_BASE_URL", "")
	c.LLM.Anthropic.Models = splitProviderModels(getEnv("NEXUS_HILBERT_ANTHROPIC_MODELS", "claude-opus-4-7,claude-sonnet-4-6,claude-haiku-4-5"))
	c.LLM.Zhipu.APIKey = getEnv("NEXUS_HILBERT_ZHIPU_API_KEY", "")
	c.LLM.Zhipu.Model = getEnv("NEXUS_HILBERT_ZHIPU_MODEL", "glm-4.7")
	c.LLM.Zhipu.BaseURL = getEnv("NEXUS_HILBERT_ZHIPU_BASE_URL", "")
	c.LLM.Zhipu.Models = splitProviderModels(getEnv("NEXUS_HILBERT_ZHIPU_MODELS", "glm-5.1,glm-5,glm-4.7,glm-4.7-flash"))
	c.LLM.Gemini.APIKey = getEnv("NEXUS_HILBERT_GEMINI_API_KEY", "")
	c.LLM.Gemini.Model = getEnv("NEXUS_HILBERT_GEMINI_MODEL", "gemini-2.5-pro")
	c.LLM.Gemini.BaseURL = getEnv("NEXUS_HILBERT_GEMINI_BASE_URL", "")
	c.LLM.Gemini.Models = splitProviderModels(getEnv("NEXUS_HILBERT_GEMINI_MODELS", "gemini-3.5-flash,gemini-2.5-pro,gemini-2.5-flash"))
	c.LLM.DeepSeek.APIKey = getEnv("NEXUS_HILBERT_DEEPSEEK_API_KEY", "")
	c.LLM.DeepSeek.Model = getEnv("NEXUS_HILBERT_DEEPSEEK_MODEL", "deepseek-v4-flash")
	c.LLM.DeepSeek.BaseURL = getEnv("NEXUS_HILBERT_DEEPSEEK_BASE_URL", "")
	c.LLM.DeepSeek.Models = splitProviderModels(getEnv("NEXUS_HILBERT_DEEPSEEK_MODELS", "deepseek-v4-pro,deepseek-v4-flash,deepseek-reasoner"))
	c.LLM.Kimi.APIKey = getEnv("NEXUS_HILBERT_KIMI_API_KEY", "")
	c.LLM.Kimi.Model = getEnv("NEXUS_HILBERT_KIMI_MODEL", "kimi-k2.6")
	c.LLM.Kimi.BaseURL = getEnv("NEXUS_HILBERT_KIMI_BASE_URL", "")
	c.LLM.Kimi.Models = splitProviderModels(getEnv("NEXUS_HILBERT_KIMI_MODELS", "kimi-k2.6,kimi-k2.5,moonshot-v1-128k"))
	c.LLM.MiniMax.APIKey = getEnv("NEXUS_HILBERT_MINIMAX_API_KEY", "")
	c.LLM.MiniMax.Model = getEnv("NEXUS_HILBERT_MINIMAX_MODEL", "MiniMax-M2.7")
	c.LLM.MiniMax.BaseURL = getEnv("NEXUS_HILBERT_MINIMAX_BASE_URL", "")
	c.LLM.MiniMax.Models = splitProviderModels(getEnv("NEXUS_HILBERT_MINIMAX_MODELS", "MiniMax-M2.7,MiniMax-M2.7-highspeed,MiniMax-M2.5"))
	c.LLM.Xiaomi.APIKey = getEnv("NEXUS_HILBERT_XIAOMI_API_KEY", "")
	c.LLM.Xiaomi.Model = getEnv("NEXUS_HILBERT_XIAOMI_MODEL", "mimo-v2.5-pro")
	c.LLM.Xiaomi.BaseURL = getEnv("NEXUS_HILBERT_XIAOMI_BASE_URL", "")
	c.LLM.Xiaomi.Models = splitProviderModels(getEnv("NEXUS_HILBERT_XIAOMI_MODELS", "mimo-v2.5-pro,mimo-v2.5"))
	c.LLM.Default = getEnv("NEXUS_HILBERT_LLM_DEFAULT_PROVIDER", "")
	c.LLM.DailyTokenLimit = getEnvInt("NEXUS_HILBERT_LLM_DAILY_TOKEN_LIMIT", 0)

	c.Admin.Email = getEnv("NEXUS_HILBERT_ADMIN_EMAIL", "")
	c.Admin.Password = getEnv("NEXUS_HILBERT_ADMIN_PASSWORD", "")

	c.Edge.CloudAddr = getEnv("NEXUS_HILBERT_EDGE_CLOUD_ADDR", "127.0.0.1:40012")
	c.Edge.AccessKey = getEnv("NEXUS_HILBERT_EDGE_ACCESS_KEY", "")
	c.Edge.SecretKey = getEnv("NEXUS_HILBERT_EDGE_SECRET_KEY", "")
	c.Edge.CollectorMode = getEnv("NEXUS_HILBERT_EDGE_COLLECTOR_MODE", "off")
	c.Edge.ScrapeConfigFile = getEnv("NEXUS_HILBERT_EDGE_SCRAPE_CONFIG_FILE", "/etc/nexus-hilbert/scrape.yaml")
	c.Edge.CollectorInterval = getEnvDuration("NEXUS_HILBERT_EDGE_COLLECTOR_INTERVAL", 10*time.Second)
	c.Edge.TLSCAFile = getEnv("NEXUS_HILBERT_EDGE_TLS_CA_FILE", "")
	c.Edge.TLSServerName = getEnv("NEXUS_HILBERT_EDGE_TLS_SERVER_NAME", "")
	c.Edge.TLSRequired = getEnvBool("NEXUS_HILBERT_EDGE_TLS_REQUIRED", false)
	c.Edge.SecretsFile = getEnv("NEXUS_HILBERT_EDGE_SECRETS_FILE", "")

	c.FrontierClient.Addr = getEnv("NEXUS_HILBERT_FRONTIER_ADDR", "frontier:40011")
	c.FrontierClient.ServiceName = getEnv("NEXUS_HILBERT_FRONTIER_SERVICE_NAME", "nexus-hilbert-manager")
	c.FrontierClient.Disabled = getEnvBool("NEXUS_HILBERT_FRONTIER_DISABLED", false)

	c.Prom.Enabled = getEnvBool("NEXUS_HILBERT_PROM_ENABLED", false)
	c.Prom.URL = getEnv("NEXUS_HILBERT_PROM_URL", "http://prometheus:9090")
	c.Prom.RemoteWriteURL = getEnv("NEXUS_HILBERT_PROM_REMOTE_WRITE_URL", "")
	c.Prom.QueryURL = getEnv("NEXUS_HILBERT_PROM_QUERY_URL", "")
	c.Prom.TLSInsecure = getEnvBool("NEXUS_HILBERT_PROM_TLS_INSECURE", false)
	c.Prom.TLSCAPath = getEnv("NEXUS_HILBERT_PROM_TLS_CA_FILE", "")
	c.Alertmanager.URL = strings.TrimRight(strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_URL", "")), "/")
	c.Alertmanager.BearerToken = strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_BEARER_TOKEN", ""))
	c.Alertmanager.BasicUser = strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_BASIC_USER", ""))
	c.Alertmanager.BasicPassword = getEnv("NEXUS_HILBERT_ALERTMANAGER_BASIC_PASSWORD", "")
	c.Alertmanager.TLSInsecure = getEnvBool("NEXUS_HILBERT_ALERTMANAGER_TLS_INSECURE", false)
	c.Alertmanager.TLSCAPath = strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_TLS_CA_FILE", ""))
	c.AlertIngest = AlertIngestConfig{
		Token:               strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN", "")),
		PreviousTokens:      getEnvCSV("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_TOKEN_PREVIOUS", nil),
		DomainID:            strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_DOMAIN_ID", "default")),
		OriginID:            strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ORIGIN_ID", "alertmanager-default")),
		Mode:                strings.ToLower(strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_MODE", "shadow"))),
		ActiveWritesEnabled: getEnvBool("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ACTIVE_WRITES", false),
		ClusterUID:          strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_UID", "default")),
		ClusterLabel:        strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_LABEL", "cluster")),
		ClusterMap:          strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_CLUSTER_MAP", "")),
		AllowedEnvironments: getEnvCSV("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_ALLOWED_ENVIRONMENTS", nil),
		ExpectedControls:    getEnvCSV("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_EXPECTED_CONTROLS", []string{"Watchdog"}),
		WatchdogRepeat:      getEnvDuration("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_WATCHDOG_REPEAT", 12*time.Hour),
		WatchdogGrace:       getEnvDuration("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_WATCHDOG_GRACE", 15*time.Minute),
		RequestTimeout:      getEnvDuration("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_REQUEST_TIMEOUT", 5*time.Second),
		MaxInflight:         getEnvInt("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_MAX_INFLIGHT", 4),
		RatePerSecond:       getEnvFloat("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_RATE_PER_SECOND", 50),
		RateBurst:           getEnvInt("NEXUS_HILBERT_ALERTMANAGER_WEBHOOK_RATE_BURST", 100),
	}
	c.Grafana.InternalRootURL = getEnv("NEXUS_HILBERT_GRAFANA_INTERNAL_URL", "http://grafana:3000/grafana")
	c.Grafana.BootstrapUser = getEnv("NEXUS_HILBERT_GRAFANA_BOOTSTRAP_USER", "admin")
	c.Grafana.BootstrapPassword = getEnv("NEXUS_HILBERT_GRAFANA_BOOTSTRAP_PASSWORD", "")
	c.Grafana.TLSInsecure = getEnvBool("NEXUS_HILBERT_GRAFANA_TLS_INSECURE", false)

	// Default ON: notifications are allowed out of the box, so any channel
	// the operator configures (UI or env) delivers without flipping a
	// master switch. Per-channel env enables (Slack/Feishu/... below) stay
	// OFF by default on purpose — seeding an enabled-but-URL-less channel
	// would clutter the UI; UI-created channels carry their own enabled flag.
	c.Notification.Enabled = getEnvBool("NEXUS_HILBERT_NOTIFY_ENABLED", true)
	// Default channels list defaults empty — operators can pin specific
	// channel names per env if desired. The legacy "log" entry was
	// removed alongside the log channel type.
	c.Notification.DefaultChannels = getEnvCSV("NEXUS_HILBERT_NOTIFY_DEFAULT_CHANNELS", nil)
	c.Notification.Timeout = getEnvDuration("NEXUS_HILBERT_NOTIFY_TIMEOUT", 10*time.Second)
	c.Notification.Webhook.Enabled = getEnvBool("NEXUS_HILBERT_NOTIFY_WEBHOOK_ENABLED", false)
	c.Notification.Webhook.Name = getEnv("NEXUS_HILBERT_NOTIFY_WEBHOOK_NAME", "webhook")
	c.Notification.Webhook.URL = getEnv("NEXUS_HILBERT_NOTIFY_WEBHOOK_URL", "")
	c.Notification.Webhook.Secret = getEnv("NEXUS_HILBERT_NOTIFY_WEBHOOK_SECRET", "")
	c.Notification.Slack.Enabled = getEnvBool("NEXUS_HILBERT_NOTIFY_SLACK_ENABLED", false)
	c.Notification.Slack.Name = getEnv("NEXUS_HILBERT_NOTIFY_SLACK_NAME", "slack")
	c.Notification.Slack.URL = getEnv("NEXUS_HILBERT_NOTIFY_SLACK_WEBHOOK_URL", "")
	c.Notification.Feishu.Enabled = getEnvBool("NEXUS_HILBERT_NOTIFY_FEISHU_ENABLED", false)
	c.Notification.Feishu.Name = getEnv("NEXUS_HILBERT_NOTIFY_FEISHU_NAME", "feishu")
	c.Notification.Feishu.URL = getEnv("NEXUS_HILBERT_NOTIFY_FEISHU_WEBHOOK_URL", "")
	c.Notification.Feishu.Secret = getEnv("NEXUS_HILBERT_NOTIFY_FEISHU_SECRET", "")
	c.Notification.DingTalk.Enabled = getEnvBool("NEXUS_HILBERT_NOTIFY_DINGTALK_ENABLED", false)
	c.Notification.DingTalk.Name = getEnv("NEXUS_HILBERT_NOTIFY_DINGTALK_NAME", "dingtalk")
	c.Notification.DingTalk.URL = getEnv("NEXUS_HILBERT_NOTIFY_DINGTALK_WEBHOOK_URL", "")
	c.Notification.DingTalk.Secret = getEnv("NEXUS_HILBERT_NOTIFY_DINGTALK_SECRET", "")

	c.Alert.Enabled = getEnvBool("NEXUS_HILBERT_ALERT_ENABLED", true)
	c.Alert.Cooldown = getEnvDuration("NEXUS_HILBERT_ALERT_COOLDOWN", 10*time.Minute)
	c.Alert.CPUPercent = getEnvFloat("NEXUS_HILBERT_ALERT_CPU_PERCENT", 90)
	c.Alert.MemPercent = getEnvFloat("NEXUS_HILBERT_ALERT_MEM_PERCENT", 90)
	c.Alert.DiskUsedPercent = getEnvFloat("NEXUS_HILBERT_ALERT_DISK_USED_PERCENT", 90)
	c.Alert.Load1 = getEnvFloat("NEXUS_HILBERT_ALERT_LOAD1", 0)
	c.Alert.EvaluatorInterval = getEnvDuration("NEXUS_HILBERT_ALERT_EVAL_INTERVAL", 5*time.Minute)
	c.Alert.EdgeOfflineThreshold = getEnvDuration("NEXUS_HILBERT_ALERT_EDGE_OFFLINE_THRESHOLD", 90*time.Second)
	c.Alert.PromIngestFailLimit = getEnvInt("NEXUS_HILBERT_ALERT_PROM_INGEST_FAIL_LIMIT", 5)
	c.Alert.NativeEpisodesEnabled = getEnvBool("NEXUS_HILBERT_ALERT_NATIVE_EPISODES_ENABLED", false)
	c.Alert.ResourceResolveEnabled = getEnvBool("NEXUS_HILBERT_ALERT_RESOURCE_RESOLVE_ENABLED", false)
	c.Alert.CasesEnabled = getEnvBool("NEXUS_HILBERT_ALERT_CASES_ENABLED", false)
	c.Alert.CaseAIEnabled = getEnvBool("NEXUS_HILBERT_ALERT_CASE_AI_ENABLED", false)
	c.Alert.CaseAIDailyLimit = getEnvInt("NEXUS_HILBERT_ALERT_CASE_AI_DAILY_LIMIT", 20)
	strategy := strings.ToLower(strings.TrimSpace(getEnv("NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_STRATEGY", "legacy")))
	if strategy == "" {
		strategy = "legacy"
	}
	switch strategy {
	case "legacy", "observe", "case":
		c.Alert.CaseInvestigationStrategy = strategy
	default:
		return nil, fmt.Errorf("invalid NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_STRATEGY %q: expected legacy, observe or case", strategy)
	}
	familyStrategies := map[string]string{}
	for _, entry := range getEnvCSV("NEXUS_HILBERT_ALERT_CASE_INVESTIGATION_FAMILY_STRATEGIES", nil) {
		family, rawStrategy, ok := strings.Cut(entry, "=")
		family = strings.ToLower(strings.TrimSpace(family))
		rawStrategy = strings.ToLower(strings.TrimSpace(rawStrategy))
		if !ok || family == "" || rawStrategy == "" {
			return nil, fmt.Errorf("invalid case investigation family strategy %q: expected family=strategy", entry)
		}
		switch rawStrategy {
		case "legacy", "observe", "case":
			familyStrategies[family] = rawStrategy
		default:
			return nil, fmt.Errorf("invalid case investigation family strategy %q: expected legacy, observe or case", entry)
		}
	}
	c.Alert.CaseInvestigationFamilyStrategies = familyStrategies
	c.Alert.InvestigationMaxConcurrent = getEnvInt("NEXUS_HILBERT_ALERT_INVESTIGATION_MAX_CONCURRENT", 5)
	if c.Alert.InvestigationMaxConcurrent <= 0 {
		c.Alert.InvestigationMaxConcurrent = 5
	}

	c.ExternalMCP.Enabled = getEnvBool("NEXUS_HILBERT_EXTERNAL_MCP_ENABLED", false)
	c.ExternalMCP.WritesEnabled = getEnvBool("NEXUS_HILBERT_EXTERNAL_MCP_WRITES_ENABLED", false)
	c.ExternalMCP.AllowedOrigins = getEnvCSV("NEXUS_HILBERT_EXTERNAL_MCP_ALLOWED_ORIGINS", nil)
	c.Skills.ExternalDirs = getEnvCSV("NEXUS_HILBERT_SKILLS_EXTERNAL_DIRS", nil)

	return c, nil
}

// getEnvBool parses a boolean env var. Accepts the usual strconv.ParseBool
// values (1/0, t/f, true/false, TRUE/FALSE …); any other value returns def.
func getEnvBool(key string, def bool) bool {
	return envcompat.Bool(envcompat.Suffix(key), def)
}

func getEnv(key, def string) string {
	return envcompat.Or(envcompat.Suffix(key), def)
}

func getOptionalURL(key, def string) string {
	value, ok, _ := envcompat.Lookup(envcompat.Suffix(key))
	if !ok || strings.TrimSpace(value) == "" {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "off", "disabled", "disable", "none", "null":
		return ""
	default:
		return strings.TrimSpace(value)
	}
}

// splitProviderModels parses a comma-separated list of model slugs into
// a trimmed, dedup'd slice. Empty input returns nil so the wiring site
// can decide whether to fall back to the default model only.
func splitProviderModels(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';'
	})
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func getEnvCSV(key string, def []string) []string {
	out := envcompat.CSV(envcompat.Suffix(key), def)
	if len(out) == 0 {
		return def
	}
	return out
}

func getEnvInt(key string, def int) int {
	return envcompat.Int(envcompat.Suffix(key), def)
}

func getEnvFloat(key string, def float64) float64 {
	return envcompat.Float(envcompat.Suffix(key), def)
}

func getEnvDuration(key string, def time.Duration) time.Duration {
	return envcompat.Duration(envcompat.Suffix(key), def)
}

func normalizeCMDBACLMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "shadow":
		return "shadow"
	case "enforce":
		return "enforce"
	default:
		return "off"
	}
}

func normalizeCMDBACLAuditRetentionDays(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 180
	}
	days, err := strconv.Atoi(raw)
	if err != nil || days <= 0 || days > 36500 {
		return 180
	}
	return days
}
