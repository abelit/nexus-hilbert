package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/tenantctx"
)

// HostMappingApplyReport is the operator-facing result of applying the
// reviewed legacy host/platform mapping plan.
type HostMappingApplyReport struct {
	DryRun                  bool                   `json:"dry_run"`
	Planned                 int                    `json:"planned"`
	ReviewCount             int                    `json:"review_count"`
	CreatedTargets          int                    `json:"created_targets"`
	UpdatedTargets          int                    `json:"updated_targets"`
	UnchangedTargets        int                    `json:"unchanged_targets"`
	IdentitiesCreated       int                    `json:"identities_created"`
	IdentitiesExisting      int                    `json:"identities_existing"`
	ServiceInstancesUpdated int                    `json:"service_instances_updated"`
	RelationsCreated        int                    `json:"relations_created"`
	RelationsExisting       int                    `json:"relations_existing"`
	RelationsSkipped        int                    `json:"relations_skipped"`
	Review                  []HostMappingReviewRow `json:"review,omitempty"`
	Conflicts               []HostMappingConflict  `json:"conflicts,omitempty"`
}

var errHostMappingDryRunRollback = errors.New("host mapping dry run rollback")

type hostMappingAttr struct {
	Attribute citypemodel.Attribute
	Binding   citypemodel.CITypeAttribute
	Spec      cibiz.AttributeSpec
}

type hostMappingModelMeta struct {
	Type   citypemodel.CIType
	ByName map[string]hostMappingAttr
	ByID   map[model.ID]hostMappingAttr
	Specs  map[model.ID]cibiz.AttributeSpec
}

type hostMappingRule struct {
	RelationTypeID model.ID
	Constraint     *string
}

// HostMappingApplyOptions carries explicit operator review decisions for rows
// the planner keeps in review. Keys are CI ids in the legacy source model.
type HostMappingApplyOptions struct {
	HostKinds     map[model.ID]string
	PlatformTypes map[model.ID]string
}

// ApplyHostMapping materializes the mappable legacy server/vserver/vmware
// instances into host/platform CIs, records legacy external identities, mirrors
// relations onto the target AIOps graph, and backfills the matching
// service_instance lifecycle/host relationships. It is additive: legacy CIs and
// edges are left untouched, and a second run is a no-op.
func ApplyHostMapping(ctx context.Context, db *gorm.DB, dryRun bool, options ...HostMappingApplyOptions) (*HostMappingApplyReport, error) {
	var opts HostMappingApplyOptions
	if len(options) > 0 {
		opts = options[0]
	}
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	plan, err := PlanHostMapping(ctx, db)
	if err != nil {
		return nil, err
	}
	items := append([]HostMappingItem{}, plan.Items...)
	review := append([]HostMappingReviewRow{}, plan.Review...)
	if len(opts.HostKinds) > 0 || len(opts.PlatformTypes) > 0 {
		remaining := make([]HostMappingReviewRow, 0, len(review))
		for _, row := range review {
			switch row.SourceModel {
			case "host":
				kind, ok := opts.HostKinds[row.CIID]
				if !ok || !validHostKind(kind) {
					remaining = append(remaining, row)
					continue
				}
				items = append(items, HostMappingItem{
					SourceModel: "host", SourceCIID: row.CIID, Name: row.Name,
					SourceSystem: "legacy", EntityType: "host", SourceID: row.Identifier,
					TargetModel: "host", HostKind: kind, EvidenceSource: "review:operator",
				})
			case "virtual_platform":
				platformType, ok := opts.PlatformTypes[row.CIID]
				if !ok || !validPlatformType(platformType) {
					remaining = append(remaining, row)
					continue
				}
				items = append(items, HostMappingItem{
					SourceModel: "virtual_platform", SourceCIID: row.CIID, Name: row.Name,
					SourceSystem: "legacy", EntityType: "virtual_platform", SourceID: row.Identifier,
					TargetModel: "platform", PlatformType: platformType, EvidenceSource: "review:operator",
				})
			default:
				remaining = append(remaining, row)
			}
		}
		review = remaining
	}
	resolvedPlan := *plan
	resolvedPlan.Items = items
	resolvedPlan.Review = review
	resolvedPlan.ReviewCount = int64(len(review))
	resolvedPlan.Mappable = int64(len(items))
	report := &HostMappingApplyReport{
		DryRun:      dryRun,
		Planned:     len(items),
		ReviewCount: len(review),
		Review:      review,
		Conflicts:   plan.Conflicts,
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := applyHostMappingTx(ctx, tx, &resolvedPlan, report); err != nil {
			return err
		}
		if dryRun {
			return errHostMappingDryRunRollback
		}
		return nil
	})
	if err != nil && !errors.Is(err, errHostMappingDryRunRollback) {
		return nil, err
	}
	return report, nil
}

