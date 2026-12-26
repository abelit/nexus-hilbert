package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

var _ cibiz.LineageReader = (*Repo)(nil)

// These joins are explicit because Raw queries do not go through the default
// tenant or soft-delete scopes. Use the same cutoff for the whole traversal.
const lineageRelations = `
SELECT r.id, a.id AS source, b.id AS target, a.type_id AS source_type,b.type_id AS target_type,
 ma.name AS source_model, p.name AS predicate, r.evidence_source AS evidence, r.observed_at,r.valid_from,r.valid_to,r.confidence,r.stance,
 NOT EXISTS (SELECT 1 FROM c_ci_type_relations t WHERE t.parent_id=a.type_id AND t.child_id=b.type_id
  AND t.relation_type_id=p.id AND t.delete_marker=0 AND t.deleted_at IS NULL) AS unconfigured
FROM c_ci_relations r
JOIN c_relation_types p ON p.id=r.relation_type_id AND p.delete_marker=0 AND p.deleted_at IS NULL AND p.deprecated=0
JOIN c_cis a ON a.id=r.first_ci_id AND a.tenant_id=r.tenant_id AND a.delete_marker=0 AND a.deleted_at IS NULL
JOIN c_cis b ON b.id=r.second_ci_id AND b.tenant_id=r.tenant_id AND b.delete_marker=0 AND b.deleted_at IS NULL
JOIN c_ci_types ma ON ma.id=a.type_id AND ma.delete_marker=0 AND ma.deleted_at IS NULL
JOIN c_ci_types mb ON mb.id=b.type_id AND mb.delete_marker=0 AND mb.deleted_at IS NULL
WHERE r.tenant_id=? AND r.delete_marker=0 AND r.deleted_at IS NULL
 AND (r.first_ci_id IN ? OR r.second_ci_id IN ?)
 AND (r.valid_from IS NULL OR r.valid_from<=?) AND (r.valid_to IS NULL OR r.valid_to>?)
 AND (r.observed_at IS NULL OR r.observed_at<=?)
ORDER BY r.id LIMIT ?`

// Cross the legacy boundary only with an unambiguous mapping and an
// exact match of the two unique keys, independent of database collation.
const lineageKeys = `
 AND x.value<>'' AND HEX(x.value)=HEX(y.value)
 AND NOT EXISTS (SELECT 1 FROM c_value_index_texts z WHERE z.ci_id=x.ci_id AND z.attr_id=x.attr_id
  AND z.id<>x.id AND z.delete_marker=0 AND z.deleted_at IS NULL)
 AND NOT EXISTS (SELECT 1 FROM c_value_index_texts z WHERE z.ci_id=y.ci_id AND z.attr_id=y.attr_id
  AND z.id<>y.id AND z.delete_marker=0 AND z.deleted_at IS NULL)
`

const lineageMappings = `
SELECT m.id,a.id AS source,b.id AS target,a.type_id AS source_type,b.type_id AS target_type
FROM c_ci_layer_mappings m
JOIN c_cis a ON a.id=m.source_ci_id AND a.tenant_id=m.tenant_id AND a.delete_marker=0 AND a.deleted_at IS NULL
JOIN c_cis b ON b.id=m.target_ci_id AND b.tenant_id=m.tenant_id AND b.delete_marker=0 AND b.deleted_at IS NULL
JOIN c_ci_types ma ON ma.id=a.type_id AND ma.name=m.source_model AND ma.delete_marker=0 AND ma.deleted_at IS NULL
JOIN c_ci_types mb ON mb.id=b.type_id AND mb.name=m.target_model AND mb.delete_marker=0 AND mb.deleted_at IS NULL
JOIN c_value_index_texts x ON x.ci_id=a.id AND x.attr_id=ma.unique_id AND x.delete_marker=0 AND x.deleted_at IS NULL
JOIN c_value_index_texts y ON y.ci_id=b.id AND y.attr_id=mb.unique_id AND y.delete_marker=0 AND y.deleted_at IS NULL
WHERE m.tenant_id=? AND m.batch IN ('service-layers','deployment-groups') AND m.delete_marker=0 AND m.deleted_at IS NULL
 AND (m.source_ci_id IN ? OR m.target_ci_id IN ?)
 AND ((ma.name='application' AND mb.name='application_service')
   OR (ma.name='service' AND mb.name IN ('business_service','application_service','service_catalog'))
   OR (m.batch='deployment-groups' AND ma.name='app_cluster' AND mb.name='deployment_group')
   OR (ma.name='app_instance' AND mb.name='service_instance' AND EXISTS (
    SELECT 1 FROM c_ci_external_identities e WHERE e.ci_id=b.id AND e.tenant_id=m.tenant_id
     AND e.source_system='legacy' AND e.source_entity_type='app_instance' AND e.source_id=x.value
     AND HEX(e.source_id)=HEX(x.value) AND e.identity_state='active' AND e.stale_at IS NULL
     AND e.delete_marker=0 AND e.deleted_at IS NULL)))
 AND NOT EXISTS (SELECT 1 FROM c_ci_layer_mappings d WHERE d.tenant_id=m.tenant_id AND d.batch=m.batch
  AND d.delete_marker=0 AND d.deleted_at IS NULL AND d.id<>m.id
  AND (d.source_ci_id=m.source_ci_id OR d.target_ci_id=m.target_ci_id))
` + lineageKeys + `ORDER BY m.id LIMIT ?`

