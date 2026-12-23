package ci

import (
	cmdbmodel "github.com/abelit/nexus-hilbert/internal/cmdb/model"
)

// QualitySnapshot is an append-only persisted data-quality report used for
// trend inspection. It stores the rendered report JSON, not normalized
// metrics, so new report fields stay backward compatible.
type QualitySnapshot struct {
	cmdbmodel.AppendOnlyBase

	ReportJSON string `gorm:"column:report_json;type:mediumtext;not null"`
}

func (QualitySnapshot) TableName() string { return "c_quality_snapshots" }
