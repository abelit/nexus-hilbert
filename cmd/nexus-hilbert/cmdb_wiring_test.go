package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	cmdbclient "github.com/abelit/nexus-hilbert/internal/manager/biz/aiops/tools/cmdb"
	topologybiz "github.com/abelit/nexus-hilbert/internal/manager/biz/topology"
	"github.com/abelit/nexus-hilbert/internal/pkg/auth"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func TestNewCMDBClientGatedOnURL(t *testing.T) {
	signer := auth.NewSigner("test-secret", time.Minute, time.Hour)
	if got := newCMDBClient(&config.Config{}, signer, slog.Default()); got != nil {
		t.Fatal("empty URL must disable CMDB tools")
	}

	cfg := &config.Config{CMDB: config.CMDBConfig{APIURL: "http://nexus-hilbert-cmdb:8082"}}
	if got := newCMDBClient(cfg, signer, slog.Default()); got == nil {
		t.Fatal("configured URL must build a client")
	}
	cfg.CMDB.ServiceReadEnabled = true
	if got := newCMDBClient(cfg, signer, slog.Default()); got == nil {
		t.Fatal("service-read CMDB client must build")
	}
}

func TestTopologyShadowResolverUsesIdentityResolveContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/cmdb/identities/resolve" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
		}
		var body struct {
			SourceSystem string `json:"source_system"`
			Items        []struct {
				EntityType string `json:"entity_type"`
				SourceID   string `json:"source_id"`
			} `json:"items"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body.SourceSystem != "manager" || len(body.Items) != 1 ||
			body.Items[0].EntityType != "topology_node" || body.Items[0].SourceID != "7" {
			t.Fatalf("request body = %+v", body)
		}
		_, _ = w.Write([]byte(`{"items":[{"source_id":"7","status":"matched","ci_id":42,"canonical_key":"node-7"}]}`))
	}))
	defer srv.Close()

	client := cmdbclient.New(srv.URL, func(tenantctx.Tenant) (string, error) { return "test-token", nil }, srv.Client(), slog.Default())
	resolver := topologyShadowResolver{client: client}
	ctx := tenantctx.With(context.Background(), tenantctx.Tenant{UserID: 1, Role: "admin"})
	out, err := resolver.ResolveTopologyNodes(ctx, []topologybiz.ShadowNodeQuery{{NodeID: 7, Type: "device", Name: "host-a"}})
	if err != nil {
		t.Fatalf("ResolveTopologyNodes: %v", err)
	}
	if len(out) != 1 || out[0].Status != "matched" || out[0].CIID == nil || *out[0].CIID != 42 || out[0].CanonicalKey != "node-7" {
		t.Fatalf("resolutions = %+v", out)
	}
}
