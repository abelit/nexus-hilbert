package store

import (
	"context"
	"fmt"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

var _ cibiz.QualityRepo = (*Repo)(nil)

// QualityReport computes the M5 read-only data-quality snapshot. All queries
// are bounded aggregate reads; nothing is mutated.
func (r *Repo) QualityReport(ctx context.Context) (*cibiz.QualityReport, error) {
	if r.db == nil {
		return nil, errNilDB
	}
	report := &cibiz.QualityReport{
		Governance: map[string]cibiz.CategoryCoverage{},
		Lifecycle:  map[string]int64{},
	}
	db := r.db.WithContext(ctx)
	if err := db.Table("c_ci_types").Where("delete_marker = 0 AND deleted_at IS NULL").Count(&report.Models).Error; err != nil {
		return nil, fmt.Errorf("cmdb quality: count models: %w", err)
	}
	if err := db.Table("c_cis").Where("delete_marker = 0 AND deleted_at IS NULL").Count(&report.Instances).Error; err != nil {
		return nil, fmt.Errorf("cmdb quality: count instances: %w", err)
	}
	if err := db.Table("c_ci_relations").Where("delete_marker = 0 AND deleted_at IS NULL").Count(&report.Relations).Error; err != nil {
		return nil, fmt.Errorf("cmdb quality: count relations: %w", err)
	}

	var err error
	if report.Hosts, err = r.textCoverage(ctx, "host", "host_kind"); err != nil {
		return nil, err
	}
	if report.Platforms, err = r.textCoverage(ctx, "platform", "platform_type"); err != nil {
		return nil, err
	}
	if report.Clusters, err = r.textCoverage(ctx, "cluster", "cluster_type"); err != nil {
		return nil, err
	}
	for _, item := range []struct{ key, model, attr string }{
		{"host.environment", "host", "environment"},
		{"host.owner_team", "host", "owner_team"},
		{"host.criticality", "host", "criticality"},
		{"host.lifecycle_status", "host", "lifecycle_status"},
		{"service_instance.lifecycle_status", "service_instance", "lifecycle_status"},
	} {
		cov, err := r.textCoverage(ctx, item.model, item.attr)
		if err != nil {
			return nil, err
		}
		if cov.Total > 0 {
			report.Governance[item.key] = cov
		}
	}
	if report.ServiceInstances, err = r.serviceInstanceCoverage(ctx); err != nil {
		return nil, err
	}
	if report.RelationQuality, err = r.relationQuality(ctx); err != nil {
		return nil, err
	}
	if report.Identity, err = r.identityQuality(ctx); err != nil {
		return nil, err
	}
	if report.Lifecycle, err = r.lifecycleQuality(ctx); err != nil {
		return nil, err
	}
	return report, nil
}

func (r *Repo) modelCount(ctx context.Context, modelName string) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Table("c_cis AS c").
		Joins("JOIN c_ci_types ct ON ct.id = c.type_id").
		Where("ct.name = ? AND ct.delete_marker = 0 AND ct.deleted_at IS NULL AND c.delete_marker = 0 AND c.deleted_at IS NULL", modelName).
		Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("cmdb quality: count %s instances: %w", modelName, err)
	}
	return n, nil
}

