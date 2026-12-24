package store

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"

	"gorm.io/gorm"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	valuemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

const (
	hostMemTotalBytesAttr  = "mem_total_bytes"
	hostDiskTotalBytesAttr = "disk_total_bytes"
)

// HostAttributeMigrationReport is the operator-facing result of moving the
// host byte-count attributes from TEXT to FLOAT EAV storage.
type HostAttributeMigrationReport struct {
	DryRun       bool                         `json:"dry_run"`
	Attributes   []HostAttributeMigrationItem `json:"attributes"`
	TotalRows    int64                        `json:"total_rows"`
	MigratedRows int64                        `json:"migrated_rows"`
}

// HostAttributeMigrationItem describes one attribute touched by the migration.
type HostAttributeMigrationItem struct {
	Attribute       string   `json:"attribute"`
	AttributeID     model.ID `json:"attribute_id"`
	FromType        string   `json:"from_type"`
	ToType          string   `json:"to_type"`
	Rows            int64    `json:"rows"`
	MigratedRows    int64    `json:"migrated_rows"`
	AlreadyMigrated bool     `json:"already_migrated,omitempty"`
}

type textAttributeValue struct {
	CIID  model.ID `gorm:"column:ci_id"`
	Value string   `gorm:"column:value"`
}

// MigrateHostAttributeTypes converts the two host byte-count attributes from
// TEXT to FLOAT. It is an explicit maintenance command, not a startup side
// effect: the attribute value type is immutable through the normal API, and
// the database needs matching value-table rows.
//
// The migration is idempotent and all-or-nothing in a transaction. A dry run
// validates every value and reports counts without writing.
func MigrateHostAttributeTypes(ctx context.Context, db *gorm.DB, dryRun bool) (*HostAttributeMigrationReport, error) {
	if db == nil {
		return nil, errNilDB
	}
	if dryRun {
		return inspectHostAttributeMigration(db.WithContext(ctx))
	}
	report := &HostAttributeMigrationReport{DryRun: false, Attributes: []HostAttributeMigrationItem{}}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		got, err := inspectHostAttributeMigration(tx)
		if err != nil {
			return err
		}
		report = got
		report.DryRun = false
		for i := range report.Attributes {
			item := &report.Attributes[i]
			if item.AlreadyMigrated || item.Rows == 0 {
				continue
			}
			attrID := item.AttributeID
			rows, err := loadTextAttributeValues(tx, attrID)
			if err != nil {
				return err
			}
			floats := make([]valuemodel.ValueIndexFloat, 0, len(rows))
			for _, row := range rows {
				value, err := parseHostByteValue(row.Value)
				if err != nil {
					return fmt.Errorf("cmdb host attribute migration: %s ci %d: %w", item.Attribute, row.CIID, err)
				}
				floats = append(floats, valuemodel.ValueIndexFloat{
					CIID: row.CIID, AttrID: attrID, Value: value,
				})
			}
			if len(floats) > 0 {
				if err := tx.Create(&floats).Error; err != nil {
					return fmt.Errorf("cmdb host attribute migration: insert floats for %s: %w", item.Attribute, err)
				}
			}
			deleted, err := deleteTextAttributeValues(tx, attrID)
			if err != nil {
				return err
			}
			if deleted != int64(len(rows)) {
				return fmt.Errorf("cmdb host attribute migration: %s deleted %d of %d text values", item.Attribute, deleted, len(rows))
			}
			res := tx.Model(&citypemodel.Attribute{}).
				Where("id = ? AND value_type = ?", attrID, string(valuemodel.TypeText)).
				Update("value_type", string(valuemodel.TypeFloat))
			if res.Error != nil {
				return fmt.Errorf("cmdb host attribute migration: update %s type: %w", item.Attribute, res.Error)
			}
			if res.RowsAffected != 1 {
				return fmt.Errorf("cmdb host attribute migration: update %s type affected %d rows, want 1", item.Attribute, res.RowsAffected)
			}
			item.MigratedRows = int64(len(rows))
			item.FromType = string(valuemodel.TypeText)
			report.MigratedRows += item.MigratedRows
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return report, nil
}

func inspectHostAttributeMigration(db *gorm.DB) (*HostAttributeMigrationReport, error) {
	report := &HostAttributeMigrationReport{DryRun: true, Attributes: []HostAttributeMigrationItem{}}
	attrs, err := loadHostByteAttributes(db)
	if err != nil {
		return nil, err
	}
	for _, attr := range attrs {
		item := HostAttributeMigrationItem{
			Attribute:   attr.Name,
			AttributeID: attr.ID,
			FromType:    attr.ValueType,
			ToType:      string(valuemodel.TypeFloat),
		}
		switch attr.ValueType {
		case string(valuemodel.TypeFloat):
			var floats int64
			if err := db.Model(&valuemodel.ValueIndexFloat{}).
				Where("attr_id = ?", attr.ID).Count(&floats).Error; err != nil {
				return nil, fmt.Errorf("cmdb host attribute migration: count floats for %s: %w", attr.Name, err)
			}
			textRows, err := loadTextAttributeValues(db, attr.ID)
			if err != nil {
				return nil, err
			}
			if len(textRows) > 0 {
				return nil, fmt.Errorf("cmdb host attribute migration: %s is already FLOAT but has %d text value(s)", attr.Name, len(textRows))
			}
			item.AlreadyMigrated = true
			item.Rows = floats
			report.Attributes = append(report.Attributes, item)
			report.TotalRows += floats
		case string(valuemodel.TypeText):
			rows, err := loadTextAttributeValues(db, attr.ID)
			if err != nil {
				return nil, err
			}
			for _, row := range rows {
				if _, err := parseHostByteValue(row.Value); err != nil {
					return nil, fmt.Errorf("cmdb host attribute migration: %s ci %d: %w", attr.Name, row.CIID, err)
				}
			}
			item.Rows = int64(len(rows))
			report.Attributes = append(report.Attributes, item)
			report.TotalRows += item.Rows
		default:
			return nil, fmt.Errorf("cmdb host attribute migration: %s has unsupported value_type %q", attr.Name, attr.ValueType)
		}
	}
	return report, nil
}

func loadHostByteAttributes(db *gorm.DB) ([]citypemodel.Attribute, error) {
	names := []string{hostMemTotalBytesAttr, hostDiskTotalBytesAttr}
	var attrs []citypemodel.Attribute
	if err := db.Where("name IN ?", names).Order("name").Find(&attrs).Error; err != nil {
		return nil, fmt.Errorf("cmdb host attribute migration: load attributes: %w", err)
	}
	if len(attrs) != len(names) {
		found := map[string]bool{}
		for _, attr := range attrs {
			found[attr.Name] = true
		}
		for _, name := range names {
			if !found[name] {
				return nil, fmt.Errorf("cmdb host attribute migration: attribute %q is missing", name)
			}
		}
	}
	return attrs, nil
}

func loadTextAttributeValues(db *gorm.DB, attrID model.ID) ([]textAttributeValue, error) {
	var rows []textAttributeValue
	if err := db.Model(&valuemodel.ValueText{}).
		Select("ci_id, value").
		Where("attr_id = ?", attrID).
		Order("ci_id").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("cmdb host attribute migration: load unindexed text values for attr %d: %w", attrID, err)
	}
	var indexed []textAttributeValue
	if err := db.Model(&valuemodel.ValueIndexText{}).
		Select("ci_id, value").
		Where("attr_id = ?", attrID).
		Order("ci_id").
		Find(&indexed).Error; err != nil {
		return nil, fmt.Errorf("cmdb host attribute migration: load indexed text values for attr %d: %w", attrID, err)
	}
	rows = append(rows, indexed...)
	return rows, nil
}

func deleteTextAttributeValues(db *gorm.DB, attrID model.ID) (int64, error) {
	res := db.Where("attr_id = ?", attrID).Delete(&valuemodel.ValueText{})
	if res.Error != nil {
		return 0, fmt.Errorf("cmdb host attribute migration: delete text values for attr %d: %w", attrID, res.Error)
	}
	deleted := res.RowsAffected
	res = db.Where("attr_id = ?", attrID).Delete(&valuemodel.ValueIndexText{})
	if res.Error != nil {
		return 0, fmt.Errorf("cmdb host attribute migration: delete indexed text values for attr %d: %w", attrID, res.Error)
	}
	deleted += res.RowsAffected
	return deleted, nil
}

func parseHostByteValue(raw string) (float64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, fmt.Errorf("empty byte value")
	}
	value, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, fmt.Errorf("byte value is not numeric")
	}
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return 0, fmt.Errorf("byte value is not a finite non-negative number")
	}
	return value, nil
}
