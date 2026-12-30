package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

// InvestigationBudget implements the shared database-backed investigation
// concurrency gate.
type InvestigationBudget struct {
	db *gorm.DB
}

func NewInvestigationBudget(db *gorm.DB) *InvestigationBudget {
	return &InvestigationBudget{db: db}
}

func (b *InvestigationBudget) locking(ctx context.Context) *gorm.DB {
	tx := dbx.WithContext(ctx, b.db)
	if b.db.Dialector.Name() == "mysql" {
		tx = tx.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	return tx
}

func (b *InvestigationBudget) Acquire(ctx context.Context, key, kind, owner string, limit int, now, leaseUntil time.Time) (bool, error) {
	if limit <= 0 {
		return true, nil
	}
	if key == "" || kind == "" || owner == "" {
		return false, fmt.Errorf("%w: investigation budget requires key, kind and owner", errs.ErrInvalid)
	}
	now = now.UTC()
	if leaseUntil.IsZero() || !leaseUntil.After(now) {
		return false, fmt.Errorf("%w: investigation budget lease must be in the future", errs.ErrInvalid)
	}
	allowed := false
	err := dbx.Transaction(ctx, b.db, func(txCtx context.Context) error {
		seed := model.InvestigationBudgetLock{Name: "shared"}
		if err := dbx.WithContext(txCtx, b.db).Clauses(clause.OnConflict{DoNothing: true}).Create(&seed).Error; err != nil {
			return err
		}
		var lock model.InvestigationBudgetLock
		if err := b.locking(txCtx).Where("name = ?", "shared").First(&lock).Error; err != nil {
			return err
		}
		if err := dbx.WithContext(txCtx, b.db).Where("lease_until < ?", now).
			Delete(&model.InvestigationSlot{}).Error; err != nil {
			return err
		}
		var existing model.InvestigationSlot
		qerr := dbx.WithContext(txCtx, b.db).Where("slot_key = ?", key).First(&existing).Error
		if qerr == nil {
			allowed = false
			return nil
		}
		if !errors.Is(qerr, gorm.ErrRecordNotFound) {
			return qerr
		}
		var count int64
		if err := dbx.WithContext(txCtx, b.db).Model(&model.InvestigationSlot{}).Count(&count).Error; err != nil {
			return err
		}
		if count >= int64(limit) {
			allowed = false
			return nil
		}
		slot := &model.InvestigationSlot{
			SlotKey: key, Kind: kind, LeaseOwner: owner, LeaseUntil: leaseUntil.UTC(),
		}
		if err := dbx.WithContext(txCtx, b.db).Create(slot).Error; err != nil {
			if isDuplicateKey(err) {
				allowed = false
				return nil
			}
			return err
		}
		allowed = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return allowed, nil
}

func (b *InvestigationBudget) Release(ctx context.Context, key, owner string) error {
	if key == "" || owner == "" {
		return fmt.Errorf("%w: investigation budget release requires key and owner", errs.ErrInvalid)
	}
	return dbx.WithContext(ctx, b.db).
		Where("slot_key = ? AND lease_owner = ?", key, owner).
		Delete(&model.InvestigationSlot{}).Error
}