func applyHostMappingTx(ctx context.Context, tx *gorm.DB, plan *HostMappingPlan, report *HostMappingApplyReport) error {
	now := time.Now().UTC()
	modelNames := []string{"server", "vserver", "vmware", "virtual_platform", "host", "platform", "app_instance", "service_instance"}
	metas, err := loadHostMappingModelMetas(tx, modelNames)
	if err != nil {
		return err
	}
	var dictionaryAttrs []citypemodel.Attribute
	if err := tx.Find(&dictionaryAttrs).Error; err != nil {
		return fmt.Errorf("cmdb host mapping apply: load attribute dictionary: %w", err)
	}
	dictionaryAttrIDs := make(map[string]model.ID, len(dictionaryAttrs))
	for _, a := range dictionaryAttrs {
		dictionaryAttrIDs[a.Name] = a.ID
	}
	for _, item := range plan.Items {
		if metas[item.SourceModel] == nil {
			return fmt.Errorf("cmdb host mapping apply: source model %q is missing", item.SourceModel)
		}
		if metas[item.TargetModel] == nil {
			return fmt.Errorf("cmdb host mapping apply: target model %q is missing", item.TargetModel)
		}
	}

	sourceIDs := make([]model.ID, 0, len(plan.Items))
	for _, item := range plan.Items {
		sourceIDs = append(sourceIDs, item.SourceCIID)
	}
	sourceCIs := map[model.ID]cimodel.CI{}
	if len(sourceIDs) > 0 {
		var rows []cimodel.CI
		if err := tx.Where("id IN ?", sourceIDs).Find(&rows).Error; err != nil {
			return fmt.Errorf("cmdb host mapping apply: load source CIs: %w", err)
		}
		for _, ci := range rows {
			sourceCIs[ci.ID] = ci
		}
	}
	var appCIs, svcCIs []cimodel.CI
	if meta := metas["app_instance"]; meta != nil {
		appCIs, err = loadCIsByType(tx, meta.Type.ID)
		if err != nil {
			return err
		}
		for _, ci := range appCIs {
			sourceIDs = append(sourceIDs, ci.ID)
		}
	}
	if meta := metas["service_instance"]; meta != nil {
		svcCIs, err = loadCIsByType(tx, meta.Type.ID)
		if err != nil {
			return err
		}
		for _, ci := range svcCIs {
			sourceIDs = append(sourceIDs, ci.ID)
		}
	}
	allValues, err := (&Repo{db: tx}).ValueRowsForCIs(ctx, uniqueIDs(sourceIDs))
	if err != nil {
		return err
	}

	mapped := map[model.ID]model.ID{}
	targetTypes := map[model.ID]model.ID{}
	for _, item := range plan.Items {
		targetMeta, ok := metas[item.TargetModel]
		if !ok {
			return fmt.Errorf("cmdb host mapping apply: unknown target model %q", item.TargetModel)
		}
		sourceMeta := metas[item.SourceModel]
		var observedAt time.Time
		if sourceCI, ok := sourceCIs[item.SourceCIID]; ok {
			switch {
			case item.SourceModel == item.TargetModel && !sourceCI.CreatedAt.IsZero():
				observedAt = sourceCI.CreatedAt
			case !sourceCI.UpdatedAt.IsZero():
				observedAt = sourceCI.UpdatedAt
			case !sourceCI.CreatedAt.IsZero():
				observedAt = sourceCI.CreatedAt
			}
		}
		values, _ := buildHostMappingValues(item, sourceMeta, dictionaryAttrIDs, allValues[item.SourceCIID], observedAt)
		incoming, _ := buildTargetValues(targetMeta, values)
		res, err := writeMappedCIIncoming(tx, targetMeta, item.SourceID, incoming, item.SourceModel)
		if err != nil {
			return fmt.Errorf("cmdb host mapping apply: write %s CI from %s/%d: %w", item.TargetModel, item.SourceModel, item.SourceCIID, err)
		}
		if res.Created {
			report.CreatedTargets++
		} else if len(res.Changes) > 0 {
			report.UpdatedTargets++
		} else {
			report.UnchangedTargets++
		}
		mapped[item.SourceCIID] = res.CIID
		targetTypes[res.CIID] = targetMeta.Type.ID
		identityCreated, err := ensureLegacyIdentityTx(tx, ctx,
			"legacy", item.SourceModel, item.SourceID, res.CIID,
			fmt.Sprintf("legacy:%s:%s", item.SourceModel, item.SourceID),
			"legacy_"+item.SourceModel, now)
		if err != nil {
			return err
		}
		if identityCreated {
			report.IdentitiesCreated++
		} else {
			report.IdentitiesExisting++
		}
	}

	// Map legacy app_instance CIs to the existing service_instance CIs by their
	// stable legacy UUID == service_instance_code, and backfill lifecycle
	// status/source. This is exact identifier matching, not name heuristics.
	svcMeta := metas["service_instance"]
	appMeta := metas["app_instance"]
	if svcMeta == nil || appMeta == nil {
		return mirrorLegacyRelationsTx(ctx, tx, mapped, targetTypes, report, now)
	}
	svcCodeAttr := svcAttrID(svcMeta, "service_instance_code")
	if svcCodeAttr == 0 {
		svcCodeAttr = svcMeta.Type.UniqueID
	}
	svcByCode := map[string]model.ID{}
	for _, ci := range svcCIs {
		if code := rowsText(allValues[ci.ID], svcCodeAttr); code != "" {
			svcByCode[code] = ci.ID
		}
	}
	appUUIDAttr := appAttrID(appMeta, "uuid")
	if appUUIDAttr == 0 {
		appUUIDAttr = appMeta.Type.UniqueID
	}
	appDataStatusAttr := appAttrID(appMeta, "data_status")
	if appDataStatusAttr == 0 {
		appDataStatusAttr = dictionaryAttrID(tx, "data_status")
	}
	appStatusAttr := appAttrID(appMeta, "status")
	if appStatusAttr == 0 {
		appStatusAttr = dictionaryAttrID(tx, "status")
	}
	for _, appCI := range appCIs {
		uuid := rowsText(allValues[appCI.ID], appUUIDAttr)
		if uuid == "" {
			continue
		}
		svcID, ok := svcByCode[uuid]
		if !ok {
			continue
		}
		mapped[appCI.ID] = svcID
		targetTypes[svcID] = svcMeta.Type.ID
		identityCreated, err := ensureLegacyIdentityTx(tx, ctx,
			"legacy", "app_instance", uuid, svcID,
			"legacy:app_instance:"+uuid, "legacy_app_instance", now)
		if err != nil {
			return err
		}
		if identityCreated {
			report.IdentitiesCreated++
		} else {
			report.IdentitiesExisting++
		}
		backfill := map[string]any{
			"source_system": "legacy",
			"lifecycle_status": mapLegacyLifecycle(
				rowsText(allValues[appCI.ID], appDataStatusAttr),
				rowsText(allValues[appCI.ID], appStatusAttr),
			),
		}
		vals, _ := buildTargetValues(svcMeta, backfill)
		if len(vals) == 0 {
			continue
		}
		res, err := writeMappedCIIncoming(tx, svcMeta, uuid, vals, "app_instance")
		if err != nil {
			return fmt.Errorf("cmdb host mapping apply: backfill service_instance %d: %w", svcID, err)
		}
		if res.Created || len(res.Changes) > 0 {
			report.ServiceInstancesUpdated++
		}
	}

	if err := mirrorLegacyRelationsTx(ctx, tx, mapped, targetTypes, report, now); err != nil {
		return err
	}
	return nil
}

