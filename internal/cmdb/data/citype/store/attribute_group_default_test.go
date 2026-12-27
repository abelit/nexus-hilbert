package store

import (
	"testing"

	"gorm.io/gorm"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func groupNamesInOrder(t *testing.T, db *gorm.DB, typeID model.ID) []string {
	t.Helper()
	var groups []citypemodel.CITypeAttributeGroup
	if err := db.Where("type_id = ?", typeID).Find(&groups).Error; err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(groups); i++ {
		for j := i; j > 0 && (groups[j-1].Order > groups[j].Order ||
			(groups[j-1].Order == groups[j].Order && groups[j-1].ID > groups[j].ID)); j-- {
			groups[j-1], groups[j] = groups[j], groups[j-1]
		}
	}
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		out = append(out, g.Name)
	}
	return out
}

func attributeNamesInGroup(t *testing.T, db *gorm.DB, groupID model.ID) []string {
	t.Helper()
	var items []citypemodel.CITypeAttributeGroupItem
	if err := db.Where("group_id = ?", groupID).Find(&items).Error; err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j-1].Order > items[j].Order; j-- {
			items[j-1], items[j] = items[j], items[j-1]
		}
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		var attr citypemodel.Attribute
		if err := db.First(&attr, it.AttrID).Error; err != nil {
			t.Fatal(err)
		}
		out = append(out, attr.Name)
	}
	return out
}

func TestBackfillAttributeGroupsUsesBasicAndMetaSections(t *testing.T) {
	_, db := newAttrRepo(t)
	unique := seedAttr(t, db, "uuid")
	code := seedAttr(t, db, "code")
	name := seedAttr(t, db, "name")
	alias := seedAttr(t, db, "alias")
	description := seedAttr(t, db, "description")
	cpu := seedAttr(t, db, "cpu_count")
	env := seedAttr(t, db, "environment")
	status := seedAttr(t, db, "data_status")
	team := seedAttr(t, db, "owner_team")
	owner := seedAttr(t, db, "data_owner")
	maintype := seedAttr(t, db, "maintype")
	subtype := seedAttr(t, db, "subtype")
	scope := seedAttr(t, db, "ai_scope")

	ct := seedType(t, db, "host", "主机", unique.ID, nil)
	for _, attr := range []citypemodel.Attribute{unique, code, name, alias, description, cpu, env, status, team, owner, maintype, subtype, scope} {
		bindAttr(t, db, ct.ID, attr.ID)
	}

	if err := backfillAttributeGroups(db); err != nil {
		t.Fatalf("backfillAttributeGroups() error = %v", err)
	}
	if got := groupNamesInOrder(t, db, ct.ID); len(got) != 2 || got[0] != citypebiz.AttributeGroupBasic || got[1] != citypebiz.AttributeGroupMeta {
		t.Fatalf("groups = %v, want [%s %s]", got, citypebiz.AttributeGroupBasic, citypebiz.AttributeGroupMeta)
	}
	basic := groupOf(t, db, ct.ID, citypebiz.AttributeGroupBasic)
	meta := groupOf(t, db, ct.ID, citypebiz.AttributeGroupMeta)
	if got := attributeNamesInGroup(t, db, basic.ID); len(got) != 7 || got[0] != "uuid" || got[1] != "code" || got[2] != "name" || got[3] != "alias" || got[4] != "description" || got[5] != "cpu_count" || got[6] != "owner_team" {
		t.Fatalf("basic membership = %v", got)
	}
	if got := attributeNamesInGroup(t, db, meta.ID); len(got) != 6 || got[0] != "environment" || got[1] != "data_status" || got[2] != "data_owner" || got[3] != "maintype" || got[4] != "subtype" || got[5] != "ai_scope" {
		t.Fatalf("meta membership = %v", got)
	}

	// A second run is a no-op: no extra groups or duplicated items.
	if err := backfillAttributeGroups(db); err != nil {
		t.Fatalf("second backfillAttributeGroups() error = %v", err)
	}
	if got := groupNamesInOrder(t, db, ct.ID); len(got) != 2 {
		t.Fatalf("groups after second run = %v, want unchanged", got)
	}
	if got := attributeNamesInGroup(t, db, basic.ID); len(got) != 7 {
		t.Fatalf("basic membership after second run = %v, want unchanged", got)
	}
}

