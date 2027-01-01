//go:build linux && race

package resultanalysis

import "runtime/debug"

// ThreadSanitizer reserves a large address space for its shadow memory, which
// RLIMIT_DATA makes unmappable in a -race worker. Keep the Go heap limit and
// leave the OS address-space cap to production (non-race) builds.
func restrictMemory() error {
	debug.SetMemoryLimit(256 << 20)
	return nil
}
