package store

import (
	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/ciobs"
)

// Migrate registers ci_monitoring_links with GORM AutoMigrate.
func Migrate(db *gorm.DB) error {
	return db.AutoMigrate(&model.Connection{}, &model.Link{})
}
