package store

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alertbinding"
)

// Migrate registers the alert-binding tables with GORM's AutoMigrate and seeds
// the singleton meta row (ID=1). It is idempotent so repeated boots keep the
// existing revision and initialized flag. Composed from cmd/nexus-hilbert via
// dbx.RunMigrations like the other manager migrations.
func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(
		&model.Binding{},
		&model.Version{},
		&model.Meta{},
	); err != nil {
		return err
	}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.Meta{ID: 1}).Error
}
