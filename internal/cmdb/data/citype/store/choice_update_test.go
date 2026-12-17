package store

import (
	"context"
	"errors"
	"testing"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func seedChoiceAttr(t *testing.T, repo *Repo, name string, choices ...citypebiz.ChoiceValue) citypemodel.Attribute {
	t.Helper()
	created, err := repo.CreateAttribute(context.Background(), citypebiz.AttributeCreateSpec{
		Attribute:    citypemodel.Attribute{Name: name, Alias: name, ValueType: "2", IsChoice: true, IsIndex: true},
		ChoiceValues: choices,
	})
	if err != nil {
		t.Fatalf("create choice attribute: %v", err)
	}
	return *created
}

func TestUpdateAttributeRefusesRemovingChoiceValueInUse(t *testing.T) {
	repo, db := newAttrRepo(t)
	ctx := context.Background()
	attr := seedChoiceAttr(t, repo, "data_status",
		citypebiz.ChoiceValue{Value: "active", Option: map[string]any{"label": "使用中"}},
		citypebiz.ChoiceValue{Value: "inactive", Option: map[string]any{"label": "未使用"}},
	)
	ciID := seedCI(t, db, 3)
	if err := db.Create(&valuemodel.ValueIndexText{CIID: ciID, AttrID: attr.ID, Value: "active"}).Error; err != nil {
		t.Fatal(err)
	}

	err := repo.UpdateAttribute(ctx, citypebiz.AttributeUpdateSpec{
		Attribute:      attr,
		Previous:       attr,
		ReplaceChoices: true,
		ChoiceValues: []citypebiz.ChoiceValue{
			{Value: "inactive", Option: map[string]any{"label": "未使用"}},
		},
	})
	if !errors.Is(err, citypebiz.ErrAttributeChoiceValueInUse) {
		t.Fatalf("UpdateAttribute() error = %v, want ErrAttributeChoiceValueInUse", err)
	}

	// The refused update must leave both the choice rows and the instance value.
	var choices []valuemodel.ChoiceText
	if err := db.Where("attr_id = ?", attr.ID).Order("id").Find(&choices).Error; err != nil {
		t.Fatal(err)
	}
	if len(choices) != 2 {
		t.Fatalf("choice rows = %+v, want the original two kept", choices)
	}
}

func TestUpdateAttributeAllowsLabelChangeWithoutValueChange(t *testing.T) {
	repo, db := newAttrRepo(t)
	ctx := context.Background()
	attr := seedChoiceAttr(t, repo, "data_status",
		citypebiz.ChoiceValue{Value: "active", Option: map[string]any{"label": "使用中"}},
	)
	ciID := seedCI(t, db, 3)
	if err := db.Create(&valuemodel.ValueIndexText{CIID: ciID, AttrID: attr.ID, Value: "active"}).Error; err != nil {
		t.Fatal(err)
	}

	err := repo.UpdateAttribute(ctx, citypebiz.AttributeUpdateSpec{
		Attribute:      attr,
		Previous:       attr,
		ReplaceChoices: true,
		ChoiceValues: []citypebiz.ChoiceValue{
			{Value: "active", Option: map[string]any{"label": "启用"}},
		},
	})
	if err != nil {
		t.Fatalf("label-only update refused: %v", err)
	}
	var rows []valuemodel.ChoiceText
	if err := db.Where("attr_id = ?", attr.ID).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Option["label"] != "启用" {
		t.Fatalf("choice rows = %+v, want the updated label", rows)
	}
}

func TestUpdateAttributeAllowsRemovingUnusedChoiceValue(t *testing.T) {
	repo, db := newAttrRepo(t)
	ctx := context.Background()
	attr := seedChoiceAttr(t, repo, "data_status",
		citypebiz.ChoiceValue{Value: "active", Option: map[string]any{"label": "使用中"}},
		citypebiz.ChoiceValue{Value: "trial", Option: map[string]any{"label": "试用中"}},
	)
	ciID := seedCI(t, db, 3)
	if err := db.Create(&valuemodel.ValueIndexText{CIID: ciID, AttrID: attr.ID, Value: "active"}).Error; err != nil {
		t.Fatal(err)
	}

	err := repo.UpdateAttribute(ctx, citypebiz.AttributeUpdateSpec{
		Attribute:      attr,
		Previous:       attr,
		ReplaceChoices: true,
		ChoiceValues: []citypebiz.ChoiceValue{
			{Value: "active", Option: map[string]any{"label": "使用中"}},
		},
	})
	if err != nil {
		t.Fatalf("removing an unused choice refused: %v", err)
	}
}
