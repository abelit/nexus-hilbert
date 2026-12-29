package store

import (
	"strings"
	"testing"

	"github.com/abelit/nexus-hilbert/internal/cmdb/model/value"
)

// A keyless free-text keyword stays text. Binding it against an integer/float/
// datetime column lets MySQL coerce the string to 0 and match every row whose
// numeric value is zero (the live incident returned 669 unrelated IPAM rows for
// a Chinese keyword). The compiler must not emit those comparisons at all.
func TestFreeTextSearchSkipsNonTextTablesForTextKeyword(t *testing.T) {
	repo, _ := newSearchRepo(t)
	plan := resolvePlan(t, repo, "东软旅服主应用", "", nil)
	built, err := repo.searchQueries(plan, 50, 0, "default")
	if err != nil {
		t.Fatalf("searchQueries() error = %v", err)
	}
	if !strings.Contains(built.pageSQL, value.TableIndexTexts) {
		t.Fatalf("SQL does not query the text index: %s", built.pageSQL)
	}
	for _, table := range []string{value.TableIndexIntegers, value.TableIndexFloats, value.TableIndexDateTime} {
		if strings.Contains(built.pageSQL, table) {
			t.Fatalf("SQL queries %s for a text keyword: %s", table, built.pageSQL)
		}
	}
}

// The flip side: a numeric keyword still matches numeric indexed values. The
// operand is coerced to the column's own carrier rather than bound as text, so
// SQLite and MySQL agree and the index can serve the comparison.
func TestFreeTextSearchMatchesNumericKeyword(t *testing.T) {
	repo, _ := newSearchRepo(t)
	got := runExpr(t, repo, "8")
	want := idSet(t, "1,8,18-19")
	if formatIDs(got) != formatIDs(want) {
		t.Fatalf("free text %q = %s, want %s", "8", formatIDs(got), formatIDs(want))
	}
}
