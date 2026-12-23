package store

import (
	"context"
	"path/filepath"
	"testing"

	discoverymodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/discovery"
	"github.com/abelit/nexus-hilbert/internal/pkg/config"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

func TestDiscoveryRulesAreTenantIsolated(t *testing.T) {
	db, err := dbx.Open(config.DBConfig{Dialect: "sqlite", Path: filepath.Join(t.TempDir(), "discovery.db")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewRepo(db)
	ctxA := tenantctx.With(context.Background(), tenantctx.Tenant{TenantID: "tenant-a"})
	ctxB := tenantctx.With(context.Background(), tenantctx.Tenant{TenantID: "tenant-b"})
	for _, ctx := range []context.Context{ctxA, ctxB} {
		if err := db.WithContext(ctx).Create(&discoverymodel.Rule{Name: "same-name"}).Error; err != nil {
			t.Fatalf("create same-name rule per tenant: %v", err)
		}
	}
	rowsA, err := repo.ListRules(ctxA)
	if err != nil || len(rowsA) != 1 || rowsA[0].TenantID != "tenant-a" {
		t.Fatalf("tenant A rules = %+v, err=%v", rowsA, err)
	}
	rowsB, err := repo.ListRules(ctxB)
	if err != nil || len(rowsB) != 1 || rowsB[0].TenantID != "tenant-b" {
		t.Fatalf("tenant B rules = %+v, err=%v", rowsB, err)
	}
}
