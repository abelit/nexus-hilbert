package store

import (
	"context"
	"testing"

	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func TestListChoiceRepairRowsReadsLiveChoiceValuesWithTypeID(t *testing.T) {
	repo, db := newCIStoreRepo(t)
	if err := db.AutoMigrate(&citypemodel.Attribute{}); err != nil {
		t.Fatal(err)
	}
	attr := citypemodel.Attribute{Name: "data_status", Alias: "数据状态", ValueType: "2", IsChoice: true, IsIndex: true}
	if err := db.Create(&attr).Error; err != nil {
		t.Fatal(err)
	}
	plain := citypemodel.Attribute{Name: "note", Alias: "备注", ValueType: "2", IsIndex: true}
	if err := db.Create(&plain).Error; err != nil {
		t.Fatal(err)
	}
	ci := cimodel.CI{TypeID: 32}
	if err := db.Create(&ci).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&value.ValueIndexText{CIID: ci.ID, AttrID: attr.ID, Value: "使用中"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&value.ValueIndexText{CIID: ci.ID, AttrID: plain.ID, Value: "not a choice"}).Error; err != nil {
		t.Fatal(err)
	}

	rows, err := repo.ListChoiceRepairRows(context.Background())
	if err != nil {
		t.Fatalf("ListChoiceRepairRows() error = %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, want one row for the choice attribute only", rows)
	}
	if rows[0].CIID != ci.ID || rows[0].TypeID != 32 || rows[0].AttrID != attr.ID || rows[0].Raw != "使用中" {
		t.Fatalf("row = %+v, want CI/type/attr and raw value", rows[0])
	}
}
