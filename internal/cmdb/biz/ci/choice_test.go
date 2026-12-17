package ci

import (
	"errors"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
	"github.com/abelit/nexus-hilbert/internal/pkg/errs"
)

func choiceSpec(vt value.ValueType, choices ...Choice) AttributeSpec {
	s := spec(1, "data_status", vt)
	s.IsChoice = true
	s.Choices = choices
	return s
}

func TestValidateChoiceValueAcceptsOnlyConfiguredValues(t *testing.T) {
	s := choiceSpec(value.TypeText,
		Choice{Value: "active", Label: "使用中"},
		Choice{Value: "inactive", Label: "未使用"},
	)
	stored, err := s.ValueType.Validate("active")
	if err != nil {
		t.Fatalf("validate active: %v", err)
	}
	if err := s.ValidateChoiceValue(stored); err != nil {
		t.Fatalf("stored choice code rejected: %v", err)
	}
	label, _ := s.ValueType.Validate("使用中")
	if err := s.ValidateChoiceValue(label); !errors.Is(err, ErrValueNotInChoices) || !errors.Is(err, errs.ErrInvalid) {
		t.Fatalf("label error = %v, want ErrValueNotInChoices wrapping ErrInvalid", err)
	}
}

func TestValidateChoiceValueComparesTypedValuesByCanonicalKey(t *testing.T) {
	s := choiceSpec(value.TypeInt, Choice{Value: "1", Label: "高"})
	stored, _ := s.ValueType.Validate(1)
	if err := s.ValidateChoiceValue(stored); err != nil {
		t.Fatalf("numeric choice rejected: %v", err)
	}
	other, _ := s.ValueType.Validate(2)
	if err := s.ValidateChoiceValue(other); !errors.Is(err, ErrValueNotInChoices) {
		t.Fatalf("unknown numeric choice error = %v", err)
	}
}

func TestValidateChoiceValueSkipsDynamicAndNonChoiceAttributes(t *testing.T) {
	dynamic := choiceSpec(value.TypeText, Choice{Value: "active", Label: "使用中"})
	dynamic.HasChoiceWebHook = true
	plain := spec(2, "note", value.TypeText)
	stored, _ := value.TypeText.Validate("anything")
	for _, s := range []AttributeSpec{dynamic, plain, choiceSpec(value.TypeText)} {
		if err := s.ValidateChoiceValue(stored); err != nil {
			t.Fatalf("%s should skip validation: %v", s.Name, err)
		}
	}
}

func TestRepairChoiceValueClassifiesStoredValues(t *testing.T) {
	s := choiceSpec(value.TypeText,
		Choice{Value: "active", Label: "使用中"},
		Choice{Value: "inactive", Label: "未使用"},
		Choice{Value: "dup1", Label: "重复"},
		Choice{Value: "dup2", Label: "重复"},
	)
	if got, status := s.RepairChoiceValue("active"); status != ChoiceRepairValid {
		t.Fatalf("code = %q status=%v, want valid", got.Value, status)
	}
	got, status := s.RepairChoiceValue("使用中")
	if status != ChoiceRepairReplace || got.Value != "active" {
		t.Fatalf("label = %+v status=%v, want replace with active", got, status)
	}
	if _, status := s.RepairChoiceValue("重复"); status != ChoiceRepairAmbiguous {
		t.Fatalf("duplicate label status = %v, want ambiguous", status)
	}
	if _, status := s.RepairChoiceValue("未知"); status != ChoiceRepairUnmatched {
		t.Fatalf("unknown value status = %v, want unmatched", status)
	}
	if _, status := choiceSpec(value.TypeText).RepairChoiceValue("active"); status != ChoiceRepairSkipped {
		t.Fatalf("empty choices status = %v, want skipped", status)
	}
}
