package ci

import (
	"fmt"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

// ChoiceRepairStatus classifies one stored value against an attribute's
// configured choices, for the one-off label normalization command.
type ChoiceRepairStatus uint8

const (
	// ChoiceRepairValid means the stored value is already a configured code.
	ChoiceRepairValid ChoiceRepairStatus = iota
	// ChoiceRepairReplace means the stored value is a unique choice label and
	// should be rewritten to that choice's code.
	ChoiceRepairReplace
	// ChoiceRepairAmbiguous means several choices share the stored label.
	ChoiceRepairAmbiguous
	// ChoiceRepairUnmatched means the value matches neither a code nor a label.
	ChoiceRepairUnmatched
	// ChoiceRepairSkipped means the attribute has no static choices to check.
	ChoiceRepairSkipped
)

// hasStaticChoices reports whether this spec has configured static choices that
// a write can be checked against. Dynamic sources cannot be resolved locally.
func (s AttributeSpec) hasStaticChoices() bool {
	return s.IsChoice && !s.HasChoiceWebHook && !s.HasChoiceOther && len(s.Choices) > 0
}

// ValidateChoiceValue rejects stored values that are not configured choice
// VALUES. It is a no-op for non-choice attributes and dynamic choice sources.
func (s AttributeSpec) ValidateChoiceValue(stored value.StoredValue) error {
	if !s.hasStaticChoices() || stored == nil {
		return nil
	}
	key := value.StoredKey(s.ValueType, stored)
	for _, choice := range s.Choices {
		allowed, err := value.CanonicalKey(s.ValueType, choice.Value)
		if err != nil || allowed == "" {
			continue
		}
		if allowed == key {
			return nil
		}
	}
	return fmt.Errorf("%w: attribute %s value %q", ErrValueNotInChoices, s.Name, key)
}

// RepairChoiceValue decides how a stored raw value should be normalized.
// Only an unambiguous label match is rewritten; every other outcome is reported
// to the caller rather than guessed.
func (s AttributeSpec) RepairChoiceValue(raw string) (Choice, ChoiceRepairStatus) {
	if !s.hasStaticChoices() {
		return Choice{}, ChoiceRepairSkipped
	}
	key, err := value.CanonicalKey(s.ValueType, raw)
	if err != nil {
		return Choice{}, ChoiceRepairUnmatched
	}
	for _, choice := range s.Choices {
		allowed, err := value.CanonicalKey(s.ValueType, choice.Value)
		if err != nil || allowed == "" {
			continue
		}
		if allowed == key {
			return choice, ChoiceRepairValid
		}
	}
	trimmed := strings.TrimSpace(raw)
	var matches []Choice
	for _, choice := range s.Choices {
		label := strings.TrimSpace(choice.Label)
		if label == "" {
			label = strings.TrimSpace(fmt.Sprint(choice.Value))
		}
		if label == trimmed {
			matches = append(matches, choice)
		}
	}
	switch len(matches) {
	case 0:
		return Choice{}, ChoiceRepairUnmatched
	case 1:
		return matches[0], ChoiceRepairReplace
	default:
		return Choice{}, ChoiceRepairAmbiguous
	}
}
