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

func (r *CaseRepo) ListObservingCases(ctx context.Context, limit int) ([]model.Case, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []model.Case
	err := dbx.WithContext(ctx, r.db).Model(&model.Case{}).
		Where("status = ?", model.CaseStatusObserving).
		Order("observation_until ASC").Order("id ASC").Limit(limit).Find(&out).Error
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) ListCaseRecoveryChecks(ctx context.Context, caseID uint64, limit int) ([]model.CaseRecoveryCheck, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var out []model.CaseRecoveryCheck
	err := dbx.WithContext(ctx, r.db).Where("case_id = ?", caseID).
		Order("observed_at DESC, id DESC").Limit(limit).Find(&out).Error
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) CreateCaseRecoveryCheck(ctx context.Context, c *model.CaseRecoveryCheck) error {
	if c == nil || c.Scope == "" || c.CaseID == 0 {
		return fmt.Errorf("%w: recovery check requires scope and case id", errs.ErrInvalid)
	}
	if strings.TrimSpace(c.CheckType) == "" || strings.TrimSpace(c.Status) == "" {
		return fmt.Errorf("%w: recovery check type and status required", errs.ErrInvalid)
	}
	if c.ObservedAt.IsZero() {
		c.ObservedAt = time.Now().UTC()
	}
	if strings.TrimSpace(c.Source) == "" {
		c.Source = "external_probe"
	}
	return dbx.WithContext(ctx, r.db).Create(c).Error
}

func (r *CaseRepo) GetRecoveryPolicy(ctx context.Context, domainID, serviceKey string) (*model.CaseRecoveryPolicy, error) {
	domainID = strings.TrimSpace(domainID)
	if domainID == "" {
		domainID = "default"
	}
	var row model.CaseRecoveryPolicy
	err := dbx.WithContext(ctx, r.db).
		Where("domain_id = ? AND service_key = ?", domainID, strings.TrimSpace(serviceKey)).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errs.ErrNotFound
		}
		return nil, err
	}
	return &row, nil
}

func (r *CaseRepo) ListRecoveryPolicies(ctx context.Context, domainID string) ([]model.CaseRecoveryPolicy, error) {
	tx := dbx.WithContext(ctx, r.db).Model(&model.CaseRecoveryPolicy{})
	if strings.TrimSpace(domainID) != "" {
		tx = tx.Where("domain_id = ?", strings.TrimSpace(domainID))
	}
	var out []model.CaseRecoveryPolicy
	if err := tx.Order("domain_id ASC, service_key ASC").Find(&out).Error; err != nil {
		return nil, err
	}
	return out, nil
}

func (r *CaseRepo) UpsertRecoveryPolicy(ctx context.Context, p *model.CaseRecoveryPolicy) error {
	if p == nil || strings.TrimSpace(p.DomainID) == "" || strings.TrimSpace(p.ServiceKey) == "" {
		return fmt.Errorf("%w: recovery policy requires domain and service key", errs.ErrInvalid)
	}
	if p.PolicyVersion == "" {
		p.PolicyVersion = model.RecoveryPolicyDefaultVersion
	}
	if p.WindowSeconds <= 0 {
		p.WindowSeconds = 600
	}
	updates := clause.AssignmentColumns([]string{
		"policy_version", "require_availability_probe", "require_critical_transaction",
		"max_error_rate", "max_latency_ms", "availability_query", "availability_min_value",
		"error_rate_query", "latency_query", "window_seconds", "enabled", "updated_by", "updated_at",
	})
	if err := dbx.WithContext(ctx, r.db).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "domain_id"}, {Name: "service_key"}},
		DoUpdates: updates,
	}).Create(p).Error; err != nil {
		return err
	}
	stored, err := r.GetRecoveryPolicy(ctx, p.DomainID, p.ServiceKey)
	if err != nil {
		return err
	}
	*p = *stored
	return nil
}
