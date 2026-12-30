package alert

import model "github.com/abelit/nexus-hilbert/internal/manager/model/alert"

// SourceMode is the server-controlled lifecycle mode for an alert source.
type SourceMode string

const (
	SourceModeOff    SourceMode = "off"
	SourceModeShadow SourceMode = "shadow"
	SourceModeActive SourceMode = "active"
)

// SourcePolicy is the persisted-or-derived rule set that decides which side
// effects an incident source may trigger. It is deliberately fail-closed:
// any source that is not explicitly native or mirror+active gets no formal
// writes and no automatic actions.
type SourcePolicy struct {
	SourceType             string
	Mode                   SourceMode
	PolicyVersion          string
	WriteFormalInstances   bool
	AllowAutoNotify        bool
	AllowAutoRetry         bool
	AllowAutoWorkflow      bool
	AllowAutoTicket        bool
	AllowAutoInvestigation bool
	AllowBackfill          bool
	AllowLegacyQueries     bool
	AllowManualSilence     bool
}

// DefaultSourcePolicy returns the M1 policy for a persisted incident source.
// Native rows (including historical empty source) keep their existing
// behaviour. Mirror rows default to shadow: isolated, no formal writes and no
// automatic side effects. Unknown sources fail closed.
func DefaultSourcePolicy(sourceType string) SourcePolicy {
	if model.IsNativeIncidentSource(sourceType) {
		return nativeSourcePolicy(sourceType)
	}
	if sourceType == model.IncidentSourceMirror {
		return SourcePolicyForMode(sourceType, SourceModeShadow)
	}
	return SourcePolicyForMode(sourceType, SourceModeOff)
}

// SourcePolicyForMode builds the policy for a source under an explicit mode.
// Mirror active mode is the only mirror mode allowed to write formal
// instances, and even then no automatic notification/workflow/ticket/
// per-incident investigation is permitted.
func SourcePolicyForMode(sourceType string, mode SourceMode) SourcePolicy {
	if model.IsNativeIncidentSource(sourceType) {
		return nativeSourcePolicy(sourceType)
	}
	p := SourcePolicy{
		SourceType:    sourceType,
		Mode:          mode,
		PolicyVersion: "m1-" + string(mode) + "-v1",
	}
	if sourceType == model.IncidentSourceMirror && mode == SourceModeActive {
		p.WriteFormalInstances = true
	}
	return p
}

func nativeSourcePolicy(sourceType string) SourcePolicy {
	return SourcePolicy{
		SourceType:             sourceType,
		Mode:                   SourceModeActive,
		PolicyVersion:          "m1-native-v1",
		WriteFormalInstances:   true,
		AllowAutoNotify:        true,
		AllowAutoRetry:         true,
		AllowAutoWorkflow:      true,
		AllowAutoInvestigation: true,
		AllowBackfill:          true,
		AllowLegacyQueries:     true,
		AllowManualSilence:     true,
	}
}

// sourcePolicyForIncident resolves the policy from the persisted incident
// source. Callers must only pass an incident loaded from / persisted by the
// server, never a raw request label.
func sourcePolicyForIncident(incident *model.Incident) SourcePolicy {
	if incident == nil {
		return SourcePolicyForMode("", SourceModeOff)
	}
	return DefaultSourcePolicy(incident.SourceType)
}
