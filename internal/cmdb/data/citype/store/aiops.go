package store

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	citypebiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/citype"
	ct "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
)

// EnsureAIOpsModels is an explicit operator action. Lock the small catalogue
// before any snapshot reads so competing installers cannot both see a gap.
// In particular SaveTypeRelation normally upserts by pair.
func (r *Repo) EnsureAIOpsModels(ctx context.Context) (*citypebiz.AIOpsChanges, error) {
	return r.installAIOps(ctx, false, false, false)
}

// EnsureResilienceModels extends the baseline catalogue in the same transaction.
// The site-specific correction must be requested separately from additions.
func (r *Repo) EnsureResilienceModels(ctx context.Context, repairAccountRule bool) (*citypebiz.AIOpsChanges, error) {
	return r.installAIOps(ctx, true, false, repairAccountRule)
}

// EnsureCacheModels applies only the cache overlay. The baseline and resilience
// catalogues must already be installed, so retired models in those older
// catalogues do not block cache upgrades.
func (r *Repo) EnsureCacheModels(ctx context.Context, repairAccountRule bool) (*citypebiz.AIOpsChanges, error) {
	return r.installAIOps(ctx, false, true, repairAccountRule)
}

func (r *Repo) installAIOps(ctx context.Context, resilience, cacheOnly, repairAccountRule bool) (*citypebiz.AIOpsChanges, error) {
	var report *citypebiz.AIOpsChanges
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, table := range []any{&ct.CIType{}, &ct.Attribute{}, &ct.CITypeRelation{}, &ct.RelationType{}, &ct.CITypeGroupItem{}} {
			var ids []int64
			if err := tx.Model(table).Clauses(clause.Locking{Strength: "UPDATE"}).Order("id").Pluck("id", &ids).Error; err != nil {
				return fmt.Errorf("lock AIOps catalogue: %w", err)
			}
		}
		repo := NewRepo(tx.Session(&gorm.Session{DisableNestedTransaction: true}))
		u := citypebiz.NewUsecase(repo, nil)
		var changes *citypebiz.AIOpsChanges
		var err error
		if cacheOnly {
			changes, err = u.InstallAIOpsCacheCatalog(ctx)
		} else {
			changes, err = u.InstallAIOpsCatalog(ctx, resilience)
		}
		if err != nil {
			return err
		}
		// SetTypeGroupMembers would reorder and detach existing members. Append
		// only the new rows, leaving even sparse legacy sort orders intact.
		for _, id := range slices.Sorted(maps.Keys(changes.Groups)) {
			name := changes.Groups[id]
			group, err := repo.TypeGroupByName(ctx, name)
			if err != nil {
				return err
			}
			if group == nil {
				created, err := u.CreateTypeGroup(ctx, name)
				if err != nil {
					return err
				}
				group = &ct.CITypeGroup{}
				group.ID = created.ID
			}
			var last ct.CITypeGroupItem
			if err := tx.Where("group_id = ?", group.ID).Order(clause.OrderByColumn{Column: clause.Column{Name: "order"}, Desc: true}).Limit(1).Find(&last).Error; err != nil {
				return fmt.Errorf("read group position: %w", err)
			}
			if last.Order == 32767 {
				return fmt.Errorf("group %d is full", group.ID)
			}
			if err := tx.Create(&ct.CITypeGroupItem{GroupID: group.ID, TypeID: id, Order: last.Order + 1}).Error; err != nil {
				return fmt.Errorf("append group member: %w", err)
			}
		}
		if repairAccountRule {
			changed, err := repo.repairAccountRule(ctx, u)
			if err != nil {
				return fmt.Errorf("verify account management rule 145: %w", err)
			}
			if changed {
				changes.RepairedRuleID = 145
			}
		}
		report = changes
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("install AIOps models: %w", err)
	}
	return report, nil
}
