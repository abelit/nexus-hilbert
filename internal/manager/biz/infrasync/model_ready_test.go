package infrasync

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/pkg/infrasyncspec"
)

type mapGetter struct {
	responses map[string]string
}

func (m mapGetter) Get(_ context.Context, path string, _ url.Values) (json.RawMessage, error) {
	return json.RawMessage(m.responses[path]), nil
}

func TestCMDBModelCheckerValidatesFieldsAndUniqueAttribute(t *testing.T) {
	getter := mapGetter{responses: map[string]string{
		"/ci-types": `{"items":[{"id":138,"name":"host","alias":"主机","unique_key":"external_id"}]}`,
		"/ci-types/138/attributes": `{"unique":"external_id","attributes":[
			{"id":507,"name":"external_id","alias":"外部 ID","ownership":"source_owned","is_unique":true,"is_required":true},
			{"id":508,"name":"hostname","alias":"主机名","ownership":"source_owned"},
			{"id":522,"name":"device_environment","alias":"设备环境","ownership":"source_owned"},
			{"id":99,"name":"description","alias":"描述","ownership":"curated"},
			{"id":600,"name":"secret","alias":"密钥","ownership":"source_owned","is_password":true}
		]}`,
	}}
	checker := NewCMDBModelChecker(getter)
	ctx := context.Background()

	ready, err := checker.CheckSources(ctx, []infrasyncspec.SourceMapping{{
		SourceType: infrasyncspec.SourceDevice, Enabled: true, TargetModel: "host",
		Fields: []infrasyncspec.FieldMapping{
			{Source: "hostname", Target: "hostname"},
			{Source: "environment", Target: "device_environment"},
		},
	}})
	if err != nil {
		t.Fatalf("CheckSources: %v", err)
	}
	if !ready["device"].Ready || ready["device"].UniqueAttribute != "external_id" {
		t.Fatalf("readiness = %+v", ready["device"])
	}

	bad, err := checker.CheckSources(ctx, []infrasyncspec.SourceMapping{{
		SourceType: infrasyncspec.SourceDevice, TargetModel: "host",
		Fields: []infrasyncspec.FieldMapping{
			{Source: "description", Target: "description"},
			{Source: "name", Target: "external_id"},
			{Source: "os", Target: "missing_attr"},
			{Source: "arch", Target: "secret"},
		},
	}})
	if err != nil {
		t.Fatalf("CheckSources bad: %v", err)
	}
	if bad["device"].Ready || len(bad["device"].Errors) < 4 {
		t.Fatalf("bad readiness = %+v", bad["device"])
	}

	missing, err := checker.CheckSources(ctx, []infrasyncspec.SourceMapping{{
		SourceType: infrasyncspec.SourceNetworkDevice, TargetModel: "network_device",
		Fields: []infrasyncspec.FieldMapping{{Source: "vendor", Target: "vendor"}},
	}})
	if err != nil {
		t.Fatalf("CheckSources missing model: %v", err)
	}
	if missing["network_device"].Ready || len(missing["network_device"].Errors) == 0 {
		t.Fatalf("missing model readiness = %+v", missing["network_device"])
	}
}

func TestCMDBModelCheckerRejectsBadUniqueAttribute(t *testing.T) {
	checker := NewCMDBModelChecker(mapGetter{responses: map[string]string{
		"/ci-types": `{"items":[{"id":139,"name":"k8s_cluster","unique_key":"external_id"}]}`,
		"/ci-types/139/attributes": `{"unique":"external_id","attributes":[
			{"id":507,"name":"external_id","ownership":"curated","is_unique":true},
			{"id":515,"name":"cluster_uid","ownership":"source_owned"}
		]}`,
	}})
	ready, err := checker.CheckSources(context.Background(), []infrasyncspec.SourceMapping{{
		SourceType: infrasyncspec.SourceK8sCluster, TargetModel: "k8s_cluster",
		Fields: []infrasyncspec.FieldMapping{{Source: "cluster_uid", Target: "cluster_uid"}},
	}})
	if err != nil {
		t.Fatalf("CheckSources: %v", err)
	}
	if ready["k8s_cluster"].Ready || len(ready["k8s_cluster"].Errors) == 0 {
		t.Fatalf("readiness = %+v", ready["k8s_cluster"])
	}
}
