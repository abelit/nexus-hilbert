package store

import (
	"context"
	"strings"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func TestPlanHostMappingReportsMappableReviewAndConflicts(t *testing.T) {
	db := newTestDB(t)
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.AutoMigrate(&citypemodel.CIType{}, &citypemodel.Attribute{}, &citypemodel.CITypeAttribute{}); err != nil {
		t.Fatalf("migrate citype: %v", err)
	}

	typeSeed := []struct {
		id, unique, show model.ID
		name             string
	}{
		{10, 1, 2, "server"},
		{11, 3, 4, "vserver"},
		{12, 5, 6, "host"},
		{13, 8, 9, "platform"},
		{14, 10, 11, "vmware"},
		{15, 12, 13, "virtual_platform"},
	}
	for _, seed := range typeSeed {
		ct := citypemodel.CIType{Name: seed.name, Alias: seed.name, UniqueID: seed.unique, Enabled: true}
		ct.ID = seed.id
		show := seed.show
		ct.ShowID = &show
		if err := db.Create(&ct).Error; err != nil {
			t.Fatalf("seed type %s: %v", seed.name, err)
		}
	}
	// host_kind attribute bound to host so classified existing hosts are reusable.
	kind := citypemodel.Attribute{Name: "host_kind", Alias: "host_kind", ValueType: "2", IsChoice: true, IsIndex: true}
	kind.ID = 7
	if err := db.Create(&kind).Error; err != nil {
		t.Fatalf("seed host_kind: %v", err)
	}
	bind := citypemodel.CITypeAttribute{TypeID: 12, AttrID: 7, DefaultShow: true, Ownership: "source_owned"}
	if err := db.Create(&bind).Error; err != nil {
		t.Fatalf("bind host_kind: %v", err)
	}

	for _, ci := range []struct {
		id, typeID model.ID
	}{
		{1001, 10}, {1002, 10}, {1003, 10}, {1004, 10},
		{1101, 11}, {1102, 11},
		{1201, 12}, {1202, 12},
		{1401, 14},
		{1501, 15},
	} {
		row := cimodel.CI{TypeID: ci.typeID, PropsJSON: "{}"}
		row.ID = ci.id
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed ci %d: %v", ci.id, err)
		}
	}
	values := []struct {
		ciID, attrID model.ID
		text         string
	}{
		{1001, 1, "srv-1"}, {1001, 2, "Server 1"},
		{1002, 1, "dup"}, {1002, 2, "Server dup"},
		{1003, 1, "srv-3"}, {1003, 2, "Server 3"},
		{1004, 1, "dup"}, {1004, 2, "Server dup 2"},
		{1101, 3, "dup"}, {1101, 4, "VM dup"},
		{1102, 3, "vm-1"}, {1102, 4, "VM 1"},
		{1201, 5, "h-1"}, {1201, 6, "Host 1"}, {1201, 7, "physical_server"},
		{1202, 5, "h-2"}, {1202, 6, "Host 2"},
		{1401, 10, "vmw-1"}, {1401, 11, "vCenter"},
		{1501, 12, "vp-1"}, {1501, 13, "Legacy platform"},
	}
	for _, v := range values {
		row := value.ValueIndexText{CIID: v.ciID, AttrID: v.attrID, Value: v.text}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed value %v: %v", v, err)
		}
	}

	before := countCIs(t, db, 10)
	plan, err := PlanHostMapping(context.Background(), db)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if before != countCIs(t, db, 10) {
		t.Fatal("planner modified CIs")
	}
	if len(plan.MissingSources) != 0 || len(plan.MissingTargets) != 0 {
		t.Fatalf("unexpected missing sets: %+v / %+v", plan.MissingSources, plan.MissingTargets)
	}
	if plan.TotalInstances != 10 || plan.Mappable != 5 || plan.ReviewCount != 5 {
		t.Fatalf("totals = total %d mappable %d review %d, want 10/5/5", plan.TotalInstances, plan.Mappable, plan.ReviewCount)
	}
	if len(plan.Conflicts) != 1 || plan.Conflicts[0].Identifier != "dup" || len(plan.Conflicts[0].CIIDs) != 3 {
		t.Fatalf("conflicts = %+v, want one dup conflict with three CIs", plan.Conflicts)
	}
	items := map[model.ID]HostMappingItem{}
	for _, item := range plan.Items {
		items[item.SourceCIID] = item
	}
	if got := items[1001]; got.TargetModel != "host" || got.HostKind != "physical_server" || got.SourceID != "srv-1" {
		t.Fatalf("server item = %+v", got)
	}
	if got := items[1102]; got.TargetModel != "host" || got.HostKind != "virtual_machine" || got.SourceID != "vm-1" {
		t.Fatalf("vserver item = %+v", got)
	}
	if got := items[1201]; got.SourceModel != "host" || got.HostKind != "physical_server" {
		t.Fatalf("existing host item = %+v", got)
	}
	if got := items[1401]; got.TargetModel != "platform" || got.PlatformType != "virtualization" {
		t.Fatalf("vmware item = %+v", got)
	}
	if _, exists := items[1002]; exists {
		t.Fatal("conflicting CI 1002 must not be mappable")
	}
	reasons := map[model.ID]string{}
	for _, r := range plan.Review {
		reasons[r.CIID] = r.Reason
	}
	if reasons[1002] == "" || reasons[1004] == "" || reasons[1101] == "" || reasons[1202] == "" || reasons[1501] == "" {
		t.Fatalf("review reasons = %+v", reasons)
	}
	if !strings.Contains(reasons[1101], "conflict") {
		t.Fatalf("vserver conflict reason = %q", reasons[1101])
	}
}