const lineageIdentities = `
SELECT e.id,a.id AS source,b.id AS target,a.type_id AS source_type,b.type_id AS target_type
FROM c_ci_external_identities e
JOIN c_cis b ON b.id=e.ci_id AND b.tenant_id=e.tenant_id AND b.delete_marker=0 AND b.deleted_at IS NULL
JOIN c_ci_types mb ON mb.id=b.type_id AND mb.delete_marker=0 AND mb.deleted_at IS NULL
JOIN c_ci_types ma ON ma.name=e.source_entity_type AND ma.delete_marker=0 AND ma.deleted_at IS NULL
JOIN c_value_index_texts x ON x.attr_id=ma.unique_id AND x.value=e.source_id AND HEX(x.value)=HEX(e.source_id)
 AND x.delete_marker=0 AND x.deleted_at IS NULL
JOIN c_cis a ON a.id=x.ci_id AND a.type_id=ma.id AND a.tenant_id=e.tenant_id AND a.delete_marker=0 AND a.deleted_at IS NULL
JOIN c_value_index_texts y ON y.ci_id=b.id AND y.attr_id=mb.unique_id AND y.delete_marker=0 AND y.deleted_at IS NULL
WHERE e.tenant_id=? AND e.source_system='legacy' AND e.delete_marker=0 AND e.deleted_at IS NULL
 AND e.identity_state='active' AND e.stale_at IS NULL AND (a.id IN ? OR b.id IN ?)
 AND ((ma.name IN ('server','vserver') AND mb.name='host')
   OR (ma.name IN ('virtual_platform','vmware') AND mb.name='platform'))
 AND NOT EXISTS (SELECT 1 FROM c_value_index_texts z JOIN c_cis other ON other.id=z.ci_id
  WHERE z.attr_id=x.attr_id AND z.value=x.value AND HEX(z.value)=HEX(x.value)
   AND z.ci_id<>a.id AND other.type_id=a.type_id AND other.tenant_id=e.tenant_id
   AND z.delete_marker=0 AND z.deleted_at IS NULL AND other.delete_marker=0 AND other.deleted_at IS NULL)
` + lineageKeys + `ORDER BY e.id LIMIT ?`

func (r *Repo) LineageLinks(ctx context.Context, ids []model.ID, at time.Time, limit int) ([]cibiz.LineageEdge, error) {
	if len(ids) == 0 || limit <= 0 {
		return nil, nil
	}
	db := r.db.WithContext(ctx)
	tenant := tenantctx.ID(ctx)
	var edges []cibiz.LineageEdge
	query := lineageRelations
	// SQLite stores time offsets in the text column. Lexical comparison
	// against UTC would include expired rows written with a local offset.
	if db.Dialector.Name() == "sqlite" {
		query = strings.NewReplacer("r.valid_from<=?", "julianday(r.valid_from)<=julianday(?)", "r.valid_to>?", "julianday(r.valid_to)>julianday(?)", "r.observed_at<=?", "julianday(r.observed_at)<=julianday(?)").Replace(query)
	}
	if err := db.Raw(query, tenant, ids, ids, at, at, at, limit).Scan(&edges).Error; err != nil {
		return nil, fmt.Errorf("cmdb: query lineage relations: %w", err)
	}
	for _, q := range []struct{ query, source string }{{lineageMappings, "service-layers"}, {lineageIdentities, "legacy-identity"}} {
		if len(edges) >= limit {
			break
		}
		var rows []cibiz.LineageEdge
		if err := db.Raw(q.query, tenant, ids, ids, limit-len(edges)).Scan(&rows).Error; err != nil {
			return nil, fmt.Errorf("cmdb: query %s links: %w", q.source, err)
		}
		for _, v := range rows {
			v.Mapping = true
			v.Predicate = "IDENTITY"
			v.Evidence = q.source
			edges = append(edges, v)

		}
	}
	return edges, nil
}
