package notify

import "strings"

// businessSeverities is the single ordered business-severity ladder that all
// alert comparisons must use. Keep it in ascending order.
var businessSeverities = [...]Severity{
	SeverityInfo,
	SeverityWarning,
	SeverityImportant,
	SeverityCritical,
	SeverityDisaster,
}

// legacySeverityAliases maps the only reviewed historical aliases onto the
// five-level business contract. Unverified aliases must not be accepted here;
// they belong in the migration gap list until reviewed per source.
var legacySeverityAliases = map[string]Severity{
	"error": SeverityImportant,
	"high":  SeverityImportant,
}

// BusinessSeverities returns the five business severities in ascending order.
// The returned slice is a copy; callers may not mutate the shared ladder.
func BusinessSeverities() []Severity {
	out := make([]Severity, len(businessSeverities))
	copy(out, businessSeverities[:])
	return out
}

// LegacySeverityAliases returns a copy of the reviewed legacy alias map.
func LegacySeverityAliases() map[string]Severity {
	out := make(map[string]Severity, len(legacySeverityAliases))
	for alias, canonical := range legacySeverityAliases {
		out[alias] = canonical
	}
	return out
}

// NormalizeSeverity trims and lowercases raw, then maps it to one of the five
// business severities. Known legacy aliases (error/high) map to important.
// The second result is false for unknown values and for control-only "none".
func NormalizeSeverity(raw string) (Severity, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", false
	}
	if alias, ok := legacySeverityAliases[s]; ok {
		return alias, true
	}
	for _, sev := range businessSeverities {
		if s == string(sev) {
			return sev, true
		}
	}
	return "", false
}

// IsBusinessSeverity reports whether raw maps to a five-level business severity.
func IsBusinessSeverity(raw string) bool {
	_, ok := NormalizeSeverity(raw)
	return ok
}

// SeverityRank returns the 0-based position in
// info < warning < important < critical < disaster.
// Known legacy aliases resolve to their canonical rank; unknown values,
// empty strings and control-only "none" return (0, false).
func SeverityRank(raw string) (int, bool) {
	sev, ok := NormalizeSeverity(raw)
	if !ok {
		return 0, false
	}
	for i, candidate := range businessSeverities {
		if candidate == sev {
			return i, true
		}
	}
	return 0, false
}

// SeverityAtLeast reports whether actual meets the minimum floor. An empty or
// unknown floor does not gate (keeps pre-existing misconfigured channel/flow
// behaviour from silently dropping alerts). An unknown or control-only actual
// value never meets an explicit known floor.
func SeverityAtLeast(actual, floor string) bool {
	if strings.TrimSpace(floor) == "" {
		return true
	}
	floorRank, ok := SeverityRank(floor)
	if !ok {
		return true
	}
	actualRank, ok := SeverityRank(actual)
	if !ok {
		return false
	}
	return actualRank >= floorRank
}
