package dbx

import (
	"strings"
	"sync"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// TenantScopedTables is the allowlist used when a query is built with an
// explicit Table(...) and no GORM model schema. Every table listed here has a
// tenant_id column with the reserved "default" value for legacy rows.
var TenantScopedTables = map[string]bool{
	"c_cis":                        true,
	"c_ci_relations":               true,
	"c_records":                    true,
	"c_attribute_histories":        true,
	"c_relation_histories":         true,
	"c_ci_trigger_histories":       true,
	"c_quality_snapshots":          true,
	"c_access_audits":              true,
	"c_acl_policies":               true,
	"c_acl_policy_versions":        true,
	"c_ci_external_identities":     true,
	"c_ci_projection_batches":      true,
	"c_ci_projection_items":        true,
	"c_ipam_subnet_scans":          true,
	"c_ipam_subnet_scan_histories": true,
	"c_ipam_operation_histories":   true,
	"c_dcim_operation_histories":   true,
	"c_ci_layer_mappings":          true,
}

var tenantScopeRegistered sync.Map // map[*gorm.DB]bool

// EnsureTenantScope registers GORM callbacks that scope every CRUD operation
// on a tenant-scoped table to the context tenant. It is idempotent per *gorm.DB
// and deliberately registers after AutoMigrate in each store so schema
// inspection queries are not filtered.
func EnsureTenantScope(db *gorm.DB) *gorm.DB {
	if db == nil {
		return nil
	}
	if _, loaded := tenantScopeRegistered.LoadOrStore(db, true); loaded {
		return db
	}
	cb := db.Callback()
	_ = cb.Query().Before("gorm:query").Register("cmdb_tenant:query", tenantQueryCallback)
	_ = cb.Create().Before("gorm:create").Register("cmdb_tenant:create", tenantCreateCallback)
	_ = cb.Update().Before("gorm:update").Register("cmdb_tenant:update", tenantWriteCallback)
	_ = cb.Delete().Before("gorm:delete").Register("cmdb_tenant:delete", tenantWriteCallback)
	return db
}

func tenantScopeColumn(stmt *gorm.Statement) (string, bool) {
	if stmt == nil || stmt.Context == nil || tenantctx.AllTenants(stmt.Context) {
		return "", false
	}
	if stmt.Schema != nil {
		if stmt.Schema.LookUpField("tenant_id") == nil {
			return "", false
		}
		table := stmt.Table
		if table == "" {
			table = stmt.Schema.Table
		} else {
			base, alias := parseScopedTable(table)
			if alias != "" {
				table = alias
			} else if base != "" {
				table = base
			}
		}
		return table, true
	}
	if stmt.Table == "" {
		return "", false
	}
	base, alias := parseScopedTable(stmt.Table)
	if !TenantScopedTables[base] {
		return "", false
	}
	if alias != "" {
		return alias, true
	}
	return base, true
}

func parseScopedTable(raw string) (base, alias string) {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return "", ""
	}
	base = strings.Trim(fields[0], "`\"")
	if len(fields) >= 3 && strings.EqualFold(fields[1], "as") {
		return base, strings.Trim(fields[2], "`\"")
	}
	if len(fields) == 2 {
		return base, strings.Trim(fields[1], "`\"")
	}
	return base, ""
}

func tenantScopeEq(table, tenant string) clause.Eq {
	return clause.Eq{Column: clause.Column{Table: table, Name: "tenant_id"}, Value: tenant}
}

func tenantQueryCallback(tx *gorm.DB) {
	table, ok := tenantScopeColumn(tx.Statement)
	if !ok {
		return
	}
	tx.Statement.AddClause(clause.Where{Exprs: []clause.Expression{
		tenantScopeEq(table, tenantctx.ID(tx.Statement.Context)),
	}})
}

func tenantWriteCallback(tx *gorm.DB) {
	table, ok := tenantScopeColumn(tx.Statement)
	if !ok {
		return
	}
	tx.Statement.AddClause(clause.Where{Exprs: []clause.Expression{
		tenantScopeEq(table, tenantctx.ID(tx.Statement.Context)),
	}})
}

func tenantCreateCallback(tx *gorm.DB) {
	if tx.Statement == nil || tx.Statement.Context == nil || tenantctx.AllTenants(tx.Statement.Context) {
		return
	}
	tenant := tenantctx.ID(tx.Statement.Context)
	if tx.Statement.Schema != nil && tx.Statement.Schema.LookUpField("tenant_id") != nil {
		tx.Statement.SetColumn("tenant_id", tenant, true)
		return
	}
	// Map-based inserts through Table(...) still need the tenant value.
	if base, _ := parseScopedTable(tx.Statement.Table); base != "" && TenantScopedTables[base] {
		switch dest := tx.Statement.Dest.(type) {
		case map[string]any:
			if _, exists := dest["tenant_id"]; !exists {
				dest["tenant_id"] = tenant
			}
		case []map[string]any:
			for _, row := range dest {
				if _, exists := row["tenant_id"]; !exists {
					row["tenant_id"] = tenant
				}
			}
		}
	}
}
