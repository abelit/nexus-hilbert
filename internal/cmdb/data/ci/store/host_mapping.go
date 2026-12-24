package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	projectionmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/projection"
)

// HostMappingPlan is the READ-ONLY inventory for converging legacy server,
// vserver, host and platform models onto the host/platform contract. It
// writes nothing; conflicts and missing identifiers stay in review.
type HostMappingPlan struct {
	Rows           []HostMappingPlanRow   `json:"rows"`
	Items          []HostMappingItem      `json:"items,omitempty"`
	Review         []HostMappingReviewRow `json:"review,omitempty"`
	Conflicts      []HostMappingConflict  `json:"conflicts,omitempty"`
	MissingSources []string               `json:"missing_sources,omitempty"`
	MissingTargets []string               `json:"missing_targets,omitempty"`
	TotalInstances int64                  `json:"total_instances"`
	Mappable       int64                  `json:"mappable"`
	ReviewCount    int64                  `json:"review_count"`
}

type HostMappingPlanRow struct {
	SourceModel string `json:"source_model"`
	TargetModel string `json:"target_model"`
	Instances   int64  `json:"instances"`
	Mappable    int64  `json:"mappable"`
	Review      int64  `json:"review"`
	Reason      string `json:"reason,omitempty"`
}

type HostMappingItem struct {
	SourceModel    string   `json:"source_model"`
	SourceCIID     model.ID `json:"source_ci_id"`
	Name           string   `json:"name,omitempty"`
	SourceSystem   string   `json:"source_system"`
	EntityType     string   `json:"entity_type"`
	SourceID       string   `json:"source_id"`
	TargetModel    string   `json:"target_model"`
	HostKind       string   `json:"host_kind,omitempty"`
	PlatformType   string   `json:"platform_type,omitempty"`
	EvidenceSource string   `json:"evidence_source,omitempty"`
}

type HostMappingReviewRow struct {
	SourceModel string   `json:"source_model"`
	CIID        model.ID `json:"ci_id"`
	Name        string   `json:"name,omitempty"`
	Identifier  string   `json:"identifier,omitempty"`
	Reason      string   `json:"reason"`
}

type HostMappingConflict struct {
	Identifier   string     `json:"identifier"`
	SourceModels []string   `json:"source_models"`
	CIIDs        []model.ID `json:"ci_ids"`
}

type hostMappingSource struct {
	Source        string
	Target        string
	Reason        string
	HostKind      string
	PlatformType  string
	RequireReview bool
	Evidence      string
}

// The source model semantics are intentionally explicit: server and vserver
// have a fixed legacy meaning (physical/virtual), while virtual_platform needs
// its platform_type reviewed rather than guessed.
var hostMappingSources = []hostMappingSource{
	{Source: "server", Target: "host", HostKind: "physical_server", Reason: "legacy server model maps to host(physical_server)", Evidence: "legacy:server"},
	{Source: "vserver", Target: "host", HostKind: "virtual_machine", Reason: "legacy vserver model maps to host(virtual_machine)", Evidence: "legacy:vserver"},
	{Source: "host", Target: "host", Reason: "existing host model: classify only; do not duplicate", Evidence: "existing:host"},
	{Source: "vmware", Target: "platform", PlatformType: "virtualization", Reason: "legacy vmware model maps to platform(virtualization)", Evidence: "legacy:vmware"},
	{Source: "virtual_platform", Target: "platform", Reason: "platform_type requires review before mapping", RequireReview: true, Evidence: "legacy:virtual_platform"},
}