func TestBackfillAttributeGroupsPreservesExistingSections(t *testing.T) {
	_, db := newAttrRepo(t)
	unique := seedAttr(t, db, "hostname")
	existing := seedAttr(t, db, "rack_u")
	code := seedAttr(t, db, "code")
	env := seedAttr(t, db, "environment")

	ct := seedType(t, db, "legacy", "旧模型", unique.ID, nil)
	for _, attr := range []citypemodel.Attribute{unique, existing, code, env} {
		bindAttr(t, db, ct.ID, attr.ID)
	}
	group := citypemodel.CITypeAttributeGroup{Name: "默认", TypeID: ct.ID, Order: 1}
	if err := db.Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&citypemodel.CITypeAttributeGroupItem{GroupID: group.ID, AttrID: existing.ID, Order: 4}).Error; err != nil {
		t.Fatal(err)
	}

	if err := backfillAttributeGroups(db); err != nil {
		t.Fatalf("backfillAttributeGroups() error = %v", err)
	}
	if got := groupNamesInOrder(t, db, ct.ID); len(got) != 2 || got[0] != "默认" || got[1] != citypebiz.AttributeGroupMeta {
		t.Fatalf("groups = %v, want the existing section first and a new meta section", got)
	}
	if got := groupOf(t, db, ct.ID, "默认"); got.Order != 1 {
		t.Fatalf("existing section order = %d, want 1 preserved", got.Order)
	}
	if got := groupOf(t, db, ct.ID, citypebiz.AttributeGroupMeta); got.Order <= 1 {
		t.Fatalf("new meta section order = %d, want after the existing section", got.Order)
	}
	if got := attributeNamesInGroup(t, db, group.ID); len(got) != 3 || got[0] != "rack_u" || got[1] != "hostname" || got[2] != "code" {
		t.Fatalf("existing section membership = %v, want existing item kept first and ungrouped basic attrs appended", got)
	}
	meta := groupOf(t, db, ct.ID, citypebiz.AttributeGroupMeta)
	if got := attributeNamesInGroup(t, db, meta.ID); len(got) != 1 || got[0] != "environment" {
		t.Fatalf("meta membership = %v, want [environment]", got)
	}
}

func TestCreateTypeAndAddBindingsKeepAttributesGrouped(t *testing.T) {
	repo, db := newAttrRepo(t)
	unique := seedAttr(t, db, "hostname")
	code := seedAttr(t, db, "code")
	env := seedAttr(t, db, "environment")

	ct := mustType(t, repo, "host", unique.ID)
	if got := groupNamesInOrder(t, db, ct.ID); len(got) != 1 || got[0] != citypebiz.AttributeGroupBasic {
		t.Fatalf("groups after CreateType = %v, want [%s]", got, citypebiz.AttributeGroupBasic)
	}
	basic := groupOf(t, db, ct.ID, citypebiz.AttributeGroupBasic)
	if got := attributeNamesInGroup(t, db, basic.ID); len(got) != 1 || got[0] != "hostname" {
		t.Fatalf("basic membership after CreateType = %v, want [hostname]", got)
	}

	if _, err := repo.AddBindings(t.Context(), citypebiz.BindingsAddSpec{
		TypeID: ct.ID, AttrIDs: []model.ID{code.ID, env.ID}, DefaultShow: true, Actor: 7,
	}); err != nil {
		t.Fatalf("AddBindings() error = %v", err)
	}
	if got := attributeNamesInGroup(t, db, basic.ID); len(got) != 2 || got[0] != "hostname" || got[1] != "code" {
		t.Fatalf("basic membership after AddBindings = %v, want [hostname code]", got)
	}
	meta := groupOf(t, db, ct.ID, citypebiz.AttributeGroupMeta)
	if got := attributeNamesInGroup(t, db, meta.ID); len(got) != 1 || got[0] != "environment" {
		t.Fatalf("meta membership after AddBindings = %v, want [environment]", got)
	}

	// Binding the same attributes again is idempotent and must not duplicate items.
	if _, err := repo.AddBindings(t.Context(), citypebiz.BindingsAddSpec{
		TypeID: ct.ID, AttrIDs: []model.ID{code.ID, env.ID}, DefaultShow: true, Actor: 7,
	}); err != nil {
		t.Fatalf("second AddBindings() error = %v", err)
	}
	if got := attributeNamesInGroup(t, db, basic.ID); len(got) != 2 {
		t.Fatalf("basic membership after second AddBindings = %v, want unchanged", got)
	}
	if got := attributeNamesInGroup(t, db, meta.ID); len(got) != 1 {
		t.Fatalf("meta membership after second AddBindings = %v, want unchanged", got)
	}
}

