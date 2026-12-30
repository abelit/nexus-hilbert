package investigator

import (
	"context"

	alertmodel "github.com/abelit/nexus-hilbert/internal/manager/model/alert"
)

// CollectEvidence gathers persisted read-only tool observations for one
// runtime session using the same bounding, redaction and state classification
// as incident investigations. It is safe for case-level report workers.
func CollectEvidence(ctx context.Context, reader EvidenceReader, sessionID string) ([]alertmodel.EvidenceSource, []string, string, int) {
	uc := &Usecase{evidence: reader}
	set := uc.collectEvidence(ctx, sessionID)
	issues := append([]string(nil), set.Issues...)
	return set.Sources, issues, set.Prompt, set.CallCount
}

// CheckEvidenceReference validates citation IDs against the collected sources.
func CheckEvidenceReference(ids []string, sources []alertmodel.EvidenceSource) alertmodel.EvidenceReference {
	return checkReference(ids, sources)
}
