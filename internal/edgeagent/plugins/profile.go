package plugins

import "runtime"

// Profile selects platform/version-dependent plugin behavior. Legacy is set by
// the edge_legacy build tag used for the Go 1.20 Windows legacy agent; GOOS
// lets tests exercise Windows rendering on other hosts.
type Profile struct {
	Legacy bool
	GOOS   string
}

// ActiveProfile returns the profile for the running binary.
func ActiveProfile() Profile {
	return Profile{Legacy: activeLegacyProfile, GOOS: runtime.GOOS}
}