func TestBackfillAttributeGroupsMovesNonMetaFieldsOutOfMeta(t *testing.T) {
	_, db := newAttrRepo(t)
	unique := seedAttr(t, db, "hostname")
	env := seedAttr(t, db, "environment")
	ownerTeam := seedAttr(t, db, "owner_team")
	status := seedAttr(t, db, "data_status")
	plain := seedAttr(t, db, "plain_field")

	ct := seedType(t, db, "legacy_meta", "旧元信息", unique.ID, nil)
	for _, attr := range []citypemodel.Attribute{unique, plain, env, ownerTeam, status} {
		bindAttr(t, db, ct.ID, attr.ID)
	}
	basic := citypemodel.CITypeAttributeGroup{Name: "基本信息", TypeID: ct.ID, Order: 1}
	if err := db.Create(&basic).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&citypemodel.CITypeAttributeGroupItem{GroupID: basic.ID, AttrID: unique.ID, Order: 0}).Error; err != nil {
		t.Fatal(err)
	}
	meta := citypemodel.CITypeAttributeGroup{Name: "元信息", TypeID: ct.ID, Order: 2}
	if err := db.Create(&meta).Error; err != nil {
		t.Fatal(err)
	}
	for index, attr := range []citypemodel.Attribute{env, status, ownerTeam, plain} {
		if err := db.Create(&citypemodel.CITypeAttributeGroupItem{GroupID: meta.ID, AttrID: attr.ID, Order: model.SmallInt(index)}).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := backfillAttributeGroups(db); err != nil {
		t.Fatalf("backfillAttributeGroups() error = %v", err)
	}
	if got := attributeNamesInGroup(t, db, basic.ID); len(got) != 3 || got[0] != "hostname" || got[1] != "owner_team" || got[2] != "plain_field" {
		t.Fatalf("basic membership = %v, want existing item followed by moved fields", got)
	}
	if got := attributeNamesInGroup(t, db, meta.ID); len(got) != 2 || got[0] != "environment" || got[1] != "data_status" {
		t.Fatalf("meta membership = %v, want only allowed fields", got)
	}
}

func TestBackfillAttributeGroupsDeletesEmptiedMetaSection(t *testing.T) {
	_, db := newAttrRepo(t)
	unique := seedAttr(t, db, "hostname")
	plain := seedAttr(t, db, "plain_field")

	ct := seedType(t, db, "legacy_meta_empty", "旧元信息空", unique.ID, nil)
	for _, attr := range []citypemodel.Attribute{unique, plain} {
		bindAttr(t, db, ct.ID, attr.ID)
	}
	meta := citypemodel.CITypeAttributeGroup{Name: "元信息", TypeID: ct.ID, Order: 3}
	if err := db.Create(&meta).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&citypemodel.CITypeAttributeGroupItem{GroupID: meta.ID, AttrID: plain.ID, Order: 0}).Error; err != nil {
		t.Fatal(err)
	}

	if err := backfillAttributeGroups(db); err != nil {
		t.Fatalf("backfillAttributeGroups() error = %v", err)
	}
	if got := groupNamesInOrder(t, db, ct.ID); len(got) != 1 || got[0] != citypebiz.AttributeGroupBasic {
		t.Fatalf("groups = %v, want only 基本信息 after empty 元信息 removed", got)
	}
	basic := groupOf(t, db, ct.ID, citypebiz.AttributeGroupBasic)
	if got := attributeNamesInGroup(t, db, basic.ID); !containsAll(got, []string{"hostname", "plain_field"}) {
		t.Fatalf("basic membership = %v, want moved field in 基本信息", got)
	}
}

func containsAll(got, want []string) bool {
	set := make(map[string]bool, len(got))
	for _, s := range got {
		set[s] = true
	}
	for _, s := range want {
		if !set[s] {
			return false
		}
	}
	return true
}
