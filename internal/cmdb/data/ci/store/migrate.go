// Package store implements CMDB persistence for CI instances, their
// relations, their history, and the EAV value tables.
//
// Named `store` rather than `sqlite` because, like every other data package
// in this repo, it is dialect-agnostic: AutoMigrate picks
// BIGINT UNSIGNED AUTO_INCREMENT on MySQL and INTEGER AUTOINCREMENT on SQLite.
package store

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

// Migrate registers the CI-side schema: the CI row, the relation edge, the
// history tables, the EAV value/choice tables, and the RFC-012 projection
// identity and ledger tables.
//
// Ordering matters only for readability — AutoMigrate is per-table and
// CMDB declares no database-level foreign keys (see MigrateCI for why), so
// there is no dependency to satisfy.
//
// The three legacy value tables (c_value_integers, c_value_floats,
// c_value_datetime) are intentionally NOT migrated. cantor's own model marks
// them deprecated and its TableMap can never select them, so creating them in
// a fresh database would add tables nothing writes to. They are likewise left
// alone on an adopted cantor database — AutoMigrate never drops tables.
func Migrate(db *gorm.DB) error {
	if db == nil {
		return errNilDB
	}
	// P3 makes the projection source/batch identity tenant-scoped. Drop the
	// legacy single-tenant unique indexes before AutoMigrate so the expanded
	// unique keys can be created on both MySQL and SQLite.
	if err := dropLegacyTenantIndexes(db); err != nil {
		return err
	}
	if err := db.AutoMigrate(
		// Instance side.
		&cimodel.CI{},
		&cimodel.Relation{},
		// History.
		&cimodel.OperationRecord{},
		&cimodel.AttributeHistory{},
		&cimodel.RelationHistory{},
		&cimodel.TypeHistory{},
		&cimodel.TriggerHistory{},
		// The data centre's operation log. Append-only, like the rest of the
		// history tables — see the model.
		&cimodel.DCIMOperationHistory{},
		// IP address management: the scan configuration and the two logs.
		&cimodel.IPAMSubnetScan{},
		&cimodel.IPAMSubnetScanHistory{},
		&cimodel.IPAMOperationHistory{},
		// The M1 service-layer migration's source -> target bookkeeping.
		&cimodel.LayerMapping{},
		// EAV value tables — the six cantor ever writes.
		&valuemodel.ValueIndexInt{},
		&valuemodel.ValueIndexFloat{},
		&valuemodel.ValueIndexText{},
		&valuemodel.ValueIndexDateTime{},
		&valuemodel.ValueText{},
		&valuemodel.ValueJSON{},
		// Choice tables.
		&valuemodel.ChoiceInt{},
		&valuemodel.ChoiceFloat{},
		&valuemodel.ChoiceText{},
		// M5.2 data-quality trend snapshots (append-only).
		&cimodel.QualitySnapshot{},
		// RFC-013 P1 access audit (append-only; sensitive reads/denials).
		&cimodel.AccessAudit{},
		// RFC-013 P2 access-control policies and version markers.
		&cimodel.ACLPolicy{},
		&cimodel.ACLPolicyVersion{},
		// RFC-012 infrastructure projection: the external identity map and the
		// append-only batch/item ledger.
		&projectionmodel.ExternalIdentity{},
		&projectionmodel.Batch{},
		&projectionmodel.Item{},
	); err != nil {
		return err
	}
	if err := ensureIndexedTextCollation(db); err != nil {
		return err
	}
	if err := backfillRelationEvidence(db); err != nil {
		return err
	}
	if err := suppressDeletedCIIdentities(db); err != nil {
		return err
	}
	dbx.EnsureTenantScope(db)
	return nil
}

// suppressDeletedCIIdentities repairs external identities whose mapped CI is
// already gone (deleted before deletion started writing the suppression
// tombstone). It is idempotent and keeps scheduled projection from repeatedly
// reporting a dangling identity as a conflict.
func suppressDeletedCIIdentities(db *gorm.DB) error {
	live := db.Model(&cimodel.CI{}).Select("id").Where("delete_marker = 0")
	if err := db.Model(&projectionmodel.ExternalIdentity{}).
		Where("identity_state <> ?", projectionmodel.IdentityStateSuppressed).
		Where("ci_id NOT IN (?)", live).
		Updates(map[string]any{
			"identity_state": projectionmodel.IdentityStateSuppressed,
			"updated_at":     time.Now().UTC(),
		}).Error; err != nil {
		return fmt.Errorf("suppress external identities with deleted CI: %w", err)
	}
	return nil
}

// dropLegacyTenantIndexes removes unique indexes whose keys did not include
// tenant_id. AutoMigrate will recreate the tenant-scoped indexes from the
// current model tags afterwards. Fresh databases have none of these and skip.
func dropLegacyTenantIndexes(db *gorm.DB) error {
	steps := []struct {
		model any
		index string
	}{
		{&projectionmodel.ExternalIdentity{}, "idx_c_ci_external_identities_source"},
		{&projectionmodel.Batch{}, "idx_c_ci_projection_batches_batch_id"},
		{&projectionmodel.Item{}, "idx_c_ci_projection_items_batch_item"},
	}
	for _, step := range steps {
		if !db.Migrator().HasTable(step.model) || !db.Migrator().HasIndex(step.model, step.index) {
			continue
		}
		if err := db.Migrator().DropIndex(step.model, step.index); err != nil {
			return fmt.Errorf("cmdb ci store: drop legacy index %s: %w", step.index, err)
		}
	}
	return nil
}

