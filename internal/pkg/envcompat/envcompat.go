// Package envcompat resolves environment values from the new
// NEXUS_HILBERT_* prefix with a fallback to the legacy ONGRID_* prefix.
//
// New code must read through this package during the rebrand compatibility
// window. The new name wins whenever it is non-empty; the legacy name is
// accepted only as a fallback and logs one deprecation warning per suffix.
package envcompat

import (
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// NewPrefix is the post-rebrand environment prefix.
	NewPrefix = "NEXUS_HILBERT_"
	// LegacyPrefix is the pre-rebrand prefix, accepted for one release cycle.
	LegacyPrefix = "ONGRID_"
)

var warned sync.Map

func resetWarningsForTest() {
	warned = sync.Map{}
}

// Suffix strips either supported prefix. Bare keys are returned unchanged.
func Suffix(key string) string {
	if strings.HasPrefix(key, NewPrefix) {
		return strings.TrimPrefix(key, NewPrefix)
	}
	return strings.TrimPrefix(key, LegacyPrefix)
}

// Lookup resolves suffix from NEXUS_HILBERT_<suffix> first, then
// ONGRID_<suffix>. Empty values are treated as unset. source is "new",
// "legacy" or "default".
func Lookup(suffix string) (value string, ok bool, source string) {
	newValue := valueIfSet(os.LookupEnv(NewPrefix + suffix))
	legacyValue := valueIfSet(os.LookupEnv(LegacyPrefix + suffix))

	switch {
	case newValue != "":
		if legacyValue != "" && legacyValue != newValue {
			warnLegacy(suffix)
		}
		return newValue, true, "new"
	case legacyValue != "":
		warnLegacy(suffix)
		return legacyValue, true, "legacy"
	default:
		return "", false, "default"
	}
}

func valueIfSet(value string, set bool) string {
	if !set {
		return ""
	}
	return value
}

func warnLegacy(suffix string) {
	if strings.HasPrefix(suffix, "TEST_") {
		return
	}
	if _, loaded := warned.LoadOrStore(suffix, struct{}{}); loaded {
		return
	}
	slog.Warn("legacy environment variable is deprecated",
		"legacy", LegacyPrefix+suffix,
		"use", NewPrefix+suffix,
	)
}

// LookupValue is the two-result form used by call sites migrated from
// os.LookupEnv.
func LookupValue(suffix string) (value string, ok bool) {
	value, ok, _ = Lookup(suffix)
	return value, ok
}

// Get returns the resolved value, or "" when neither prefix is set.
func Get(suffix string) string {
	value, _, _ := Lookup(suffix)
	return value
}

// Or returns the resolved value, or def when neither prefix is set.
func Or(suffix, def string) string {
	if value, ok, _ := Lookup(suffix); ok {
		return value
	}
	return def
}

// Bool parses the value with strconv.ParseBool and returns def on error.
func Bool(suffix string, def bool) bool {
	raw, ok, _ := Lookup(suffix)
	if !ok {
		return def
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return parsed
}

// BoolLoose accepts the Edge aliases (yes/no/on/off/enabled/disabled).
func BoolLoose(suffix string, def bool) bool {
	raw, ok, _ := Lookup(suffix)
	if !ok {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "t", "yes", "y", "on", "enabled":
		return true
	case "0", "false", "f", "no", "n", "off", "disabled":
		return false
	default:
		return def
	}
}

// Int parses any base-10 int and returns def on error.
func Int(suffix string, def int) int {
	raw, ok, _ := Lookup(suffix)
	if !ok {
		return def
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return def
	}
	return parsed
}

// PositiveInt parses a positive int and returns def otherwise.
func PositiveInt(suffix string, def int) int {
	parsed := Int(suffix, def)
	if parsed <= 0 {
		return def
	}
	return parsed
}

// Int64 parses any base-10 int64 and returns def on error.
func Int64(suffix string, def int64) int64 {
	raw, ok, _ := Lookup(suffix)
	if !ok {
		return def
	}
	parsed, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return def
	}
	return parsed
}

// Float parses a base-10 float and returns def on error.
func Float(suffix string, def float64) float64 {
	raw, ok, _ := Lookup(suffix)
	if !ok {
		return def
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return def
	}
	return parsed
}

// Duration accepts a Go duration or an integer number of seconds.
func Duration(suffix string, def time.Duration) time.Duration {
	raw, ok, _ := Lookup(suffix)
	if !ok {
		return def
	}
	raw = strings.TrimSpace(raw)
	if parsed, err := time.ParseDuration(raw); err == nil {
		return parsed
	}
	if seconds, err := strconv.Atoi(raw); err == nil {
		return time.Duration(seconds) * time.Second
	}
	return def
}

// PositiveDuration requires a positive Go duration.
func PositiveDuration(suffix string, def time.Duration) time.Duration {
	raw, ok, _ := Lookup(suffix)
	if !ok {
		return def
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(raw))
	if err != nil || parsed <= 0 {
		return def
	}
	return parsed
}

// CSV splits on commas or semicolons, trims each entry, and drops empties.
func CSV(suffix string, def []string) []string {
	raw, ok, _ := Lookup(suffix)
	if !ok {
		return def
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';'
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
