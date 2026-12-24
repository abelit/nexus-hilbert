package store

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

func TestModelTextMigration(t *testing.T) {
	checkModelTextUpgrade(t, newTestDB(t))
}

func checkModelTextUpgrade(t *testing.T, db *gorm.DB) {
	t.Helper()
	// An old table without either column. Deliberately use different IDs and
	// aliases than the snapshot so matching by ID or display name cannot pass.
	type legacyType struct {
		model.Base
		Name     string   `gorm:"size:32;not null"`
		Alias    string   `gorm:"size:32;not null"`
		UniqueID model.ID `gorm:"not null"`
	}
	const table = "c_ci_types"
	if err := db.Table(table).AutoMigrate(&legacyType{}); err != nil {
		t.Fatal(err)
	}
	var catalog struct {
		Existing []struct{ Code, Definition, Description string } `json:"existing_models"`
	}
	body, err := os.ReadFile("../../../../../docs/design/CMDB-AIOps-Design/model-relations.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(body, &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Existing) != 101 {
		t.Fatalf("unexpected catalog size %d", len(catalog.Existing))
	}
	var before []legacyType
	for i, m := range catalog.Existing {
		if m.Definition == "" || m.Description == "" || utf8.RuneCountInString(m.Definition) > citypebiz.MaxDefinitionLen || utf8.RuneCountInString(m.Description) > citypebiz.MaxDescriptionLen {
			t.Fatalf("invalid catalog text for %s", m.Code)
		}
		before = append(before, legacyType{Base: model.Base{ID: model.ID(i + 500)}, Name: m.Code, Alias: "本地显示名", UniqueID: 7})
	}
	for _, name := range []string{"HOST", "custom_legacy", "storage_pool", "host", "cluster"} {
		before = append(before, legacyType{Name: name, Alias: "主机", UniqueID: 9})
	}
	before[len(before)-1].DeleteMarker = 1
	stamp := time.Now().UTC().Truncate(time.Second)
	before[len(before)-2].DeletedAt = &stamp
	for i := range before {
		before[i].UpdatedAt = stamp
		if err := db.Table(table).Create(&before[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	var rows []citypemodel.CIType
	if err := db.Unscoped().Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(before) {
		t.Fatalf("row count changed to %d", len(rows))
	}
	for i, row := range rows {
		old := before[i]
		if old.Name != row.Name || old.ID != row.ID || old.Alias != row.Alias || old.UniqueID != row.UniqueID || !row.UpdatedAt.Equal(stamp) {
			t.Fatalf("legacy row changed: %+v", row)
		}
		if i >= len(catalog.Existing) {
			if row.Definition != nil || row.Description != nil {
				t.Fatalf("touched deleted or non-catalog type %s", row.Name)
			}
			continue
		}
		item := catalog.Existing[i]
		if row.Definition == nil || *row.Definition != item.Definition || row.Description == nil || *row.Description != item.Description {
			t.Fatalf("catalog mismatch for %s", row.Name)
		}
	}
	// A partially migrated database and an intentional clear survive retries.
	if err := db.Model(&rows[0]).UpdateColumns(map[string]any{"definition": "本地定义", "description": nil}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&rows[1]).UpdateColumns(map[string]any{"definition": "", "description": "自定义说明"}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := Migrate(db); err != nil {
			t.Fatal(err)
		}
	}
	var got []citypemodel.CIType
	if err := db.Order("id").Limit(2).Find(&got).Error; err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Definition == nil || *got[0].Definition != "本地定义" || got[0].Description == nil || *got[0].Description != catalog.Existing[0].Description ||
		got[1].Definition == nil || *got[1].Definition != "" || got[1].Description == nil || *got[1].Description != "自定义说明" {
		t.Fatalf("backfill overwrote local choices: %+v", got)
	}
}

func TestModelTextWriteAndHistory(t *testing.T) {
	repo, db := newWriteRepo(t)
	seedAttr(t, db, "hostname")
	uc := citypebiz.NewUsecase(repo, nil)
	ctx := context.Background()
	v, err := uc.Create(ctx, citypebiz.CreateInput{Name: "host", UniqueKey: "hostname", Actor: 7})
	if err != nil {
		t.Fatal(err)
	}
	initial := v.Type
	def, desc := citypebiz.ModelTextDefaults("host")
	if initial.Definition == nil || *initial.Definition != def || initial.Description == nil || *initial.Description != desc {
		t.Fatal("missing defaults on create")
	}
	blank := ""
	custom := "  local\ntext  "
	if _, err := uc.Update(ctx, citypebiz.UpdateInput{ID: initial.ID, Definition: &blank, Description: &custom, Actor: 7}); err != nil {
		t.Fatal(err)
	}
	// An earlier client that only edited the alias cannot clobber the text.
	stale := initial
	stale.Alias = "别名"
	if err := repo.UpdateType(ctx, citypebiz.UpdateTypeInput{Type: stale, Previous: initial, Actor: 7}); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetType(ctx, initial.ID)
	if err != nil || got == nil || got.Definition == nil || *got.Definition != "" || got.Description == nil || *got.Description != "local\ntext" {
		t.Fatalf("read back %+v, %v", got, err)
	}
	var history []cimodel.TypeHistory
	if err := db.Order("id").Find(&history).Error; err != nil {
		t.Fatal(err)
	}
	if len(history) != 3 {
		t.Fatalf("history count %d", len(history))
	}
	added := history[0].Change["new"].(map[string]any)
	old := history[1].Change["old"].(map[string]any)
	updated := history[1].Change["new"].(map[string]any)
	if added["definition"] != def || old["description"] != desc || updated["definition"] != "" || updated["description"] != "local\ntext" {
		t.Fatal("incomplete history")
	}
}
