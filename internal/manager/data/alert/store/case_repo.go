package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// CaseRepo implements M3 case aggregation persistence.
type CaseRepo struct {
	db *gorm.DB
}

func NewCaseRepo(db *gorm.DB) *CaseRepo { return &CaseRepo{db: db} }

func (r *CaseRepo) Transaction(ctx context.Context, fn func(context.Context) error) error {
	return dbx.Transaction(ctx, r.db, fn)
}

func (r *CaseRepo) locking(ctx context.Context) *gorm.DB {
	tx := dbx.WithContext(ctx, r.db)
	if r.db.Dialector.Name() == "mysql" {
		tx = tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return tx
}

func (r *CaseRepo) ListEpisodesPendingCase(ctx context.Context, afterID uint64, limit int) ([]model.Episode, error) {
	if limit <= 0 {
		limit = 50
	}
	var out []model.Episode
	err := dbx.WithContext(ctx, r.db).
		Where("id > ? AND case_id IS NULL AND context_only = ? AND state = ?", afterID, false, model.EpisodeStateFiring).
		Where("(scope = ? OR scope LIKE ?)", "native:default", "active:%").
		Order("id ASC").Limit(limit).Find(&out).Error
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) GetEpisodeForCase(ctx context.Context, id uint64) (*model.Episode, error) {
	var ep model.Episode
	if err := dbx.WithContext(ctx, r.db).First(&ep, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &ep, nil
}

func (r *CaseRepo) GetIncidentForCase(ctx context.Context, id uint64) (*model.Incident, error) {
	var inc model.Incident
	if err := dbx.WithContext(ctx, r.db).Where("id = ? AND deleted_at IS NULL", id).First(&inc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &inc, nil
}

func (r *CaseRepo) FindRecurringCase(ctx context.Context, scope, partitionKey, anchor, family string, since time.Time) (*model.Case, error) {
	var out model.Case
	err := dbx.WithContext(ctx, r.db).
		Where("scope = ? AND partition_key = ? AND anchor = ? AND fault_family = ?", scope, partitionKey, anchor, family).
		Where("status IN ?", []string{model.CaseStatusObserving, model.CaseStatusPendingClose}).
		Where("recovered_at IS NOT NULL AND recovered_at >= ?", since).
		Order("recovered_at DESC, id DESC").First(&out).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &out, nil
}

func (r *CaseRepo) ListCandidateCases(ctx context.Context, scope, partitionKey, anchor, family string, at time.Time, limit int) ([]model.Case, error) {
	if limit <= 0 || limit > 50 {
		limit = 50
	}
	low := at.Add(-5 * time.Minute)
	high := at.Add(5 * time.Minute)
	var out []model.Case
	err := dbx.WithContext(ctx, r.db).
		Where("scope = ? AND partition_key = ? AND anchor = ? AND fault_family = ?", scope, partitionKey, anchor, family).
		Where("status IN ?", []string{model.CaseStatusOpen, model.CaseStatusAcknowledged}).
		Where("first_member_at >= ? AND first_member_at <= ?", low, high).
		Order("id ASC").Limit(limit).Find(&out).Error
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) CreateCase(ctx context.Context, c *model.Case) error {
	if c == nil {
		return errs.ErrInvalid
	}
	if c.DecisionJSON == "" {
		c.DecisionJSON = "{}"
	}
	if c.RowVersion == 0 {
		c.RowVersion = 1
	}
	if c.AnalysisVersion < 1 {
		c.AnalysisVersion = 1
	}
	return dbx.WithContext(ctx, r.db).Create(c).Error
}

func (r *CaseRepo) ListCases(ctx context.Context, status, priority string, limit, offset int) ([]model.Case, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	tx := dbx.WithContext(ctx, r.db).Model(&model.Case{})
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	if priority != "" {
		tx = tx.Where("priority = ?", priority)
	}
	var out []model.Case
	if err := tx.Order("started_at DESC").Order("id DESC").Limit(limit).Offset(offset).Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) ListCasesByDomain(ctx context.Context, domain, status, priority string, limit, offset int) ([]model.Case, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	tx := caseDomainScope(dbx.WithContext(ctx, r.db).Model(&model.Case{}), domain)
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	if priority != "" {
		tx = tx.Where("priority = ?", priority)
	}
	var out []model.Case
	if err := tx.Order("started_at DESC").Order("id DESC").Limit(limit).Offset(offset).Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) CountCasesByDomain(ctx context.Context, domain, status, priority string) (int64, error) {
	tx := caseDomainScope(dbx.WithContext(ctx, r.db).Model(&model.Case{}), domain)
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	if priority != "" {
		tx = tx.Where("priority = ?", priority)
	}
	var n int64
	if err := tx.Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

func caseDomainScope(tx *gorm.DB, domain string) *gorm.DB {
	domain = strings.TrimSpace(domain)
	if domain == "" {
		return tx
	}
	suffix := ":" + domain
	return tx.Where("scope = ? OR SUBSTR(scope, -LENGTH(?)) = ?", domain, suffix, suffix)
}

func (r *CaseRepo) CountCases(ctx context.Context, status, priority string) (int64, error) {
	tx := dbx.WithContext(ctx, r.db).Model(&model.Case{})
	if status != "" {
		tx = tx.Where("status = ?", status)
	}
	if priority != "" {
		tx = tx.Where("priority = ?", priority)
	}
	var n int64
	if err := tx.Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

func (r *CaseRepo) ListCaseMembers(ctx context.Context, caseID uint64) ([]model.Episode, error) {
	var out []model.Episode
	if err := dbx.WithContext(ctx, r.db).Where("case_id = ?", caseID).
		Order("start_sec ASC, start_nsec ASC, id ASC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) ListCaseResourceMatches(ctx context.Context, caseID uint64) ([]model.ResourceMatch, error) {
	var out []model.ResourceMatch
	err := dbx.WithContext(ctx, r.db).
		Where("episode_id IN (?)", dbx.WithContext(ctx, r.db).Model(&model.Episode{}).Select("id").Where("case_id = ?", caseID)).
		Order("episode_id ASC, role ASC, revision ASC, id ASC").Find(&out).Error
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) ListCaseEvents(ctx context.Context, caseID uint64) ([]model.CaseEvent, error) {
	var out []model.CaseEvent
	if err := dbx.WithContext(ctx, r.db).Where("case_id = ?", caseID).
		Order("seq ASC, id ASC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) CountCaseReportsSince(ctx context.Context, scope, kind string, since time.Time) (int64, error) {
	var n int64
	tx := dbx.WithContext(ctx, r.db).Model(&model.CaseReport{}).
		Where("scope = ? AND kind = ? AND created_at >= ?", scope, kind, since)
	if err := tx.Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

func (r *CaseRepo) NextCaseReportRunNo(ctx context.Context, caseID uint64, analysisVersion int) (int, error) {
	if analysisVersion < 1 {
		analysisVersion = 1
	}
	var maxRun int
	if err := dbx.WithContext(ctx, r.db).Model(&model.CaseReport{}).
		Where("case_id = ? AND analysis_version = ?", caseID, analysisVersion).
		Select("COALESCE(MAX(run_no), -1)").Scan(&maxRun).Error; err != nil {
		return 0, err
	}
	next := maxRun + 1
	if next < 1 {
		// Run number 0 is reserved for the single automatic investigation
		// per analysis version; manual reports start at 1.
		next = 1
	}
	return next, nil
}

func (r *CaseRepo) CreateCaseReport(ctx context.Context, rep *model.CaseReport) error {
	if rep == nil || rep.CaseID == 0 || rep.Scope == "" {
		return fmt.Errorf("%w: case report requires scope and case id", errs.ErrInvalid)
	}
	if rep.PinpointedTarget == "" {
		rep.PinpointedTarget = "{}"
	}
	if rep.RelatedAlertsJSON == "" {
		rep.RelatedAlertsJSON = "[]"
	}
	if rep.EvidenceJSON == "" {
		rep.EvidenceJSON = "[]"
	}
	if rep.EvidenceCheckJSON == "" {
		rep.EvidenceCheckJSON = "{}"
	}
	if rep.SuggestedJSON == "" {
		rep.SuggestedJSON = "[]"
	}
	if rep.ConfidenceFactors == "" {
		rep.ConfidenceFactors = "{}"
	}
	if rep.Trigger == "" {
		rep.Trigger = model.CaseReportTriggerManual
	}
	if err := dbx.WithContext(ctx, r.db).Create(rep).Error; err != nil {
		if isDuplicateKey(err) {
			return errs.ErrConflict
		}
		return err
	}
	return nil
}

func (r *CaseRepo) CreateCaseAIReportWithQuota(ctx context.Context, rep *model.CaseReport, dailyLimit int, now time.Time) (bool, error) {
	if rep == nil || rep.CaseID == 0 || rep.Scope == "" {
		return false, errs.ErrInvalid
	}
	day := now.UTC().Format("2006-01-02")
	dayStart := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	quotaExceeded := false
	err := dbx.Transaction(ctx, r.db, func(txCtx context.Context) error {
		seed := model.CaseAIQuota{Scope: rep.Scope, Kind: rep.Kind, Day: day}
		if err := dbx.WithContext(txCtx, r.db).Clauses(clause.OnConflict{DoNothing: true}).Create(&seed).Error; err != nil {
			return err
		}
		var q model.CaseAIQuota
		if err := r.locking(txCtx).Where("scope = ? AND kind = ? AND day = ?", rep.Scope, rep.Kind, day).First(&q).Error; err != nil {
			return err
		}
		var used int64
		if err := dbx.WithContext(txCtx, r.db).Model(&model.CaseReport{}).
			Where("scope = ? AND kind = ? AND created_at >= ? AND created_at < ?", rep.Scope, rep.Kind, dayStart, dayStart.Add(24*time.Hour)).
			Count(&used).Error; err != nil {
			return err
		}
		if dailyLimit > 0 && used >= int64(dailyLimit) {
			quotaExceeded = true
			rep.Status = model.CaseReportStatusSkipped
			rep.StatusReason = "daily_budget_exceeded"
		} else if rep.Status == "" {
			rep.Status = model.CaseReportStatusPending
		}
		if rep.PinpointedTarget == "" {
			rep.PinpointedTarget = "{}"
		}
		if rep.RelatedAlertsJSON == "" {
			rep.RelatedAlertsJSON = "[]"
		}
		if rep.EvidenceJSON == "" {
			rep.EvidenceJSON = "[]"
		}
		if rep.EvidenceCheckJSON == "" {
			rep.EvidenceCheckJSON = "{}"
		}
		if rep.SuggestedJSON == "" {
			rep.SuggestedJSON = "[]"
		}
		if rep.ConfidenceFactors == "" {
			rep.ConfidenceFactors = "{}"
		}
		if rep.Trigger == "" {
			rep.Trigger = model.CaseReportTriggerManual
		}
		if err := dbx.WithContext(txCtx, r.db).Create(rep).Error; err != nil {
			if isDuplicateKey(err) {
				return errs.ErrConflict
			}
			return err
		}
		if !quotaExceeded {
			if err := dbx.WithContext(txCtx, r.db).Model(&model.CaseAIQuota{}).
				Where("id = ?", q.ID).UpdateColumn("used", uint64(used+1)).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return quotaExceeded, nil
}

func (r *CaseRepo) CountActiveCaseReports(ctx context.Context, kind string, now time.Time) (int64, error) {
	var n int64
	if err := dbx.WithContext(ctx, r.db).Model(&model.CaseReport{}).
		Where("kind = ? AND status = ? AND (lease_until IS NULL OR lease_until >= ?)", kind, model.CaseReportStatusRunning, now.UTC()).
		Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

func (r *CaseRepo) ClaimCaseReport(ctx context.Context, id uint64, workerID string, now, leaseUntil time.Time) (bool, error) {
	if id == 0 || workerID == "" {
		return false, errs.ErrInvalid
	}
	res := dbx.WithContext(ctx, r.db).Model(&model.CaseReport{}).
		Where("id = ? AND (status = ? OR (status = ? AND (lease_until IS NULL OR lease_until < ?)))",
			id, model.CaseReportStatusPending, model.CaseReportStatusRunning, now.UTC()).
		Updates(map[string]any{
			"status": model.CaseReportStatusRunning, "lease_owner": workerID,
			"lease_until": leaseUntil.UTC(), "updated_at": now.UTC(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (r *CaseRepo) ReleaseCaseReport(ctx context.Context, id uint64, workerID string) error {
	if id == 0 {
		return errs.ErrInvalid
	}
	return dbx.WithContext(ctx, r.db).Model(&model.CaseReport{}).
		Where("id = ? AND status = ? AND lease_owner = ?", id, model.CaseReportStatusRunning, workerID).
		Updates(map[string]any{"status": model.CaseReportStatusPending, "lease_owner": "", "lease_until": nil, "updated_at": time.Now().UTC()}).Error
}

func (r *CaseRepo) ListRecoverableCaseReports(ctx context.Context, now time.Time, limit int) ([]model.CaseReport, error) {
	if limit <= 0 {
		limit = 20
	}
	var out []model.CaseReport
	err := dbx.WithContext(ctx, r.db).
		Where("superseded_at IS NULL").
		Where("status = ? OR (status = ? AND (lease_until IS NULL OR lease_until < ?))",
			model.CaseReportStatusPending, model.CaseReportStatusRunning, now.UTC()).
		Order("id ASC").Limit(limit).Find(&out).Error
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) UpdateCaseReport(ctx context.Context, id uint64, fields map[string]any) error {
	if id == 0 {
		return errs.ErrInvalid
	}
	fields["updated_at"] = time.Now().UTC()
	res := dbx.WithContext(ctx, r.db).Model(&model.CaseReport{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errs.ErrNotFound
	}
	return nil
}

func (r *CaseRepo) ListCaseReports(ctx context.Context, caseID uint64) ([]model.CaseReport, error) {
	var out []model.CaseReport
	if err := dbx.WithContext(ctx, r.db).Where("case_id = ?", caseID).
		Order("run_no DESC, id DESC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) ListCaseReportsForCaseIDs(ctx context.Context, caseIDs []uint64) ([]model.CaseReport, error) {
	if len(caseIDs) == 0 {
		return nil, nil
	}
	var out []model.CaseReport
	if err := dbx.WithContext(ctx, r.db).Where("case_id IN ?", caseIDs).
		Order("run_no DESC, id DESC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) CreateCaseExclusion(ctx context.Context, ex *model.CaseExclusion) error {
	if ex == nil || ex.Scope == "" || ex.CaseAID == 0 || ex.CaseBID == 0 || ex.CaseAID == ex.CaseBID {
		return errs.ErrInvalid
	}
	if ex.CaseAID > ex.CaseBID {
		ex.CaseAID, ex.CaseBID = ex.CaseBID, ex.CaseAID
	}
	return dbx.WithContext(ctx, r.db).Clauses(clause.OnConflict{DoNothing: true}).Create(ex).Error
}

func (r *CaseRepo) HasCaseExclusion(ctx context.Context, scope string, a, b uint64) (bool, error) {
	if a > b {
		a, b = b, a
	}
	var n int64
	if err := dbx.WithContext(ctx, r.db).Model(&model.CaseExclusion{}).
		Where("scope = ? AND case_a_id = ? AND case_b_id = ?", scope, a, b).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

func (r *CaseRepo) GetCasePostmortem(ctx context.Context, caseID uint64) (*model.CasePostmortem, error) {
	var pm model.CasePostmortem
	if err := dbx.WithContext(ctx, r.db).Where("case_id = ?", caseID).First(&pm).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &pm, nil
}

func (r *CaseRepo) UpsertCasePostmortem(ctx context.Context, pm *model.CasePostmortem) error {
	if pm == nil || pm.CaseID == 0 || pm.Scope == "" {
		return fmt.Errorf("%w: postmortem requires scope and case id", errs.ErrInvalid)
	}
	if pm.ActionsJSON == "" {
		pm.ActionsJSON = "[]"
	}
	if pm.PreventionJSON == "" {
		pm.PreventionJSON = "[]"
	}
	return dbx.WithContext(ctx, r.db).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "scope"}, {Name: "case_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"root_cause_status", "conclusion", "actual_impact", "actions_json", "prevention_json",
			"merge_correct", "ai_useful", "evidence_gaps", "updated_by", "updated_at",
		}),
	}).Create(pm).Error
}

func (r *CaseRepo) GetCaseByID(ctx context.Context, id uint64) (*model.Case, error) {
	var c model.Case
	if err := dbx.WithContext(ctx, r.db).First(&c, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &c, nil
}

func (r *CaseRepo) UpdateCase(ctx context.Context, id, expectedVersion uint64, fields map[string]any) error {
	if id == 0 {
		return errs.ErrInvalid
	}
	updates := make(map[string]any, len(fields)+2)
	for k, v := range fields {
		updates[k] = v
	}
	updates["row_version"] = expectedVersion + 1
	updates["updated_at"] = time.Now().UTC()
	res := dbx.WithContext(ctx, r.db).Model(&model.Case{}).
		Where("id = ? AND row_version = ?", id, expectedVersion).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errs.ErrConflict
	}
	return nil
}

func (r *CaseRepo) MoveCaseMembers(ctx context.Context, fromCaseID, toCaseID uint64, episodeIDs []uint64) (int64, error) {
	if fromCaseID == 0 || toCaseID == 0 || len(episodeIDs) == 0 {
		return 0, errs.ErrInvalid
	}
	res := dbx.WithContext(ctx, r.db).Model(&model.Episode{}).
		Where("case_id = ? AND id IN ?", fromCaseID, episodeIDs).
		Updates(map[string]any{"case_id": toCaseID, "updated_at": time.Now().UTC()})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

func (r *CaseRepo) AssignEpisodeCase(ctx context.Context, episodeID, caseID uint64) error {
	if episodeID == 0 || caseID == 0 {
		return errs.ErrInvalid
	}
	res := dbx.WithContext(ctx, r.db).Model(&model.Episode{}).
		Where("id = ? AND case_id IS NULL", episodeID).
		Updates(map[string]any{"case_id": caseID, "updated_at": time.Now().UTC(), "row_version": gorm.Expr("row_version + 1")})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errs.ErrConflict
	}
	return nil
}

func (r *CaseRepo) NextCaseEventSeq(ctx context.Context, caseID uint64) (int, error) {
	var maxSeq int
	if err := dbx.WithContext(ctx, r.db).Model(&model.CaseEvent{}).
		Where("case_id = ?", caseID).
		Select("COALESCE(MAX(seq), 0)").Scan(&maxSeq).Error; err != nil {
		return 0, err
	}
	return maxSeq + 1, nil
}

func (r *CaseRepo) CreateCaseEvent(ctx context.Context, ev *model.CaseEvent) error {
	if ev == nil || ev.CaseID == 0 || ev.Scope == "" {
		return fmt.Errorf("%w: case event requires scope and case id", errs.ErrInvalid)
	}
	if ev.PayloadJSON == "" {
		ev.PayloadJSON = "{}"
	}
	if ev.ActorType == "" {
		ev.ActorType = model.ActorTypeSystem
	}
	if ev.OccurredAt.IsZero() {
		ev.OccurredAt = time.Now().UTC()
	}
	return dbx.WithContext(ctx, r.db).Create(ev).Error
}

func (r *CaseRepo) CreateCasePriorityAssessment(ctx context.Context, a *model.CasePriorityAssessment) error {
	if a == nil || a.CaseID == 0 || a.Scope == "" {
		return fmt.Errorf("%w: priority assessment requires scope and case id", errs.ErrInvalid)
	}
	if a.InputsJSON == "" {
		a.InputsJSON = "{}"
	}
	if a.EvidenceRefsJSON == "" {
		a.EvidenceRefsJSON = "[]"
	}
	if a.OccurredAt.IsZero() {
		a.OccurredAt = time.Now().UTC()
	}
	return dbx.WithContext(ctx, r.db).Create(a).Error
}

func (r *CaseRepo) ListCasePriorityAssessments(ctx context.Context, caseID uint64, limit int) ([]model.CasePriorityAssessment, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []model.CasePriorityAssessment
	if err := dbx.WithContext(ctx, r.db).Where("case_id = ?", caseID).
		Order("occurred_at DESC, id DESC").Limit(limit).Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) LatestCasePriorityAssessment(ctx context.Context, caseID uint64) (*model.CasePriorityAssessment, error) {
	rows, err := r.ListCasePriorityAssessments(ctx, caseID, 1)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errs.ErrNotFound
	}
	return &rows[0], nil
}

func (r *CaseRepo) BeginCaseIdempotency(ctx context.Context, owner, operation, key, requestHash string, now, expiresAt time.Time) (*model.CaseIdempotencyKey, bool, error) {
	if owner == "" || operation == "" || key == "" || requestHash == "" {
		return nil, false, fmt.Errorf("%w: idempotency owner, operation, key and hash required", errs.ErrInvalid)
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		rec := &model.CaseIdempotencyKey{
			Owner: owner, Operation: operation, Key: key, RequestHash: requestHash,
			Status: model.CaseIdempotencyInProgress, ExpiresAt: expiresAt,
		}
		err := dbx.WithContext(ctx, r.db).Create(rec).Error
		if err == nil {
			return rec, true, nil
		}
		lastErr = err
		var existing model.CaseIdempotencyKey
		qerr := dbx.WithContext(ctx, r.db).
			Where("owner = ? AND operation = ? AND key = ?", owner, operation, key).
			First(&existing).Error
		if qerr != nil {
			return nil, false, err
		}
		if !existing.ExpiresAt.IsZero() && !now.Before(existing.ExpiresAt) {
			if derr := dbx.WithContext(ctx, r.db).Delete(&model.CaseIdempotencyKey{}, existing.ID).Error; derr != nil {
				return nil, false, derr
			}
			continue
		}
		return &existing, false, nil
	}
	return nil, false, lastErr
}

func (r *CaseRepo) CompleteCaseIdempotency(ctx context.Context, id uint64, status int, body []byte, now time.Time) error {
	if id == 0 || status == 0 {
		return errs.ErrInvalid
	}
	res := dbx.WithContext(ctx, r.db).Model(&model.CaseIdempotencyKey{}).
		Where("id = ? AND status = ?", id, model.CaseIdempotencyInProgress).
		Updates(map[string]any{
			"status": model.CaseIdempotencyCompleted, "response_status": status,
			"response_body": string(body), "updated_at": now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errs.ErrConflict
	}
	return nil
}

func (r *CaseRepo) DeleteCaseIdempotency(ctx context.Context, id uint64) error {
	if id == 0 {
		return nil
	}
	return dbx.WithContext(ctx, r.db).Delete(&model.CaseIdempotencyKey{}, id).Error
}

func (r *CaseRepo) GetCaseReportByID(ctx context.Context, caseID, reportID uint64) (*model.CaseReport, error) {
	if caseID == 0 || reportID == 0 {
		return nil, errs.ErrInvalid
	}
	var rep model.CaseReport
	if err := dbx.WithContext(ctx, r.db).Where("id = ? AND case_id = ?", reportID, caseID).First(&rep).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &rep, nil
}

func (r *CaseRepo) SupersedeCaseReports(ctx context.Context, caseID uint64, at time.Time, reason string) error {
	if caseID == 0 {
		return errs.ErrInvalid
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "superseded"
	}
	if len(reason) > 64 {
		reason = reason[:64]
	}
	// Pending reports have not started yet: cancel them. Running workers may
	// still finish, but superseded_at keeps their result historical.
	if err := dbx.WithContext(ctx, r.db).Model(&model.CaseReport{}).
		Where("case_id = ? AND superseded_at IS NULL AND status = ?", caseID, model.CaseReportStatusPending).
		Updates(map[string]any{
			"superseded_at": at.UTC(), "superseded_reason": reason,
			"status": model.CaseReportStatusSkipped, "status_reason": "superseded:" + reason,
			"lease_owner": "", "lease_until": nil, "updated_at": time.Now().UTC(),
		}).Error; err != nil {
		return err
	}
	return dbx.WithContext(ctx, r.db).Model(&model.CaseReport{}).
		Where("case_id = ? AND superseded_at IS NULL", caseID).
		Updates(map[string]any{
			"superseded_at": at.UTC(), "superseded_reason": reason, "updated_at": time.Now().UTC(),
		}).Error
}

func (r *CaseRepo) ListAutoInvestigationCandidates(ctx context.Context, limit int) ([]model.Case, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []model.Case
	err := dbx.WithContext(ctx, r.db).Model(&model.Case{}).
		Where("status IN ?", []string{model.CaseStatusOpen, model.CaseStatusAcknowledged}).
		Where("priority IN ?", []string{model.CasePriorityP0, model.CasePriorityP1, model.CasePriorityP2, model.CasePriorityP3}).
		Where("EXISTS (SELECT 1 FROM alert_episodes e WHERE e.case_id = alert_cases.id AND e.state = ?)", model.EpisodeStateFiring).
		Where(`NOT EXISTS (SELECT 1 FROM alert_case_reports r WHERE r.case_id = alert_cases.id AND r.kind = ? AND r.analysis_version = alert_cases.analysis_version AND r.superseded_at IS NULL AND (r.trigger_kind = ? OR r.status IN (?, ?)))`,
			model.CaseReportKindAI, model.CaseReportTriggerAutomatic, model.CaseReportStatusPending, model.CaseReportStatusRunning).
		Order("CASE priority WHEN 'P0' THEN 0 WHEN 'P1' THEN 1 WHEN 'P2' THEN 2 ELSE 3 END").
		Order("first_member_at ASC, id ASC").Limit(limit).Find(&out).Error
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) CountCaseAutoReportsSince(ctx context.Context, caseID uint64, since time.Time) (int64, error) {
	var n int64
	if err := dbx.WithContext(ctx, r.db).Model(&model.CaseReport{}).
		Where("case_id = ? AND kind = ? AND trigger_kind = ? AND created_at >= ?",
			caseID, model.CaseReportKindAI, model.CaseReportTriggerAutomatic, since.UTC()).
		Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}
