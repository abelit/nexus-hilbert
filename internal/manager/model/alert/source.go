package alert

// Incident source values persisted in alert_incidents.source_type.
// Historical native rows may have an empty source because the column predates
// the source contract; empty, nexus_hilbert_builtin and the legacy rebrand
// value ongrid_builtin all count as native.
// Any other value (including prometheus_external and unknown values) is
// treated as non-native fail-closed.
const (
	IncidentSourceLegacy = ""
	IncidentSourceNative = RuleSourceBuiltin
	IncidentSourceMirror = RuleSourcePrometheus
)

// IsNativeIncidentSource reports whether an incident source belongs to the
// native Manager alerting path. Do not reuse this for Rule.SourceType, where
// empty means "custom rule".
func IsNativeIncidentSource(source string) bool {
	return source == IncidentSourceLegacy || source == IncidentSourceNative || source == RuleSourceLegacyBuiltin
}

// NativeIncidentSourceValues returns the SQL/server-side native source set:
// historical empty source, current builtin value and the legacy ongrid value.
func NativeIncidentSourceValues() []string {
	return []string{IncidentSourceLegacy, IncidentSourceNative, RuleSourceLegacyBuiltin}
}

// IsBuiltinRuleSource reports whether a rule is a seeded built-in rule, including
// rows created before the ongrid -> nexus_hilbert rebrand.
func IsBuiltinRuleSource(source string) bool {
	return source == RuleSourceBuiltin || source == RuleSourceLegacyBuiltin
}

// IsNativeSource reports whether this incident belongs to the native path.
func (i Incident) IsNativeSource() bool {
	return IsNativeIncidentSource(i.SourceType)
}