func buildHostMappingValues(item HostMappingItem, sourceMeta *hostMappingModelMeta, dictionaryAttrIDs map[string]model.ID, rows []cibiz.ValueRow, observedAt time.Time) (map[string]any, string) {
	id := strings.TrimSpace(item.SourceID)
	sourceAttrID := func(name string) model.ID {
		if attrID := hostMappingSourceAttrID(sourceMeta, name); attrID != 0 {
			return attrID
		}
		return dictionaryAttrIDs[name]
	}
	text := func(names ...string) string {
		for _, name := range names {
			attrID := sourceAttrID(name)
			if attrID == 0 {
				continue
			}
			if value := rowsText(rows, attrID); value != "" {
				return value
			}
		}
		return ""
	}
	anyValue := func(names ...string) any {
		for _, name := range names {
			attrID := sourceAttrID(name)
			if attrID == 0 {
				continue
			}
			if value, ok := rowsAny(rows, attrID); ok {
				return value
			}
		}
		return nil
	}
	first := func(values ...string) string {
		for _, v := range values {
			if strings.TrimSpace(v) != "" {
				return v
			}
		}
		return ""
	}
	values := map[string]any{}
	if item.TargetModel == "host" {
		kind := item.HostKind
		values["uuid"] = id
		values["host_uuid"] = id
		if item.SourceModel != "host" {
			values["external_id"] = fmt.Sprintf("legacy:%s:%s", item.SourceModel, id)
		}
		values["host_kind"] = kind
		name := first(text("name", "server_name", "vserver_name", "host_name"), item.Name, id)
		values["name"] = name
		values["alias"] = first(text("alias"), name)
		values["hostname"] = first(text("host_name", "hostname", "name"), item.Name, id)
		values["kind_evidence_source"] = first(item.EvidenceSource, "legacy:"+item.SourceModel)
		if !observedAt.IsZero() {
			values["kind_observed_at"] = observedAt
			values["observed_at"] = observedAt
		}
		values["kind_confidence"] = float64(0.8)
		values["source_system"] = "legacy"
		values["environment"] = text("environment")
		values["criticality"] = "medium"
		values["owner_team"] = "unassigned"
		values["lifecycle_status"] = mapLegacyLifecycle(text("data_status"), text("status"))
		values["os"] = text("os_type")
		values["os_version"] = text("os_version")
		values["kernel_version"] = text("kernel_version")
		values["arch"] = text("os_architecture", "machine_architecture")
		values["cpu_count"] = anyValue("cpu_count")
		values["ip_address"] = text("ip", "private_ip")
		values["serial_number"] = text("sn", "serial_number")
		values["vendor"] = text("manufacturer", "vendor")
		values["model"] = text("model")
		values["asset_tag"] = text("asset_tag")
		values["idc"] = text("idc")
		values["rack"] = text("rack")
		values["rack_unit_start"] = anyValue("u_start")
		values["rack_unit_count"] = anyValue("u_count")
		if kind == "virtual_machine" {
			values["vm_uuid"] = id
		}
	} else {
		values["platform_code"] = id
		values["uuid"] = id
		name := first(text("name", "platform_name"), item.Name, id)
		values["name"] = name
		values["alias"] = first(text("alias"), name)
		values["platform_type"] = item.PlatformType
		vendor := text("platform_vendor", "vendor", "platform_provider")
		if vendor == "" && item.SourceModel == "vmware" {
			vendor = "vmware"
		}
		values["platform_vendor"] = vendor
		values["product"] = text("product")
		values["version"] = text("version")
		values["scope"] = text("scope")
		values["tenant"] = text("tenant")
		values["account"] = text("account")
		values["region"] = text("region")
		values["endpoint"] = text("endpoint")
		values["console_url"] = text("console_url")
		values["source_system"] = "legacy"
		if !observedAt.IsZero() {
			values["observed_at"] = observedAt
		}
		values["environment"] = text("environment")
		values["lifecycle_status"] = "in_use"
		values["criticality"] = "medium"
		values["owner_team"] = "unassigned"
	}
	// Remove nil/empty optional values so they do not create empty rows.
	for k, v := range values {
		if v == nil {
			delete(values, k)
			continue
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			delete(values, k)
		}
	}
	return values, id
}

