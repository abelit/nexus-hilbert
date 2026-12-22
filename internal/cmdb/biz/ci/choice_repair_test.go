package ci

import (
	"context"
	"strings"
	"testing"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

func TestPlanChoiceRepairsClassifiesSingleValues(t *testing.T) {
	s := choiceSpec(value.TypeText,
		Choice{Value: "active", Label: "使用中"},
		Choice{Value: "inactive", Label: "未使用"},
	)
	specs := specsOf(s, spec(2, "note", value.TypeText))
	rows := []ChoiceRepairRow{
		{CIID: 10, TypeID: 1, AttrID: 1, Raw: "active"},
		{CIID: 11, TypeID: 1, AttrID: 1, Raw: "使用中"},
		{CIID: 12, TypeID: 1, AttrID: 1, Raw: "未知"},
	}
	values, changes, unmatched, ambiguous := PlanChoiceRepairs(specs, rows)
	if len(values) != 1 || values[11][1] != "active" {
		t.Fatalf("values = %#v, want only CI 11 normalized to active", values)
	}
	if len(changes) != 1 || changes[0].CIID != 11 || changes[0].OldValue != "使用中" || changes[0].NewValue != "active" {
		t.Fatalf("changes = %+v, want CI 11 使用中 -> active", changes)
	}
	if len(unmatched) != 1 || unmatched[0].CIID != 12 {
		t.Fatalf("unmatched = %+v, want CI 12", unmatched)
	}
	if len(ambiguous) != 0 {
		t.Fatalf("ambiguous = %+v, want none", ambiguous)
	}
}

func TestPlanChoiceRepairsReportsAmbiguousAndSkipsWholeAttribute(t *testing.T) {
	s := choiceSpec(value.TypeText,
		Choice{Value: "a", Label: "相同"},
		Choice{Value: "b", Label: "相同"},
	)
	values, _, _, ambiguous := PlanChoiceRepairs(specsOf(s), []ChoiceRepairRow{
		{CIID: 10, TypeID: 1, AttrID: 1, Raw: "相同"},
	})
	if len(values) != 0 || len(ambiguous) != 1 {
		t.Fatalf("values=%v ambiguous=%+v, want a reported ambiguous value", values, ambiguous)
	}
}

func TestPlanChoiceRepairsNormalizesMultiValuedRowsTogether(t *testing.T) {
	s := choiceSpec(value.TypeText,
		Choice{Value: "prod", Label: "生产"},
		Choice{Value: "dev", Label: "研发"},
	)
	s.IsList = true
	values, changes, unmatched, _ := PlanChoiceRepairs(specsOf(s), []ChoiceRepairRow{
		{CIID: 10, TypeID: 1, AttrID: 1, Raw: "prod"},
		{CIID: 10, TypeID: 1, AttrID: 1, Raw: "研发"},
	})
	if len(unmatched) != 0 || len(changes) != 1 {
		t.Fatalf("unmatched=%+v changes=%+v, want one repaired item", unmatched, changes)
	}
	list, ok := values[10][1].([]any)
	if !ok || len(list) != 2 || list[0] != "prod" || list[1] != "dev" {
		t.Fatalf("multi value = %#v, want [prod dev]", values[10][1])
	}

	// Any unmatched element leaves the whole attribute untouched.
	values, _, unmatched, _ = PlanChoiceRepairs(specsOf(s), []ChoiceRepairRow{
		{CIID: 10, TypeID: 1, AttrID: 1, Raw: "prod"},
		{CIID: 10, TypeID: 1, AttrID: 1, Raw: "研发"},
		{CIID: 10, TypeID: 1, AttrID: 1, Raw: "未知"},
	})
	if len(values) != 0 || len(unmatched) != 1 {
		t.Fatalf("values=%v unmatched=%+v, want the attribute skipped", values, unmatched)
	}
}

type repairRepo struct {
	readRepoStub
	rows    []ChoiceRepairRow
	updates []UpdateInput
	failErr error
}

func (r *repairRepo) ListChoiceRepairRows(context.Context) ([]ChoiceRepairRow, error) {
	return r.rows, nil
}

func (r *repairRepo) UpsertCIValues(_ context.Context, in UpdateInput) ([]Change, error) {
	r.updates = append(r.updates, in)
	if r.failErr != nil {
		return nil, r.failErr
	}
	return nil, nil
}

func repairFixture() (*repairRepo, *resolverStub, *Usecase) {
	ct := citypemodel.CIType{Name: "database", UniqueID: 1, Enabled: true}
	ct.ID = 1
	specs := map[model.ID]AttributeSpec{
		1: {
			ID: 1, Name: "data_status", Alias: "数据状态", ValueType: value.TypeText, IsIndex: true,
			IsChoice: true,
			Choices:  []Choice{{Value: "active", Label: "使用中"}},
		},
		2: {ID: 2, Name: "hostname", Alias: "主机名", ValueType: value.TypeText, IsIndex: true},
	}
	repo := &repairRepo{readRepoStub: readRepoStub{readRepo: readRepo{}}}
	repo.rows = []ChoiceRepairRow{
		{CIID: 10, TypeID: 1, AttrID: 1, Raw: "使用中"},
		{CIID: 11, TypeID: 1, AttrID: 1, Raw: "active"},
		{CIID: 12, TypeID: 1, AttrID: 1, Raw: "未知"},
	}
	res := &resolverStub{ct: ct, specs: specs}
	uc := NewUsecase(repo, res, nil).WithChoiceRepair(repo)
	return repo, res, uc
}

func TestRepairChoiceValuesDryRunDoesNotWrite(t *testing.T) {
	repo, _, uc := repairFixture()
	report, err := uc.RepairChoiceValues(context.Background(), ChoiceRepairInput{DryRun: true})
	if err != nil {
		t.Fatalf("RepairChoiceValues() error = %v", err)
	}
	if len(repo.updates) != 0 {
		t.Fatalf("dry run wrote %d updates", len(repo.updates))
	}
	if !report.DryRun || report.CIsChanged != 1 || report.ValuesChanged != 1 || len(report.Changes) != 1 || len(report.Unmatched) != 1 {
		t.Fatalf("report = %+v, want one planned CI, one change and one unmatched", report)
	}
}

func TestRepairChoiceValuesApplyUsesExistingWritePathWithFullSpecs(t *testing.T) {
	repo, _, uc := repairFixture()
	report, err := uc.RepairChoiceValues(context.Background(), ChoiceRepairInput{DryRun: false})
	if err != nil {
		t.Fatalf("RepairChoiceValues() error = %v", err)
	}
	if len(repo.updates) != 1 {
		t.Fatalf("updates = %d, want 1", len(repo.updates))
	}
	got := repo.updates[0]
	if got.CIID != 10 || got.Values[1] != "active" || got.Audit.Origin != "repair" {
		t.Fatalf("update = %+v, want CI 10 normalized with repair origin", got)
	}
	if len(got.Specs) != 2 || got.Specs[2].Name != "hostname" {
		t.Fatalf("specs = %+v, want the full model attribute set", got.Specs)
	}
	if report.CIsChanged != 1 || len(report.Failed) != 0 {
		t.Fatalf("report = %+v, want one changed CI and no failures", report)
	}
}

func TestRepairChoiceValuesRejectsNonCuratedChoiceAttribute(t *testing.T) {
	repo, res, uc := repairFixture()
	spec := res.specs[1]
	spec.Ownership = citypemodel.OwnershipSourceOwned
	res.specs[1] = spec

	for _, dryRun := range []bool{true, false} {
		report, err := uc.RepairChoiceValues(context.Background(), ChoiceRepairInput{DryRun: dryRun})
		if err != nil {
			t.Fatalf("RepairChoiceValues(dryRun=%v) error = %v", dryRun, err)
		}
		if len(repo.updates) != 0 {
			t.Fatalf("dryRun=%v wrote %d updates, want none for a source-owned attribute", dryRun, len(repo.updates))
		}
		if report.CIsChanged != 0 || report.ValuesChanged != 0 {
			t.Fatalf("dryRun=%v report = %+v, want no changed CI", dryRun, report)
		}
		if len(report.Failed) != 1 || !strings.Contains(report.Failed[0].Reason, "ownership") {
			t.Fatalf("dryRun=%v failed = %+v, want an ownership refusal", dryRun, report.Failed)
		}
	}
}
