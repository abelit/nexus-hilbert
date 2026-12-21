package store

import (
	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/ciobs"
)

// Migrate registers ci_monitoring_links with GORM AutoMigrate.
//
// Earlier releases allowed one link per (provider, ci_type_id) through the
// unique index uniq_ciobs_provider_type. Multiple conditioned links per type
// need that constraint gone; AutoMigrate creates indexes but never drops
// them, so drop the legacy unique index explicitly before migrating.
func Migrate(db *gorm.DB) error {
	m := db.Migrator()
	if m.HasTable(&model.Link{}) && m.HasIndex(&model.Link{}, "uniq_ciobs_provider_type") {
		if err := m.DropIndex(&model.Link{}, "uniq_ciobs_provider_type"); err != nil {
			return err
		}
	}
	if err := db.AutoMigrate(&model.Connection{}, &model.Link{}); err != nil {
		return err
	}
	// Normalise rows migrated from the single-link schema so they read as
	// unconditional links and later writes keep the columns non-NULL.
	if err := db.Model(&model.Link{}).
		Where("conditions_json IS NULL OR conditions_json = ''").
		Update("conditions_json", "[]").Error; err != nil {
		return err
	}
	return db.Model(&model.Link{}).
		Where("url_params_json IS NULL OR url_params_json = ''").
		Update("url_params_json", "[]").Error
}
