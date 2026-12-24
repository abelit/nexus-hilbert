package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	cibiz "github.com/abelit/nexus-hilbert/internal/cmdb/biz/ci"
	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/pkg/dbx"
)

// ModelAliasBackfillItem reports one model's alias backfill.
type ModelAliasBackfillItem struct {
	Model             string `json:"model"`
	CIs               int    `json:"cis"`
	AliasesBackfilled int    `json:"aliases_backfilled"`
	Skipped           int    `json:"skipped"`
}

// ModelAliasBackfillReport is the operator-facing result of filling the
// standard alias attribute on the new AIOps models.
type ModelAliasBackfillReport struct {
	DryRun       bool                     `json:"dry_run"`
	Models       []ModelAliasBackfillItem `json:"models"`
	TotalAliases int                      `json:"total_aliases"`
	TotalSkipped int                      `json:"total_skipped"`
}

// BackfillModelAliases fills missing alias from name on the new AIOps models.
// It never overwrites a non-empty alias and is safe to run repeatedly.
func BackfillModelAliases(ctx context.Context, db *gorm.DB, dryRun bool) (*ModelAliasBackfillReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	modelNames := make([]string, 0, len(cibiz.BuiltinStandardModels()))
	for _, m := range cibiz.BuiltinStandardModels() {
		modelNames = append(modelNames, string(m))
	}
	report := &ModelAliasBackfillReport{DryRun: dryRun, Models: []ModelAliasBackfillItem{}}
	err := db.Transaction(func(tx *gorm.DB) error {
		metas, err := loadHostMappingModelMetas(tx, modelNames)
		if err != nil {
			return err
		}
		for _, modelName := range modelNames {
			meta := metas[modelName]
			if meta == nil {
				return fmt.Errorf("cmdb model aliases: model %q is missing", modelName)
			}
			aliasAttr, ok := meta.ByName["alias"]
			if !ok {
				return fmt.Errorf("cmdb model aliases: %s.alias is not bound; run --ensure-builtin-models first", modelName)
			}
			nameAttr, ok := meta.ByName["name"]
			if !ok {
				return fmt.Errorf("cmdb model aliases: %s.name is not bound", modelName)
			}
			cis, err := loadCIsByType(tx, meta.Type.ID)
			if err != nil {
				return err
			}
			ids := make([]model.ID, 0, len(cis))
			for _, ci := range cis {
				ids = append(ids, ci.ID)
			}
			rowsByCI, err := (&Repo{db: tx}).ValueRowsForCIs(ctx, ids)
			if err != nil {
				return err
			}
			item := ModelAliasBackfillItem{Model: modelName, CIs: len(cis)}
			for _, ci := range cis {
				rows := rowsByCI[ci.ID]
				uniqueValue := rowsText(rows, meta.Type.UniqueID)
				aliasValue := rowsText(rows, aliasAttr.Attribute.ID)
				nameValue := rowsText(rows, nameAttr.Attribute.ID)
				if uniqueValue == "" {
					item.Skipped++
					continue
				}
				if aliasValue != "" || nameValue == "" {
					continue
				}
				item.AliasesBackfilled++
				if dryRun {
					continue
				}
				if _, err := writeCITx(tx, cibiz.WriteSpec{
					TypeRef:      meta.Type.Name,
					TypeID:       meta.Type.ID,
					UniqueAttrID: meta.Type.UniqueID,
					UniqueValue:  uniqueValue,
					Policy:       cibiz.ExistReplace,
					Specs:        meta.Specs,
					Values:       map[model.ID]any{aliasAttr.Attribute.ID: nameValue},
					Audit: cibiz.AuditInfo{
						Origin: "model_aliases",
						Reason: "backfill alias from name",
					},
				}); err != nil {
					return fmt.Errorf("cmdb model aliases: update %s CI %d: %w", modelName, ci.ID, err)
				}
			}
			report.Models = append(report.Models, item)
			report.TotalAliases += item.AliasesBackfilled
			report.TotalSkipped += item.Skipped
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}

// ModelUUIDBackfillItem reports one model's UUID backfill.
type ModelUUIDBackfillItem struct {
	Model           string `json:"model"`
	CIs             int    `json:"cis"`
	UUIDsBackfilled int    `json:"uuids_backfilled"`
	Skipped         int    `json:"skipped"`
}

// ModelUUIDBackfillReport is the operator-facing result of filling the
// standard uuid ID attribute on the new AIOps models.
type ModelUUIDBackfillReport struct {
	DryRun       bool                    `json:"dry_run"`
	Models       []ModelUUIDBackfillItem `json:"models"`
	TotalUUIDs   int                     `json:"total_uuids"`
	TotalSkipped int                     `json:"total_skipped"`
}

// BackfillModelUUIDs fills missing uuid from the model's unique key when that
// value is already a UUID; otherwise it derives a deterministic UUIDv5 so
// repeated runs produce the same ID. Existing uuid values are never replaced.
func BackfillModelUUIDs(ctx context.Context, db *gorm.DB, dryRun bool) (*ModelUUIDBackfillReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	db = dbx.EnsureTenantScope(db.WithContext(ctx))
	modelNames := make([]string, 0, len(cibiz.BuiltinStandardModels()))
	for _, m := range cibiz.BuiltinStandardModels() {
		modelNames = append(modelNames, string(m))
	}
	report := &ModelUUIDBackfillReport{DryRun: dryRun, Models: []ModelUUIDBackfillItem{}}
	err := db.Transaction(func(tx *gorm.DB) error {
		metas, err := loadHostMappingModelMetas(tx, modelNames)
		if err != nil {
			return err
		}
		for _, modelName := range modelNames {
			meta := metas[modelName]
			if meta == nil {
				return fmt.Errorf("cmdb model uuids: model %q is missing", modelName)
			}
			uuidAttr, ok := meta.ByName["uuid"]
			if !ok {
				return fmt.Errorf("cmdb model uuids: %s.uuid is not bound; run --ensure-builtin-models first", modelName)
			}
			cis, err := loadCIsByType(tx, meta.Type.ID)
			if err != nil {
				return err
			}
			ids := make([]model.ID, 0, len(cis))
			for _, ci := range cis {
				ids = append(ids, ci.ID)
			}
			rowsByCI, err := (&Repo{db: tx}).ValueRowsForCIs(ctx, ids)
			if err != nil {
				return err
			}
			item := ModelUUIDBackfillItem{Model: modelName, CIs: len(cis)}
			for _, ci := range cis {
				rows := rowsByCI[ci.ID]
				existingUUID := rowsText(rows, uuidAttr.Attribute.ID)
				if existingUUID != "" {
					continue
				}
				uniqueValue := strings.TrimSpace(rowsText(rows, meta.Type.UniqueID))
				if uniqueValue == "" {
					item.Skipped++
					continue
				}
				newUUID := deterministicModelUUID(modelName, uniqueValue)
				item.UUIDsBackfilled++
				if dryRun {
					continue
				}
				if _, err := writeCITx(tx, cibiz.WriteSpec{
					TypeRef:      meta.Type.Name,
					TypeID:       meta.Type.ID,
					UniqueAttrID: meta.Type.UniqueID,
					UniqueValue:  uniqueValue,
					Policy:       cibiz.ExistReplace,
					Specs:        meta.Specs,
					Values:       map[model.ID]any{uuidAttr.Attribute.ID: newUUID},
					Audit: cibiz.AuditInfo{
						Origin: "model_uuids",
						Reason: "backfill standard uuid id",
					},
				}); err != nil {
					return fmt.Errorf("cmdb model uuids: update %s CI %d: %w", modelName, ci.ID, err)
				}
			}
			report.Models = append(report.Models, item)
			report.TotalUUIDs += item.UUIDsBackfilled
			report.TotalSkipped += item.Skipped
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}

func deterministicModelUUID(modelName, uniqueValue string) string {
	if parsed, err := uuid.Parse(uniqueValue); err == nil {
		return parsed.String()
	}
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("cmdb:"+modelName+":"+uniqueValue)).String()
}