func buildTargetValues(meta *hostMappingModelMeta, values map[string]any) (map[model.ID]any, string) {
	out := make(map[model.ID]any, len(values))
	uniqueValue := ""
	for name, raw := range values {
		if raw == nil {
			continue
		}
		if s, ok := raw.(string); ok && strings.TrimSpace(s) == "" {
			continue
		}
		attr, ok := meta.ByName[name]
		if !ok {
			continue
		}
		out[attr.Attribute.ID] = raw
		if attr.Attribute.ID == meta.Type.UniqueID {
			uniqueValue = fmt.Sprint(raw)
		}
	}
	return out, uniqueValue
}

func writeMappedCIIncoming(tx *gorm.DB, meta *hostMappingModelMeta, uniqueValue string, incoming map[model.ID]any, sourceModel string) (*cibiz.WriteResult, error) {
	if strings.TrimSpace(uniqueValue) == "" {
		return nil, fmt.Errorf("cmdb host mapping apply: source CI identifier is empty")
	}
	if _, ok := incoming[meta.Type.UniqueID]; !ok {
		if _, ok := meta.ByID[meta.Type.UniqueID]; !ok {
			return nil, fmt.Errorf("unique attribute %d is not bound", meta.Type.UniqueID)
		}
		incoming[meta.Type.UniqueID] = uniqueValue
	}
	return writeCIResult(tx, meta, uniqueValue, incoming, sourceModel)
}

