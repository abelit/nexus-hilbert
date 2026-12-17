package ci

import (
	"errors"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/cmdb/model"
	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func TestPlanRejectsLabelWrittenToChoiceAttribute(t *testing.T) {
	s := choiceSpec(value.TypeText,
		Choice{Value: "active", Label: "使用中"},
	)
	specs := specsOf(s)
	_, _, err := PlanValueUpsert(10, 3, specs, nil, map[model.ID]any{1: "使用中"})
	if !errors.Is(err, ErrValueNotInChoices) || !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("error = %v, want ErrValueNotInChoices wrapping ErrInvalid", err)
	}
	plan, _, err := PlanValueUpsert(10, 3, specs, nil, map[model.ID]any{1: "active"})
	if err != nil {
		t.Fatalf("configured choice rejected: %v", err)
	}
	if len(plan.Inserts) != 1 {
		t.Fatalf("plan = %+v, want one insert", plan)
	}
}

func TestPlanRejectsUnknownItemInMultiChoice(t *testing.T) {
	s := choiceSpec(value.TypeText,
		Choice{Value: "prod", Label: "生产"},
		Choice{Value: "dev", Label: "研发"},
	)
	s.IsList = true
	specs := specsOf(s)
	_, _, err := PlanValueUpsert(10, 3, specs, nil, map[model.ID]any{1: []any{"prod", "生产"}})
	if !errors.Is(err, ErrValueNotInChoices) {
		t.Fatalf("error = %v, want ErrValueNotInChoices", err)
	}
	if _, _, err := PlanValueUpsert(10, 3, specs, nil, map[model.ID]any{1: []any{"prod", "dev"}}); err != nil {
		t.Fatalf("configured multi values rejected: %v", err)
	}
}

func TestPlanSkipsChoiceValidationForDynamicChoices(t *testing.T) {
	s := choiceSpec(value.TypeText, Choice{Value: "active", Label: "使用中"})
	s.HasChoiceOther = true
	_, _, err := PlanValueUpsert(10, 3, specsOf(s), nil, map[model.ID]any{1: "remote-value"})
	if err != nil {
		t.Fatalf("dynamic choice rejected: %v", err)
	}
}
