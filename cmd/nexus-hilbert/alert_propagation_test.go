package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	cmdbclient "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/cmdb"
	"github.com/abelit/nexus-hilbert/internal/manager/biz/alert/cases"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func testCMDBClient(t *testing.T, handler http.Handler) *cmdbclient.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := cmdbclient.New(server.URL, func(tenantctx.Tenant) (string, error) { return "test-token", nil }, server.Client(), nil)
	require.NotNil(t, client)
	return client
}

func withTestCaller() context.Context {
	return tenantctx.With(context.Background(), tenantctx.Tenant{UserID: 7, Role: "user", TenantID: "default"})
}

func TestCMDBPropagationProviderDecodesImpactStepDirectionAndEvidence(t *testing.T) {
	observed := time.Now().UTC().Add(-time.Minute)
	var gotBody map[string]any
	client := testCMDBClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "/api/v1/cmdb/impact", r.URL.Path)
		require.NoError(t, json.NewDecoder(r.Body).Decode(&gotBody))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"start_ci_id": 202, "start_name": "db-host", "truncated": false, "filtered": true,
			"nodes": []map[string]any{{"ci_id": 303, "name": "order-api"}},
			"affected": []map[string]any{{
				"ci_id": 303, "name": "order-api",
				"paths": []map[string]any{{
					"nodes": []uint64{202, 303},
					"edges": []map[string]any{{
						"relation_id": 77, "relation_type": "DEPENDS_ON", "direction": "dst_to_src",
						"propagates": true, "from_ci_id": 303, "to_ci_id": 202,
						"evidence_source": "cmdb", "observed_at": observed.Format(time.RFC3339Nano),
					}},
				}},
			}},
		})
	}))
	provider := cmdbPropagationProvider{client: client}
	res, err := provider.CMDBPropagation(withTestCaller(), []uint64{202}, time.Now().UTC(), 2, 100, 200)
	require.NoError(t, err)
	require.True(t, res.Filtered)
	require.Len(t, res.Edges, 1)
	edge := res.Edges[0]
	require.Equal(t, uint64(202), edge.FromCIID)
	require.Equal(t, uint64(303), edge.ToCIID)
	require.Equal(t, "downstream", edge.Direction, "dst_to_src: stored Second(202) -> First(303) is downstream")
	require.Equal(t, "db-host", edge.FromName)
	require.Equal(t, "order-api", edge.ToName)
	require.Equal(t, "DEPENDS_ON", edge.RelationType)
	require.Equal(t, "cmdb", edge.EvidenceSource)
	require.NotNil(t, edge.ObservedAt)
	require.True(t, gotBody["only_propagating"].(bool))
	require.Equal(t, false, gotBody["include_structural_ancestors"])
	require.Equal(t, "both", gotBody["direction"])
}

func TestCMDBPropagationProviderReturnsPartialResultAndError(t *testing.T) {
	client := testCMDBClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("never") != "" {
			return
		}
		// Both starts are sent to the same handler; fail all calls to assert
		// the provider returns the original error instead of nil edges.
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	provider := cmdbPropagationProvider{client: client}
	res, err := provider.CMDBPropagation(withTestCaller(), []uint64{1, 2}, time.Now().UTC(), 2, 100, 200)
	require.Error(t, err)
	require.Empty(t, res.Edges)
}

func TestCMDBReportTargetCheckerRechecksReadAccess(t *testing.T) {
	client := testCMDBClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/cmdb/instances/1":
			_, _ = w.Write([]byte(`{"name":"host-a"}`))
		case "/api/v1/cmdb/instances/2":
			http.Error(w, "forbidden", http.StatusForbidden)
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	checker := cmdbReportTargetChecker{client: client}
	ctx := withTestCaller()
	ok, err := checker.CanReadReportTargets(ctx, cases.ReportActor{UserID: 7}, []uint64{1})
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = checker.CanReadReportTargets(ctx, cases.ReportActor{UserID: 7}, []uint64{1, 2})
	require.NoError(t, err)
	require.False(t, ok)
	ok, err = checker.CanReadReportTargets(ctx, cases.ReportActor{UserID: 7}, []uint64{3})
	require.Error(t, err)
	require.False(t, ok)
}
