package store

import (
	"context"
	"encoding/json"
	"fmt"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
)

var _ cibiz.QualityHistoryRepo = (*Repo)(nil)

func (r *Repo) SaveQualitySnapshot(ctx context.Context, report cibiz.QualityReport) (*cibiz.QualitySnapshotView, error) {
	if r.db == nil {
		return nil, errNilDB
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return nil, fmt.Errorf("cmdb quality snapshot: marshal: %w", err)
	}
	row := cimodel.QualitySnapshot{ReportJSON: string(raw)}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, fmt.Errorf("cmdb quality snapshot: save: %w", err)
	}
	return &cibiz.QualitySnapshotView{ID: row.ID, CreatedAt: row.CreatedAt, Report: report}, nil
}

func (r *Repo) ListQualitySnapshots(ctx context.Context, limit int) ([]cibiz.QualitySnapshotView, error) {
	if r.db == nil {
		return nil, errNilDB
	}
	var rows []cimodel.QualitySnapshot
	if err := r.db.WithContext(ctx).Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("cmdb quality snapshot: list: %w", err)
	}
	out := make([]cibiz.QualitySnapshotView, 0, len(rows))
	for _, row := range rows {
		var report cibiz.QualityReport
		if err := json.Unmarshal([]byte(row.ReportJSON), &report); err != nil {
			return nil, fmt.Errorf("cmdb quality snapshot %d: decode: %w", row.ID, err)
		}
		out = append(out, cibiz.QualitySnapshotView{ID: row.ID, CreatedAt: row.CreatedAt, Report: report})
	}
	return out, nil
}
