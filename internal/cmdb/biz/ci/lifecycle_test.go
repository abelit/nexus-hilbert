package ci

import (
	"context"
	"testing"
	"time"

	model "github.com/abelit/nexus-hilbert/internal/cmdb/model"
	cimodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/ci"
	citypemodel "github.com/abelit/nexus-hilbert/internal/cmdb/model/citype"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

type sweepRepo struct {
	readRepoStub
	cis     []cimodel.CI
	rows    map[model.ID][]ValueRow
	updates []UpdateInput
}

func (r *sweepRepo) ListCIsByType(context.Context, model.ID, int, int) ([]cimodel.CI, int64, error) {
	return r.cis, int64(len(r.cis)), nil
}
func (r *sweepRepo) LoadCI(_ context.Context, id model.ID) (*cimodel.CI, error) {
	for i := range r.cis {
		if r.cis[i].ID == id {
			return &r.cis[i], nil
		}
	}
	return nil, nil
}
func (r *sweepRepo) ValueRowsForCIs(_ context.Context, ids []model.ID) (map[model.ID][]ValueRow, error) {
	out := map[model.ID][]ValueRow{}
	for _, id := range ids {
		out[id] = r.rows[id]
	}
	return out, nil
}
func (r *sweepRepo) UpsertCIValues(_ context.Context, in UpdateInput) ([]Change, error) {
	r.updates = append(r.updates, in)
	return nil, nil
}

type sweepResolver struct {
	set *AttributeSet
}

func (r sweepResolver) ResolveForCI(_ context.Context, ref string) (*AttributeSet, error) {
	if ref == "service_instance" || ref == "1" {
		return r.set, nil
	}
	return nil, nil
}
func (r sweepResolver) RelationBetween(context.Context, model.ID, model.ID) (TypeRelationRule, bool, error) {
	return TypeRelationRule{}, false, nil
}
func (r sweepResolver) HierarchyLevels(context.Context, model.ID, int, bool) (HierarchyLevels, error) {
	return HierarchyLevels{}, nil
}

func TestSweepStaleServiceInstancesMarksRetired(t *testing.T) {
	attrs := map[model.ID]AttributeSpec{
		1: {ID: 1, Name: "service_instance_code", ValueType: value.TypeText, IsUnique: true},
		2: {ID: 2, Name: "observed_at", ValueType: value.TypeDateTime, IsIndex: true},
		3: {ID: 3, Name: "lifecycle_status", ValueType: value.TypeText, Ownership: citypemodel.OwnershipCurated},
		4: {ID: 4, Name: "name", ValueType: value.TypeText},
	}
	set := &AttributeSet{
		Type:  citypemodel.CIType{Base: model.Base{ID: 1}, Name: "service_instance"},
		Specs: attrs, ByName: map[string]model.ID{"service_instance_code": 1, "observed_at": 2, "lifecycle_status": 3, "name": 4},
		ByAlias: map[string]model.ID{}, UniqueAttrID: 1, UniqueAttr: attrs[1], ShowAttr: attrs[4],
	}
	old := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	recent := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	repo := &sweepRepo{
		cis: []cimodel.CI{
			{Base: model.Base{ID: 10}, TypeID: 1},
			{Base: model.Base{ID: 11}, TypeID: 1},
			{Base: model.Base{ID: 12}, TypeID: 1},
		},
		rows: map[model.ID][]ValueRow{
			10: {{AttrID: 1, Table: value.TableIndexTexts, Text: "pod-old"}, {AttrID: 4, Table: value.TableIndexTexts, Text: "old-pod"}, {AttrID: 2, Table: value.TableIndexDateTime, Time: old}, {AttrID: 3, Table: value.TableIndexTexts, Text: "in_use"}},
			11: {{AttrID: 1, Table: value.TableIndexTexts, Text: "pod-new"}, {AttrID: 2, Table: value.TableIndexDateTime, Time: recent}, {AttrID: 3, Table: value.TableIndexTexts, Text: "in_use"}},
			12: {{AttrID: 1, Table: value.TableIndexTexts, Text: "pod-retired"}, {AttrID: 2, Table: value.TableIndexDateTime, Time: old}, {AttrID: 3, Table: value.TableIndexTexts, Text: "retired"}},
		},
	}
	uc := NewUsecase(repo, sweepResolver{set: set}, nil)
	cutoff := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

	dry, err := uc.SweepStaleServiceInstances(context.Background(), ShortLivedSweepInput{Cutoff: cutoff, DryRun: true})
	if err != nil {
		t.Fatalf("dry sweep: %v", err)
	}
	if dry.Scanned != 3 || len(dry.Retired) != 1 || dry.Retired[0].CIID != 10 || dry.Retired[0].Name != "old-pod" || len(repo.updates) != 0 {
		t.Fatalf("dry report = %+v, updates=%d", dry, len(repo.updates))
	}

	report, err := uc.SweepStaleServiceInstances(context.Background(), ShortLivedSweepInput{Cutoff: cutoff})
	if err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if len(report.Retired) != 1 || len(repo.updates) != 1 || repo.updates[0].CIID != 10 {
		t.Fatalf("report = %+v, updates = %+v", report, repo.updates)
	}
	if got := repo.updates[0].Values[3]; got != "retired" {
		t.Fatalf("lifecycle_status written = %v, want retired", got)
	}
}
