// Package protocol defines identifiers shared by the manager and edge.
package protocol

import "strings"

const (
	// ShellSubprotocol is the WebSocket subprotocol for the webshell.
	ShellSubprotocol = "nexus-hilbert.shell.v1"
	// TargetPreface introduces the VNC/RDP loopback target line.
	TargetPreface = "NEXUS-HILBERT-TARGET "
)

// ShellSubprotocols lists the advertised subprotocols.
func ShellSubprotocols() []string {
	return []string{ShellSubprotocol}
}

// ParseTargetPreface parses the VNC/RDP preface.
func ParseTargetPreface(line string) (string, bool) {
	if !strings.HasPrefix(line, TargetPreface) {
		return "", false
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, TargetPreface))
	if target == "" {
		return "", false
	}
	return target, true
}
