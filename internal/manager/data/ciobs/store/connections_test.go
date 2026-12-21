package store_test

import (
	"context"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	ciobsdata "github.com/abelit/nexus-hilbert/internal/manager/data/ciobs/store"
	model "github.com/abelit/nexus-hilbert/internal/manager/model/ciobs"
)

func newStore(t *testing.T) (*ciobsdata.Repo, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := ciobsdata.Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return ciobsdata.NewRepo(db), db
}

// Create + Update builds a fresh Link without timestamps; the update must
// keep the stored created_at instead of writing the zero datetime MySQL
// rejects.
func TestUpdateLinkKeepsCreatedAt(t *testing.T) {
	repo, db := newStore(t)
	ctx := context.Background()
	first := &model.Link{
		Provider: model.ProviderGrafana, CITypeID: 3, Enabled: true,
		DashboardUID: "dash", OpenMode: model.OpenModeLink,
		VarMappingJSON: "[]", LabelMappingJSON: "[]", ExtraMatchersJSON: "[]",
		ConditionsJSON: "[]",
	}
	if err := repo.Create(ctx, first); err != nil {
		t.Fatalf("Create: %v", err)
	}
	var stored model.Link
	if err := db.First(&stored, first.ID).Error; err != nil {
		t.Fatalf("load: %v", err)
	}
	if stored.CreatedAt.IsZero() {
		t.Fatalf("created_at was not persisted")
	}

	update := &model.Link{
		ID: stored.ID, Provider: model.ProviderGrafana, CITypeID: 3, Enabled: false,
		DashboardUID: "dash", OpenMode: model.OpenModeLink,
		VarMappingJSON: "[]", LabelMappingJSON: "[]", ExtraMatchersJSON: "[]",
		ConditionsJSON: "[]",
	}
	if err := repo.Update(ctx, update); err != nil {
		t.Fatalf("Update: %v", err)
	}
	var reloaded model.Link
	if err := db.First(&reloaded, stored.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Enabled {
		t.Fatalf("enabled was not updated")
	}
	if !reloaded.CreatedAt.Equal(stored.CreatedAt) {
		t.Fatalf("created_at changed: %v -> %v", stored.CreatedAt, reloaded.CreatedAt)
	}
}

// A legacy database created the unique index on (provider, ci_type_id);
// Migrate must drop it so two conditioned links can share a CI type.
func TestMigrateDropsLegacyUniqueIndex(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.Exec(`CREATE TABLE ci_monitoring_links (
		id integer PRIMARY KEY AUTOINCREMENT,
		ci_type_id integer NOT NULL,
		provider text NOT NULL,
		enabled numeric NOT NULL,
		connection_id integer NOT NULL DEFAULT 0,
		dashboard_uid text NOT NULL DEFAULT '',
		dashboard_slug text NOT NULL DEFAULT '',
		open_mode text NOT NULL DEFAULT 'link',
		var_mapping_json text NOT NULL,
		label_mapping_json text NOT NULL,
		extra_matchers_json text NOT NULL,
		created_at datetime,
		updated_at datetime
	)`).Error; err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	if err := db.Exec(`CREATE UNIQUE INDEX uniq_ciobs_provider_type ON ci_monitoring_links(provider, ci_type_id)`).Error; err != nil {
		t.Fatalf("create legacy index: %v", err)
	}
	if err := db.Exec(`INSERT INTO ci_monitoring_links
		(ci_type_id, provider, enabled, dashboard_uid, var_mapping_json, label_mapping_json, extra_matchers_json)
		VALUES (5, 'grafana', 1, 'legacy-dash', '[]', '[]', '[]')`).Error; err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}
	if err := ciobsdata.Migrate(db); err != nil {
		t.Fatalf("migrate legacy: %v", err)
	}
	repo := ciobsdata.NewRepo(db)
	ctx := context.Background()
	legacyRows, err := repo.ListByType(ctx, model.ProviderGrafana, 5)
	if err != nil || len(legacyRows) != 1 {
		t.Fatalf("legacy rows = %+v, %v", legacyRows, err)
	}
	if string(legacyRows[0].ConditionsJSON) != "[]" || legacyRows[0].Priority != 100 {
		t.Fatalf("legacy row = %+v", legacyRows[0])
	}
	if string(legacyRows[0].URLParamsJSON) != "[]" {
		t.Fatalf("legacy url_params_json = %q", legacyRows[0].URLParamsJSON)
	}
	for _, cond := range []string{`[{"attribute":"os","op":"eq","value":"linux"}]`, `[{"attribute":"os","op":"eq","value":"windows"}]`} {
		link := &model.Link{
			Provider: model.ProviderGrafana, CITypeID: 3, Enabled: true,
			DashboardUID: "dash", OpenMode: model.OpenModeLink,
			VarMappingJSON: "[]", LabelMappingJSON: "[]", ExtraMatchersJSON: "[]",
			ConditionsJSON: model.JSONText(cond),
		}
		if err := repo.Create(ctx, link); err != nil {
			t.Fatalf("create conditioned link: %v", err)
		}
	}
	rows, err := repo.ListByType(ctx, model.ProviderGrafana, 3)
	if err != nil || len(rows) != 2 {
		t.Fatalf("ListByType = %d rows, %v", len(rows), err)
	}
	if rows[0].ID == rows[1].ID {
		t.Fatalf("created links share an id")
	}
	get, err := repo.GetByID(ctx, rows[0].ID)
	if err != nil || get.ID != rows[0].ID {
		t.Fatalf("GetByID = %+v, %v", get, err)
	}
	if err := repo.DeleteByID(ctx, rows[0].ID); err != nil {
		t.Fatalf("DeleteByID: %v", err)
	}
	if _, err := repo.GetByID(ctx, rows[0].ID); err == nil {
		t.Fatalf("deleted link still found")
	}
}

// UpdateConnection is called with a freshly built row that carries no
// timestamps. A full Save would write a zero created_at, which MySQL rejects
// under strict mode; the update must leave that column alone.
func TestUpdateConnectionKeepsCreatedAt(t *testing.T) {
	repo, db := newStore(t)
	ctx := context.Background()
	created := &model.Connection{
		Provider: model.ProviderGrafana, Name: "external",
		BaseURL: "https://grafana.example.com/grafana", AuthType: "bearer",
		AuthCipher: "cipher", Enabled: true,
	}
	if err := repo.CreateConnection(ctx, created); err != nil {
		t.Fatalf("CreateConnection: %v", err)
	}
	var stored model.Connection
	if err := db.First(&stored, created.ID).Error; err != nil {
		t.Fatalf("load: %v", err)
	}
	if stored.CreatedAt.IsZero() {
		t.Fatalf("created_at was not persisted")
	}

	update := &model.Connection{
		ID: created.ID, Provider: model.ProviderGrafana, Name: "external",
		BaseURL: created.BaseURL, AuthType: "bearer", AuthCipher: "cipher",
		Enabled: false,
	}
	if err := repo.UpdateConnection(ctx, update); err != nil {
		t.Fatalf("UpdateConnection: %v", err)
	}
	var reloaded model.Connection
	if err := db.First(&reloaded, created.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Enabled {
		t.Fatalf("enabled was not updated")
	}
	if !reloaded.CreatedAt.Equal(stored.CreatedAt) {
		t.Fatalf("created_at changed: %v -> %v", stored.CreatedAt, reloaded.CreatedAt)
	}
}