// backfillRelationEvidence gives existing edges a semantic provenance value.
//
// cantor stored a one-character `source` and left most rows NULL. The
// semantic field (evidence_source) is what AIOps reads, so the migration maps
// the two known legacy codes and marks everything else legacy — it does not
// claim an unknown edge was manual. Rows that already carry an evidence source
// (a later sync, or an edge written by this code) are left alone, which makes
// the backfill idempotent. Soft-deleted rows are included so history has one
// vocabulary.
func backfillRelationEvidence(db *gorm.DB) error {
	legacy := []struct{ source, evidence string }{
		{string(model.RelationFromAttributeValues), string(model.RelationEvidenceAttributeRule)},
		{string(model.RelationFromAutoDiscovery), string(model.RelationEvidenceAutoDiscovery)},
	}
	for _, step := range legacy {
		if err := db.Unscoped().Model(&cimodel.Relation{}).
			Where("evidence_source = '' AND source = ?", step.source).
			Update("evidence_source", step.evidence).Error; err != nil {
			return fmt.Errorf("cmdb ci: backfill relation evidence from source %s: %w", step.source, err)
		}
	}
	if err := db.Unscoped().Model(&cimodel.Relation{}).
		Where("evidence_source = ''").
		Update("evidence_source", string(model.RelationEvidenceLegacy)).Error; err != nil {
		return fmt.Errorf("cmdb ci: backfill relation evidence legacy: %w", err)
	}
	return nil
}

// ensureIndexedTextCollation re-creates the indexed-text value index on SQLite
// with a NOCASE collation on the value column.
//
// This is a deliberate, measured fix rather than a stylistic choice. SQLite's
// LIKE is case-insensitive by default, and the query planner cannot use a
// BINARY-collated index to serve it, so a wildcard search over
// c_value_index_texts degrades to a full scan. Measured on 200k rows with
// hilbert's own driver (SQLite 3.50.4 via glebarez/sqlite v1.11.0):
//
//	LIKE 'web-017777'  on a BINARY index   36.46 ms   (scan)
//	LIKE 'web-0177%'   on a BINARY index   36.46 ms   (scan)
//	LIKE 'web-017777'  on a NOCASE index   42.29 us   (index)
//	LIKE 'web-0177%'   on a NOCASE index   53.99 us   (index)
//
// That is an ~860x regression on every wildcard term, which the CMDB query DSL
// emits for `attr:value*`. It would be silent: the results are correct.
//
// Why explicit DDL rather than a struct tag: GORM's `collate:nocase` tag is
// silently ignored on BOTH dialects (verified — SQLite emits no COLLATE clause
// and MySQL emits a plain varchar(128)), so a tag would look like a fix while
// doing nothing.
//
// Why index-level rather than column-level: an index-level collation needs no
// change to the column definition, so it cannot disturb anything already
// stored. The trade-off is that `=` remains case-SENSITIVE on SQLite (only
// LIKE becomes case-insensitive), whereas MySQL's table collation makes both
// case-insensitive. That divergence is recorded in the plan and must be
// resolved when the query compiler is written; it does not affect this index.
//
// MySQL needs no equivalent: its utf8mb4_0900_ai_ci table collation already
// makes LIKE case-insensitive, and the same benchmark showed MySQL serving
// LIKE prefix terms from a range scan on the existing index.
//
// It is idempotent: an index whose definition already carries NOCASE is left
// alone, so a second boot writes nothing.
func ensureIndexedTextCollation(db *gorm.DB) error {
	if db.Dialector.Name() != "sqlite" {
		return nil
	}
	const indexName = "text_attr_value_index"
	table := valuemodel.ValueIndexText{}.TableName()

	var existing string
	if err := db.Raw(
		"SELECT COALESCE(sql, '') FROM sqlite_master WHERE type = 'index' AND name = ?",
		indexName,
	).Scan(&existing).Error; err != nil {
		return fmt.Errorf("cmdb ci store: inspect %s: %w", indexName, err)
	}
	if strings.Contains(strings.ToUpper(existing), "NOCASE") {
		return nil
	}

	// DROP + CREATE rather than CREATE ... IF NOT EXISTS: AutoMigrate has
	// already created the BINARY version, and rebuilding is the only way to
	// change an index's collation.
	if err := db.Exec("DROP INDEX IF EXISTS " + indexName).Error; err != nil {
		return fmt.Errorf("cmdb ci store: drop %s: %w", indexName, err)
	}
	if err := db.Exec(fmt.Sprintf(
		"CREATE INDEX %s ON %s(attr_id, value COLLATE NOCASE)", indexName, table,
	)).Error; err != nil {
		return fmt.Errorf("cmdb ci store: recreate %s with NOCASE: %w", indexName, err)
	}
	return nil
}