func writeCIResult(tx *gorm.DB, meta *hostMappingModelMeta, uniqueValue string, incoming map[model.ID]any, sourceModel string) (*cibiz.WriteResult, error) {
	res, err := writeCITx(tx, cibiz.WriteSpec{
		TypeRef:      meta.Type.Name,
		TypeID:       meta.Type.ID,
		UniqueAttrID: meta.Type.UniqueID,
		UniqueValue:  uniqueValue,
		Policy:       cibiz.ExistReplace,
		Specs:        meta.Specs,
		Values:       incoming,
		Audit: cibiz.AuditInfo{
			Origin: "host_mapping",
			Reason: "legacy " + sourceModel + " mapping",
		},
	})
	if err != nil {
		return nil, err
	}
	return &res, nil
}

func mirrorLegacyRelationsTx(ctx context.Context, tx *gorm.DB, mapped map[model.ID]model.ID, targetTypes map[model.ID]model.ID, report *HostMappingApplyReport, now time.Time) error {
	if len(mapped) == 0 {
		return nil
	}
	var relations []cimodel.Relation
	if err := tx.Where("delete_marker = 0").Order("id").Find(&relations).Error; err != nil {
		return fmt.Errorf("cmdb host mapping apply: load relations: %w", err)
	}
	var typeRelations []citypemodel.CITypeRelation
	if err := tx.Find(&typeRelations).Error; err != nil {
		return fmt.Errorf("cmdb host mapping apply: load relation rules: %w", err)
	}
	type pair struct{ parent, child model.ID }
	rules := make(map[pair]hostMappingRule, len(typeRelations))
	for _, tr := range typeRelations {
		rules[pair{tr.ParentID, tr.ChildID}] = hostMappingRule{RelationTypeID: tr.RelationTypeID, Constraint: tr.Constraint}
	}

	ids := map[model.ID]bool{}
	for _, rel := range relations {
		ids[rel.FirstCIID] = true
		ids[rel.SecondCIID] = true
	}
	for id := range mapped {
		ids[id] = true
	}
	queryIDs := make([]model.ID, 0, len(ids))
	for id := range ids {
		queryIDs = append(queryIDs, id)
	}
	ciTypes := map[model.ID]model.ID{}
	var cis []cimodel.CI
	if err := tx.Where("id IN ?", queryIDs).Find(&cis).Error; err != nil {
		return fmt.Errorf("cmdb host mapping apply: load CI types: %w", err)
	}
	for _, ci := range cis {
		ciTypes[ci.ID] = ci.TypeID
	}
	for id, typeID := range targetTypes {
		ciTypes[id] = typeID
	}

	for _, rel := range relations {
		first, firstMapped := mapped[rel.FirstCIID]
		if !firstMapped {
			first = rel.FirstCIID
		}
		second, secondMapped := mapped[rel.SecondCIID]
		if !secondMapped {
			second = rel.SecondCIID
		}
		if !firstMapped && !secondMapped {
			continue
		}
		if first == second {
			report.RelationsSkipped++
			continue
		}
		firstType := ciTypes[first]
		secondType := ciTypes[second]
		rule, ok := rules[pair{firstType, secondType}]
		if firstType == 0 || secondType == 0 || !ok {
			report.RelationsSkipped++
			continue
		}
		existing, err := findRelation(tx, cibiz.RelationRef{FirstCIID: first, SecondCIID: second})
		if err != nil {
			return fmt.Errorf("cmdb host mapping apply: check relation %d->%d: %w", first, second, err)
		}
		if existing != nil {
			report.RelationsExisting++
			continue
		}
		constraint := model.Constraint("")
		if rule.Constraint != nil {
			constraint = model.Constraint(strings.TrimSpace(*rule.Constraint))
		}
		_, err = addRelationTx(tx, cibiz.RelationAddSpec{
			FirstCIID:         first,
			SecondCIID:        second,
			RelationTypeID:    rule.RelationTypeID,
			FirstTypeID:       firstType,
			SecondTypeID:      secondType,
			Constraint:        constraint,
			EnforceConstraint: constraint.Valid(),
			EvidenceSource:    string(model.RelationEvidenceLegacy),
			ObservedAt:        &now,
		})
		if err != nil {
			return fmt.Errorf("cmdb host mapping apply: mirror relation %d->%d: %w", first, second, err)
		}
		report.RelationsCreated++
	}
	_ = ctx
	return nil
}

