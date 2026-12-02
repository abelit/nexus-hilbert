package webshell

import (
	"context"
	"strings"

	"github.com/abelit/nexus-hilbert/internal/pkg/envcompat"
	"github.com/abelit/nexus-hilbert/internal/pkg/protocol"
)

// selectTargetPreface resolves the VNC/RDP preface from the operator policy
// and the Edge agent version. auto prefers the new preface only for v0.23.0+.
func selectTargetPreface(policy, version string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "new":
		return protocol.TargetPreface
	case "legacy":
		return protocol.TargetPrefaceLegacy
	default:
		if protocol.AgentSupportsTargetPreface(version) {
			return protocol.TargetPreface
		}
		return protocol.TargetPrefaceLegacy
	}
}

func (h *Handler) targetPreface(ctx context.Context, edgeID uint64) string {
	policy := envcompat.Or("EDGE_PREFACE_POLICY", "auto")
	version := ""
	if h.edges != nil {
		if edge, err := h.edges.GetByID(ctx, edgeID); err == nil && edge != nil {
			version = edge.AgentVersion
		}
	}
	return selectTargetPreface(policy, version)
}
