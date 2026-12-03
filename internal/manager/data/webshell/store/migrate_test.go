package store_test

import (
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	webshellstore "github.com/abelit/nexus-hilbert/internal/manager/data/webshell/store"
	wsmodel "github.com/abelit/nexus-hilbert/internal/manager/model/webshell"
)

func TestMigrateRenamesLegacyUserColumn(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE webshell_sessions (id text PRIMARY KEY, ongrid_user_id integer NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	if err := webshellstore.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasColumn(&wsmodel.Session{}, "ongrid_user_id") {
		t.Fatal("legacy ongrid_user_id column survived migration")
	}
	if !db.Migrator().HasColumn(&wsmodel.Session{}, "user_id") {
		t.Fatal("user_id column missing after migration")
	}
}
