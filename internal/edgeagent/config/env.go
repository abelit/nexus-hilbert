package config

import (
	"time"

	"github.com/abelit/nexus-hilbert/internal/pkg/envcompat"
)

// EnvDuration reads a positive duration, or returns fallback.
func EnvDuration(key string, fallback time.Duration) time.Duration {
	return envcompat.PositiveDuration(envcompat.Suffix(key), fallback)
}

// EnvInt reads a positive integer, or returns fallback.
func EnvInt(key string, fallback int) int {
	return envcompat.PositiveInt(envcompat.Suffix(key), fallback)
}

// EnvBool accepts the Edge boolean aliases, or returns fallback.
func EnvBool(key string, fallback bool) bool {
	return envcompat.BoolLoose(envcompat.Suffix(key), fallback)
}

// EnvOr reads an env var, returning def when unset/empty.
func EnvOr(key, def string) string {
	return envcompat.Or(envcompat.Suffix(key), def)
}