// PlanHostMapping reads legacy CI models and reports which instances carry a
// usable identity, which need review, and which identifiers conflict across
// source models. It never writes or creates anything.
func PlanHostMapping(ctx context.Context, db *gorm.DB) (*HostMappingPlan, error) {
	if db == nil {
		return nil, errNilDB
	}
	repo := NewRepo(db)
	plan := &HostMappingPlan{Rows: []HostMappingPlanRow{}}

	targetNames := []string{"host", "platform"}
	var targetTypes []citypemodel.CIType
	if err := db.WithContext(ctx).Where("name IN ?", targetNames).Find(&targetTypes).Error; err != nil {
		return nil, fmt.Errorf("cmdb ci: plan host mapping: load targets: %w", err)
	}
	present := make(map[string]bool, len(targetTypes))
	for _, ct := range targetTypes {
		present[ct.Name] = true
	}
	for _, name := range targetNames {
		if !present[name] {
			plan.MissingTargets = append(plan.MissingTargets, name)
		}
	}

	type candidate struct {
		sourceModel string
		ciID        model.ID
		name        string
		identifier  string
	}
	identifierOwners := map[string][]candidate{}
	rowBySource := map[string]int{}
	reviewedCI := map[model.ID]bool{}
	var items []HostMappingItem

	// Host CIs already attached to a legacy external identity are materialized
	// targets of an earlier apply, not legacy source rows to map again.
	var mappedHostIDs []model.ID
	if err := db.WithContext(ctx).Model(&projectionmodel.ExternalIdentity{}).
		Joins("JOIN c_cis ON c_cis.id = c_ci_external_identities.ci_id").
		Joins("JOIN c_ci_types ON c_ci_types.id = c_cis.type_id").
		Where("c_ci_external_identities.source_system = ? AND c_ci_types.name = ?",
			"legacy", string(cibiz.ModelHost)).
		Pluck("c_ci_external_identities.ci_id", &mappedHostIDs).Error; err != nil {
		return nil, fmt.Errorf("cmdb ci: plan host mapping: load mapped host targets: %w", err)
	}
	skipHostTargets := make(map[model.ID]bool, len(mappedHostIDs))
	for _, id := range mappedHostIDs {
		skipHostTargets[id] = true
	}

	for _, source := range hostMappingSources {
		if source.Source == "virtual_platform" {
			source = classifyVirtualPlatformSource(db, source)
		}
		var ct citypemodel.CIType
		err := db.WithContext(ctx).Where("name = ?", source.Source).First(&ct).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			plan.MissingSources = append(plan.MissingSources, source.Source)
			continue
		case err != nil:
			return nil, fmt.Errorf("cmdb ci: plan host mapping: load %s: %w", source.Source, err)
		}
		var cis []cimodel.CI
		if err := db.WithContext(ctx).Where("type_id = ?", ct.ID).Order("id").Find(&cis).Error; err != nil {
			return nil, fmt.Errorf("cmdb ci: plan host mapping: list %s: %w", source.Source, err)
		}
		if source.Source == string(cibiz.ModelHost) && len(skipHostTargets) > 0 {
			kept := cis[:0]
			for _, ci := range cis {
				if !skipHostTargets[ci.ID] {
					kept = append(kept, ci)
				}
			}
			cis = kept
		}
		row := HostMappingPlanRow{
			SourceModel: source.Source, TargetModel: source.Target,
			Instances: int64(len(cis)), Reason: source.Reason,
		}
		plan.TotalInstances += int64(len(cis))
		if len(cis) == 0 {
			rowBySource[source.Source] = len(plan.Rows)
			plan.Rows = append(plan.Rows, row)
			continue
		}
		ids := make([]model.ID, 0, len(cis))
		for _, ci := range cis {
			ids = append(ids, ci.ID)
		}
		values, err := repo.ValueRowsForCIs(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("cmdb ci: plan host mapping: values of %s: %w", source.Source, err)
		}
		kindAttrID := hostMappingAttrID(db, ct.ID, "host_kind")
		platformTypeAttrID := hostMappingAttrID(db, ct.ID, "platform_type")
		identifiers := make(map[model.ID]string, len(cis))
		names := make(map[model.ID]string, len(cis))
		identifierCounts := make(map[string]int, len(cis))
		for _, ci := range cis {
			names[ci.ID] = serviceLayerLabel(values[ci.ID], ct.ShowID, &ct.UniqueID)
			identifier := serviceLayerLabel(values[ci.ID], &ct.UniqueID, nil)
			identifiers[ci.ID] = identifier
			if identifier != "" {
				identifierCounts[identifier]++
			}
		}
		for _, ci := range cis {
			identifier := identifiers[ci.ID]
			name := names[ci.ID]
			if name == "" {
				name = identifier
			}
			reason := ""
			switch {
			case identifier == "":
				reason = "missing the model's unique identifier"
			case identifierCounts[identifier] > 1:
				reason = "duplicate unique identifier " + identifier
			case source.RequireReview:
				reason = source.Reason
			case source.Target == "host" && source.Source == "host":
				kind := hostMappingValue(values[ci.ID], kindAttrID)
				if kind == "" {
					reason = "existing host is missing host_kind"
				} else if kind != "physical_server" && kind != "virtual_machine" && kind != "cloud_instance" {
					reason = "existing host has invalid host_kind " + kind
				}
			}
			if identifier != "" {
				// Every non-empty identifier participates in conflict detection,
				// including rows already in review for an in-model duplicate or a
				// missing classification.
				identifierOwners[identifier] = append(identifierOwners[identifier], candidate{
					sourceModel: source.Source, ciID: ci.ID, name: name, identifier: identifier,
				})
			}
			if reason != "" {
				row.Review++
				plan.ReviewCount++
				reviewedCI[ci.ID] = true
				plan.Review = append(plan.Review, HostMappingReviewRow{
					SourceModel: source.Source, CIID: ci.ID, Name: name, Identifier: identifier, Reason: reason,
				})
				continue
			}
			item := HostMappingItem{
				SourceModel: source.Source, SourceCIID: ci.ID, Name: name,
				SourceSystem: "legacy", EntityType: source.Source, SourceID: identifier,
				TargetModel: source.Target, HostKind: source.HostKind, PlatformType: source.PlatformType,
				EvidenceSource: source.Evidence,
			}
			if source.Source == "host" {
				item.HostKind = hostMappingValue(values[ci.ID], kindAttrID)
			}
			if source.Target == "platform" && source.PlatformType == "" {
				item.PlatformType = hostMappingValue(values[ci.ID], platformTypeAttrID)
			}
			row.Mappable++
			plan.Mappable++
			items = append(items, item)
		}
		rowBySource[source.Source] = len(plan.Rows)
		plan.Rows = append(plan.Rows, row)
	}

	// Cross-model identifier collisions are reported as conflicts and removed
	// from the mappable list; they need a human decision, not a merge.
	conflictIDs := map[model.ID]bool{}
	var identifiers []string
	for id := range identifierOwners {
		identifiers = append(identifiers, id)
	}
	sort.Strings(identifiers)
	for _, identifier := range identifiers {
		owners := identifierOwners[identifier]
		distinctModels := map[string]bool{}
		for _, owner := range owners {
			distinctModels[owner.sourceModel] = true
		}
		if len(owners) < 2 || len(distinctModels) < 2 {
			continue
		}
		conflict := HostMappingConflict{Identifier: identifier}
		seenModel := map[string]bool{}
		for _, owner := range owners {
			if !seenModel[owner.sourceModel] {
				seenModel[owner.sourceModel] = true
				conflict.SourceModels = append(conflict.SourceModels, owner.sourceModel)
			}
			conflict.CIIDs = append(conflict.CIIDs, owner.ciID)
			conflictIDs[owner.ciID] = true
			if reviewedCI[owner.ciID] {
				continue
			}
			reviewedCI[owner.ciID] = true
			plan.Review = append(plan.Review, HostMappingReviewRow{
				SourceModel: owner.sourceModel, CIID: owner.ciID, Name: owner.name, Identifier: identifier,
				Reason: "identifier conflict across source models",
			})
			plan.ReviewCount++
			if idx, ok := rowBySource[owner.sourceModel]; ok {
				plan.Rows[idx].Review++
			}
		}
		sort.Strings(conflict.SourceModels)
		plan.Conflicts = append(plan.Conflicts, conflict)
	}
	keep := items[:0]
	for _, item := range items {
		if !conflictIDs[item.SourceCIID] {
			keep = append(keep, item)
		}
	}
	plan.Items = keep
	plan.Mappable = int64(len(keep))
	for i := range plan.Rows {
		plan.Rows[i].Mappable = 0
		for _, item := range keep {
			if item.SourceModel == plan.Rows[i].SourceModel {
				plan.Rows[i].Mappable++
			}
		}
	}
	sort.SliceStable(plan.Review, func(i, j int) bool {
		if plan.Review[i].SourceModel != plan.Review[j].SourceModel {
			return plan.Review[i].SourceModel < plan.Review[j].SourceModel
		}
		return plan.Review[i].CIID < plan.Review[j].CIID
	})
	return plan, nil
}