func ensureLegacyIdentityTx(tx *gorm.DB, ctx context.Context, sourceSystem, entityType, sourceID string, ciID model.ID, canonicalKey, identityKind string, now time.Time) (bool, error) {
	existing, err := findProjectionIdentityTx(tx, sourceSystem, entityType, sourceID)
	if err != nil {
		return false, err
	}
	if existing != nil {
		if existing.CIID != ciID {
			return false, fmt.Errorf("cmdb host mapping apply: identity %s/%s/%s already maps to CI %d, not %d",
				sourceSystem, entityType, sourceID, existing.CIID, ciID)
		}
		updates := map[string]any{
			"canonical_key":  canonicalKey,
			"identity_state": projectionmodel.IdentityStateActive,
			"observed_at":    now,
			"last_seen_at":   now,
			"stale_at":       nil,
		}
		if identityKind != "" {
			updates["identity_kind"] = identityKind
		}
		if err := tx.Model(&projectionmodel.ExternalIdentity{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
			return false, fmt.Errorf("cmdb host mapping apply: update identity %d: %w", existing.ID, err)
		}
		return false, nil
	}
	next := projectionmodel.ExternalIdentity{
		TenantID:         tenantctx.ID(ctx),
		SourceSystem:     sourceSystem,
		SourceEntityType: entityType,
		SourceID:         sourceID,
		CIID:             ciID,
		CanonicalKey:     canonicalKey,
		IdentityKind:     identityKind,
		IdentityState:    projectionmodel.IdentityStateActive,
		ObservedAt:       &now,
		LastSeenAt:       &now,
	}
	if err := tx.Create(&next).Error; err != nil {
		return false, fmt.Errorf("cmdb host mapping apply: create identity %s/%s/%s: %w", sourceSystem, entityType, sourceID, err)
	}
	return true, nil
}

func loadHostMappingModelMetas(db *gorm.DB, names []string) (map[string]*hostMappingModelMeta, error) {
	var types []citypemodel.CIType
	if err := db.Where("name IN ?", names).Find(&types).Error; err != nil {
		return nil, fmt.Errorf("cmdb host mapping apply: load models: %w", err)
	}
	byName := make(map[string]*hostMappingModelMeta, len(types))
	typeIDs := make([]model.ID, 0, len(types))
	for _, ct := range types {
		ct := ct
		byName[ct.Name] = &hostMappingModelMeta{
			Type:   ct,
			ByName: map[string]hostMappingAttr{},
			ByID:   map[model.ID]hostMappingAttr{},
			Specs:  map[model.ID]cibiz.AttributeSpec{},
		}
		typeIDs = append(typeIDs, ct.ID)
	}
	if len(typeIDs) == 0 {
		return byName, nil
	}
	var bindings []citypemodel.CITypeAttribute
	if err := db.Where("type_id IN ?", typeIDs).Find(&bindings).Error; err != nil {
		return nil, fmt.Errorf("cmdb host mapping apply: load bindings: %w", err)
	}
	attrIDs := make([]model.ID, 0, len(bindings))
	for _, b := range bindings {
		attrIDs = append(attrIDs, b.AttrID)
	}
	var attrs []citypemodel.Attribute
	if err := db.Where("id IN ?", attrIDs).Find(&attrs).Error; err != nil {
		return nil, fmt.Errorf("cmdb host mapping apply: load attributes: %w", err)
	}
	attrsByID := make(map[model.ID]citypemodel.Attribute, len(attrs))
	for _, a := range attrs {
		attrsByID[a.ID] = a
	}
	typeByID := make(map[model.ID]*citypemodel.CIType, len(types))
	for i := range types {
		typeByID[types[i].ID] = &types[i]
	}
	for _, b := range bindings {
		a, ok := attrsByID[b.AttrID]
		if !ok {
			continue
		}
		meta := byName[typeByID[b.TypeID].Name]
		spec := cibiz.AttributeSpec{
			ID:         a.ID,
			Name:       a.Name,
			Alias:      a.Alias,
			ValueType:  valuemodel.ValueType(a.ValueType),
			IsList:     a.IsList,
			IsIndex:    a.IsIndex,
			IsUnique:   a.IsUnique,
			IsRequired: b.IsRequired,
			IsDynamic:  a.IsDynamic,
			Ownership:  b.Ownership,
			IsPassword: a.IsPassword,
			IsLink:     a.IsLink,
			IsFile:     a.IsFile,
			IsChoice:   a.IsChoice,
		}
		entry := hostMappingAttr{Attribute: a, Binding: b, Spec: spec}
		meta.ByName[a.Name] = entry
		meta.ByID[a.ID] = entry
		meta.Specs[a.ID] = spec
	}
	return byName, nil
}

func loadCIsByType(db *gorm.DB, typeID model.ID) ([]cimodel.CI, error) {
	var cis []cimodel.CI
	if err := db.Where("type_id = ?", typeID).Order("id").Find(&cis).Error; err != nil {
		return nil, fmt.Errorf("cmdb host mapping apply: load CIs of model %d: %w", typeID, err)
	}
	return cis, nil
}

func uniqueIDs(ids []model.ID) []model.ID {
	seen := map[model.ID]bool{}
	out := make([]model.ID, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func hostMappingSourceAttrID(meta *hostMappingModelMeta, name string) model.ID {
	attr, ok := meta.ByName[name]
	if !ok {
		return 0
	}
	return attr.Attribute.ID
}

func svcAttrID(meta *hostMappingModelMeta, name string) model.ID {
	attr, ok := meta.ByName[name]
	if !ok {
		return 0
	}
	return attr.Attribute.ID
}

func appAttrID(meta *hostMappingModelMeta, name string) model.ID {
	attr, ok := meta.ByName[name]
	if !ok {
		return 0
	}
	return attr.Attribute.ID
}

func rowsText(rows []cibiz.ValueRow, attrID model.ID) string {
	if attrID == 0 {
		return ""
	}
	for _, row := range rows {
		if row.AttrID == attrID {
			switch row.Table {
			case valuemodel.TableIndexIntegers:
				return fmt.Sprint(row.Int)
			case valuemodel.TableIndexFloats:
				return fmt.Sprint(row.Float)
			case valuemodel.TableIndexDateTime:
				return row.Time.Format("2006-01-02 15:04:05")
			default:
				return row.Text
			}
		}
	}
	return ""
}

func rowsAny(rows []cibiz.ValueRow, attrID model.ID) (any, bool) {
	if attrID == 0 {
		return nil, false
	}
	for _, row := range rows {
		if row.AttrID != attrID {
			continue
		}
		switch row.Table {
		case valuemodel.TableIndexIntegers:
			return int64(row.Int), true
		case valuemodel.TableIndexFloats:
			return row.Float, true
		case valuemodel.TableIndexDateTime:
			return row.Time, true
		default:
			if strings.TrimSpace(row.Text) == "" {
				continue
			}
			return row.Text, true
		}
	}
	return nil, false
}

func validHostKind(kind string) bool {
	switch kind {
	case "physical_server", "virtual_machine", "cloud_instance":
		return true
	default:
		return false
	}
}

func validPlatformType(platformType string) bool {
	switch platformType {
	case "bare_metal", "virtualization", "hci", "private_cloud", "public_cloud", "other":
		return true
	default:
		return false
	}
}

func mapLegacyLifecycle(values ...string) string {
	for _, raw := range values {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "active", "in_use", "running", "online":
			return "in_use"
		case "maintenance":
			return "maintenance"
		case "planned":
			return "planned"
		case "deprecated", "inactive", "offline", "offine", "retired":
			return "retired"
		case "archived":
			return "archived"
		}
	}
	return "in_use"
}

func dictionaryAttrID(tx *gorm.DB, name string) model.ID {
	var a citypemodel.Attribute
	if err := tx.Where("name = ?", name).First(&a).Error; err != nil {
		return 0
	}
	return a.ID
}
