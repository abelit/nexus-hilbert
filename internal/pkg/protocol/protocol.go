// Package protocol defines identifiers shared by the manager and edge.
package protocol

import (
	"strconv"
	"strings"
)

const (
	// ShellSubprotocol is the post-rebrand WebSocket subprotocol.
	ShellSubprotocol = "nexus-hilbert.shell.v1"
	// ShellSubprotocolLegacy is accepted during the compatibility window.
	ShellSubprotocolLegacy = "ongrid.shell.v1"
	// TargetPreface introduces the VNC/RDP loopback target line.
	TargetPreface = "NEXUS-HILBERT-TARGET "
	// TargetPrefaceLegacy is accepted during the compatibility window.
	TargetPrefaceLegacy = "ONGRID-TARGET "
)

// ShellSubprotocols lists the advertised subprotocols, newest first.
func ShellSubprotocols() []string {
	return []string{ShellSubprotocol, ShellSubprotocolLegacy}
}

// AgentSupportsTargetPreface reports whether an Edge agent version supports
// the Nexus Hilbert target preface. The first supporting release is v0.23.0;
// unknown or malformed versions fall back to the legacy preface.
func AgentSupportsTargetPreface(version string) bool {
	raw := strings.TrimSpace(strings.TrimPrefix(version, "v"))
	if raw == "" {
		return false
	}
	if idx := strings.IndexByte(raw, '-'); idx >= 0 {
		raw = raw[:idx]
	}
	parts := strings.Split(raw, ".")
	if len(parts) < 3 {
		return false
	}
	nums := make([]int, 0, 3)
	for _, part := range parts[:3] {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return false
		}
		nums = append(nums, n)
	}
	if nums[0] != 0 {
		return nums[0] > 0
	}
	if nums[1] != 23 {
		return nums[1] > 23
	}
	return nums[2] >= 0
}

// ParseTargetPreface parses either supported VNC/RDP preface.
func ParseTargetPreface(line string) (string, bool) {
	for _, prefix := range []string{TargetPreface, TargetPrefaceLegacy} {
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		target := strings.TrimSpace(strings.TrimPrefix(line, prefix))
		if target == "" {
			return "", false
		}
		return target, true
	}
	return "", false
}