func hostMappingAttrID(db *gorm.DB, typeID model.ID, attrName string) model.ID {
	var row struct{ AttrID model.ID }
	_ = db.Table("c_ci_type_attributes AS b").
		Select("b.attr_id AS attr_id").
		Joins("JOIN c_attributes AS a ON a.id = b.attr_id").
		Where("b.type_id = ? AND a.name = ? AND b.deleted_at IS NULL AND a.deleted_at IS NULL", typeID, attrName).
		Limit(1).Scan(&row).Error
	return row.AttrID
}

func hostMappingValue(rows []cibiz.ValueRow, attrID model.ID) string {
	if attrID == 0 {
		return ""
	}
	for _, row := range rows {
		if row.AttrID == attrID {
			return valueLabel(row)
		}
	}
	return ""
}

// classifyVirtualPlatformSource turns the reviewed virtual_platform shape into
// an explicit platform classification when the legacy provider/name gives a
// clear answer. Unknown providers stay in review.
func classifyVirtualPlatformSource(db *gorm.DB, source hostMappingSource) hostMappingSource {
	ct := citypemodel.CIType{}
	if err := db.Where("name = ?", source.Source).First(&ct).Error; err != nil {
		return source
	}
	providerAttr := hostMappingAttrID(db, ct.ID, "platform_provider")
	nameAttr := hostMappingAttrID(db, ct.ID, "name")
	aliasAttr := hostMappingAttrID(db, ct.ID, "alias")
	attrIDs := make([]model.ID, 0, 3)
	for _, id := range []model.ID{providerAttr, nameAttr, aliasAttr} {
		if id > 0 {
			attrIDs = append(attrIDs, id)
		}
	}
	if len(attrIDs) == 0 {
		return source
	}
	var cis []cimodel.CI
	if err := db.Where("type_id = ?", ct.ID).Order("id").Find(&cis).Error; err != nil || len(cis) == 0 {
		return source
	}
	ciIDs := make([]model.ID, 0, len(cis))
	for _, ci := range cis {
		ciIDs = append(ciIDs, ci.ID)
	}
	type textRow struct {
		CIID   model.ID
		AttrID model.ID
		Value  string
	}
	var rows []textRow
	if err := db.Table("c_value_index_texts").
		Select("ci_id, attr_id, value").
		Where("ci_id IN ? AND attr_id IN ? AND delete_marker = 0", ciIDs, attrIDs).
		Find(&rows).Error; err != nil {
		return source
	}
	byCI := make(map[model.ID]map[model.ID]string, len(cis))
	for _, row := range rows {
		if byCI[row.CIID] == nil {
			byCI[row.CIID] = map[model.ID]string{}
		}
		byCI[row.CIID][row.AttrID] = row.Value
	}
	platformType := ""
	evidence := ""
	for _, ci := range cis {
		values := byCI[ci.ID]
		pt, ev, ok := classifyVirtualPlatform(
			values[providerAttr], values[nameAttr], values[aliasAttr],
		)
		if !ok {
			continue
		}
		if platformType != "" && platformType != pt {
			return source
		}
		platformType, evidence = pt, ev
	}
	if platformType == "" {
		return source
	}
	source.RequireReview = false
	source.PlatformType = platformType
	source.Evidence = evidence
	source.Reason = "virtual_platform classified from legacy provider/name"
	return source
}

func classifyVirtualPlatform(provider, name, alias string) (string, string, bool) {
	all := strings.ToLower(strings.TrimSpace(provider + " " + name + " " + alias))
	containsAny := func(parts ...string) bool {
		for _, part := range parts {
			if strings.Contains(all, strings.ToLower(part)) {
				return true
			}
		}
		return false
	}
	switch {
	case containsAny("深信服", "sangfor", "超融合", "hci", "nutanix", "smartx"):
		return "hci", "legacy:virtual_platform:provider=" + strings.TrimSpace(provider), true
	case containsAny("私有云", "private cloud", "私有云平台", "openstack", "zstack", "cloudstack", "huawei cloud stack"):
		return "private_cloud", "legacy:virtual_platform:provider=" + strings.TrimSpace(provider), true
	case containsAny("vmware", "vsphere", "esxi", "kvm", "hyper-v", "hyperv", "xen", "proxmox", "虚拟化"):
		return "virtualization", "legacy:virtual_platform:provider=" + strings.TrimSpace(provider), true
	}
	return "", "", false
}
