package store

import (
	"context"
	"fmt"
	"strings"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func (r *CaseRepo) CreateCaseReportFeedback(ctx context.Context, f *model.CaseReportFeedback) error {
	if f == nil || f.Scope == "" || f.CaseID == 0 || f.ReportID == 0 || strings.TrimSpace(f.Feedback) == "" {
		return fmt.Errorf("%w: report feedback requires scope, case, report and feedback", errs.ErrInvalid)
	}
	if strings.TrimSpace(f.Reason) == "" {
		return fmt.Errorf("%w: report feedback reason required", errs.ErrInvalid)
	}
	return dbx.WithContext(ctx, r.db).Create(f).Error
}

func (r *CaseRepo) ListCaseReportFeedbacks(ctx context.Context, caseID, reportID uint64, limit int) ([]model.CaseReportFeedback, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	tx := dbx.WithContext(ctx, r.db).Where("case_id = ?", caseID)
	if reportID > 0 {
		tx = tx.Where("report_id = ?", reportID)
	}
	var out []model.CaseReportFeedback
	if err := tx.Order("created_at DESC, id DESC").Limit(limit).Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}
