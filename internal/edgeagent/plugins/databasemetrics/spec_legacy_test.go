package databasemetrics

import (
	"strings"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/edgeagent/plugins"
)

var legacyProfile = plugins.Profile{Legacy: true, GOOS: "windows"}

func specWithExporter(dbType string, exporter map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{
		"sources": []interface{}{
			map[string]interface{}{
				"id":      "db-1",
				"db_type": dbType,
				"connection": map[string]interface{}{
					"type": "managed",
					"path": "/var/lib/nexus-hilbert-edge/secrets/db-1.secret",
				},
				"exporter": exporter,
			},
		},
	}
}

func TestParseSpecLegacyRejectsUnsupportedExporterOptions(t *testing.T) {
	tests := []struct {
		name     string
		dbType   string
		exporter map[string]interface{}
	}{
		{"mysql lock wait timeout", "mysql", map[string]interface{}{"exporter_enable_lock_wait_timeout": true}},
		{"mysql exclude schemas", "mysql", map[string]interface{}{"perf_schema_eventsstatements_exclude_schemas": []interface{}{"tmp"}}},
		{"mysql rocksdb perf context", "mysql", map[string]interface{}{"collectors": []interface{}{"info_schema.rocksdb_perf_context"}}},
		{"postgres buffercache summary", "postgresql", map[string]interface{}{"collector_buffercache_summary": true}},
		{"postgres roles", "postgresql", map[string]interface{}{"collector_roles": true}},
		{"postgres stat checkpointer", "postgresql", map[string]interface{}{"collector_stat_checkpointer": true}},
		{"postgres stat progress vacuum", "postgresql", map[string]interface{}{"collector_stat_progress_vacuum": true}},
		{"postgres stat statements include query", "postgresql", map[string]interface{}{"collector_stat_statements_include_query": true}},
		{"postgres collection timeout", "postgresql", map[string]interface{}{"collection_timeout": "5s"}},
		{"postgres stat statements limit", "postgresql", map[string]interface{}{"stat_statements_limit": 10}},
		{"postgres stat statements query length", "postgresql", map[string]interface{}{"stat_statements_query_length": 10}},
		{"postgres exclude databases", "postgresql", map[string]interface{}{"stat_statements_exclude_databases": []interface{}{"postgres"}}},
		{"postgres exclude users", "postgresql", map[string]interface{}{"stat_statements_exclude_users": []interface{}{"postgres"}}},
		{"redis append instance role label", "redis", map[string]interface{}{"append_instance_role_label": true}},
		{"redis cluster discover hostnames", "redis", map[string]interface{}{"cluster_discover_hostnames": true}},
		{"redis include go runtime metrics", "redis", map[string]interface{}{"include_go_runtime_metrics": true}},
		{"redis include metrics for empty databases", "redis", map[string]interface{}{"include_metrics_for_empty_databases": true}},
		{"redis include rdb file size", "redis", map[string]interface{}{"include_rdb_file_size_metric": true}},
		{"redis include search indexes", "redis", map[string]interface{}{"include_search_indexes_metrics": true}},
		{"redis include sentinel peer info", "redis", map[string]interface{}{"include_sentinel_peer_info": true}},
		{"redis lua script read only", "redis", map[string]interface{}{"lua_script_read_only": true}},
		{"redis skip checkkeys for role master", "redis", map[string]interface{}{"skip_checkkeys_for_role_master": true}},
		{"redis check search indexes", "redis", map[string]interface{}{"check_search_indexes": "idx:*"}},
		{"redis log level", "redis", map[string]interface{}{"log_level": "debug"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseSpecWithProfile(specWithExporter(tt.dbType, tt.exporter), legacyProfile); err == nil {
				t.Fatalf("legacy profile accepted unsupported option %#v", tt.exporter)
			}
			if _, err := parseSpecWithProfile(specWithExporter(tt.dbType, tt.exporter), plugins.Profile{}); err != nil {
				t.Fatalf("modern profile rejected supported option %#v: %v", tt.exporter, err)
			}
		})
	}
}

func TestParseSpecLegacyAcceptsSupportedExporterOptions(t *testing.T) {
	cases := []struct {
		dbType   string
		exporter map[string]interface{}
	}{
		{"mysql", map[string]interface{}{"exporter_log_slow_filter": true}},
		{"mysql", map[string]interface{}{"collectors": []interface{}{"perf_schema.eventsstatements"}}},
		{"postgresql", map[string]interface{}{"collector_locks": true}},
		{"postgresql", map[string]interface{}{"metric_prefix": "pg"}},
		{"redis", map[string]interface{}{"include_modules_metrics": true}},
		{"redis", map[string]interface{}{"export_client_port": true}},
	}
	for _, tc := range cases {
		sources, err := parseSpecWithProfile(specWithExporter(tc.dbType, tc.exporter), legacyProfile)
		if err != nil {
			t.Fatalf("legacy profile rejected %s option %#v: %v", tc.dbType, tc.exporter, err)
		}
		if len(sources) != 1 || sources[0].Profile.Legacy != true {
			t.Fatalf("sources = %#v, want one legacy source", sources)
		}
	}
}

func TestLegacyRedisCommandKeepsTLSFlags(t *testing.T) {
	src := sourceSpec{
		DBType:        "redis",
		ListenAddress: "127.0.0.1:19121",
		TLS: tlsSpec{
			Enabled: true, SkipVerify: true,
			CAFile: "/certs/ca.crt", CertFile: "/certs/client.crt", KeyFile: "/certs/client.key",
		},
		Exporter: exporterSpec{Bools: map[string]bool{"export_client_port": true}},
		Profile:  legacyProfile,
	}
	_, args, _, err := src.command("/bin", "/secret", "rediss://:p@127.0.0.1:6379")
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"-skip-tls-verification",
		"-tls-ca-cert-file=/certs/ca.crt",
		"-tls-client-cert-file=/certs/client.crt",
		"-tls-client-key-file=/certs/client.key",
		"--export-client-port",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args = %v, missing %q", args, want)
		}
	}
}
