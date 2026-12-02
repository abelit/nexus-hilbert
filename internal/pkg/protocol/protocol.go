// Package protocol defines identifiers shared by the manager and edge.
package protocol

import "strings"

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
