package search

import (
	"errors"
	"strings"
	"testing"
)

func TestUnknownTypeHintsCommaSeparatorForSpaceSeparatedTerms(t *testing.T) {
	q, err := Parse("_type:application 东软")
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	_, err = Resolve(q, testCatalog(), "", nil)
	if !errors.Is(err, ErrUnknownType) {
		t.Fatalf("Resolve() error = %v, want ErrUnknownType", err)
	}
	if !strings.Contains(err.Error(), "comma") {
		t.Fatalf("Resolve() error = %q, want a hint that terms are comma-separated", err)
	}
}
