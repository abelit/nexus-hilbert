package tools

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	edgebiz "github.com/abelit/nexus-hilbert/internal/manager/biz/edge"
	edgemodel "github.com/abelit/nexus-hilbert/internal/manager/model/edge"
	"github.com/abelit/nexus-hilbert/internal/pkg/promquery"
)

func redisTopologyMetricNames() []string {
	return []string{
		"redis_up", "redis_master_link_status", "redis_master_repl_offset", "redis_slave_repl_offset",
		"redis_cluster_enabled", "redis_cluster_slots_assigned", "redis_cluster_slots_ok",
		"redis_cluster_slots_pfail", "redis_cluster_slots_fail",
		"redis_sentinel_master_ok_sentinels", "redis_sentinel_master_quorum",
		"redis_sentinel_master_ok_slaves", "redis_sentinel_master_failover_in_progress",
	}
}

func TestAnalyzeDatabaseStatus_RedisTopologyFindings(t *testing.T) {
	deviceID := uint64(7)
	edge := &edgemodel.Edge{ID: 2, Name: "redis-node", DeviceID: &deviceID}
	uc := edgebiz.NewUsecase(newFakeEdgeRepo(edge), nil, nil, slog.Default())
	selector := `device_id="7",nexus_hilbert_source="custom:redis-exporter"`
	names := redisTopologyMetricNames()
	rows := make([]promTestValue, 0, len(names))
	for _, name := range names {
		rows = append(rows, promTestValue{metric: map[string]string{"__name__": name}, value: "1"})
	}
	prom := &fakeDatabaseProm{results: map[string]*promquery.InstantResult{
		`sum(count by (__name__) ({` + selector + `}))`:                     promVector(promTestValue{value: "13"}),
		`count by (__name__) ({` + selector + `})`:                          promVector(rows...),
		`min(redis_up{` + selector + `})`:                                   promVector(promTestValue{value: "1"}),
		`max(redis_master_link_status{` + selector + `})`:                   promVector(promTestValue{value: "0"}),
		`max(redis_master_repl_offset{` + selector + `})`:                   promVector(promTestValue{value: "314572800"}),
		`max(redis_slave_repl_offset{` + selector + `})`:                    promVector(promTestValue{value: "104857600"}),
		`max(redis_cluster_enabled{` + selector + `})`:                      promVector(promTestValue{value: "1"}),
		`max(redis_cluster_slots_assigned{` + selector + `})`:               promVector(promTestValue{value: "16380"}),
		`max(redis_cluster_slots_ok{` + selector + `})`:                     promVector(promTestValue{value: "16370"}),
		`max(redis_cluster_slots_pfail{` + selector + `})`:                  promVector(promTestValue{value: "2"}),
		`max(redis_cluster_slots_fail{` + selector + `})`:                   promVector(promTestValue{value: "1"}),
		`max(redis_sentinel_master_ok_sentinels{` + selector + `})`:         promVector(promTestValue{value: "1"}),
		`max(redis_sentinel_master_quorum{` + selector + `})`:               promVector(promTestValue{value: "2"}),
		`max(redis_sentinel_master_ok_slaves{` + selector + `})`:            promVector(promTestValue{value: "0"}),
		`max(redis_sentinel_master_failover_in_progress{` + selector + `})`: promVector(promTestValue{value: "1"}),
	}}
	reg := NewRegistry(&fakeCaller{}, uc, testHostInventory(t, uc), prom, nil, nil, nil, slog.Default())
	reg.SetPluginConfigLister(fakePluginConfigLister{rows: map[uint64][]edgebiz.PluginRow{
		2: {{
			PluginName: "custommetrics",
			Enabled:    true,
			Spec: map[string]interface{}{
				"targets": []interface{}{map[string]interface{}{
					"id": "redis-exporter", "enabled": true,
					"resource": map[string]interface{}{"category": "database", "type": "redis"},
				}},
			},
		}},
	}})
	out, err := baseToolByName(t, reg.BuildBaseTools(), ToolNameAnalyzeDatabaseStatus).InvokableRun(context.Background(), `{"db_types":["redis"]}`)
	if err != nil {
		t.Fatalf("InvokableRun: %v", err)
	}
	var resp DatabaseStatusResponse
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(resp.Sources) != 1 {
		t.Fatalf("sources = %d: %s", len(resp.Sources), out)
	}
	src := resp.Sources[0]
	codes := map[string]DatabaseStatusFinding{}
	for _, f := range src.Findings {
		codes[f.Code] = f
	}
	for _, want := range []string{
		"redis_replication_link_down",
		"redis_replication_lag_high",
		"redis_cluster_slots_incomplete",
		"redis_cluster_slots_degraded",
		"redis_cluster_slots_pfail",
		"redis_cluster_slots_fail",
		"redis_sentinel_quorum_lost",
		"redis_sentinel_no_healthy_replica",
		"redis_sentinel_failover_in_progress",
	} {
		if _, ok := codes[want]; !ok {
			t.Fatalf("missing finding %s in %+v", want, src.Findings)
		}
	}
	if codes["redis_replication_link_down"].Severity != "critical" {
		t.Fatalf("link down severity = %+v", codes["redis_replication_link_down"])
	}
	if src.Metrics["replication_lag_bytes"] != 209715200 {
		t.Fatalf("replication_lag_bytes = %v", src.Metrics["replication_lag_bytes"])
	}
	if src.Metrics["sentinel_ok_sentinels"] != 1 || src.Metrics["sentinel_quorum"] != 2 {
		t.Fatalf("sentinel metrics = %+v", src.Metrics)
	}
	if src.Metrics["cluster_slots_assigned"] != 16380 || src.Metrics["cluster_slots_ok"] != 16370 {
		t.Fatalf("cluster metrics = %+v", src.Metrics)
	}
}