func (r *Repo) textAttrID(ctx context.Context, name string) (model.ID, error) {
	var ids []model.ID
	if err := r.db.WithContext(ctx).Table("c_attributes").
		Where("name = ? AND delete_marker = 0 AND deleted_at IS NULL", name).
		Limit(1).Pluck("id", &ids).Error; err != nil {
		return 0, fmt.Errorf("cmdb quality: resolve attribute %s: %w", name, err)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return ids[0], nil
}

func (r *Repo) textCoverage(ctx context.Context, modelName, attrName string) (cibiz.CategoryCoverage, error) {
	cov := cibiz.CategoryCoverage{Values: map[string]int64{}}
	total, err := r.modelCount(ctx, modelName)
	if err != nil {
		return cov, err
	}
	cov.Total = total
	if total == 0 {
		cov.Values = nil
		return cov, nil
	}
	attrID, err := r.textAttrID(ctx, attrName)
	if err != nil {
		return cov, err
	}
	if attrID == 0 {
		cov.Missing = total
		cov.Values = nil
		return cov, nil
	}
	byCI := map[model.ID]string{}
	tenant := tenantctx.ID(ctx)
	for _, table := range []string{value.TableIndexTexts, value.TableTexts} {
		var rows []struct {
			CIID  model.ID `gorm:"column:ci_id"`
			Value string   `gorm:"column:value"`
		}
		query := fmt.Sprintf(
			"SELECT DISTINCT v.ci_id AS ci_id, v.value AS value FROM %s v "+
				"JOIN c_cis c ON c.id = v.ci_id "+
				"JOIN c_ci_types ct ON ct.id = c.type_id "+
				"WHERE v.attr_id = ? AND ct.name = ? AND c.delete_marker = 0 AND c.deleted_at IS NULL "+
				"AND c.tenant_id = ? AND ct.delete_marker = 0 AND ct.deleted_at IS NULL AND v.value <> ''",
			table)
		if err := r.db.WithContext(ctx).Raw(query, attrID, modelName, tenant).Scan(&rows).Error; err != nil {
			return cov, fmt.Errorf("cmdb quality: %s.%s coverage: %w", modelName, attrName, err)
		}
		for _, row := range rows {
			byCI[row.CIID] = row.Value
		}
	}
	cov.WithValue = int64(len(byCI))
	cov.Missing = total - cov.WithValue
	if cov.Missing < 0 {
		cov.Missing = 0
	}
	for _, raw := range byCI {
		cov.Values[raw]++
	}
	if len(cov.Values) == 0 {
		cov.Values = nil
	}
	return cov, nil
}

func (r *Repo) serviceInstanceCoverage(ctx context.Context) (cibiz.ServiceInstanceQuality, error) {
	out := cibiz.ServiceInstanceQuality{}
	total, err := r.modelCount(ctx, "service_instance")
	if err != nil {
		return out, err
	}
	out.Total = total
	query := `SELECT COUNT(DISTINCT si.id)
		FROM c_cis si
		JOIN c_ci_types sit ON sit.id = si.type_id
		JOIN c_ci_relations cr ON cr.first_ci_id = si.id
		JOIN c_relation_types rt ON rt.id = cr.relation_type_id
		WHERE sit.name = 'service_instance' AND sit.delete_marker = 0 AND sit.deleted_at IS NULL
		  AND si.delete_marker = 0 AND si.deleted_at IS NULL
		  AND si.tenant_id = ? AND cr.tenant_id = ? AND cr.tenant_id = si.tenant_id
		  AND cr.delete_marker = 0 AND cr.deleted_at IS NULL
		  AND rt.delete_marker = 0 AND rt.deleted_at IS NULL
		  AND rt.name = 'RUNS_ON'`
	tenant := tenantctx.ID(ctx)
	if err := r.db.WithContext(ctx).Raw(query, tenant, tenant).Scan(&out.WithHost).Error; err != nil {
		return out, fmt.Errorf("cmdb quality: service instance host coverage: %w", err)
	}
	out.MissingHost = total - out.WithHost
	if out.MissingHost < 0 {
		out.MissingHost = 0
	}
	return out, nil
}

func (r *Repo) relationQuality(ctx context.Context) (cibiz.RelationQuality, error) {
	out := cibiz.RelationQuality{ByType: map[string]int64{}}
	db := r.db.WithContext(ctx)
	if err := db.Table("c_ci_relations").Where("delete_marker = 0 AND deleted_at IS NULL").Count(&out.Total).Error; err != nil {
		return out, fmt.Errorf("cmdb quality: relation total: %w", err)
	}
	var rows []struct {
		Name  string `gorm:"column:name"`
		Count int64  `gorm:"column:count"`
	}
	if err := db.Table("c_ci_relations AS cr").
		Select("COALESCE(rt.name, '') AS name, COUNT(*) AS count").
		Joins("LEFT JOIN c_relation_types rt ON rt.id = cr.relation_type_id").
		Where("cr.delete_marker = 0 AND cr.deleted_at IS NULL").
		Group("COALESCE(rt.name, '')").Scan(&rows).Error; err != nil {
		return out, fmt.Errorf("cmdb quality: relation by type: %w", err)
	}
	for _, row := range rows {
		out.ByType[row.Name] = row.Count
	}
	if len(out.ByType) == 0 {
		out.ByType = nil
	}
	tenant := tenantctx.ID(ctx)
	queries := []struct {
		dest  *int64
		query string
		args  []any
	}{
		{&out.OrphanEndpoints, `SELECT COUNT(*) FROM c_ci_relations cr
			LEFT JOIN c_cis f ON f.id = cr.first_ci_id AND f.delete_marker = 0 AND f.deleted_at IS NULL AND f.tenant_id = cr.tenant_id
			LEFT JOIN c_cis s ON s.id = cr.second_ci_id AND s.delete_marker = 0 AND s.deleted_at IS NULL AND s.tenant_id = cr.tenant_id
			WHERE cr.delete_marker = 0 AND cr.deleted_at IS NULL AND cr.tenant_id = ? AND (f.id IS NULL OR s.id IS NULL)`, []any{tenant}},
		{&out.OrphanRelationType, `SELECT COUNT(*) FROM c_ci_relations cr
			LEFT JOIN c_relation_types rt ON rt.id = cr.relation_type_id AND rt.delete_marker = 0 AND rt.deleted_at IS NULL
			WHERE cr.delete_marker = 0 AND cr.deleted_at IS NULL AND cr.tenant_id = ? AND rt.id IS NULL`, []any{tenant}},
		{&out.SelfLoops, `SELECT COUNT(*) FROM c_ci_relations
			WHERE delete_marker = 0 AND deleted_at IS NULL AND tenant_id = ? AND first_ci_id = second_ci_id`, []any{tenant}},
		{&out.MissingEvidence, `SELECT COUNT(*) FROM c_ci_relations
			WHERE delete_marker = 0 AND deleted_at IS NULL AND tenant_id = ? AND (evidence_source = '' OR evidence_source IS NULL)`, []any{tenant}},
		{&out.LegacyEvidence, `SELECT COUNT(*) FROM c_ci_relations
			WHERE delete_marker = 0 AND deleted_at IS NULL AND tenant_id = ? AND evidence_source = 'legacy'`, []any{tenant}},
		{&out.MissingObservedAt, `SELECT COUNT(*) FROM c_ci_relations
			WHERE delete_marker = 0 AND deleted_at IS NULL AND tenant_id = ? AND observed_at IS NULL`, []any{tenant}},
	}
	for _, q := range queries {
		if err := db.Raw(q.query, q.args...).Scan(q.dest).Error; err != nil {
			return out, fmt.Errorf("cmdb quality: relation integrity: %w", err)
		}
	}
	return out, nil
}

func (r *Repo) identityQuality(ctx context.Context) (cibiz.IdentityQuality, error) {
	out := cibiz.IdentityQuality{ByState: map[string]int64{}, ProjectionOutcomes: map[string]int64{}}
	db := r.db.WithContext(ctx)
	var stateRows []struct {
		State string `gorm:"column:state"`
		Count int64  `gorm:"column:count"`
	}
	if err := db.Table("c_ci_external_identities").
		Select("identity_state AS state, COUNT(*) AS count").
		Where("delete_marker = 0 AND deleted_at IS NULL").
		Group("identity_state").Scan(&stateRows).Error; err != nil {
		return out, fmt.Errorf("cmdb quality: identity states: %w", err)
	}
	for _, row := range stateRows {
		out.ByState[row.State] = row.Count
		out.Total += row.Count
	}
	if len(out.ByState) == 0 {
		out.ByState = nil
	}
	if err := db.Raw(`SELECT COUNT(*) FROM c_ci_external_identities
		WHERE delete_marker = 0 AND deleted_at IS NULL AND tenant_id = ?
		  AND (stale_at IS NOT NULL OR identity_state IN ('retired', 'suppressed'))`, tenantctx.ID(ctx)).Scan(&out.Stale).Error; err != nil {
		return out, fmt.Errorf("cmdb quality: stale identities: %w", err)
	}
	var outcomeRows []struct {
		Status string `gorm:"column:status"`
		Count  int64  `gorm:"column:count"`
	}
	if err := db.Table("c_ci_projection_items").
		Select("status, COUNT(*) AS count").Group("status").Scan(&outcomeRows).Error; err != nil {
		return out, fmt.Errorf("cmdb quality: projection outcomes: %w", err)
	}
	for _, row := range outcomeRows {
		out.ProjectionOutcomes[row.Status] = row.Count
	}
	if len(out.ProjectionOutcomes) == 0 {
		out.ProjectionOutcomes = nil
	}
	return out, nil
}

func (r *Repo) lifecycleQuality(ctx context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	cov, err := r.textCoverage(ctx, "service_instance", "lifecycle_status")
	if err != nil {
		return out, err
	}
	if cov.WithValue == 0 {
		return out, nil
	}
	for status, count := range cov.Values {
		out["service_instance."+status] = count
	}
	out["service_instance.missing"] = cov.Missing
	out["service_instance.total"] = cov.Total
	return out, nil
}
